package meshcore

import (
	"strings"
	"testing"
	"time"
)

// Manual contact mode (CMD_SET_OTHER_PARAMS 38) and PUSH_CODE_NEW_ADVERT both
// first ship in companion-v1.5.0 (FIRMWARE_VER_CODE 4), so v3 is not exercised.
func TestManualContactLifecycle(t *testing.T) {
	for _, version := range []byte{4, 5, 7} {
		c := Start(simulateVersion(version))
		defer c.Close()
		until := time.Now().Add(3 * time.Second)
		for !c.Snapshot().Ready && time.Now().Before(until) {
			time.Sleep(time.Millisecond * 10)
		}
		d, e := c.DeviceSettings(nil)
		if e != nil {
			t.Fatal(e)
		}
		want := d.Self.Policy
		want.ManualContacts = 1
		if _, e = c.DeviceSettings(&DeviceChange{Identity: d.Self.Key, ExpectedName: d.Self.Name, Confirm: true, Policy: &want, ExpectedPolicy: &d.Self.Policy}); e != nil {
			t.Fatal(e)
		}
		x, e := c.ContactAdmin(nil)
		if e != nil || len(x.Pending) != 1 || len(x.Saved) != 1 {
			t.Fatalf("%+v %v", x, e)
		}
		p := x.Pending[0]
		r := ContactChange{Identity: x.Identity, Key: p.Contact.Key, Revision: p.Revision, Action: "approve", Confirm: true}
		bad := r
		bad.Revision = "stale"
		if _, e = c.ContactAdmin(&bad); e == nil {
			t.Fatal("stale approval")
		}
		bad = r
		bad.Identity = strings.Repeat("aa", 32)
		if _, e = c.ContactAdmin(&bad); e == nil {
			t.Fatal("wrong radio")
		}
		bad = r
		bad.Confirm = false
		if _, e = c.ContactAdmin(&bad); e == nil {
			t.Fatal("unconfirmed")
		}
		x, e = c.ContactAdmin(&r)
		if e != nil || len(x.Pending) != 0 || len(x.Saved) != 2 {
			t.Fatalf("%+v %v", x, e)
		}
		if _, e = c.ContactAdmin(&r); e == nil {
			t.Fatal("replayed approval")
		}
		r.Action = "remove"
		r.Revision = ""
		x, e = c.ContactAdmin(&r)
		if e != nil || len(x.Saved) != 1 {
			t.Fatalf("%+v %v", x, e)
		}
		c.Close()
	}
}
