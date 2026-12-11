package application

import (
	"encoding/json"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/radios"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtendedLocalBackup(t *testing.T) {
	d := t.TempDir()
	a, e := Open(filepath.Join(d, "messages"), filepath.Join(d, "profiles"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := NewBridge(a)
	if e != nil {
		t.Fatal(e)
	}
	call := func(route string, body, out any) {
		t.Helper()
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		s, e := b.Request(route, "default", string(data))
		if e != nil {
			t.Fatal(route, e)
		}
		if out != nil {
			if e = json.Unmarshal([]byte(s), out); e != nil {
				t.Fatal(e)
			}
		}
	}
	call("connect", map[string]any{"kind": "simulator", "protocol": "meshtastic", "address": "extended-local-backup", "auto": true}, nil)
	deadline := time.Now().Add(time.Second)
	for {
		var s struct{ Ready bool }
		call("state", nil, &s)
		if s.Ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not ready")
		}
		time.Sleep(time.Millisecond)
	}
	pass := "a lengthy passphrase for extended test"
	var bundle radios.SettingsBundle
	call("settings/backup", radios.SettingsBackupRequest{Passphrase: pass, Extended: true}, &bundle)
	for _, tc := range []struct {
		section, name string
		value         uint32
	}{{"device", "nodeInfoInterval", 7200}, {"position", "gpsInterval", 300}, {"power", "minimumWake", 20}} {
		var cfg mt.LocalConfig
		call("meshtastic/config?section="+tc.section, nil, &cfg)
		call("meshtastic/config/set", mt.LocalConfigEdit{Local: cfg.Local, Section: tc.section, Revision: cfg.Revision, Confirm: true, ConfirmReboot: true, Changes: map[string]uint32{tc.name: tc.value}}, nil)
	}
	var preview radios.SettingsPreview
	r := radios.SettingsRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass}
	call("settings/restore", r, &preview)
	if len(preview.Sections) != 3 {
		t.Fatal(preview.Sections)
	}
	for _, section := range []string{"mt-device", "mt-position", "mt-power"} {
		if len(preview.Sections) == 0 || preview.Sections[0] != section {
			t.Fatal(preview.Sections)
		}
		write := r
		write.Section = section
		write.Revision = preview.Revision
		write.Confirm = true
		write.ConfirmReboot = true
		var result radios.SettingsPreview
		call("settings/restore", write, &result)
		if result.Applied != section {
			t.Fatal(result.Applied)
		}
		payload, _ := json.Marshal(write)
		if _, err := b.Request("settings/restore", "default", string(payload)); err == nil || !strings.Contains(err.Error(), "preview") {
			t.Fatal("stale preview accepted", err)
		}
		call("settings/restore", r, &preview)
	}
	if len(preview.Sections) != 0 {
		t.Fatal(preview.Sections)
	}
}
