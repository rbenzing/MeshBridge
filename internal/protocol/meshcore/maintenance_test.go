package meshcore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func fastSettle(t *testing.T) {
	r, f := rebootSettle, resetSettle
	rebootSettle, resetSettle = 300*time.Millisecond, 600*time.Millisecond
	t.Cleanup(func() { rebootSettle, resetSettle = r, f })
}

func startDevice(t *testing.T, d *SimulatedDevice) *Client {
	t.Helper()
	c := Start(d.Connect())
	t.Cleanup(func() { c.Close() })
	wait(t, c, func(v Snapshot) bool { return v.Ready })
	return c
}

func waitEnded(t *testing.T, c *Client) {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("session did not end")
	}
	if s := c.Snapshot(); s.Connected || s.Ready || s.Self.Network != "" {
		t.Fatalf("ended session still usable: %+v", s)
	}
}

// onlyReads asserts that every command the device received was read-only in
// the matrix: MeshBridge performs no automatic writes when it connects.
func onlyReads(t *testing.T, d *SimulatedDevice) {
	t.Helper()
	cmds := d.Commands()
	if len(cmds) == 0 {
		t.Fatal("no commands recorded")
	}
	for _, code := range cmds {
		// CMD_GET_CHANNEL is a secret-class read, used for the network proof.
		if commandIndex[code].Risk != RiskRead && code != 0x1f {
			t.Fatalf("connect sent command %d (%s)", code, commandIndex[code].Risk)
		}
	}
}

func hasCommand(d *SimulatedDevice, code byte) bool { return bytes.IndexByte(d.Commands(), code) >= 0 }

func TestRebootLifecycle(t *testing.T) {
	fastSettle(t)
	dev := NewSimulatedDevice(false)
	c := startDevice(t, dev)
	id := c.Snapshot().Self.Key
	if id != dev.Identity() {
		t.Fatal("identity")
	}
	// Refusals send nothing and keep the session.
	for _, r := range []RebootRequest{{Identity: id}, {Identity: strings.Repeat("ab", 32), Confirm: true}, {Confirm: true}} {
		if _, e := c.Reboot(r); e == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if dev.Reboots() != 0 || hasCommand(dev, cmdReboot) || !c.Snapshot().Ready {
		t.Fatal("refused reboot reached the radio or ended the session")
	}
	res, e := c.Reboot(RebootRequest{Identity: id, Confirm: true})
	if e != nil || !res.Sent || !res.LinkDropped || !res.SessionEnded || res.Verified || res.Risk != RiskDisruptive || res.Identity != id ||
		res.Reconnect != (ReconnectExpectation{Operation: OpReboot, Identity: id}) {
		t.Fatalf("%+v %v", res, e)
	}
	waitEnded(t, c)
	if !strings.Contains(c.Snapshot().Error, "rebooting") || dev.Reboots() != 1 {
		t.Fatal(c.Snapshot().Error, dev.Reboots())
	}
	if _, e = c.Reboot(RebootRequest{Identity: id, Confirm: true}); e == nil {
		t.Fatal("ended session accepted another reboot")
	}
	// Reconnect: only reads are sent, and the identity is re-verified.
	dev.ClearCommands()
	c2 := startDevice(t, dev)
	chk, e := c2.CheckReconnect(res.Reconnect)
	if e != nil || chk.IdentityChanged || chk.Fresh || chk.Identity != id {
		t.Fatalf("%+v %v", chk, e)
	}
	onlyReads(t, dev)

	// A USB-UART bridge keeps the port open: silence is also a sent reboot.
	dev.SetSilentReboot(true)
	res, e = c2.Reboot(RebootRequest{Identity: id, Confirm: true})
	if e != nil || !res.Sent || res.LinkDropped || !res.SessionEnded {
		t.Fatalf("%+v %v", res, e)
	}
	waitEnded(t, c2)
	if dev.Reboots() != 2 {
		t.Fatal(dev.Reboots())
	}
}

func TestRebootIdentityMismatchAfterReconnect(t *testing.T) {
	fastSettle(t)
	dev := NewSimulatedDevice(false)
	c := startDevice(t, dev)
	res, e := c.Reboot(RebootRequest{Identity: c.Snapshot().Self.Key, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	// A different radio is connected where the rebooted one was expected.
	stranger := Start(Simulate())
	t.Cleanup(func() { stranger.Close() })
	wait(t, stranger, func(v Snapshot) bool { return v.Ready })
	chk, e := stranger.CheckReconnect(res.Reconnect)
	if e == nil || !chk.IdentityChanged || !strings.Contains(e.Error(), "do not write") || !stranger.Snapshot().Ready {
		t.Fatalf("%+v %v", chk, e)
	}
	for _, bad := range []ReconnectExpectation{{}, {Operation: "x", Identity: "a"}, {Operation: OpReboot, Identity: "a", IdentityMayChange: true}, {Operation: OpFactoryReset, Identity: "a"}} {
		if _, e := stranger.CheckReconnect(bad); e == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestMaintenanceLinkLoss(t *testing.T) {
	fastSettle(t)
	dev := NewSimulatedDevice(false)
	c := startDevice(t, dev)
	id := c.Snapshot().Self.Key
	// The link is lost (another connection takes the port) before the request:
	// no success is reported and nothing reaches the radio.
	dev.ClearCommands()
	c2 := Start(dev.Connect())
	t.Cleanup(func() { c2.Close() })
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("lost link not detected")
	}
	if _, e := c.Reboot(RebootRequest{Identity: id, Confirm: true}); e == nil {
		t.Fatal("reboot reported over a lost link")
	}
	if _, e := c.FactoryReset(FactoryResetRequest{Identity: id, Confirm: true, AcceptDataLoss: true}); e == nil {
		t.Fatal("factory reset reported over a lost link")
	}
	if dev.Reboots() != 0 || hasCommand(dev, cmdReboot) || hasCommand(dev, cmdFactoryReset) {
		t.Fatal("command reached the radio")
	}
}

func TestFactoryResetLifecycle(t *testing.T) {
	fastSettle(t)
	dev := NewSimulatedDevice(true)
	c := StartObservedWithNetwork(dev.Connect(), [32]byte{1}, nil)
	t.Cleanup(func() { c.Close() })
	wait(t, c, func(v Snapshot) bool { return v.Ready && v.Self.Network != "" })
	id := c.Snapshot().Self.Key
	if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: repeaterKey, Password: "sim-admin", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	for _, r := range []FactoryResetRequest{{Identity: id, Confirm: true}, {Identity: id, AcceptDataLoss: true}, {Identity: strings.Repeat("ab", 32), Confirm: true, AcceptDataLoss: true}} {
		if _, e := c.FactoryReset(r); e == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if hasCommand(dev, cmdFactoryReset) || c.Snapshot().Self.Network == "" {
		t.Fatal("refused reset reached the radio or cleared the proof")
	}
	res, e := c.FactoryReset(FactoryResetRequest{Identity: id, Confirm: true, AcceptDataLoss: true})
	if e != nil || !res.Sent || res.Acknowledged || !res.SessionEnded || res.Risk != RiskDestructive || !res.Reconnect.IdentityMayChange || res.Reconnect.Identity != id {
		t.Fatalf("%+v %v", res, e)
	}
	waitEnded(t, c)
	if len(c.RemoteSessions()) != 0 {
		t.Fatal("remote sessions survived the reset")
	}
	dev.ClearCommands()
	c2 := StartObservedWithNetwork(dev.Connect(), [32]byte{1}, nil)
	t.Cleanup(func() { c2.Close() })
	wait(t, c2, func(v Snapshot) bool { return v.Ready })
	chk, e := c2.CheckReconnect(res.Reconnect)
	if e != nil || !chk.Fresh || !chk.IdentityChanged || chk.Identity != dev.Identity() || chk.PreviousIdentity != id {
		t.Fatalf("%+v %v", chk, e)
	}
	s := c2.Snapshot()
	if len(s.Contacts) != 0 || s.Self.Name != strings.ToUpper(s.Self.Key[:8]) {
		t.Fatalf("erased device state: %+v", s.Self)
	}
	onlyReads(t, dev)
}

func TestFactoryResetLegacyReplies(t *testing.T) {
	fastSettle(t)
	// Firmware before companion-v1.12.0 (codes 7-8) acknowledges the erase.
	_, l := newSimWith(7, false, false)
	c := Start(l)
	t.Cleanup(func() { c.Close() })
	wait(t, c, func(v Snapshot) bool { return v.Ready })
	res, e := c.FactoryReset(FactoryResetRequest{Identity: c.Snapshot().Self.Key, Confirm: true, AcceptDataLoss: true})
	if e != nil || !res.Acknowledged || !res.SessionEnded {
		t.Fatalf("%+v %v", res, e)
	}
	waitEnded(t, c)
	// ...or reports a failed format (ERR 5) without rebooting: state unknown.
	s, l := newSimWith(8, false, false)
	s.failFormat.Store(true)
	c = Start(l)
	t.Cleanup(func() { c.Close() })
	wait(t, c, func(v Snapshot) bool { return v.Ready })
	res, e = c.FactoryReset(FactoryResetRequest{Identity: c.Snapshot().Self.Key, Confirm: true, AcceptDataLoss: true})
	if e == nil || res.Acknowledged || !res.SessionEnded || !strings.Contains(c.Snapshot().Error, "failed") {
		t.Fatalf("%+v %v", res, e)
	}
	waitEnded(t, c)
	// Version gate: v6 predates the command; nothing is sent.
	c6, s6 := startSim(t, 6, false)
	if _, e := c6.FactoryReset(FactoryResetRequest{Identity: c6.Snapshot().Self.Key, Confirm: true, AcceptDataLoss: true}); e == nil || !c6.Snapshot().Ready {
		t.Fatal("v6 factory reset accepted")
	}
	s6.mu.Lock()
	sent := bytes.IndexByte(s6.log, cmdFactoryReset) >= 0
	s6.mu.Unlock()
	if sent {
		t.Fatal("v6 factory reset sent")
	}
}

func TestDevicePIN(t *testing.T) {
	c, s := startSim(t, pinnedVersion, false)
	id := c.Snapshot().Self.Key
	for _, r := range []DevicePINRequest{
		{Identity: id, PIN: "654321"},
		{Identity: id, PIN: "12345", Confirm: true},
		{Identity: id, PIN: "099999", Confirm: true},
		{Identity: id, PIN: "1234567", Confirm: true},
		{Identity: id, PIN: "12a456", Confirm: true},
		{Identity: id, Confirm: true},
		{Identity: id, PIN: "654321", ResetToDefault: true, Confirm: true},
		{Identity: strings.Repeat("ab", 32), PIN: "654321", Confirm: true},
	} {
		_, e := c.SetDevicePIN(r)
		if e == nil || strings.Contains(e.Error(), r.PIN) && r.PIN != "" {
			t.Fatalf("%s: %v", r, e)
		}
	}
	res, e := c.SetDevicePIN(DevicePINRequest{Identity: id, PIN: "654321", Confirm: true})
	if e != nil || !res.Verified || res.Default || res.Risk != RiskWrite || res.Pending == "" {
		t.Fatalf("%+v %v", res, e)
	}
	s.mu.Lock()
	stored := s.blePIN
	s.mu.Unlock()
	if stored != 654321 {
		t.Fatal(stored)
	}
	j, _ := json.Marshal(res)
	snap, _ := json.Marshal(c.Snapshot())
	if bytes.Contains(j, []byte("654321")) || bytes.Contains(snap, []byte("654321")) {
		t.Fatal("PIN surfaced")
	}
	if res, e = c.SetDevicePIN(DevicePINRequest{Identity: id, ResetToDefault: true, Confirm: true}); e != nil || !res.Verified || !res.Default {
		t.Fatalf("%+v %v", res, e)
	}
	// A radio that does not store the PIN fails the in-memory comparison.
	s.ignoreSets.Store(true)
	if res, e = c.SetDevicePIN(DevicePINRequest{Identity: id, PIN: "222333", Confirm: true}); e == nil || res.Verified || strings.Contains(e.Error(), "222333") {
		t.Fatalf("%+v %v", res, e)
	}
	// Redaction of the request in every output form.
	r := DevicePINRequest{Identity: id, PIN: "987654", Confirm: true}
	j, _ = json.Marshal(r)
	for _, out := range []string{r.String(), r.GoString(), fmt.Sprintf("%v %+v %#v %d %x %q %s", r, r, r, r, r, r, r), fmt.Sprintf("%+v", []any{r, &r}), string(j)} {
		if strings.Contains(out, "987654") {
			t.Fatal("PIN not redacted:", out)
		}
	}
	// Firmware before companion-v1.6.0 stores any value; MeshBridge still validates.
	c4, s4 := startSim(t, 4, false)
	if _, e := c4.SetDevicePIN(DevicePINRequest{Identity: c4.Snapshot().Self.Key, PIN: "000001", Confirm: true}); e == nil {
		t.Fatal("v4 accepted an out-of-range PIN")
	}
	s4.mu.Lock()
	sent := bytes.IndexByte(s4.log, cmdSetDevicePIN) >= 0
	s4.mu.Unlock()
	if sent {
		t.Fatal("invalid PIN sent")
	}
}

// With client repeat on, a modem change to a frequency outside the allowed
// repeat ranges is refused before anything is sent (MyMesh.cpp:1430).
func TestModemChangeHonoursRepeatFrequencies(t *testing.T) {
	c, s := startSim(t, pinnedVersion, false)
	id := c.Snapshot().Self.Key
	before, e := c.DeviceSettings(nil)
	if e != nil {
		t.Fatal(e)
	}
	rf := before.RF
	rf.FrequencyKHz = 918000
	if _, e = c.DeviceSettings(&DeviceChange{Identity: id, ExpectedName: before.Self.Name, Confirm: true, RF: &rf, ExpectedRF: &before.RF}); e != nil {
		t.Fatal(e)
	}
	on, off := true, false
	if _, e = c.RadioOptions(&RadioOptionsChange{Identity: id, ClientRepeat: &on, ExpectedClientRepeat: &off, Confirm: true}); e != nil {
		t.Fatal(e)
	}
	cur, _ := c.DeviceSettings(nil)
	next := cur.RF
	next.FrequencyKHz = 915000
	s.mu.Lock()
	s.log = nil
	s.mu.Unlock()
	if _, e = c.DeviceSettings(&DeviceChange{Identity: id, ExpectedName: cur.Self.Name, Confirm: true, RF: &next, ExpectedRF: &cur.RF}); e == nil || !strings.Contains(e.Error(), "repeat") {
		t.Fatal(e)
	}
	s.mu.Lock()
	sent := bytes.IndexByte(s.log, cmdSetRadioParams) >= 0
	s.mu.Unlock()
	if sent || !c.Snapshot().Ready {
		t.Fatal("refused modem change was sent")
	}
}
