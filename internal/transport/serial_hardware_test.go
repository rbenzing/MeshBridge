//go:build hardware && windows

// Physical CP2102 / Heltec acceptance tests for the cp2102-hardware gate. They
// need a Meshtastic radio on a real COM port and never run in normal builds:
//
//	set MESHBRIDGE_HW_PORT=COM14
//	go test -tags hardware -v -count=1 -run TestHardware ./internal/transport
//
// Two tests need the operator and run only when asked for:
//   - MESHBRIDGE_HW_UNPLUG=1: unplug and replug the USB cable when prompted.
//   - MESHBRIDGE_HW_REBOOT=1: sends one local admin reboot to the radio.
//
// Nothing here transmits over RF: config requests, heartbeats, disconnects and
// local admin packets addressed to the radio's own node stay on the serial
// link. No settings are written.
package transport

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

const (
	hwBaud = 115200
	// dcb.Flags bit fields (winbase.h): fDtrControl bits 4-5, fRtsControl bits 12-13.
	dcbDtrControlMask = 0x3 << 4
	dcbRtsControlMask = 0x3 << 12
	syncTimeout       = 30 * time.Second
	operatorTimeout   = 5 * time.Minute
)

func hwPort(t *testing.T) string {
	t.Helper()
	p := os.Getenv("MESHBRIDGE_HW_PORT")
	if p == "" {
		t.Skip("set MESHBRIDGE_HW_PORT (for example COM14) to run physical CP2102 tests")
	}
	return strings.ToUpper(p)
}

func hwOpen(t *testing.T, port string) Link {
	t.Helper()
	l, err := OpenSerial(context.Background(), Spec{Kind: "serial", Address: port, Baud: hwBaud})
	if err != nil {
		t.Fatalf("open %s: %v", port, err)
	}
	return l
}

func nonce(t *testing.T) uint32 {
	t.Helper()
	var b [4]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			t.Fatal(err)
		}
		if n := binary.LittleEndian.Uint32(b[:]); n != 0 && n != mt.Broadcast {
			return n
		}
	}
}

// radioState is what one Meshtastic config exchange reports.
type radioState struct {
	Local       uint32
	RebootCount uint32
	Uptime      *uint32 // the local node's DeviceMetrics.uptime_seconds, when reported
	Firmware    string
	Hardware    string
	Frames      int
	Elapsed     time.Duration
}

// syncRadio sends want_config over the link (serial TX) and reads frames until
// config_complete echoes the same id (serial RX), then tells the firmware the
// client is leaving.
func syncRadio(t *testing.T, l Link) radioState {
	t.Helper()
	st, err := trySync(t, l, syncTimeout)
	if err == nil {
		err = leave(l)
	}
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// leave tells the firmware this API client is going away.
func leave(l Link) error {
	f, err := mt.Frame(mt.DisconnectRequest())
	if err == nil {
		_, err = l.Write(f)
	}
	if err != nil {
		return fmt.Errorf("write disconnect: %w", err)
	}
	return nil
}

// trySync is syncRadio returning an error, for retries while a radio boots.
func trySync(t *testing.T, l Link, timeout time.Duration) (radioState, error) {
	t.Helper()
	id := nonce(t)
	start := time.Now()
	f := mustFrame(t, mt.ConfigRequest(id))
	if _, err := l.Write(f); err != nil {
		return radioState{}, fmt.Errorf("write config request: %w", err)
	}
	var st radioState
	var dec mt.Decoder
	var nodes []*mt.Node
	buf := make([]byte, 1024)
	done := false
	for !done {
		if time.Since(start) > timeout {
			return st, fmt.Errorf("no config_complete for id %d within %s (%d frames)", id, timeout, st.Frames)
		}
		n, err := l.Read(buf)
		if err != nil {
			return st, fmt.Errorf("read during sync: %w", err)
		}
		dec.Feed(buf[:n], func(p []byte) {
			st.Frames++
			u, err := mt.Decode(p)
			if err != nil {
				return // frames this client does not model are not a link failure
			}
			switch u.Type {
			case "local":
				st.Local, st.RebootCount = u.Local, u.RebootCount
			case "node":
				nodes = append(nodes, u.Node)
			case "config-13":
				st.Firmware, st.Hardware = u.Firmware, u.HardwareModel
			case "complete":
				done = done || u.Nonce == id
			}
		})
	}
	for _, n := range nodes {
		if n != nil && n.ID == st.Local && n.Metrics != nil {
			st.Uptime = n.Metrics.Uptime
		}
	}
	st.Elapsed = time.Since(start)
	if st.Local == 0 {
		return st, errors.New("config completed without MyNodeInfo")
	}
	return st, nil
}

// syncWhenReady retries open and sync until the radio answers.
func syncWhenReady(t *testing.T, port, what string) (radioState, time.Duration) {
	t.Helper()
	var st radioState
	var last error
	took := waitFor(t, what, func() bool {
		l, err := OpenSerial(context.Background(), Spec{Kind: "serial", Address: port, Baud: hwBaud})
		if err != nil {
			last = err
			return false
		}
		defer l.Close()
		if st, last = trySync(t, l, 5*time.Second); last == nil {
			last = leave(l)
		}
		return last == nil
	})
	if last != nil {
		t.Fatal(last)
	}
	return st, took
}

func (s radioState) String() string {
	up := "not reported"
	if s.Uptime != nil {
		up = strconv.FormatUint(uint64(*s.Uptime), 10) + " s"
	}
	return "reboot_count " + strconv.FormatUint(uint64(s.RebootCount), 10) + ", uptime " + up +
		", firmware " + s.Firmware + ", hardware " + s.Hardware + ", " + strconv.Itoa(s.Frames) +
		" frames in " + s.Elapsed.Round(time.Millisecond).String()
}

// syncOnce opens the port, syncs and closes it again.
func syncOnce(t *testing.T, port string) radioState {
	t.Helper()
	l := hwOpen(t, port)
	defer l.Close()
	return syncRadio(t, l)
}

func TestHardwareEnumeration(t *testing.T) {
	port := hwPort(t)
	devs, err := Discover(context.Background())
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	var found *Device
	for i := range devs {
		t.Logf("enumerated %s: %q VID %s PID %s", devs[i].Address, devs[i].Name, devs[i].VID, devs[i].PID)
		if devs[i].Address == port {
			found = &devs[i]
		}
	}
	if found == nil {
		t.Fatalf("%s not enumerated", port)
	}
	if found.VID != "10C4" {
		t.Fatalf("%s VID %q, want 10C4 (Silicon Labs CP210x)", port, found.VID)
	}
	if found.PID == "" || !strings.Contains(found.Name, "CP210") {
		t.Fatalf("%s metadata incomplete: name %q PID %q", port, found.Name, found.PID)
	}
	if n, _ := strconv.Atoi(strings.TrimPrefix(port, "COM")); n >= 10 {
		t.Logf("COM10+ path exercised: %s needs the \\\\.\\ device prefix", port)
	}
}

func TestHardwareLineSettings(t *testing.T) {
	port := hwPort(t)
	l := hwOpen(t, port)
	defer l.Close()
	var d dcb
	d.Length = uint32(unsafe.Sizeof(d))
	if err := call(getState, l.(*winLink).h, unsafe.Pointer(&d)); err != nil {
		t.Fatal(err)
	}
	t.Logf("DCB: baud %d, %d data bits, parity %d, stop bits code %d, flags %#x", d.Baud, d.ByteSize, d.Parity, d.StopBits, d.Flags)
	if d.Baud != hwBaud || d.ByteSize != 8 || d.Parity != 0 || d.StopBits != 0 {
		t.Fatalf("line is not %d 8N1", hwBaud)
	}
	// DTR and RTS drive the ESP32 EN/IO0 auto-reset circuit on CP2102 boards;
	// both stay de-asserted so opening the port cannot reset the radio.
	if d.Flags&dcbDtrControlMask != 0 || d.Flags&dcbRtsControlMask != 0 {
		t.Fatalf("DTR/RTS control enabled (flags %#x); opening could reset the radio", d.Flags)
	}
}

func TestHardwareExclusiveOpen(t *testing.T) {
	port := hwPort(t)
	first := hwOpen(t, port)
	second, err := OpenSerial(context.Background(), Spec{Kind: "serial", Address: port, Baud: hwBaud})
	if err == nil {
		second.Close()
		first.Close()
		t.Fatalf("second open of %s succeeded; the port must be exclusive", port)
	}
	t.Logf("second open refused: %v", err)
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Errorf("second open error %v, want ERROR_ACCESS_DENIED", err)
	}
	first.Close()
	again := hwOpen(t, port) // closing must release the port
	again.Close()
}

// TestHardwareTxRxNoReset proves real serial TX/RX (the radio answers our
// config id) and that opening and closing the port does not restart the radio.
func TestHardwareTxRxNoReset(t *testing.T) {
	port := hwPort(t)
	base := syncOnce(t, port)
	t.Logf("baseline: node !%08x, %s", base.Local, base)
	for i := 1; i <= 3; i++ {
		time.Sleep(2 * time.Second)
		s := syncOnce(t, port)
		t.Logf("reopen %d: %s", i, s)
		if s.Local != base.Local {
			t.Fatalf("node changed: !%08x then !%08x", base.Local, s.Local)
		}
		if s.RebootCount != base.RebootCount {
			t.Fatalf("reboot_count %d -> %d: reopening the port restarted the radio", base.RebootCount, s.RebootCount)
		}
	}
}

// waitFor polls cond until it holds or the operator timeout passes.
func waitFor(t *testing.T, what string, cond func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for !cond() {
		if time.Since(start) > operatorTimeout {
			t.Fatalf("timed out after %s waiting for %s", operatorTimeout, what)
		}
		time.Sleep(250 * time.Millisecond)
	}
	return time.Since(start)
}

func enumerated(port string) bool {
	devs, err := Discover(context.Background())
	if err != nil {
		return false
	}
	for _, d := range devs {
		if d.Address == port {
			return true
		}
	}
	return false
}

func TestHardwareUnplugReplug(t *testing.T) {
	port := hwPort(t)
	if os.Getenv("MESHBRIDGE_HW_UNPLUG") != "1" {
		t.Skip("set MESHBRIDGE_HW_UNPLUG=1 with an operator at the radio")
	}
	before := syncOnce(t, port)
	t.Logf("before unplug: node !%08x, %s", before.Local, before)

	l := hwOpen(t, port)
	t.Logf("OPERATOR: unplug the USB cable of %s now", port)
	var linkErr error
	buf := make([]byte, 256)
	took := waitFor(t, "the open link to fail after unplug", func() bool {
		if _, err := l.Read(buf); err != nil {
			linkErr = err
			return true
		}
		if _, err := l.Write(mustFrame(t, mt.Heartbeat())); err != nil {
			linkErr = err
			return true
		}
		return false
	})
	t.Logf("open link failed %s after the prompt: %v", took.Round(time.Millisecond), linkErr)
	if !errors.Is(linkErr, ErrSerialDisconnected) {
		t.Errorf("unplug reported as %v, want ErrSerialDisconnected", linkErr)
	}
	if err := l.Close(); err != nil {
		t.Logf("close after unplug: %v", err)
	}
	gone := waitFor(t, port+" to leave enumeration", func() bool { return !enumerated(port) })
	t.Logf("%s left enumeration %s later", port, gone.Round(time.Millisecond))

	t.Logf("OPERATOR: plug the USB cable back in now")
	back := waitFor(t, port+" to enumerate again", func() bool { return enumerated(port) })
	t.Logf("%s enumerated again after %s", port, back.Round(time.Millisecond))

	// A radio without a battery boots on power-up; give firmware time to answer.
	after, ready := syncWhenReady(t, port, "the radio to answer a config request")
	t.Logf("after replug (+%s): %s", ready.Round(time.Millisecond), after)
	if after.Local != before.Local {
		t.Fatalf("node changed across replug: !%08x then !%08x", before.Local, after.Local)
	}
	if after.RebootCount == before.RebootCount {
		t.Logf("radio stayed powered through the unplug (reboot_count unchanged)")
	} else {
		t.Logf("radio restarted on power loss (reboot_count %d -> %d)", before.RebootCount, after.RebootCount)
	}
	// The reconnect itself must not restart the radio.
	time.Sleep(2 * time.Second)
	again := syncOnce(t, port)
	t.Logf("reconnect after replug: %s", again)
	if again.RebootCount != after.RebootCount {
		t.Fatalf("reboot_count %d -> %d: reconnecting restarted the radio", after.RebootCount, again.RebootCount)
	}
}

func mustFrame(t *testing.T, p []byte) []byte {
	t.Helper()
	f, err := mt.Frame(p)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// awaitRouting reads frames until the routing reply to request id arrives.
func awaitRouting(l Link, id, local uint32, timeout time.Duration) (mt.Update, error) {
	var dec mt.Decoder
	var got *mt.Update
	buf := make([]byte, 1024)
	for start := time.Now(); got == nil; {
		if time.Since(start) > timeout {
			return mt.Update{}, fmt.Errorf("no routing reply to request %d within %s", id, timeout)
		}
		n, err := l.Read(buf)
		if err != nil {
			return mt.Update{}, fmt.Errorf("read routing reply: %w", err)
		}
		dec.Feed(buf[:n], func(p []byte) {
			if u, err := mt.Decode(p); err == nil && u.Type == "routing" && u.RequestID == id && u.RoutingFrom == local {
				got = &u
			}
		})
	}
	return *got, nil
}

// TestHardwareRebootReconnect is the positive control for the reset checks
// above: a real restart must raise reboot_count by one, keep the node number,
// and allow a clean reconnect.
func TestHardwareRebootReconnect(t *testing.T) {
	port := hwPort(t)
	if os.Getenv("MESHBRIDGE_HW_REBOOT") != "1" {
		t.Skip("set MESHBRIDGE_HW_REBOOT=1 to send one local reboot (operator approval required)")
	}
	// Like the app's session: handshake, then the request on the same link,
	// then wait for the firmware's routing acknowledgement of that request.
	l := hwOpen(t, port)
	before := syncRadio(t, l)
	l.Close()
	t.Logf("before reboot: node !%08x, %s", before.Local, before)

	l = hwOpen(t, port)
	if _, err := trySync(t, l, syncTimeout); err != nil {
		l.Close()
		t.Fatal(err)
	}
	id := nonce(t)
	req, err := mt.OperationRequest(before.Local, id, mt.OpReboot, mt.OperationArgs{Seconds: 7}, nil)
	if err != nil {
		l.Close()
		t.Fatal(err)
	}
	// OperationRequest returns a complete frame (unlike ConfigRequest), so it
	// is written as is; framing it again makes the firmware drop it.
	if n, err := l.Write(req); err != nil || n != len(req) {
		l.Close()
		t.Fatalf("write reboot request: %d of %d bytes: %v", n, len(req), err)
	}
	ack, err := awaitRouting(l, id, before.Local, 15*time.Second)
	if err == nil {
		err = leave(l)
	}
	l.Close()
	if err != nil {
		t.Fatal(err)
	}
	if ack.RoutingCode != 0 {
		t.Fatalf("radio refused the reboot: routing error %d", ack.RoutingCode)
	}
	t.Logf("reboot acknowledged by !%08x (7 s delay)", ack.RoutingFrom)

	time.Sleep(10 * time.Second)
	after, took := syncWhenReady(t, port, "the radio to answer after the reboot")
	t.Logf("after reboot (+%s): %s", took.Round(time.Millisecond), after)
	if after.Local != before.Local {
		t.Fatalf("node changed across reboot: !%08x then !%08x", before.Local, after.Local)
	}
	if after.RebootCount != before.RebootCount+1 {
		t.Fatalf("reboot_count %d -> %d, want +1", before.RebootCount, after.RebootCount)
	}
	if before.Uptime != nil && after.Uptime != nil && *after.Uptime >= *before.Uptime {
		t.Logf("note: uptime %d -> %d did not drop", *before.Uptime, *after.Uptime)
	}
}
