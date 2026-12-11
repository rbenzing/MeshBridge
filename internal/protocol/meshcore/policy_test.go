package meshcore

import (
	"bytes"
	"testing"
	"time"
)

func TestPolicyWireVersions(t *testing.T) {
	base := DevicePolicy{}
	if _, e := policyCommand(7, DevicePolicy{Location: 2}, base); e == nil {
		t.Fatal("rewrote unknown policy")
	}
	v := DevicePolicy{ManualContacts: 1, Location: 1, Telemetry: 6, MultiACK: 1}
	for _, x := range []struct {
		version byte
		wanted  DevicePolicy
		wire    []byte
	}{{4, DevicePolicy{ManualContacts: 1}, []byte{38, 1}}, {5, DevicePolicy{ManualContacts: 1, Location: 1, Telemetry: 6}, []byte{38, 1, 6, 1}}, {7, v, []byte{38, 1, 6, 1, 1}}} {
		got, e := policyCommand(x.version, base, x.wanted)
		if e != nil || !bytes.Equal(got, x.wire) {
			t.Fatalf("v%d: %x %v", x.version, got, e)
		}
	}
	for _, x := range []struct {
		version byte
		wanted  DevicePolicy
	}{{3, DevicePolicy{ManualContacts: 1}}, {4, v}, {5, v}, {5, DevicePolicy{Telemetry: 0x10}}, {7, DevicePolicy{Telemetry: 3}}, {7, DevicePolicy{Telemetry: 0x30}}, {7, DevicePolicy{Telemetry: 0x40}}, {7, DevicePolicy{Location: 2}}, {7, DevicePolicy{MultiACK: 2}}, {7, DevicePolicy{ManualContacts: 2}}} {
		if _, e := policyCommand(x.version, base, x.wanted); e == nil {
			t.Fatalf("accepted invalid %+v", x)
		}
	}
	// Environment mode occupies bits 4-5 from v6 (MyMesh.cpp:1090,1484).
	if got, e := policyCommand(14, base, DevicePolicy{Telemetry: 0x26}); e != nil || !bytes.Equal(got, []byte{38, 0, 0x26, 0, 0}) {
		t.Fatalf("env telemetry: %x %v", got, e)
	}
	// An unchanged env mode reported by v5 firmware (companion-v1.6.2) is preserved.
	if got, e := policyCommand(5, DevicePolicy{Telemetry: 0x10}, DevicePolicy{Telemetry: 0x11}); e != nil || !bytes.Equal(got, []byte{38, 0, 0x11, 0}) {
		t.Fatalf("v5 env preserve: %x %v", got, e)
	}
}
func TestPolicyReadback(t *testing.T) {
	// CMD_SET_OTHER_PARAMS first ships in companion-v1.5.0 (code 4): a v3
	// companion is refused locally, before anything is sent.
	c3 := Start(simulateVersion(3))
	wait(t, c3, func(v Snapshot) bool { return v.Ready })
	before3, e := c3.DeviceSettings(nil)
	if e != nil {
		t.Fatal(e)
	}
	p3 := DevicePolicy{ManualContacts: 1}
	if _, e = c3.DeviceSettings(&DeviceChange{Identity: before3.Self.Key, ExpectedName: before3.Self.Name, Confirm: true, Policy: &p3, ExpectedPolicy: &before3.Self.Policy}); e == nil || !c3.Snapshot().Ready {
		t.Fatalf("v3 policy write: %v", e)
	}
	c3.Close()
	for _, version := range []byte{4, 5, 7} {
		c := Start(simulateVersion(version))
		until := time.Now().Add(3 * time.Second)
		for !c.Snapshot().Ready && time.Now().Before(until) {
			time.Sleep(10 * time.Millisecond)
		}
		before, e := c.DeviceSettings(nil)
		if e != nil {
			c.Close()
			t.Fatal(e)
		}
		want := DevicePolicy{ManualContacts: 1}
		if version >= 5 {
			want.Telemetry = 5
			want.Location = 1
		}
		if version >= 7 {
			want.MultiACK = 1
		}
		req := DeviceChange{Identity: before.Self.Key, ExpectedName: before.Self.Name, Confirm: true, Policy: &want, ExpectedPolicy: &before.Self.Policy}
		bad := req
		bad.SyncClock = true
		if _, e = c.DeviceSettings(&bad); e == nil {
			t.Fatal("ambiguous edit")
		}
		bad = req
		bad.ExpectedPolicy = nil
		if _, e = c.DeviceSettings(&bad); e == nil {
			t.Fatal("missing revision")
		}
		bad = req
		bad.Identity = "wrong"
		if _, e = c.DeviceSettings(&bad); e == nil {
			t.Fatal("wrong device")
		}
		got, e := c.DeviceSettings(&req)
		if e != nil || got.Self.Policy != want || got.Self.Name != before.Self.Name || got.Position != before.Position {
			t.Fatalf("v%d: %+v %v", version, got, e)
		}
		if _, e = c.DeviceSettings(&req); e == nil {
			t.Fatal("stale edit")
		}
		c.Close()
	}
}
