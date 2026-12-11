package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func prefsDesktop(t *testing.T) (*Desktop, *fakeWindow, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "MeshBridge", preferencesFileName)
	w := &fakeWindow{}
	return &Desktop{ctx: context.Background(), prefs: &preferenceStore{path: path}, win: w}, w, path
}

func TestPreferencesPathFollowsProfileDatabase(t *testing.T) {
	dir := t.TempDir()
	got, err := preferencesPath(filepath.Join(dir, "profiles.json"))
	if err != nil || got != filepath.Join(dir, preferencesFileName) {
		t.Fatalf("isolated path: %q %v", got, err)
	}
	t.Setenv("APPDATA", dir) // os.UserConfigDir on Windows
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	got, err = preferencesPath("")
	if err != nil || filepath.Base(got) != preferencesFileName || filepath.Base(filepath.Dir(got)) != "MeshBridge" {
		t.Fatalf("default path: %q %v", got, err)
	}
}

func TestPreferencesRoundTrip(t *testing.T) {
	d, _, path := prefsDesktop(t)
	if got, err := d.GetPreferences(); err != nil || got != "{}" {
		t.Fatalf("missing file: %q %v", got, err)
	}
	in := `{"version":1,"theme":"dark","experienceLevel":"advanced","sidebarCollapsed":true,` +
		`"onboarding":{"state":"dismissed","reason":"existing-data","at":"2026-12-11T10:00:00Z"},` +
		`"lastRadio":"base_2","lastByRadio":{"base_2":{"page":"configuration","tab":"radio"}},"startPage":"overview"}`
	if err := d.SetPreferences(in); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetPreferences()
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	_ = json.Unmarshal([]byte(in), &a)
	_ = json.Unmarshal([]byte(got), &b)
	if !jsonEqual(a, b) {
		t.Fatalf("round trip:\n%s\n%s", in, got)
	}
	// Whole replacement: omitted fields return to their defaults.
	if err := d.SetPreferences(`{"version":1}`); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.GetPreferences(); got != `{"version":1}` {
		t.Fatalf("replacement: %s", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestSetPreferencesRejectsInvalidInput(t *testing.T) {
	d, _, path := prefsDesktop(t)
	many := map[string]pageLocation{}
	for i := 0; i <= maxLastByRadio; i++ {
		many[strings.Repeat("r", 1+i%40)+string(rune('a'+i%26))+string(rune('a'+i/26))] = pageLocation{Page: "overview"}
	}
	tooMany, _ := json.Marshal(rendererPreferences{Version: 1, LastByRadio: many})
	cases := map[string]string{
		"not json":           `theme=dark`,
		"array":              `[]`,
		"trailing data":      `{"version":1} {}`,
		"missing version":    `{"theme":"dark"}`,
		"wrong version":      `{"version":2}`,
		"unknown key":        `{"version":1,"password":"x"}`,
		"window geometry":    `{"version":1,"window":{"x":0,"y":0,"width":900,"height":700,"maximised":false}}`,
		"theme":              `{"version":1,"theme":"blue"}`,
		"level":              `{"version":1,"experienceLevel":"expert"}`,
		"start page":         `{"version":1,"startPage":"messages"}`,
		"onboarding state":   `{"version":1,"onboarding":{"state":"started","reason":"","at":"2026-12-11T10:00:00Z"}}`,
		"onboarding reason":  `{"version":1,"onboarding":{"state":"dismissed","reason":"` + strings.Repeat("a", 33) + `","at":"2026-12-11T10:00:00Z"}}`,
		"onboarding text":    `{"version":1,"onboarding":{"state":"dismissed","reason":"Has Spaces","at":"2026-12-11T10:00:00Z"}}`,
		"onboarding time":    `{"version":1,"onboarding":{"state":"completed","reason":"","at":"yesterday"}}`,
		"last radio length":  `{"version":1,"lastRadio":"` + strings.Repeat("r", 41) + `"}`,
		"last radio chars":   `{"version":1,"lastRadio":"base station"}`,
		"location radio":     `{"version":1,"lastByRadio":{"bad id":{"page":"overview","tab":""}}}`,
		"location page":      `{"version":1,"lastByRadio":{"base":{"page":"Overview","tab":""}}}`,
		"location empty":     `{"version":1,"lastByRadio":{"base":{"page":"","tab":""}}}`,
		"location tab":       `{"version":1,"lastByRadio":{"base":{"page":"nodes","tab":"` + strings.Repeat("t", 33) + `"}}}`,
		"too many locations": string(tooMany),
		"oversized":          `{"version":1,"lastRadio":"base"` + strings.Repeat(" ", maxPreferencesSize) + `}`,
		"invalid utf-8":      "{\"version\":1,\"lastRadio\":\"\xff\"}",
	}
	for name, in := range cases {
		if err := d.SetPreferences(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a refused write created the file: %v", err)
	}
}

func TestPreferencesKeepGoOwnedWindowGeometry(t *testing.T) {
	d, w, path := prefsDesktop(t)
	w.x, w.y, w.w, w.h = 40, 50, 1300, 820
	if d.beforeClose(context.Background()) {
		t.Fatal("close prevented without a guard")
	}
	if err := d.SetPreferences(`{"version":1,"theme":"light"}`); err != nil {
		t.Fatal(err)
	}
	stored, err := d.prefs.read()
	if err != nil || stored.Window == nil || *stored.Window != (windowGeometry{X: 40, Y: 50, Width: 1300, Height: 820}) || stored.Theme != "light" {
		t.Fatalf("stored %+v %+v %v", stored.rendererPreferences, stored.Window, err)
	}
	if got, _ := d.GetPreferences(); strings.Contains(got, "window") || got != `{"version":1,"theme":"light"}` {
		t.Fatalf("GetPreferences exposes window geometry: %s", got)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"window"`) {
		t.Fatalf("file lacks geometry: %s", raw)
	}
}

func TestInvalidPreferencesFileIsReportedAndReplaced(t *testing.T) {
	d, _, path := prefsDesktop(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"version":1,"theme":"neon"}`, `{"version":1,"window":{"x":0,"y":0,"width":-5,"height":0,"maximised":false}}`, `not json`, strings.Repeat(" ", maxPreferencesSize+1)} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := d.GetPreferences(); err == nil || !strings.Contains(err.Error(), "defaults are used") {
			t.Fatalf("invalid file %q not reported: %v", bad[:min(len(bad), 30)], err)
		}
	}
	if err := d.SetPreferences(`{"version":1,"theme":"dark"}`); err != nil {
		t.Fatal(err)
	}
	if got, err := d.GetPreferences(); err != nil || got != `{"version":1,"theme":"dark"}` {
		t.Fatalf("after replacement: %q %v", got, err)
	}
}

func TestSetPreferencesAppliesChangedThemeToTheWindow(t *testing.T) {
	d, w, _ := prefsDesktop(t)
	// system → system and dark → dark are not changes; every other step applies the new theme once.
	for _, prefs := range []string{`{"version":1}`, `{"version":1,"theme":"dark"}`, `{"version":1,"theme":"dark","lastRadio":"x"}`,
		`{"version":1,"theme":"light"}`, `{"version":1,"theme":"system"}`} {
		if err := d.SetPreferences(prefs); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(w.themes, ",") != "dark,light,system" {
		t.Fatalf("theme history %v", w.themes)
	}
}

func TestPreferencesUnavailable(t *testing.T) {
	d := &Desktop{}
	if _, err := d.GetPreferences(); err == nil {
		t.Fatal("GetPreferences without a store")
	}
	if err := d.SetPreferences(`{"version":1}`); err == nil {
		t.Fatal("SetPreferences without a store")
	}
}
