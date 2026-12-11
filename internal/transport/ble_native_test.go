package transport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// ---- fake GATT backend -------------------------------------------------

type fakeChar struct {
	props    GATTProperty
	mu       sync.Mutex
	writes   [][]byte
	withResp []bool
	reads    [][]byte // FromRadio values; empty value once drained
	readErr  error
	write    func(p []byte) error        // optional hook, may block
	read     func(p []byte) (int, error) // optional hook replacing reads, may block
	subErr   error
	cb       func([]byte)
}

func (c *fakeChar) Properties() GATTProperty { return c.props }
func (c *fakeChar) Read(p []byte) (int, error) {
	c.mu.Lock()
	hook := c.read
	c.mu.Unlock()
	if hook != nil {
		return hook(p)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return 0, c.readErr
	}
	if len(c.reads) == 0 {
		return 0, nil
	}
	v := c.reads[0]
	c.reads = c.reads[1:]
	n := copy(p, v)
	if n < len(v) {
		return n, io.ErrShortBuffer
	}
	return n, nil
}
func (c *fakeChar) Write(p []byte, withResponse bool) error {
	c.mu.Lock()
	c.writes = append(c.writes, append([]byte(nil), p...))
	c.withResp = append(c.withResp, withResponse)
	hook := c.write
	c.mu.Unlock()
	if hook != nil {
		return hook(p)
	}
	return nil
}
func (c *fakeChar) Subscribe(fn func([]byte)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.subErr != nil {
		return c.subErr
	}
	c.cb = fn
	return nil
}
func (c *fakeChar) notify(b []byte) {
	c.mu.Lock()
	cb := c.cb
	c.mu.Unlock()
	cb(b)
}
func (c *fakeChar) queue(v ...[]byte) {
	c.mu.Lock()
	c.reads = append(c.reads, v...)
	c.mu.Unlock()
}
func (c *fakeChar) written() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]byte(nil), c.writes...)
}

type fakeDevice struct {
	service  string
	chars    map[string]*fakeChar
	mtu      int
	discover func() // optional hook, may block
	gone     chan struct{}
	goneOnce sync.Once
	closed   chan struct{}
	closes   atomic.Int32
}

func newFakeDevice(protocol string) *fakeDevice {
	p := gattProfiles[protocol]
	d := &fakeDevice{service: p.service, chars: map[string]*fakeChar{}, mtu: 517, gone: make(chan struct{}), closed: make(chan struct{})}
	if p.pull() {
		d.chars[p.write] = &fakeChar{props: PropWrite}
		d.chars[p.notify] = &fakeChar{props: PropNotify | PropRead}
		d.chars[p.read] = &fakeChar{props: PropRead}
	} else {
		d.chars[p.write] = &fakeChar{props: PropWrite | PropWriteNoResponse}
		d.chars[p.notify] = &fakeChar{props: PropNotify | PropRead}
	}
	return d
}
func (d *fakeDevice) Characteristics(service string, uuids []string) ([]GATTCharacteristic, error) {
	if d.discover != nil {
		d.discover()
	}
	if service != d.service {
		return nil, ErrGATTServiceMissing
	}
	out := []GATTCharacteristic{}
	for _, u := range uuids {
		c := d.chars[u]
		if c == nil {
			return nil, ErrGATTCharMissing
		}
		out = append(out, c)
	}
	return out, nil
}
func (d *fakeDevice) MTU() (int, error)             { return d.mtu, nil }
func (d *fakeDevice) Disconnected() <-chan struct{} { return d.gone }
func (d *fakeDevice) drop()                         { d.goneOnce.Do(func() { close(d.gone) }) }
func (d *fakeDevice) Close() error {
	if d.closes.Add(1) == 1 {
		close(d.closed)
	}
	d.drop()
	return nil
}

type fakeBackend struct {
	mu      sync.Mutex
	devices map[string]*fakeDevice
	connect func(ctx context.Context) error // optional hook, may block
	ads     []BLEAdvertisement
	scanErr error
	scans   atomic.Int32
}

func (b *fakeBackend) Connect(ctx context.Context, address string) (GATTDevice, error) {
	if b.connect != nil {
		if err := b.connect(ctx); err != nil {
			return nil, err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.devices[address]
	if d == nil {
		return nil, errors.New("device not found")
	}
	return d, nil
}
func (b *fakeBackend) Scan(ctx context.Context, found func(BLEAdvertisement)) error {
	b.scans.Add(1)
	for _, a := range b.ads {
		found(a)
	}
	if b.scanErr != nil {
		return b.scanErr
	}
	<-ctx.Done()
	return nil
}

const (
	addrA = "01:23:45:67:89:AB"
	addrB = "01:23:45:67:89:AC"
)

var fastTimings = bleTimings{write: 200 * time.Millisecond, read: 200 * time.Millisecond, op: 200 * time.Millisecond, drain: 20 * time.Millisecond, close: time.Second}

func open(t *testing.T, b *fakeBackend, protocol, addr string) *NativeBLELink {
	t.Helper()
	l, err := openNativeBLE(context.Background(), b, Spec{Kind: KindNativeBLE, Protocol: protocol, Address: strings.ToLower(addr)}, fastTimings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// readFrame reads one complete session frame (the link returns whole frames).
func readFrame(t *testing.T, l *NativeBLELink) ([]byte, error) {
	t.Helper()
	type r struct {
		b []byte
		e error
	}
	ch := make(chan r, 1)
	go func() {
		buf := make([]byte, 4096)
		n, e := l.Read(buf)
		ch <- r{buf[:n], e}
	}()
	select {
	case x := <-ch:
		return x.b, x.e
	case <-time.After(3 * time.Second):
		t.Fatal("read timed out")
		return nil, nil
	}
}

func waitUntil(t *testing.T, fn func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if fn() {
			return
		}
	}
	t.Fatal("condition not reached")
}

func mcFrame(p []byte) []byte { return append([]byte{'<', byte(len(p)), byte(len(p) >> 8)}, p...) }

// ---- tests ----------------------------------------------------------------

func TestNativeBLEMeshtasticDrainAndWrite(t *testing.T) {
	d := newFakeDevice("meshtastic")
	p := gattProfiles["meshtastic"]
	d.chars[p.read].queue([]byte{1, 2, 3}, []byte{4})
	b := &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}
	l := open(t, b, "meshtastic", addrA)
	if l.Address() != addrA || l.Protocol() != "meshtastic" {
		t.Fatalf("identity %s %s", l.Address(), l.Protocol())
	}
	for _, want := range [][]byte{{1, 2, 3}, {4}} {
		got, err := readFrame(t, l)
		f, _ := mt.Frame(want)
		if err != nil || !bytes.Equal(got, f) {
			t.Fatalf("initial drain got %x %v want %x", got, err, f)
		}
	}
	// FromNum notification triggers a read-until-empty drain.
	d.chars[p.read].queue([]byte{5}, []byte{6})
	d.chars[p.notify].notify([]byte{9, 0, 0, 0})
	for _, want := range [][]byte{{5}, {6}} {
		got, _ := readFrame(t, l)
		if f, _ := mt.Frame(want); !bytes.Equal(got, f) {
			t.Fatalf("FromNum drain got %x want %x", got, f)
		}
	}
	// The session's stream envelope is stripped; GATT carries the bare payload.
	f, _ := mt.Frame([]byte{0x0a, 0x0b})
	if n, err := l.Write(f); err != nil || n != len(f) {
		t.Fatal(n, err)
	}
	tx := d.chars[p.write]
	if w := tx.written(); len(w) != 1 || !bytes.Equal(w[0], []byte{0x0a, 0x0b}) || !tx.withResp[0] {
		t.Fatalf("write %x %v", w, tx.withResp)
	}
	// A serial wake preamble or a raw payload is not a valid BLE envelope.
	if _, err := l.Write(append([]byte{0x94, 0x94, 0x94, 0x94}, f...)); err == nil {
		t.Fatal("preamble accepted")
	}
	if l.closedErr() != nil {
		t.Fatal("invalid envelope must not close the link")
	}
}

func TestNativeBLEMeshtasticPeriodicDrainWithoutNotification(t *testing.T) {
	d := newFakeDevice("meshtastic")
	b := &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}
	l := open(t, b, "meshtastic", addrA)
	time.Sleep(30 * time.Millisecond)
	d.chars[gattProfiles["meshtastic"].read].queue([]byte{7})
	got, _ := readFrame(t, l)
	if f, _ := mt.Frame([]byte{7}); !bytes.Equal(got, f) {
		t.Fatalf("fallback drain got %x", got)
	}
}

func TestNativeBLEMeshCoreOneNotificationPerFrame(t *testing.T) {
	d := newFakeDevice("meshcore")
	p := gattProfiles["meshcore"]
	b := &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}
	l := open(t, b, "meshcore", addrA)
	d.chars[p.notify].notify([]byte{0x05, 1, 2})
	d.chars[p.notify].notify([]byte{0x06})
	d.chars[p.notify].notify(nil) // empty notifications carry no frame
	for _, want := range [][]byte{{'>', 3, 0, 5, 1, 2}, {'>', 1, 0, 6}} {
		got, err := readFrame(t, l)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("got %x %v want %x", got, err, want)
		}
	}
	if _, err := l.Write(mcFrame([]byte{0x16, 0x03})); err != nil {
		t.Fatal(err)
	}
	if w := d.chars[p.write].written(); len(w) != 1 || !bytes.Equal(w[0], []byte{0x16, 0x03}) || !d.chars[p.write].withResp[0] {
		t.Fatalf("write %x", w)
	}
	// Firmware that only offers write-without-response (Bluefruit BLEUart RX).
	d2 := newFakeDevice("meshcore")
	d2.chars[p.write].props = PropWriteNoResponse
	b.devices[addrB] = d2
	l2 := open(t, b, "meshcore", addrB)
	if _, err := l2.Write(mcFrame([]byte{0x01})); err != nil || d2.chars[p.write].withResp[0] {
		t.Fatal("expected write without response", err)
	}
}

func TestNativeBLEProfileVerificationFailsClosed(t *testing.T) {
	mtp, mcp := gattProfiles["meshtastic"], gattProfiles["meshcore"]
	cases := map[string]func() (*fakeDevice, string){
		"missing service": func() (*fakeDevice, string) {
			d := newFakeDevice("meshtastic")
			d.service = "other"
			return d, "meshtastic"
		},
		"missing FromRadio": func() (*fakeDevice, string) {
			d := newFakeDevice("meshtastic")
			delete(d.chars, mtp.read)
			return d, "meshtastic"
		},
		"missing FromNum": func() (*fakeDevice, string) {
			d := newFakeDevice("meshtastic")
			delete(d.chars, mtp.notify)
			return d, "meshtastic"
		},
		"missing MeshCore TX": func() (*fakeDevice, string) {
			d := newFakeDevice("meshcore")
			delete(d.chars, mcp.notify)
			return d, "meshcore"
		},
		"ToRadio not writable": func() (*fakeDevice, string) {
			d := newFakeDevice("meshtastic")
			d.chars[mtp.write].props = PropWriteNoResponse
			return d, "meshtastic"
		},
		"FromRadio unreadable": func() (*fakeDevice, string) {
			d := newFakeDevice("meshtastic")
			d.chars[mtp.read].props = PropWrite
			return d, "meshtastic"
		},
		"TX cannot notify": func() (*fakeDevice, string) {
			d := newFakeDevice("meshcore")
			d.chars[mcp.notify].props = PropRead
			return d, "meshcore"
		},
		"wrong firmware chosen": func() (*fakeDevice, string) { return newFakeDevice("meshcore"), "meshtastic" },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			d, protocol := mk()
			_, err := openNativeBLE(context.Background(), &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, Spec{Protocol: protocol, Address: addrA}, fastTimings)
			if !errors.Is(err, ErrBLEProfileMismatch) {
				t.Fatalf("got %v", err)
			}
			if d.closes.Load() != 1 {
				t.Fatalf("device closes %d", d.closes.Load())
			}
		})
	}
}

func TestNativeBLESubscribeFailureAndPairing(t *testing.T) {
	for name, subErr := range map[string]error{"notify": errors.New("CCCD write failed"), "pairing": errors.Join(ErrBLEPairingRequired, errors.New("ATT 0x05"))} {
		t.Run(name, func(t *testing.T) {
			d := newFakeDevice("meshtastic")
			d.chars[gattProfiles["meshtastic"].notify].subErr = subErr
			_, err := openNativeBLE(context.Background(), &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, Spec{Protocol: "meshtastic", Address: addrA}, fastTimings)
			if !errors.Is(err, subErr) || !strings.Contains(err.Error(), "notification subscribe") || d.closes.Load() != 1 {
				t.Fatalf("got %v closes %d", err, d.closes.Load())
			}
			if name == "pairing" && !errors.Is(err, ErrBLEPairingRequired) {
				t.Fatal("pairing state not distinct")
			}
		})
	}
	// Authentication failure on a FromRadio read surfaces as the link error.
	d := newFakeDevice("meshtastic")
	d.chars[gattProfiles["meshtastic"].read].readErr = errors.Join(ErrBLEPairingRequired, errors.New("ATT 0x0F"))
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshtastic", addrA)
	if _, err := readFrame(t, l); !errors.Is(err, ErrBLEPairingRequired) {
		t.Fatalf("got %v", err)
	}
}

func TestNativeBLEOversizeWriteRejectedWithoutClosing(t *testing.T) {
	d := newFakeDevice("meshtastic")
	d.mtu = 23 // 20-byte ATT payload
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshtastic", addrA)
	big, _ := mt.Frame(bytes.Repeat([]byte{1}, 21))
	if _, err := l.Write(big); !errors.Is(err, ErrBLEPayloadTooLarge) {
		t.Fatalf("got %v", err)
	}
	small, _ := mt.Frame(bytes.Repeat([]byte{1}, 20))
	if _, err := l.Write(small); err != nil {
		t.Fatal(err)
	}
	if w := d.chars[gattProfiles["meshtastic"].write].written(); len(w) != 1 || len(w[0]) != 20 {
		t.Fatalf("writes %d", len(w))
	}
	// Above the firmware bound the envelope itself is rejected.
	d.mtu = 600
	huge := append([]byte{0x94, 0xc3, 0x02, 0x01}, make([]byte, 513)...)
	if _, err := l.Write(huge); err == nil {
		t.Fatal("frame above MAX_TO_FROM_RADIO_SIZE accepted")
	}
	// MeshCore is bounded by MAX_FRAME_SIZE even with a large MTU.
	dc := newFakeDevice("meshcore")
	lc := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: dc}}, "meshcore", addrA)
	if _, err := lc.Write(mcFrame(make([]byte, 177))); err == nil {
		t.Fatal("frame above MAX_FRAME_SIZE accepted")
	}
	tiny := newFakeDevice("meshtastic")
	tiny.mtu = 10
	if _, err := openNativeBLE(context.Background(), &fakeBackend{devices: map[string]*fakeDevice{addrB: tiny}}, Spec{Protocol: "meshtastic", Address: addrB}, fastTimings); err == nil || !strings.Contains(err.Error(), "MTU") {
		t.Fatalf("MTU below ATT minimum got %v", err)
	}
}

func TestNativeBLEReceiveOverflowFailsLink(t *testing.T) {
	d := newFakeDevice("meshcore")
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshcore", addrA)
	n := d.chars[gattProfiles["meshcore"].notify]
	for i := 0; i <= bleReceiveQueue; i++ {
		n.notify([]byte{byte(i)})
	}
	for i := 0; i < bleReceiveQueue; i++ { // every accepted frame is delivered, in order
		got, err := readFrame(t, l)
		if err != nil || got[3] != byte(i) {
			t.Fatalf("frame %d: %x %v", i, got, err)
		}
	}
	if _, err := readFrame(t, l); !errors.Is(err, ErrBLEReceiveOverflow) {
		t.Fatalf("got %v", err)
	}
	waitUntil(t, func() bool { return d.closes.Load() == 1 })
}

func TestNativeBLEOversizeInboundFailsLink(t *testing.T) {
	dc := newFakeDevice("meshcore")
	lc := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: dc}}, "meshcore", addrA)
	dc.chars[gattProfiles["meshcore"].notify].notify(make([]byte, 177))
	if _, err := readFrame(t, lc); !errors.Is(err, ErrBLEFrameTooLarge) {
		t.Fatalf("meshcore got %v", err)
	}
	dt := newFakeDevice("meshtastic")
	dt.chars[gattProfiles["meshtastic"].read].queue(make([]byte, 513))
	lt := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: dt}}, "meshtastic", addrA)
	if _, err := readFrame(t, lt); !errors.Is(err, ErrBLEFrameTooLarge) {
		t.Fatalf("meshtastic got %v", err)
	}
}

func TestNativeBLEDisconnectMidWriteIsNotRetried(t *testing.T) {
	d := newFakeDevice("meshcore")
	tx := d.chars[gattProfiles["meshcore"].write]
	tx.write = func([]byte) error {
		d.drop()   // the OS reports link loss while the write is in flight
		<-d.closed // the link releases the device, failing the pending operation
		return errors.New("unreachable")
	}
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshcore", addrA)
	if _, err := l.Write(mcFrame([]byte{1})); !errors.Is(err, ErrBLEDisconnected) {
		t.Fatalf("write got %v", err)
	}
	if _, err := readFrame(t, l); !errors.Is(err, ErrBLEDisconnected) {
		t.Fatalf("read got %v", err)
	}
	if _, err := l.Write(mcFrame([]byte{2})); !errors.Is(err, ErrBLEDisconnected) {
		t.Fatalf("later write got %v", err)
	}
	if w := tx.written(); len(w) != 1 {
		t.Fatalf("write attempted %d times", len(w))
	}
}

func TestNativeBLEWriteTimeoutClosesLink(t *testing.T) {
	d := newFakeDevice("meshtastic")
	tx := d.chars[gattProfiles["meshtastic"].write]
	tx.write = func([]byte) error { <-d.closed; return errors.New("cancelled") }
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshtastic", addrA)
	f, _ := mt.Frame([]byte{1})
	start := time.Now()
	if _, err := l.Write(f); !errors.Is(err, ErrBLETimeout) {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("write not bounded")
	}
	if _, err := l.Write(f); !errors.Is(err, ErrBLETimeout) || len(tx.written()) != 1 {
		t.Fatalf("retried or reopened: %v %d", err, len(tx.written()))
	}
}

func TestNativeBLEUnexpectedDisconnectSurfacesAsLinkError(t *testing.T) {
	d := newFakeDevice("meshtastic")
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshtastic", addrA)
	d.drop()
	if _, err := readFrame(t, l); !errors.Is(err, ErrBLEDisconnected) {
		t.Fatalf("got %v", err)
	}
	waitUntil(t, func() bool { return d.closes.Load() == 1 })
}

func TestNativeBLECloseIsCleanAndIdempotent(t *testing.T) {
	d := newFakeDevice("meshtastic")
	l := open(t, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, "meshtastic", addrA)
	l.Close()
	l.Close()
	if d.closes.Load() != 1 {
		t.Fatalf("closes %d", d.closes.Load())
	}
	if _, err := readFrame(t, l); err != io.EOF {
		t.Fatalf("read got %v", err)
	}
	f, _ := mt.Frame([]byte{1})
	if _, err := l.Write(f); err != io.ErrClosedPipe {
		t.Fatalf("write got %v", err)
	}
}

func TestNativeBLECancelDuringConnectAndDiscovery(t *testing.T) {
	started := make(chan struct{})
	b := &fakeBackend{devices: map[string]*fakeDevice{addrA: newFakeDevice("meshtastic")}, connect: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return errors.New("aborted by OS")
	}}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	if _, err := openNativeBLE(ctx, b, Spec{Protocol: "meshtastic", Address: addrA}, fastTimings); !errors.Is(err, context.Canceled) {
		t.Fatalf("connect got %v", err)
	}
	d := newFakeDevice("meshtastic")
	release := make(chan struct{})
	defer close(release)
	d.discover = func() { <-release }
	ctx, cancel = context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := openNativeBLE(ctx, &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, Spec{Protocol: "meshtastic", Address: addrA}, fastTimings); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("discovery got %v", err)
	}
	if d.closes.Load() != 1 {
		t.Fatal("device not released after cancelled discovery")
	}
	done, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := openNativeBLE(done, b, Spec{Protocol: "meshtastic", Address: addrA}, fastTimings); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled got %v", err)
	}
}

func TestNativeBLEReconnectDoesNotReplayWrites(t *testing.T) {
	d := newFakeDevice("meshtastic")
	b := &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}
	tx := d.chars[gattProfiles["meshtastic"].write]
	first := open(t, b, "meshtastic", addrA)
	a, _ := mt.Frame([]byte{0xa})
	if _, err := first.Write(a); err != nil {
		t.Fatal(err)
	}
	d.drop()
	if _, err := readFrame(t, first); !errors.Is(err, ErrBLEDisconnected) {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return d.closes.Load() == 1 })
	// The radio comes back as a new GATT connection to the same endpoint and
	// characteristics. The old device is not reset in place: its asynchronous
	// release may still be running.
	back := newFakeDevice("meshtastic")
	back.chars = d.chars
	b.mu.Lock()
	b.devices[addrA] = back
	b.mu.Unlock()
	second := open(t, b, "meshtastic", addrA)
	time.Sleep(50 * time.Millisecond)
	if w := tx.written(); len(w) != 1 {
		t.Fatalf("reopen replayed writes: %x", w)
	}
	c, _ := mt.Frame([]byte{0xc})
	if _, err := second.Write(c); err != nil {
		t.Fatal(err)
	}
	if w := tx.written(); len(w) != 2 || w[0][0] != 0xa || w[1][0] != 0xc {
		t.Fatalf("writes %x", w)
	}
}

func TestNativeBLETwoRadiosIsolated(t *testing.T) {
	da, db := newFakeDevice("meshcore"), newFakeDevice("meshcore")
	b := &fakeBackend{devices: map[string]*fakeDevice{addrA: da, addrB: db}}
	la, lb := open(t, b, "meshcore", addrA), open(t, b, "meshcore", addrB)
	p := gattProfiles["meshcore"]
	da.chars[p.notify].notify([]byte{0xaa})
	db.chars[p.notify].notify([]byte{0xbb})
	if got, _ := readFrame(t, la); got[3] != 0xaa {
		t.Fatalf("radio A got %x", got)
	}
	if got, _ := readFrame(t, lb); got[3] != 0xbb {
		t.Fatalf("radio B got %x", got)
	}
	da.drop()
	if _, err := readFrame(t, la); !errors.Is(err, ErrBLEDisconnected) {
		t.Fatal(err)
	}
	if _, err := lb.Write(mcFrame([]byte{1})); err != nil {
		t.Fatalf("radio B affected by radio A loss: %v", err)
	}
	if len(da.chars[p.write].written()) != 0 || len(db.chars[p.write].written()) != 1 {
		t.Fatal("write crossed radios")
	}
}

func TestNativeBLESpecValidation(t *testing.T) {
	b := &fakeBackend{devices: map[string]*fakeDevice{}}
	for _, s := range []Spec{{Protocol: "raw", Address: addrA}, {Protocol: "", Address: addrA}, {Protocol: "meshtastic", Address: "COM3"}, {Protocol: "meshtastic", Address: "01:23:45:67:89"}} {
		if _, err := openNativeBLE(context.Background(), b, s, fastTimings); err == nil {
			t.Fatalf("accepted %+v", s)
		}
	}
	if _, err := Open(context.Background(), Spec{Kind: KindNativeBLE, Protocol: "raw", Address: addrA}); !errors.Is(err, errBLEUnsupportedProto) {
		t.Fatalf("Open got %v", err)
	}
	if _, err := openNativeBLE(context.Background(), b, Spec{Protocol: "meshtastic", Address: addrA}, fastTimings); err == nil || !strings.Contains(err.Error(), "connect") {
		t.Fatalf("absent device got %v", err)
	}
}

func TestNormalizeBLEAddress(t *testing.T) {
	for in, want := range map[string]string{"01:23:45:67:89:ab": "01:23:45:67:89:AB", " 01-23-45-67-89-AB ": "01:23:45:67:89:AB"} {
		if got, err := NormalizeBLEAddress(in); err != nil || got != want {
			t.Fatalf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "01:23:45:67:89", "01:23:45:67:89:AB:CD", "0123456789AB", "01:23:45:67:89:GG", "01::23:45:67:89A"} {
		if _, err := NormalizeBLEAddress(in); err == nil {
			t.Fatalf("accepted %q", in)
		}
	}
	if !IsBLE("ble") || !IsBLE(KindNativeBLE) || IsBLE("serial") {
		t.Fatal("IsBLE")
	}
}
