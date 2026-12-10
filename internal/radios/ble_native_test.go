package radios

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// recLink stands in for a native BLE link: it records submitted frames and
// can be dropped by the "radio".
type recLink struct {
	mu     sync.Mutex
	writes [][]byte
	done   chan struct{}
	once   sync.Once
}

func newRecLink() *recLink { return &recLink{done: make(chan struct{})} }
func (l *recLink) Read([]byte) (int, error) {
	<-l.done
	return 0, transport.ErrBLEDisconnected
}
func (l *recLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writes = append(l.writes, append([]byte(nil), p...))
	return len(p), nil
}
func (l *recLink) Close() error { l.once.Do(func() { close(l.done) }); return nil }
func (l *recLink) written() [][]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]byte(nil), l.writes...)
}

const bleAddr = "01:23:45:67:89:AB"

func TestNativeBLESpecValidation(t *testing.T) {
	for _, s := range []transport.Spec{
		{Kind: transport.KindNativeBLE, Address: bleAddr, Protocol: "raw"},
		{Kind: transport.KindNativeBLE, Address: bleAddr},
		{Kind: transport.KindNativeBLE, Address: "COM3", Protocol: "meshtastic"},
		{Kind: transport.KindNativeBLE, Protocol: "meshcore"},
	} {
		if validate(s, false) == nil {
			t.Fatalf("accepted %+v", s)
		}
	}
	ok := transport.Spec{Kind: transport.KindNativeBLE, Address: bleAddr, Protocol: "meshcore"}
	if err := validate(ok, true); err != nil {
		t.Fatalf("automatic reconnect rejected: %v", err)
	}
	if err := validate(transport.Spec{Kind: "ble", Address: "x", Protocol: "meshcore"}, true); err == nil {
		t.Fatal("browser lease must not auto-reconnect")
	}
	if key(ok) != key(transport.Spec{Kind: transport.KindNativeBLE, Address: "01-23-45-67-89-ab"}) {
		t.Fatal("address spellings reserve different endpoints")
	}
	// A native endpoint can be stored in a profile; browser leases cannot.
	p, err := OpenProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.Save(Profile{Name: "ble1", Spec: ok, Auto: true}); err != nil {
		t.Fatal(err)
	}
	if err = p.Save(Profile{Name: "ble2", Spec: transport.Spec{Kind: "ble", Address: "x", Protocol: "meshcore"}}); err == nil {
		t.Fatal("browser lease profile accepted")
	}
}

func TestNativeBLEEndpointReservationAndReconnectWithoutReplay(t *testing.T) {
	h := New(nil)
	defer h.Close()
	var mu sync.Mutex
	var links []*recLink
	var dialled []transport.Spec
	h.dial = func(_ context.Context, s transport.Spec) (transport.Link, error) {
		mu.Lock()
		defer mu.Unlock()
		l := newRecLink()
		links = append(links, l)
		dialled = append(dialled, s)
		return l, nil
	}
	link := func(i int) *recLink {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(links) {
			return nil
		}
		return links[i]
	}
	a, _ := h.Get("")
	if err := h.Add("second"); err != nil {
		t.Fatal(err)
	}
	b, _ := h.Get("second")
	spec := transport.Spec{Kind: transport.KindNativeBLE, Address: bleAddr, Protocol: "meshtastic"}
	if err := h.Connect(context.Background(), a, spec, true); err != nil {
		t.Fatal(err)
	}
	same := spec
	same.Address = strings.ToLower(bleAddr)
	if err := h.Connect(context.Background(), b, same, false); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("second session on one device: %v", err)
	}
	waitFor(t, func() bool { l := link(0); return l != nil && len(l.written()) == 1 })
	first := link(0).written()[0]
	if !bytes.HasPrefix(first, []byte{0x94, 0xc3}) {
		t.Fatalf("BLE config request must carry no serial wake preamble: %x", first[:4])
	}
	// The radio drops the link; the hub reconnects with a fresh session.
	link(0).Close()
	waitFor(t, func() bool { l := link(1); return l != nil && len(l.written()) >= 1 })
	if w := link(1).written(); len(w) != 1 || bytes.Equal(w[0], first) {
		t.Fatalf("reconnect replayed or reused writes: %d writes", len(w))
	}
	if len(link(0).written()) != 1 {
		t.Fatal("old link written after loss")
	}
	mu.Lock()
	if dialled[1] != spec {
		t.Fatalf("reconnect endpoint changed: %+v", dialled[1])
	}
	mu.Unlock()
	if err := h.Disconnect(a); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if err := h.Connect(context.Background(), b, same, false); err != nil {
		t.Fatalf("endpoint not released after disconnect: %v", err)
	}
	h.Disconnect(b)
}
