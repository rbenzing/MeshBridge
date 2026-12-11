package application

import (
	"encoding/json"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/radios"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettingsBackupRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(filepath.Join(dir, "messages"), filepath.Join(dir, "profiles"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	call := func(route, radio string, body any, out any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		v, e := b.Request(route, radio, string(raw))
		if e != nil {
			t.Fatal(route, e)
		}
		if out != nil {
			if e = json.Unmarshal([]byte(v), out); e != nil {
				t.Fatal(route, e)
			}
		}
	}
	rejected := func(route, radio string, body any, needle string) {
		t.Helper()
		raw, _ := json.Marshal(body)
		_, e := b.Request(route, radio, string(raw))
		if e == nil || !strings.Contains(e.Error(), needle) {
			t.Fatalf("expected %s rejection %s, got %v", route, needle, e)
		}
	}
	ready := func(id string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for {
			var s struct{ Ready bool }
			call("state", id, nil, &s)
			if s.Ready {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("not ready", id)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	call("radios/add", "default", map[string]string{"id": "mc"}, nil)
	call("connect", "default", map[string]any{"kind": "simulator", "protocol": "meshtastic", "address": "settings-backup-round-trip", "auto": true}, nil)
	ready("default")
	call("connect", "mc", map[string]string{"kind": "simulator", "protocol": "meshcore"}, nil)
	ready("mc")
	password := "a lengthy test passphrase"
	rejected("settings/backup", "default", radios.SettingsBackupRequest{Passphrase: "short"}, "passphrase")
	for _, radio := range []string{"default", "mc"} {
		var bundle radios.SettingsBundle
		call("settings/backup", radio, radios.SettingsBackupRequest{Passphrase: password}, &bundle)
		if bundle.Bundle == "" || strings.Contains(bundle.Bundle, password) {
			t.Fatal("unsafe bundle")
		}
		r := radios.SettingsRestoreRequest{Bundle: bundle.Bundle, Passphrase: password}
		other := "default"
		if radio == other {
			other = "mc"
		}
		rejected("settings/restore", other, r, "identity or firmware")
		wrong := r
		wrong.Passphrase = "wrong passphrase for test"
		rejected("settings/restore", radio, wrong, "authentication failed")
		bad := r
		bad.Bundle = bad.Bundle[:20] + "!" + bad.Bundle[21:]
		rejected("settings/restore", radio, bad, "encoding")
		var preview radios.SettingsPreview
		call("settings/restore", radio, r, &preview)
		if len(preview.Sections) != 0 || preview.Revision == "" {
			t.Fatal("initial preview", preview)
		}
		if radio == "default" {
			var live mt.DisplaySettings
			call("meshtastic/display", radio, nil, &live)
			n := uint32(180)
			if live.Display.ScreenOnSeconds == n {
				n = 120
			}
			call("meshtastic/display/set", radio, mt.DisplayEdit{Local: live.Local, Revision: live.Revision, Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &n}, nil)
			r.Confirm = true
			r.Section = "display"
			r.Revision = preview.Revision
			rejected("settings/restore", radio, r, "settings changed")
		} else {
			var live mc.DeviceSettings
			call("meshcore/device", radio, nil, &live)
			call("meshcore/device/set", radio, mc.DeviceChange{Identity: live.Self.Key, ExpectedName: live.Self.Name, Name: "Changed name", Confirm: true}, nil)
			r.Confirm = true
			r.Section = "name"
			r.Revision = preview.Revision
			rejected("settings/restore", radio, r, "settings changed")
		}
		section := r.Section
		r.Section = ""
		r.Revision = ""
		r.Confirm = false
		call("settings/restore", radio, r, &preview)
		if len(preview.Sections) != 1 || preview.Sections[0] != section {
			t.Fatal("diff", preview)
		}
		r.Section = section
		r.Revision = preview.Revision
		rejected("settings/restore", radio, r, "confirmation")
		r.Confirm = true
		r.ConfirmReboot = true
		var applied radios.SettingsPreview
		call("settings/restore", radio, r, &applied)
		if applied.Applied != section || applied.Revision != "" {
			t.Fatal(applied)
		}
		rejected("settings/restore", radio, r, "settings changed")
		r.Section = ""
		r.Revision = ""
		r.Confirm = false
		call("settings/restore", radio, r, &preview)
		if len(preview.Sections) != 0 {
			t.Fatal("not restored", preview)
		}
		if radio == "mc" {
			var live mc.DeviceSettings
			call("meshcore/device", radio, nil, &live)
			pos := mc.AdvertPosition{LatE6: 12345678, LonE6: -23456789}
			if live.Position == pos {
				pos.LatE6++
			}
			policy := live.Self.Policy
			policy.ManualContacts ^= 1
			call("meshcore/device/set", radio, mc.DeviceChange{Identity: live.Self.Key, ExpectedName: live.Self.Name, Confirm: true, Position: &pos, ExpectedPosition: &live.Position}, nil)
			call("meshcore/device/set", radio, mc.DeviceChange{Identity: live.Self.Key, ExpectedName: live.Self.Name, Confirm: true, Policy: &policy, ExpectedPolicy: &live.Self.Policy}, nil)
			call("settings/restore", radio, r, &preview)
			if len(preview.Sections) != 2 {
				t.Fatal("expected both position and policy", preview)
			}
			for _, section := range []string{"position", "policy"} {
				r.Section = section
				r.Revision = preview.Revision
				r.Confirm = true
				call("settings/restore", radio, r, &applied)
				r.Section = ""
				r.Revision = ""
				r.Confirm = false
				call("settings/restore", radio, r, &preview)
			}
			if len(preview.Sections) != 0 {
				t.Fatal("not restored", preview)
			}
		}
		if radio == "mc" {
			var live mc.DeviceSettings
			call("meshcore/device", radio, nil, &live)
			modem := live.RF
			modem.FrequencyKHz = 915000
			modem.BandwidthHz = 125000
			call("meshcore/device/set", radio, mc.DeviceChange{Identity: live.Self.Key, ExpectedName: live.Self.Name, Confirm: true, RF: &modem, ExpectedRF: &live.RF}, &live)
			power := live.RF
			power.Power = 17
			call("meshcore/device/set", radio, mc.DeviceChange{Identity: live.Self.Key, ExpectedName: live.Self.Name, Confirm: true, RF: &power, ExpectedRF: &live.RF}, nil)
			call("settings/restore", radio, r, &preview)
			if len(preview.Sections) != 2 || preview.Sections[0] != "rf-modem" || preview.Sections[1] != "rf-power" {
				t.Fatal("expected modem and power diffs", preview)
			}
			for _, section := range []string{"rf-modem", "rf-power"} {
				r.Section = section
				r.Revision = preview.Revision
				r.Confirm = true
				call("settings/restore", radio, r, nil)
				r.Section = ""
				r.Revision = ""
				r.Confirm = false
				call("settings/restore", radio, r, &preview)
			}
			if len(preview.Sections) != 0 {
				t.Fatal("RF backup not restored", preview)
			}
		}

		// A new session must invalidate a previous preview even if settings match.
		oldRevision := preview.Revision
		call("disconnect", radio, map[string]any{}, nil)
		protocol := "meshtastic"
		if radio == "mc" {
			protocol = "meshcore"
		}
		call("connect", radio, map[string]string{"kind": "simulator", "protocol": protocol}, nil)
		ready(radio)
		r.Section = section
		r.Revision = oldRevision
		r.Confirm = true
		rejected("settings/restore", radio, r, "settings changed")

	}
}

func TestMeshCoreChannelBackupRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(filepath.Join(dir, "messages"), filepath.Join(dir, "profiles"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	call := func(route string, body any, out any) string {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		v, e := b.Request(route, "default", string(raw))
		if e != nil {
			t.Fatal(route, e)
		}
		if out != nil {
			if e = json.Unmarshal([]byte(v), out); e != nil {
				t.Fatal(e)
			}
		}
		return v
	}
	reject := func(route string, body any, needle string) {
		t.Helper()
		raw, _ := json.Marshal(body)
		_, e := b.Request(route, "default", string(raw))
		if e == nil || !strings.Contains(e.Error(), needle) {
			t.Fatalf("expected %s, got %v", needle, e)
		}
	}
	call("connect", map[string]string{"kind": "simulator", "protocol": "meshcore"}, nil)
	deadline := time.Now().Add(4 * time.Second)
	for {
		var s struct{ Ready bool }
		call("state", nil, &s)
		if s.Ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not ready")
		}
		time.Sleep(15 * time.Millisecond)
	}
	var dev mc.DeviceSettings
	call("meshcore/device", nil, &dev)
	slot := byte(1)
	password := "unique backup test passphrase"
	secretA := strings.Repeat("ab", 16)
	secretB := strings.Repeat("cd", 16)
	secretC := strings.Repeat("ef", 16)
	var v mc.ChannelInfo
	// Channel GET requires an index query; native bridge supports the same route.
	call("meshcore/channel?index=1", nil, &v)
	change := func(name, secret string) {
		t.Helper()
		call("meshcore/channel/set", struct {
			Identity string `json:"identity"`
			mc.ChannelChange
		}{dev.Self.Key, mc.ChannelChange{Index: slot, Name: name, Secret: secret, Confirm: true, Revision: v.Revision, ExpectedName: v.Name}}, &v)
	}
	var empty radios.SettingsBundle
	call("settings/backup", radios.SettingsBackupRequest{Passphrase: password, Channel: &slot}, &empty)
	change("Private", secretA)
	var bundle radios.SettingsBundle
	call("settings/backup", radios.SettingsBackupRequest{Passphrase: password, Channel: &slot}, &bundle)
	r := radios.SettingsRestoreRequest{Bundle: bundle.Bundle, Passphrase: password}
	var preview radios.SettingsPreview
	assertRedacted := func(raw string) {
		t.Helper()
		for _, secret := range []string{secretA, secretB, secretC, `"secret"`} {
			if strings.Contains(raw, secret) {
				t.Fatal("channel key field leaked")
			}
		}
	}
	assertRedacted(call("settings/restore", r, &preview))
	if len(preview.Sections) != 0 {
		t.Fatal("initial diff", preview.Sections)
	}
	change("Private", secretB)
	assertRedacted(call("settings/restore", r, &preview))
	if len(preview.Sections) != 1 || preview.Sections[0] != "channel" || !preview.ChannelKeyChanged {
		t.Fatal("missing key-only diff", preview.Sections)
	}
	// A second same-name key change must invalidate a previously issued preview.
	change("Private", secretC)
	r.Section = "channel"
	r.Revision = preview.Revision
	r.Confirm = true
	reject("settings/restore", r, "settings changed")
	r.Section = ""
	r.Revision = ""
	r.Confirm = false
	assertRedacted(call("settings/restore", r, &preview))
	r.Section = "channel"
	r.Revision = preview.Revision
	r.Confirm = true
	assertRedacted(call("settings/restore", r, &preview))
	if preview.Applied != "channel" {
		t.Fatal("not restored")
	}
	reject("settings/restore", r, "settings changed")
	r.Section = ""
	r.Revision = ""
	r.Confirm = false
	assertRedacted(call("settings/restore", r, &preview))
	if len(preview.Sections) != 0 {
		t.Fatal("key did not round trip", preview.Sections)
	}
	// An explicitly backed-up empty secondary slot may be restored to empty.
	r.Bundle = empty.Bundle
	assertRedacted(call("settings/restore", r, &preview))
	r.Section = "channel"
	r.Revision = preview.Revision
	r.Confirm = true
	assertRedacted(call("settings/restore", r, &preview))
	call("meshcore/channel?index=1", nil, &v)
	if v.Name != "" || v.KeyConfigured {
		t.Fatal("slot not cleared", v)
	}
	change("Private", secretA)
	var inventory radios.SettingsBundle
	call("settings/backup", radios.SettingsBackupRequest{Passphrase: password, AllChannels: true}, &inventory)
	reject("settings/backup", radios.SettingsBackupRequest{Passphrase: password, AllChannels: true, Channel: &slot}, "not both")
	change("Private", secretB)
	var second mc.ChannelInfo
	call("meshcore/channel?index=2", nil, &second)
	call("meshcore/channel/set", struct {
		Identity string `json:"identity"`
		mc.ChannelChange
	}{dev.Self.Key, mc.ChannelChange{Index: 2, Name: "Extra", Secret: secretC, Confirm: true, Revision: second.Revision, ExpectedName: second.Name}}, nil)
	r = radios.SettingsRestoreRequest{Bundle: inventory.Bundle, Passphrase: password}
	assertRedacted(call("settings/restore", r, &preview))
	if len(preview.Sections) != 2 || preview.Sections[0] != "channel:1" || preview.Sections[1] != "channel:2" || len(preview.ChangedKeySlots) != 2 {
		t.Fatal("inventory diff", preview.Sections, preview.ChangedKeySlots)
	}
	r.Section = "channel:1"
	r.Revision = preview.Revision
	r.Confirm = true
	assertRedacted(call("settings/restore", r, &preview))
	r.Section = "channel:2"
	reject("settings/restore", r, "settings changed")
	r.Section = ""
	r.Revision = ""
	r.Confirm = false
	assertRedacted(call("settings/restore", r, &preview))
	if len(preview.Sections) != 1 || preview.Sections[0] != "channel:2" {
		t.Fatal("inventory restore changed wrong slot", preview.Sections)
	}
	r.Section = "channel:2"
	r.Revision = preview.Revision
	r.Confirm = true
	assertRedacted(call("settings/restore", r, &preview))
	r.Section = ""
	r.Revision = ""
	r.Confirm = false
	assertRedacted(call("settings/restore", r, &preview))
	if len(preview.Sections) != 0 {
		t.Fatal("inventory not restored", preview.Sections)
	}

	invalid := byte(64)
	reject("settings/backup", radios.SettingsBackupRequest{Passphrase: password, Channel: &invalid}, "supported MeshCore slot")
}
