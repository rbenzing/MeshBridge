package session

import "testing"

// Enabling a disabled slot with an empty stored key is a plain direct write:
// no secret opt-in, and the (unchanged) key is never returned.
func TestMeshtasticEnableChannelSlot(t *testing.T) {
	r := newSimRadio(t)
	ch, e := r.m.MeshtasticSection("channel.6", false)
	if e != nil {
		t.Fatal(e)
	}
	res, e := r.m.EditMeshtastic(MeshtasticEdit{Local: ch.Local, Section: "channel.6", Revision: ch.Revision, Confirm: true,
		Expected: map[string]any{"role": "DISABLED"}, Changes: map[string]any{"role": "SECONDARY"}})
	if e != nil || res.Rebooted || sectionValue(res.After, "role") != "SECONDARY" {
		t.Fatal(res, e)
	}
	for _, f := range res.After.Fields {
		if f.Path == "settings.psk" && (!f.Redacted || f.Value != nil) {
			t.Fatalf("key exposed: %+v", f)
		}
	}
}
