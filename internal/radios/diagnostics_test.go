package radios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/diagnostics"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// consoleLink stands in for a serial port: it yields recorded-style console
// output, then idles like the Windows link (a bounded wait, then 0 bytes).
// Any write is recorded so tests can prove capture never writes.
type consoleLink struct {
	mu     sync.Mutex
	chunks [][]byte
	writes int
	closed bool
	done   chan struct{}
	once   sync.Once
}

func newConsoleLink(out ...string) *consoleLink {
	l := &consoleLink{done: make(chan struct{})}
	for _, s := range out {
		l.chunks = append(l.chunks, []byte(s))
	}
	return l
}

func (l *consoleLink) Read(p []byte) (int, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return 0, errors.New("closed")
	}
	if len(l.chunks) > 0 {
		n := copy(p, l.chunks[0])
		l.chunks[0] = l.chunks[0][n:]
		if len(l.chunks[0]) == 0 {
			l.chunks = l.chunks[1:]
		}
		l.mu.Unlock()
		return n, nil
	}
	l.mu.Unlock()
	select {
	case <-l.done:
		return 0, errors.New("closed")
	case <-time.After(20 * time.Millisecond):
		return 0, nil
	}
}

func (l *consoleLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writes++
	return len(p), nil
}

func (l *consoleLink) Close() error {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *consoleLink) writeCount() int { l.mu.Lock(); defer l.mu.Unlock(); return l.writes }

// ESP-IDF v4.4.7 panic.c:261-265,383 and the esptool-documented ROM reset
// line, repeated: a crash loop.
const crashLoop = "Guru Meditation Error: Core  0 panic'ed (StoreProhibited). Exception was unhandled.\r\n" +
	"Backtrace: 0x400d1a2b:0x3ffb1f20 0x400d3c4d:0x3ffb1f40\r\nRebooting...\r\n" +
	"rst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\r\n"

// dialer installs a fake dial and returns an accessor for the specs dialled.
func dialer(h *Hub, links map[string]*consoleLink) func() []transport.Spec {
	var mu sync.Mutex
	var dialled []transport.Spec
	h.dial = func(_ context.Context, s transport.Spec) (transport.Link, error) {
		mu.Lock()
		defer mu.Unlock()
		dialled = append(dialled, s)
		if l, ok := links[s.Address]; ok {
			return l, nil
		}
		return nil, context.DeadlineExceeded
	}
	return func() []transport.Spec {
		mu.Lock()
		defer mu.Unlock()
		return append([]transport.Spec(nil), dialled...)
	}
}

func TestDiagnosticCaptureDecodesAndNeverWrites(t *testing.T) {
	h := New(nil)
	defer h.Close()
	link := newConsoleLink(strings.Repeat(crashLoop, 3))
	dialled := dialer(h, map[string]*consoleLink{"COM7": link})
	res, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM7", Seconds: 1, Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Opened || res.Ended != "time" || res.Bytes != 3*len(crashLoop) || res.Millis < 900 || len(res.Notes) == 0 {
		t.Fatalf("%+v", res)
	}
	if link.writeCount() != 0 {
		t.Fatal("capture wrote to the port")
	}
	if got := dialled()[0]; got.Kind != "serial" || got.Baud != 115200 || got.Protocol != "raw" {
		t.Fatalf("%+v", got)
	}
	found := map[string]bool{}
	for _, f := range res.Decoded.Findings {
		found[f.Code] = true
	}
	if !found["BOOT_LOOP"] || !found["ESP_PANIC"] || len(res.Decoded.Panics) != 3 || res.Decoded.WindowSeconds < 0.9 {
		t.Fatalf("%+v", res.Decoded)
	}
	h.mu.Lock()
	n := len(h.owners)
	h.mu.Unlock()
	if n != 0 {
		t.Fatal("capture reservation not released")
	}
}

func TestDiagnosticCaptureRefusesOwnedPort(t *testing.T) {
	h := New(nil)
	defer h.Close()
	session := newConsoleLink()
	dialled := dialer(h, map[string]*consoleLink{"COM7": session})
	e, _ := h.Get("")
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "serial", Address: "COM7", Protocol: "raw"}, false); err != nil {
		t.Fatal(err)
	}
	_, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM7", Seconds: 1, Confirm: true})
	if !errors.Is(err, diagnostics.ErrPortOwned) || !strings.Contains(err.Error(), "radio default") {
		t.Fatal(err)
	}
	if len(dialled()) != 1 {
		t.Fatal("capture opened a port owned by a session")
	}
	if c := diagnostics.Classify(err, nil); c.Code != "CONN_PORT_RESERVED" {
		t.Fatal(c)
	}
	// Disconnecting releases the port for capture.
	if err := h.Disconnect(e); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM7", Seconds: 1, Confirm: true}); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticCaptureReservesPortWhileRunning(t *testing.T) {
	h := New(nil)
	defer h.Close()
	dialer(h, map[string]*consoleLink{"COM8": newConsoleLink("ets Jun  8 2016 00:22:57\r\n")})
	done := make(chan error, 1)
	go func() {
		_, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM8", Seconds: 2, Confirm: true})
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		h.mu.Lock()
		owner := h.owners[key(transport.Spec{Kind: "serial", Address: "COM8"})]
		h.mu.Unlock()
		if owner == captureOwner {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("capture did not reserve the port")
		}
		time.Sleep(5 * time.Millisecond)
	}
	e, _ := h.Get("")
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "serial", Address: "COM8", Protocol: "raw"}, false); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatal("connect during capture:", err)
	}
	if _, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM8", Seconds: 1, Confirm: true}); !errors.Is(err, diagnostics.ErrPortOwned) {
		t.Fatal("second capture:", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticCaptureValidationAndOpenFailure(t *testing.T) {
	h := New(nil)
	defer h.Close()
	dialled := dialer(h, nil)
	if _, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM9", Seconds: 1}); !errors.Is(err, diagnostics.ErrConfirmRequired) {
		t.Fatal(err)
	}
	if _, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM9", Seconds: 99, Confirm: true}); err == nil {
		t.Fatal("unbounded capture accepted")
	}
	if len(dialled()) != 0 {
		t.Fatal("invalid request opened a port")
	}
	res, err := h.DiagnosticCapture(context.Background(), diagnostics.CaptureRequest{Port: "COM9", Seconds: 1, Confirm: true})
	if err != nil || res.Opened || res.Connection == nil || res.Connection.Code != "CONN_TIMEOUT" || res.Decoded != nil {
		t.Fatalf("%+v %v", res, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.owners) != 0 {
		t.Fatal("reservation leaked after open failure")
	}
}

func TestDiagnosticCaptureCancel(t *testing.T) {
	h := New(nil)
	defer h.Close()
	dialer(h, map[string]*consoleLink{"COM10": newConsoleLink()})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	res, err := h.DiagnosticCapture(ctx, diagnostics.CaptureRequest{Port: "COM10", Seconds: 10, Confirm: true})
	if err != nil || res.Ended != "cancelled" || time.Since(start) > 2*time.Second {
		t.Fatalf("%+v %v %v", res, err, time.Since(start))
	}
}

func TestDiagnosticReportRedactsRadios(t *testing.T) {
	h := New(nil)
	defer h.Close()
	dialer(h, map[string]*consoleLink{"COM11": newConsoleLink()})
	if err := h.Add("hilltop-relay"); err != nil {
		t.Fatal(err)
	}
	e, _ := h.Get("hilltop-relay")
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "serial", Address: "COM11", Protocol: "raw"}, false); err != nil {
		t.Fatal(err)
	}
	d, _ := h.Get("")
	if err := h.Connect(context.Background(), d, transport.Spec{Kind: transport.KindNativeBLE, Address: "01:23:45:67:89:AB", Protocol: "meshcore"}, false); err == nil {
		t.Fatal("expected dial failure")
	}
	rep := h.DiagnosticReport(context.Background(), diagnostics.ReportRequest{Text: "Brownout detector was triggered\n"}, "0.6.21", diagnostics.EnvironmentOptions{})
	b, _ := json.Marshal(rep)
	for _, secret := range []string{"hilltop", "01:23:45:67:89:AB"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("%q in report", secret)
		}
	}
	if len(rep.Radios) != 2 || rep.Log == nil || rep.Application.Version != "0.6.21" {
		t.Fatalf("%+v", rep)
	}
	var def, other diagnostics.RadioDiagnostic
	for _, r := range rep.Radios {
		if r.ID == "default" {
			def = r
		} else {
			other = r
		}
	}
	if def.Connection == nil || def.Connection.Code != "CONN_UNCLASSIFIED" && def.Connection.Code != "CONN_TIMEOUT" {
		t.Fatalf("%+v", def)
	}
	if !other.Connected || other.Kind != "serial" || other.Address != "COM11" || !strings.HasPrefix(other.ID, "radio-") {
		t.Fatalf("%+v", other)
	}
	// A radio held by a long operation is reported busy, not waited for.
	e.mu.Lock()
	start := time.Now()
	radios := h.DiagnosticRadios()
	e.mu.Unlock()
	busy := false
	for _, r := range radios {
		busy = busy || r.Busy
	}
	if !busy || time.Since(start) > time.Second {
		t.Fatal("busy radio blocked or not marked")
	}
}
