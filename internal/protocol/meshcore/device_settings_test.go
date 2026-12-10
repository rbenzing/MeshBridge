package meshcore

import (
	"testing"
	"time"
)

func TestDeviceSettings(t *testing.T) {
	c := Start(Simulate())
	defer c.Close()
	until := time.Now().Add(3 * time.Second)
	for !c.Snapshot().Ready && time.Now().Before(until) {
		time.Sleep(time.Millisecond * 10)
	}
	before, e := c.DeviceSettings(nil)
	if e != nil {
		t.Fatal(e)
	}
	v := DeviceChange{Identity: before.Self.Key, ExpectedName: before.Self.Name, Name: "New Heltec", Confirm: true}
	bad := v
	bad.Identity = "wrong"
	if _, e = c.DeviceSettings(&bad); e == nil {
		t.Fatal("accepted wrong identity")
	}
	bad = v
	bad.Confirm = false
	if _, e = c.DeviceSettings(&bad); e == nil {
		t.Fatal("accepted unconfirmed edit")
	}
	after, e := c.DeviceSettings(&v)
	if e != nil || after.Self.Name != v.Name || c.Snapshot().Self.Name != v.Name {
		t.Fatalf("%+v %v", after, e)
	}
	if _, e = c.DeviceSettings(&v); e == nil {
		t.Fatal("accepted stale name")
	}
	clock, e := c.DeviceSettings(&DeviceChange{Identity: after.Self.Key, ExpectedName: after.Self.Name, Confirm: true, SyncClock: true})
	if e != nil || int64(clock.Clock) < time.Now().Unix()-3 {
		t.Fatalf("clock %+v %v", clock, e)
	}
}

func TestAdvertPosition(t *testing.T) {
	c := Start(Simulate())
	defer c.Close()
	until := time.Now().Add(3 * time.Second)
	for !c.Snapshot().Ready && time.Now().Before(until) {
		time.Sleep(time.Millisecond * 10)
	}
	before, e := c.DeviceSettings(nil)
	if e != nil {
		t.Fatal(e)
	}
	desired := AdvertPosition{12345678, -87654321}
	req := DeviceChange{Identity: before.Self.Key, ExpectedName: before.Self.Name, Confirm: true, ExpectedPosition: &before.Position, Position: &desired}
	for _, bad := range []DeviceChange{
		{Identity: req.Identity, ExpectedName: req.ExpectedName, Confirm: true, Position: &desired},
		{Identity: req.Identity, ExpectedName: req.ExpectedName, Confirm: true, Position: &AdvertPosition{90000001, 0}, ExpectedPosition: &before.Position},
		{Identity: req.Identity, ExpectedName: req.ExpectedName, Confirm: true, Position: &desired, ExpectedPosition: &before.Position, SyncClock: true},
		{Identity: "other", ExpectedName: req.ExpectedName, Confirm: true, Position: &desired, ExpectedPosition: &before.Position},
	} {
		if _, e = c.DeviceSettings(&bad); e == nil {
			t.Fatal("accepted invalid position edit")
		}
	}
	after, e := c.DeviceSettings(&req)
	if e != nil || after.Position != desired || after.Self.Name != before.Self.Name {
		t.Fatalf("%+v %v", after, e)
	}
	if _, e = c.DeviceSettings(&req); e == nil {
		t.Fatal("accepted stale coordinates")
	}
	req.ExpectedPosition = &after.Position
	req.Position = &AdvertPosition{}
	after, e = c.DeviceSettings(&req)
	if e != nil || after.Position != (AdvertPosition{}) {
		t.Fatalf("reset %+v %v", after, e)
	}
}
func TestAdvertPositionWire(t *testing.T) {
	p, e := positionCommand(AdvertPosition{1, -2})
	if e != nil || string(p) != string([]byte{14, 1, 0, 0, 0, 254, 255, 255, 255}) {
		t.Fatalf("%x %v", p, e)
	}
}
