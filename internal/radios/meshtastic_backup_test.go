package radios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// meshtasticHub connects the default entry, with automatic reconnect, to a
// persistent simulated radio through the hub's own reconnect loop.
func meshtasticHub(t *testing.T, dev *mt.SimDevice, spec transport.Spec, auto bool) (*Hub, *Entry) {
	t.Helper()
	h := New(nil)
	t.Cleanup(h.Close)
	h.dial = func(context.Context, transport.Spec) (transport.Link, error) { return dev.Open() }
	e, _ := h.Get("")
	e.Manager.SetNetworkKey([32]byte{1}) // test key: network proofs need a key
	if err := h.Connect(context.Background(), e, spec, auto); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.Manager.Snapshot(0).Ready })
	return h, e
}

var serialSpec = transport.Spec{Kind: "serial", Address: "COM-SIM", Protocol: "meshtastic"}

func current(t *testing.T, h *Hub, e *Entry, section string) session.MeshtasticSection {
	t.Helper()
	v, err := h.MeshtasticSection(e, section, false)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func value(v session.MeshtasticSection, path string) any {
	for _, f := range v.Fields {
		if f.Path == path {
			return f.Value
		}
	}
	return nil
}

func TestHubMeshtasticChannelOwnerEdit(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	proof := e.Manager.Snapshot(0).Network
	if proof == "" {
		t.Fatal("no network proof")
	}
	channels, err := h.MeshtasticChannels(e, false)
	if err != nil || len(channels) != 8 {
		t.Fatal(len(channels), err)
	}
	for _, f := range channels[0].Fields {
		if f.Path == "settings.psk" && (!f.Redacted || f.Value != nil || !f.Set) {
			t.Fatalf("psk not redacted: %+v", f)
		}
	}
	before := channels[1]
	psk := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	edit := session.MeshtasticEdit{Local: before.Local, Section: "channel.1", Revision: before.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"settings.name": "", "role": "DISABLED"},
		Changes:  map[string]any{"settings.name": "Ops", "role": "SECONDARY", "settings.psk": psk}}
	for name, bad := range map[string]func(*session.MeshtasticEdit){
		"secret without opt-in": func(x *session.MeshtasticEdit) {},
		"stale expected value": func(x *session.MeshtasticEdit) {
			x.AllowSecrets, x.Expected = true, map[string]any{"settings.name": "Other", "role": "DISABLED"}
		},
		"missing expected value": func(x *session.MeshtasticEdit) { x.AllowSecrets, x.Expected = true, map[string]any{"role": "DISABLED"} },
		"wrong radio":            func(x *session.MeshtasticEdit) { x.AllowSecrets, x.Local = true, x.Local+1 },
		"stale revision":         func(x *session.MeshtasticEdit) { x.AllowSecrets, x.Revision = true, "x" },
		"read-only field":        func(x *session.MeshtasticEdit) { x.AllowSecrets, x.Changes = true, map[string]any{"settings.id": 1} },
	} {
		x := edit
		bad(&x)
		if _, err := h.EditMeshtastic(e, x); err == nil || errors.Is(err, session.ErrUnverified) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, commits := dev.Stats(); commits != 0 {
		t.Fatal("rejected edit reached the radio")
	}
	edit.AllowSecrets = true
	start := time.Now()
	res, err := h.EditMeshtastic(e, edit)
	// Channels never reboot (AdminModule.cpp:1022-1030): direct write, no
	// reboot confirmation needed, verified in the same session.
	if err != nil || res.Status != "verified" || res.Rebooted || res.Plan.Strategy != "direct" || value(res.After, "settings.name") != "Ops" {
		t.Fatalf("%+v %v", res, err)
	}
	t.Logf("verified direct channel write in %v", time.Since(start))
	if b, _ := json.Marshal(res); strings.Contains(string(b), "AAECAwQFBgcICQoLDA0ODw") {
		t.Fatal("psk leaked in result")
	}
	if reboots, commits := dev.Stats(); reboots != 0 || commits != 0 {
		t.Fatalf("reboots %d commits %d", reboots, commits)
	}
	if after := e.Manager.Snapshot(0).Network; after == "" || after == proof {
		t.Fatal("network proof not invalidated by channel change")
	}
	if err = e.Manager.ChatTrackedVerified(mt.Broadcast, 0, "stale", "", proof); err == nil {
		t.Fatal("message accepted with the pre-change network proof")
	}
	withKey, _ := h.MeshtasticSection(e, "channel.1", true)
	if k, _ := value(withKey, "settings.psk").([]byte); string(k) != string(psk) {
		t.Fatal("psk not written or not returned on explicit request")
	}
	// Security never reboots (the comparison at AdminModule.cpp:897-899 runs
	// after the new values were applied): direct.
	sec := current(t, h, e, "config.security")
	res, err = h.EditMeshtastic(e, session.MeshtasticEdit{Local: sec.Local, Section: "config.security", Revision: sec.Revision, Confirm: true,
		Expected: map[string]any{"debug_log_api_enabled": false}, Changes: map[string]any{"debug_log_api_enabled": true}})
	if err != nil || res.Rebooted || value(res.After, "debug_log_api_enabled") != true {
		t.Fatalf("%+v %v", res, err)
	}
	// A changed owner name reboots (AdminModule.cpp:599-610, 627-629 with the
	// default saveChanges reboot, AdminModule.h:44): transactional.
	owner := current(t, h, e, "owner")
	ownerEdit := session.MeshtasticEdit{Local: owner.Local, Section: "owner", Revision: owner.Revision, Confirm: true,
		Expected: map[string]any{"long_name": value(owner, "long_name")}, Changes: map[string]any{"long_name": "Bridge Node"}}
	if _, err = h.EditMeshtastic(e, ownerEdit); err == nil || !strings.Contains(err.Error(), "confirmReboot") {
		t.Fatal("owner rename without reboot confirmation", err)
	}
	res, err = h.EditMeshtastic(e, session.MeshtasticEdit{Local: owner.Local, Section: "owner", Revision: owner.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"long_name": value(owner, "long_name"), "short_name": value(owner, "short_name")},
		Changes:  map[string]any{"long_name": "Bridge Node", "short_name": "BRDG"}})
	if err != nil || !res.Rebooted || res.Plan.Strategy != "transaction" || value(res.After, "long_name") != "Bridge Node" || value(res.After, "short_name") != "BRDG" {
		t.Fatalf("%+v %v", res, err)
	}
	if reboots, commits := dev.Stats(); reboots != 1 || commits != 1 {
		t.Fatalf("only the owner write may reboot: reboots %d commits %d", reboots, commits)
	}
}

func TestHubMeshtasticRebootFailureAndPolicy(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	e.Manager.SetMeshtasticRebootWait(time.Second)
	d := current(t, h, e, "config.display")
	dev.SetDown(true)
	_, err := h.EditMeshtastic(e, session.MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"screen_on_secs": 60}, Changes: map[string]any{"screen_on_secs": 120}})
	if !errors.Is(err, session.ErrUnverified) || !strings.Contains(err.Error(), "rebooting/unreachable") {
		t.Fatalf("unexpected result %v", err)
	}
	if _, commits := dev.Stats(); commits != 1 {
		t.Fatal("write retried")
	}
	dev.SetDown(false)
	waitFor(t, func() bool { return e.Manager.Snapshot(0).Ready })
	if v := current(t, h, e, "config.display"); value(v, "screen_on_secs") != uint32(120) {
		t.Fatal("committed change missing after the radio returned")
	}
	// Without automatic reconnect a write could never be verified: refused.
	h2, e2 := meshtasticHub(t, mt.NewSimDevice(mt.SimOptions{}), serialSpec, false)
	d = current(t, h2, e2, "config.display")
	if _, err = h2.EditMeshtastic(e2, session.MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"screen_on_secs": 60}, Changes: map[string]any{"screen_on_secs": 120}}); err == nil || !strings.Contains(err.Error(), "automatic reconnect") {
		t.Fatal(err)
	}
	// ... but a change firmware saves without rebooting is written directly.
	d = current(t, h2, e2, "config.display")
	if res, err := h2.EditMeshtastic(e2, session.MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true,
		Expected: map[string]any{"heading_bold": false}, Changes: map[string]any{"heading_bold": true}}); err != nil || res.Rebooted {
		t.Fatal(res, err)
	}
	// Over Bluetooth, sections whose set turns Bluetooth off are refused.
	ble := transport.Spec{Kind: transport.KindNativeBLE, Address: "AA:BB:CC:DD:EE:FF", Protocol: "meshtastic"}
	h3, e3 := meshtasticHub(t, mt.NewSimDevice(mt.SimOptions{}), ble, true)
	q := current(t, h3, e3, "module.mqtt")
	if _, err = h3.EditMeshtastic(e3, session.MeshtasticEdit{Local: q.Local, Section: "module.mqtt", Revision: q.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"enabled": false}, Changes: map[string]any{"enabled": true}}); err == nil || !strings.Contains(err.Error(), "Bluetooth") {
		t.Fatal(err)
	}
}

func TestHubMeshtasticBackupRestore(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	pass := "a lengthy meshtastic test passphrase"
	if _, err := h.BackupMeshtastic(e, MeshtasticBackupRequest{Passphrase: "short"}); err == nil {
		t.Fatal("short passphrase accepted")
	}
	plain, err := h.BackupMeshtastic(e, MeshtasticBackupRequest{Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	full, err := h.BackupMeshtastic(e, MeshtasticBackupRequest{Passphrase: pass, IncludeSecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	// Change a channel (name and key) and the display, each with reboot.
	ch := current(t, h, e, "channel.0")
	if _, err = h.EditMeshtastic(e, session.MeshtasticEdit{Local: ch.Local, Section: "channel.0", Revision: ch.Revision, Confirm: true, ConfirmReboot: true, AllowSecrets: true,
		Expected: map[string]any{"settings.name": "Demo"}, Changes: map[string]any{"settings.name": "Changed", "settings.psk": []byte{2}}}); err != nil {
		t.Fatal(err)
	}
	d := current(t, h, e, "config.display")
	if _, err = h.EditMeshtastic(e, session.MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"screen_on_secs": 60}, Changes: map[string]any{"screen_on_secs": 300}}); err != nil {
		t.Fatal(err)
	}
	preview, err := h.RestoreMeshtastic(e, MeshtasticRestoreRequest{Bundle: plain.Bundle, Passphrase: pass})
	if err != nil || preview.Revision == "" || len(preview.Unsupported) != 3 {
		t.Fatalf("%+v %v", preview, err)
	}
	sections := map[string]MeshtasticRestoreSection{}
	for _, s := range preview.Sections {
		sections[s.Section] = s
	}
	if c := sections["channel.0"]; len(c.Changes) != 1 || c.Changes[0].Path != "settings.name" || len(c.Skipped) != 1 || c.Skipped[0].Path != "settings.psk" {
		t.Fatalf("channel preview %+v", c)
	}
	if c := sections["config.display"]; len(c.Changes) != 1 || c.Changes[0].Path != "screen_on_secs" {
		t.Fatalf("display preview %+v", c)
	}
	if b, _ := json.Marshal(preview); strings.Contains(string(b), `"psk":"Ag=="`) || strings.Contains(string(b), "AQ==") {
		t.Fatal("secret in preview")
	}
	write := MeshtasticRestoreRequest{Bundle: plain.Bundle, Passphrase: pass, Section: "config.display", Revision: preview.Revision, Confirm: true}
	if _, err = h.RestoreMeshtastic(e, write); err == nil || !strings.Contains(err.Error(), "confirmReboot") {
		t.Fatal("restore without reboot confirmation", err)
	}
	write.ConfirmReboot = true
	applied, err := h.RestoreMeshtastic(e, write)
	if err != nil || applied.Applied != "config.display" || applied.Result == nil || applied.Result.Status != "verified" {
		t.Fatalf("%+v %v", applied, err)
	}
	if _, err = h.RestoreMeshtastic(e, write); err == nil || !strings.Contains(err.Error(), "preview") {
		t.Fatal("preview revision reused", err)
	}
	if value(current(t, h, e, "config.display"), "screen_on_secs") != uint32(60) {
		t.Fatal("display not restored")
	}
	// The secret-bearing backup restores the key only with allowSecrets.
	preview, err = h.RestoreMeshtastic(e, MeshtasticRestoreRequest{Bundle: full.Bundle, Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range preview.Sections {
		if s.Section == "channel.0" && (len(s.SecretChanges) != 1 || s.SecretChanges[0] != "settings.psk") {
			t.Fatalf("%+v", s)
		}
	}
	applied, err = h.RestoreMeshtastic(e, MeshtasticRestoreRequest{Bundle: full.Bundle, Passphrase: pass, Section: "channel.0", Revision: preview.Revision, Confirm: true, ConfirmReboot: true, AllowSecrets: true})
	if err != nil || applied.Applied != "channel.0" {
		t.Fatalf("%+v %v", applied, err)
	}
	withKey, _ := h.MeshtasticSection(e, "channel.0", true)
	if k, _ := value(withKey, "settings.psk").([]byte); len(k) != 1 || k[0] != 1 || value(withKey, "settings.name") != "Demo" {
		t.Fatal("channel not restored", withKey)
	}
	// Another radio (different node number) is refused.
	h2, e2 := meshtasticHub(t, mt.NewSimDevice(mt.SimOptions{NodeNum: 0x0badcafe}), serialSpec, true)
	if _, err = h2.RestoreMeshtastic(e2, MeshtasticRestoreRequest{Bundle: plain.Bundle, Passphrase: pass}); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatal(err)
	}
	if _, err = h.RestoreMeshtastic(e, MeshtasticRestoreRequest{Bundle: plain.Bundle, Passphrase: "a wrong but lengthy passphrase"}); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
	// Old local-settings bundles are refused here with a pointer to their route.
	old, err := h.BackupSettings(e, SettingsBackupRequest{Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.RestoreMeshtastic(e, MeshtasticRestoreRequest{Bundle: old.Bundle, Passphrase: pass}); err == nil || !strings.Contains(err.Error(), "settings/restore") {
		t.Fatal(err)
	}
}
