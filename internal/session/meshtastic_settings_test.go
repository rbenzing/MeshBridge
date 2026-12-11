package session

import (
	"strings"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

func sectionValue(v MeshtasticSection, path string) any {
	for _, f := range v.Fields {
		if f.Path == path {
			return f.Value
		}
	}
	return nil
}

func displayEdit(t *testing.T, m *Manager, changes, expected map[string]any) MeshtasticEdit {
	t.Helper()
	d, e := m.MeshtasticSection("config.display", false)
	if e != nil {
		t.Fatal(e)
	}
	return MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true, ConfirmReboot: true, Expected: expected, Changes: changes}
}

// The same section is written directly or transactionally depending only on
// whether a firmware reboot field changes (AdminModule.cpp:738-742).
func TestMeshtasticWriteStrategy(t *testing.T) {
	r := newSimRadio(t)
	bold := displayEdit(t, r.m, map[string]any{"heading_bold": true}, map[string]any{"heading_bold": false})
	plan, e := r.m.PlanMeshtastic(bold)
	if e != nil || plan.Strategy != "direct" || plan.Reboot {
		t.Fatalf("%+v %v", plan, e)
	}
	bold.ConfirmReboot = false // not needed for a direct write
	res, e := r.m.EditMeshtastic(bold)
	if e != nil || res.Rebooted || sectionValue(res.After, "heading_bold") != true {
		t.Fatalf("%+v %v", res, e)
	}
	if reboots, commits := r.dev.Stats(); reboots != 0 || commits != 0 {
		t.Fatalf("direct write rebooted: %d %d", reboots, commits)
	}
	screen := displayEdit(t, r.m, map[string]any{"screen_on_secs": 120, "heading_bold": false}, map[string]any{"screen_on_secs": 60, "heading_bold": true})
	if plan, e = r.m.PlanMeshtastic(screen); e != nil || plan.Strategy != "transaction" || len(plan.RebootFields) != 1 || plan.RebootFields[0] != "screen_on_secs" {
		t.Fatalf("%+v %v", plan, e)
	}
	screen.ConfirmReboot = false
	if _, e = r.m.EditMeshtastic(screen); e == nil || !strings.Contains(e.Error(), "confirmReboot") {
		t.Fatal("rebooting write without confirmation", e)
	}
	screen.ConfirmReboot = true
	if res, e = r.m.EditMeshtastic(screen); e != nil || !res.Rebooted || res.Plan.Strategy != "transaction" {
		t.Fatalf("%+v %v", res, e)
	}
	if reboots, commits := r.dev.Stats(); reboots != 1 || commits != 1 {
		t.Fatalf("one transaction expected: %d %d", reboots, commits)
	}
}

// A direct channel write updates the network proof at once.
func TestMeshtasticDirectChannelWriteRefreshesNetworkProof(t *testing.T) {
	r := newSimRadio(t)
	r.m.SetNetworkKey([32]byte{1})
	r.m.Disconnect()
	r.waitReady()
	proof := r.m.Snapshot(0).Network
	ch, e := r.m.MeshtasticSection("channel.0", false)
	if e != nil || proof == "" {
		t.Fatal(proof, e)
	}
	res, e := r.m.EditMeshtastic(MeshtasticEdit{Local: ch.Local, Section: "channel.0", Revision: ch.Revision, Confirm: true, AllowSecrets: true,
		Expected: map[string]any{"settings.name": "Demo"}, Changes: map[string]any{"settings.name": "Ops", "settings.psk": []byte{3}}})
	if e != nil || res.Rebooted {
		t.Fatal(res, e)
	}
	s := r.m.Snapshot(0)
	if s.Network == "" || s.Network == proof || s.Channels[0].Name != "Ops" {
		t.Fatalf("network proof or channel inventory not refreshed: %q %+v", s.Network, s.Channels)
	}
	if e = r.m.ChatTrackedVerified(mt.Broadcast, 0, "stale", "", proof); e == nil {
		t.Fatal("old network proof accepted")
	}
}

// Firmware closes an edit transaction only with commit or a restart
// (AdminModule.cpp:330-339). A rejected set is closed with the confirmed
// commit; an unanswered one blocks writes until the radio restarts.
func TestMeshtasticInterruptedTransaction(t *testing.T) {
	r := newSimRadio(t)
	screen := func(from, to int) MeshtasticEdit {
		return displayEdit(t, r.m, map[string]any{"screen_on_secs": to}, map[string]any{"screen_on_secs": from})
	}
	r.dev.FailNextSet(32) // BAD_REQUEST
	_, e := r.m.EditMeshtastic(screen(60, 120))
	if e == nil || !strings.Contains(e.Error(), "closed with commit_edit_settings") {
		t.Fatal(e)
	}
	// The closing commit restarts the radio; writes resume after it is back.
	deadline := time.Now().Add(3 * time.Second)
	for r.m.transactionBlocked() != nil {
		if time.Now().After(deadline) {
			t.Fatal("writes still blocked after the restart")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.waitReady()
	if d, _ := r.m.MeshtasticSection("config.display", false); sectionValue(d, "screen_on_secs") != uint32(60) {
		t.Fatal("rejected set changed the settings")
	}
	r.dev.FailNextSet(0) // the set is lost: outcome unknown
	r.m.SetMeshtasticRebootWait(500 * time.Millisecond)
	if _, e = r.m.EditMeshtastic(screen(60, 120)); e == nil || !strings.Contains(e.Error(), "blocked until it restarts") {
		t.Fatal(e)
	}
	bold := displayEdit(t, r.m, map[string]any{"heading_bold": true}, map[string]any{"heading_bold": false})
	if _, e = r.m.EditMeshtastic(bold); e == nil || !strings.Contains(e.Error(), "blocked until it restarts") {
		t.Fatal("write accepted while the firmware transaction may be open", e)
	}
	if _, e = r.m.MeshtasticSection("config.display", false); e != nil {
		t.Fatal("reads must stay available", e)
	}
	r.m.Disconnect() // a reconnect alone does not close the transaction
	r.waitReady()
	if r.m.transactionBlocked() == nil {
		t.Fatal("reconnect without restart unblocked writes")
	}
	r.dev.Reboot()
	deadline = time.Now().Add(3 * time.Second)
	for r.m.transactionBlocked() != nil {
		if time.Now().After(deadline) {
			t.Fatal("writes still blocked after the restart")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.waitReady()
	bold = displayEdit(t, r.m, map[string]any{"heading_bold": true}, map[string]any{"heading_bold": false})
	if res, e := r.m.EditMeshtastic(bold); e != nil || res.Rebooted {
		t.Fatal(res, e)
	}
}
