package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// fakeBLE is a native BLE backend that produces real transport errors through
// transport.OpenNativeBLE, without hardware.
type fakeBLE struct {
	connectErr error
	device     *fakeDevice
	scan       func(ctx context.Context) error
}

func (f *fakeBLE) Scan(ctx context.Context, found func(transport.BLEAdvertisement)) error {
	if f.scan != nil {
		return f.scan(ctx)
	}
	<-ctx.Done()
	return nil
}

func (f *fakeBLE) Connect(context.Context, string) (transport.GATTDevice, error) {
	if f.connectErr != nil {
		return nil, f.connectErr
	}
	return f.device, nil
}

type fakeDevice struct {
	charsErr  error
	props     transport.GATTProperty
	subErr    error
	mtu       int
	mtuErr    error
	gone      chan struct{}
	closeOnce sync.Once
}

func (d *fakeDevice) Characteristics(_ string, uuids []string) ([]transport.GATTCharacteristic, error) {
	if d.charsErr != nil {
		return nil, d.charsErr
	}
	out := make([]transport.GATTCharacteristic, len(uuids))
	for i := range uuids {
		out[i] = fakeChar{d}
	}
	return out, nil
}
func (d *fakeDevice) MTU() (int, error)             { return d.mtu, d.mtuErr }
func (d *fakeDevice) Disconnected() <-chan struct{} { return d.gone }
func (d *fakeDevice) Close() error                  { d.closeOnce.Do(func() { close(d.gone) }); return nil }

type fakeChar struct{ d *fakeDevice }

func (c fakeChar) Properties() transport.GATTProperty { return c.d.props }
func (c fakeChar) Read(p []byte) (int, error)         { return 0, nil }
func (c fakeChar) Write([]byte, bool) error           { return errors.New("fake: writes are not expected") }
func (c fakeChar) Subscribe(func([]byte)) error       { return c.d.subErr }

const allProps = transport.PropRead | transport.PropWrite | transport.PropNotify

func openFake(t *testing.T, b *fakeBLE) (*transport.NativeBLELink, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return transport.OpenNativeBLE(ctx, b, transport.Spec{Kind: transport.KindNativeBLE, Address: "01:23:45:67:89:AB", Protocol: "meshcore"})
}

func dev() *fakeDevice { return &fakeDevice{props: allProps, mtu: 247, gone: make(chan struct{})} }

func TestClassifyNativeBLEErrors(t *testing.T) {
	pairing := dev()
	pairing.subErr = fmt.Errorf("%w (ATT 0x05)", transport.ErrBLEPairingRequired)
	noService := dev()
	noService.charsErr = transport.ErrGATTServiceMissing
	noChar := dev()
	noChar.charsErr = transport.ErrGATTCharMissing
	noNotify := dev()
	noNotify.props = transport.PropRead | transport.PropWrite
	subFail := dev()
	subFail.subErr = errors.New("CCCD write rejected")
	cases := []struct {
		name string
		b    *fakeBLE
		code string
	}{
		{"unsupported", &fakeBLE{connectErr: transport.ErrBLEUnsupported}, "BLE_UNSUPPORTED_OS"},
		{"pairing", &fakeBLE{device: pairing}, "BLE_PAIRING_REQUIRED"},
		{"service", &fakeBLE{device: noService}, "BLE_GATT_SERVICE_MISSING"},
		{"characteristic", &fakeBLE{device: noChar}, "BLE_GATT_CHARACTERISTIC_MISSING"},
		{"properties", &fakeBLE{device: noNotify}, "BLE_GATT_PROFILE_MISMATCH"},
		{"subscribe", &fakeBLE{device: subFail}, "BLE_NOTIFY_FAILED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, err := openFake(t, c.b)
			if err == nil {
				l.Close()
				t.Fatal("open succeeded")
			}
			got := Classify(err, nil)
			if got.Code != c.code {
				t.Fatalf("%v -> %s, want %s", err, got.Code, c.code)
			}
			// The hub records only err.Error(); the recorded text classifies the same.
			if m := ClassifyMessage(err.Error(), nil); m.Code != c.code {
				t.Fatalf("message %q -> %s", err.Error(), m.Code)
			}
			if strings.Contains(got.Detail, "01:23:45:67:89:AB") {
				t.Fatal("address in detail")
			}
		})
	}
}

func TestClassifyMTUAndLinkErrors(t *testing.T) {
	small := dev()
	small.mtu = 10
	unreadable := dev()
	unreadable.mtuErr = errors.New("GattSession unavailable")
	for _, d := range []*fakeDevice{small, unreadable} {
		l, err := openFake(t, &fakeBLE{device: d})
		if err == nil {
			// The MTU is re-read before each write.
			_, err = l.Write(append([]byte{'<', 1, 0}, 0x16))
			l.Close()
		}
		if err == nil || Classify(err, nil).Code != "BLE_MTU" || ClassifyMessage(err.Error(), nil).Code != "BLE_MTU" {
			t.Fatalf("%v -> %+v", err, Classify(err, nil))
		}
	}
	for err, code := range map[error]string{
		transport.ErrBLEDisconnected:                        "BLE_DISCONNECTED",
		fmt.Errorf("write: %w", transport.ErrBLETimeout):    "BLE_TIMEOUT",
		transport.ErrBLEReceiveOverflow:                     "BLE_LINK_PROTOCOL",
		transport.ErrBLEFrameTooLarge:                       "BLE_LINK_PROTOCOL",
		transport.ErrBLEPayloadTooLarge:                     "BLE_MTU",
		transport.ErrBLEScanBusy:                            "BLE_SCAN_BUSY",
		context.DeadlineExceeded:                            "CONN_TIMEOUT",
		context.Canceled:                                    "CONN_CANCELLED",
		io.EOF:                                              "CONN_CLOSED",
		fmt.Errorf("x: %w", ErrPortOwned):                   "CONN_PORT_RESERVED",
		errors.New("endpoint already reserved by radio r2"): "CONN_PORT_RESERVED",
		errors.New("something odd"):                         "CONN_UNCLASSIFIED",
	} {
		if got := Classify(err, nil).Code; got != code {
			t.Errorf("%v -> %s, want %s", err, got, code)
		}
	}
	if c := Classify(nil, nil); c.Code != "" {
		t.Fatal(c)
	}
}

func TestClassifyOSErrors(t *testing.T) {
	for _, e := range errnoTable {
		wrapped := fmt.Errorf("open port: %w", e.errno)
		if got := Classify(wrapped, nil).Code; got != e.code {
			t.Errorf("errno %d -> %s, want %s", uintptr(e.errno), got, e.code)
		}
		if got := ClassifyMessage("serial: "+e.errno.Error(), nil).Code; got != e.code {
			t.Errorf("message %q -> %s", e.errno.Error(), got)
		}
	}
	// A real open of a port that does not exist (no hardware is touched).
	port := "/dev/ttyUSB249"
	if runtime.GOOS == "windows" {
		port = "COM249"
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("native serial is Windows and Linux only")
	}
	l, err := transport.OpenSerial(context.Background(), transport.Spec{Kind: "serial", Address: port})
	if err == nil {
		l.Close()
		t.Skip(port, "exists on this host")
	}
	if got := Classify(err, nil).Code; got != "CONN_PORT_NOT_FOUND" {
		t.Fatalf("%v -> %s", err, got)
	}
}

func TestClassifyMessageAndEvents(t *testing.T) {
	if c := ClassifyMessage("  ", nil); c.Code != "" {
		t.Fatal(c)
	}
	if c := ClassifyMessage(transport.ErrBLEPairingRequired.Error()+" (01:23:45:67:89:AB)", nil); c.Code != "BLE_PAIRING_REQUIRED" || strings.Contains(c.Detail, "89:AB") {
		t.Fatal(c)
	}
	c, ok := ClassifyEvents([]string{"Connected: serial COM5", "Meshtastic sync timed out; verify firmware and reconnect"}, nil)
	if !ok || c.Code != "CONN_NO_RESPONSE" {
		t.Fatal(c, ok)
	}
	c, ok = ClassifyEvents([]string{"Connection closed: " + io.ErrClosedPipe.Error()}, nil)
	if !ok || c.Code != "CONN_CLOSED" {
		t.Fatal(c, ok)
	}
	// An unplugged USB serial radio: the session shows the plain transport error.
	c, ok = ClassifyEvents([]string{"Connection closed: " + transport.ErrSerialDisconnected.Error()}, nil)
	if !ok || c.Code != "CONN_PORT_DISAPPEARED" {
		t.Fatal(c, ok)
	}
	if _, ok := ClassifyEvents([]string{"Connected: serial COM5"}, nil); ok {
		t.Fatal("no failure event")
	}
	for _, d := range Catalogue() {
		if strings.HasPrefix(d.Code, "CONN_") || strings.HasPrefix(d.Code, "BLE_") {
			if d.Guidance == "" || len(d.Sources) == 0 {
				t.Fatal(d)
			}
		}
	}
}

func TestBluetoothErrorParse(t *testing.T) {
	n, name := bluetoothError("Bluetooth scan ended by the operating system (adapter off or unavailable): failed to stop scanning (error code 1)")
	if n != 1 || name != "RadioNotAvailable" {
		t.Fatal(n, name)
	}
	if n, _ := bluetoothError("nothing here"); n != -1 {
		t.Fatal(n)
	}
}
