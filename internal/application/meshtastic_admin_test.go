package application

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
)

func meshtasticBridge(t *testing.T, address string, auto bool) adminHarness {
	t.Helper()
	d := t.TempDir()
	a, err := Open(filepath.Join(d, "messages"), filepath.Join(d, "profiles"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	h := adminHarness{t: t, b: b}
	h.call("connect", map[string]any{"kind": "simulator", "protocol": "meshtastic", "address": address, "auto": auto}, nil)
	deadline := time.Now().Add(5 * time.Second)
	for {
		var s struct{ Ready bool }
		h.call("state", nil, &s)
		if s.Ready {
			return h
		}
		if time.Now().After(deadline) {
			t.Fatal("not ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func fieldValue(v session.MeshtasticSection, path string) any {
	for _, f := range v.Fields {
		if f.Path == path {
			return f.Value
		}
	}
	return nil
}

func TestBridgeMeshtasticSettings(t *testing.T) {
	h := meshtasticBridge(t, "bridge-meshtastic-settings", true)
	var sections []mt.SectionInfo
	h.call("meshtastic/sections", nil, &sections)
	if len(sections) != 35 || sections[0].ID != "config.device" || sections[0].Firmware == nil {
		t.Fatalf("%d %+v", len(sections), sections[0])
	}
	var lora session.MeshtasticSection
	h.call("meshtastic/section?section=config.lora", nil, &lora)
	if lora.Revision == "" || fieldValue(lora, "hop_limit") != float64(3) || lora.Firmware == nil || !lora.Firmware.RebootOnCommit {
		t.Fatalf("%+v", lora)
	}
	h.rejected("meshtastic/section?section=config.device_ui", nil, "unsupported")
	h.rejected("meshtastic/section?section=nope", nil, "unknown settings section")
	// Channels: redacted by default, key only with secrets=1.
	raw := h.call("meshtastic/channels", nil, nil)
	var channels []session.MeshtasticSection
	if json.Unmarshal([]byte(raw), &channels) != nil || len(channels) != 8 || strings.Contains(raw, `"value":"AQ=="`) {
		t.Fatal("channels", raw)
	}
	if raw = h.call("meshtastic/section?section=channel.0&secrets=1", nil, nil); !strings.Contains(raw, `"value":"AQ=="`) {
		t.Fatal("explicit secret read", raw)
	}
	// The plan tells the UI whether to ask for reboot confirmation: hop_limit
	// is not a LoRa reboot field, modem_preset is (AdminModule.cpp:778-787).
	set := session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true,
		Expected: map[string]any{"hop_limit": 3}, Changes: map[string]any{"hop_limit": 5}}
	var plan radios.MeshtasticPlan
	h.call("meshtastic/section/plan", set, &plan)
	if plan.Strategy != "direct" || plan.Reboot || plan.RequiresConfirmReboot || !plan.AutoReconnect {
		t.Fatalf("%+v", plan)
	}
	preset := set
	preset.Expected, preset.Changes = map[string]any{"modem_preset": "LONG_FAST"}, map[string]any{"modem_preset": "MEDIUM_FAST"}
	h.call("meshtastic/section/plan", preset, &plan)
	// MEDIUM_FAST also changes the preset-derived spread_factor (RadioInterface.cpp:508-534).
	if plan.Strategy != "transaction" || !plan.RequiresConfirmReboot || !slices.Contains(plan.RebootFields, "modem_preset") || !strings.Contains(plan.Reason, "modem_preset") {
		t.Fatalf("%+v", plan)
	}
	// Firmware source references stay server-side (TestUserFacingTextHasNoDeveloperReferences).
	if plan.Citation != "" {
		t.Fatalf("%+v", plan)
	}
	h.rejected("meshtastic/section/set", preset, "confirmReboot")
	h.rejected("meshtastic/section/plan", map[string]any{"local": lora.Local, "section": "config.lora", "changes": map[string]any{"override_frequency": 869.5}}, "unsupported")
	h.rejected("meshtastic/section/set", map[string]any{"local": lora.Local, "unknown": true}, "unknown field")
	// The client cannot supply a plan: the server always recomputes it.
	h.rejected("meshtastic/section/set", map[string]any{"local": lora.Local, "section": "config.lora", "strategy": "direct"}, "unknown field")
	bad := set
	bad.Changes = map[string]any{"override_duty_cycle": true}
	bad.Expected = map[string]any{"override_duty_cycle": false}
	h.rejected("meshtastic/section/set", bad, "unsupported")
	bad = set
	bad.Expected = map[string]any{"hop_limit": 4}
	h.rejected("meshtastic/section/set", bad, "changed since it was read")
	var res session.MeshtasticEditResult
	h.call("meshtastic/section/set", set, &res)
	if res.Status != "verified" || res.Rebooted || res.Plan.Strategy != "direct" || fieldValue(res.After, "hop_limit") != float64(5) {
		t.Fatalf("%+v", res)
	}
	h.rejected("meshtastic/section/set", set, "refresh") // revision of the old settings
	h.call("meshtastic/section?section=config.lora", nil, &lora)
	preset.Revision, preset.ConfirmReboot = lora.Revision, true
	h.call("meshtastic/section/set", preset, &res)
	if res.Status != "verified" || !res.Rebooted || res.Plan.Strategy != "transaction" || fieldValue(res.After, "modem_preset") != "MEDIUM_FAST" {
		t.Fatalf("%+v", res)
	}
	// Channel name, role and key with explicit secret opt-in.
	var ch session.MeshtasticSection
	h.call("meshtastic/section?section=channel.2", nil, &ch)
	chEdit := session.MeshtasticEdit{Local: ch.Local, Section: "channel.2", Revision: ch.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"settings.name": "", "role": "DISABLED"},
		Changes:  map[string]any{"settings.name": "Ops", "role": "SECONDARY", "settings.psk": "AAECAwQFBgcICQoLDA0ODw=="}}
	h.rejected("meshtastic/section/set", chEdit, "secret")
	chEdit.AllowSecrets = true
	raw = h.call("meshtastic/section/set", chEdit, &res)
	if res.Status != "verified" || strings.Contains(raw, "AAECAwQFBgcICQoLDA0ODw") {
		t.Fatal("channel", raw)
	}
	// Owner names.
	var owner session.MeshtasticSection
	h.call("meshtastic/section?section=owner", nil, &owner)
	h.call("meshtastic/section/set", session.MeshtasticEdit{Local: owner.Local, Section: "owner", Revision: owner.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"long_name": fieldValue(owner, "long_name"), "short_name": fieldValue(owner, "short_name")},
		Changes:  map[string]any{"long_name": "Bridge Owner", "short_name": "BO"}}, &res)
	if fieldValue(res.After, "long_name") != "Bridge Owner" {
		t.Fatalf("%+v", res)
	}
	// Backup, preview and per-section restore.
	pass := "a lengthy bridge test passphrase"
	var bundle radios.SettingsBundle
	h.rejected("meshtastic/backup", radios.MeshtasticBackupRequest{Passphrase: "short"}, "passphrase")
	h.call("meshtastic/backup", radios.MeshtasticBackupRequest{Passphrase: pass}, &bundle)
	h.call("meshtastic/section?section=config.lora", nil, &lora)
	h.call("meshtastic/section/set", session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"hop_limit": 5}, Changes: map[string]any{"hop_limit": 2}}, &res)
	var preview radios.MeshtasticRestorePreview
	h.call("meshtastic/restore", radios.MeshtasticRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass}, &preview)
	// Only LoRa differs; channels with keys list the key as skipped (not in a
	// backup made without secrets).
	for _, s := range preview.Sections {
		switch {
		case s.Section == "config.lora" && len(s.Changes) == 1 && s.Changes[0].Path == "hop_limit":
		case strings.HasPrefix(s.Section, "channel.") && len(s.Changes) == 0 && len(s.Skipped) == 1 && s.Skipped[0].Path == "settings.psk":
		default:
			t.Fatalf("unexpected preview section %+v", s)
		}
	}
	write := radios.MeshtasticRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass, Section: "config.lora", Revision: preview.Revision, Confirm: true}
	// hop_limit restores directly: no reboot confirmation needed.
	h.call("meshtastic/restore", write, &preview)
	if preview.Applied != "config.lora" || preview.Result == nil || fieldValue(preview.Result.After, "hop_limit") != float64(5) {
		t.Fatalf("%+v", preview)
	}
	h.rejected("meshtastic/restore", write, "preview")
	// Legacy display route through the same reboot-verified path.
	var live mt.DisplaySettings
	h.call("meshtastic/display", nil, &live)
	n := uint32(240)
	h.rejected("meshtastic/display/set", mt.DisplayEdit{Local: live.Local, Revision: live.Revision, Confirm: true, ScreenOnSeconds: &n}, "confirmReboot")
	h.call("meshtastic/display/set", mt.DisplayEdit{Local: live.Local, Revision: live.Revision, Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &n}, &live)
	if live.Display.ScreenOnSeconds != 240 {
		t.Fatalf("%+v", live)
	}
}

// Without automatic reconnect a rebooting write could never be verified.
func TestBridgeMeshtasticWriteNeedsReconnect(t *testing.T) {
	h := meshtasticBridge(t, "bridge-meshtastic-no-auto", false)
	var lora session.MeshtasticSection
	h.call("meshtastic/section?section=config.lora", nil, &lora)
	h.rejected("meshtastic/section/set", session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"modem_preset": "LONG_FAST"}, Changes: map[string]any{"modem_preset": "SHORT_FAST"}}, "automatic reconnect")
	var after session.MeshtasticSection
	h.call("meshtastic/section?section=config.lora", nil, &after)
	if fieldValue(after, "modem_preset") != "LONG_FAST" {
		t.Fatal("refused write reached the radio")
	}
	// A change firmware saves without rebooting needs no reconnect.
	var res session.MeshtasticEditResult
	h.call("meshtastic/section/set", session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: after.Revision, Confirm: true,
		Expected: map[string]any{"hop_limit": 3}, Changes: map[string]any{"hop_limit": 5}}, &res)
	if res.Rebooted || fieldValue(res.After, "hop_limit") != float64(5) {
		t.Fatalf("%+v", res)
	}
}
