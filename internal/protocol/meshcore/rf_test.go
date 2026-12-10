package meshcore

import (
	"bytes"
	"testing"
	"time"
)

func TestRFCommand(t *testing.T) {
	old := RFSettings{910525, 62500, 7, 5, 20}
	next := RFSettings{915000, 125000, 9, 6, 20}
	p, e := rfCommand(old, next, 22)
	if e != nil || !bytes.Equal(p, []byte{11, 0x38, 0xf6, 0x0d, 0, 0x48, 0xe8, 0x01, 0, 9, 6}) {
		t.Fatalf("%x %v", p, e)
	}
	power := old
	power.Power = 18
	p, e = rfCommand(old, power, 22)
	if e != nil || !bytes.Equal(p, []byte{12, 18}) {
		t.Fatalf("%x %v", p, e)
	}
	for _, bad := range []RFSettings{old, {868000, 62500, 7, 5, 20}, {902001, 62500, 7, 5, 20}, {910525, 70000, 7, 5, 20}, {910525, 62500, 6, 5, 20}, {910525, 62500, 7, 9, 20}, {910525, 62500, 7, 5, 23}, {910525, 62500, 7, 5, -1}, {915000, 62500, 7, 5, 18}} {
		if _, e = rfCommand(old, bad, 22); e == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	power.Power = 21
	if _, e = rfCommand(old, power, 20); e == nil {
		t.Fatal("accepted above reported max")
	}
}
func TestRFAdmin(t *testing.T) {
	key := [32]byte{1}
	c := StartObservedWithNetwork(Simulate(), key, nil)
	defer c.Close()
	deadline := time.Now().Add(3 * time.Second)
	for !c.Snapshot().Ready && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	live, e := c.DeviceSettings(nil)
	if e != nil {
		t.Fatal(e)
	}
	proof := c.Snapshot().Self.Network
	if proof == "" {
		t.Fatal("missing initial proof")
	}
	old := live.RF
	power := old
	power.Power = 17
	req := DeviceChange{Identity: live.Self.Key, ExpectedName: live.Self.Name, Confirm: true, RF: &power, ExpectedRF: &old}
	bad := req
	bad.Identity = "other"
	if _, e = c.DeviceSettings(&bad); e == nil {
		t.Fatal("wrong radio")
	}
	bad = req
	bad.Confirm = false
	if _, e = c.DeviceSettings(&bad); e == nil {
		t.Fatal("unconfirmed")
	}
	bad = req
	bad.Name = "new"
	if _, e = c.DeviceSettings(&bad); e == nil {
		t.Fatal("ambiguous")
	}
	live, e = c.DeviceSettings(&req)
	if e != nil || live.RF != power || c.Snapshot().Self.Network != proof {
		t.Fatalf("power %+v %v", live, e)
	}
	if _, e = c.DeviceSettings(&req); e == nil {
		t.Fatal("stale RF accepted")
	}
	modem := power
	modem.FrequencyKHz = 915000
	modem.BandwidthHz = 125000
	req.RF = &modem
	req.ExpectedRF = &power
	live, e = c.DeviceSettings(&req)
	if e != nil || live.RF != modem || c.Snapshot().Self.Network != "" {
		t.Fatalf("modem %+v %v", live, e)
	}
	ch := byte(0)
	if e = c.SendTrackedVerified("", &ch, "stale network", "test", proof); e == nil {
		t.Fatal("stale network proof accepted")
	}
	// Fresh channel inventory restores only the new network proof.
	for i := byte(0); i < 4; i++ {
		if _, e = c.Channel(i); e != nil {
			t.Fatal(e)
		}
	}
	if p := c.Snapshot().Self.Network; p == "" || p == proof {
		t.Fatal("old proof retained after modem change")
	}
}
