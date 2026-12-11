package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func writeFile(t *testing.T, name, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadBackupBundle(t *testing.T) {
	ok := writeFile(t, "ok.json", `{"bundle":"abc"}`)
	if got, err := readBackupBundle(ok); err != nil || got != "abc" {
		t.Fatalf("valid backup: %q %v", got, err)
	}
	cases := map[string]string{
		"extra member":   `{"bundle":"abc","x":1}`,
		"wrong member":   `{"other":"abc"}`,
		"non-string":     `{"bundle":5}`,
		"empty bundle":   `{"bundle":""}`,
		"array":          `["abc"]`,
		"not json":       `bundle`,
		"oversized file": `{"bundle":"` + strings.Repeat("a", maxBackupFile) + `"}`,
	}
	for name, body := range cases {
		if _, err := readBackupBundle(writeFile(t, "bad.json", body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := readBackupBundle(t.TempDir()); err == nil {
		t.Error("directory accepted")
	}
	if _, err := readBackupBundle(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("missing file accepted")
	}
}

func fakeDesktop(d nativeDialogs) *Desktop {
	return &Desktop{ctx: context.Background(), dialogs: d, title: "MeshBridge test"}
}

func TestExportUsesDialogAndRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	var asked wruntime.SaveDialogOptions
	path := filepath.Join(dir, "chosen.txt")
	d := fakeDesktop(nativeDialogs{save: func(_ context.Context, o wruntime.SaveDialogOptions) (string, error) { asked = o; return path, nil }})
	if ok, err := d.Export("console", "hello"); !ok || err != nil {
		t.Fatalf("export: %v %v", ok, err)
	}
	if asked.DefaultFilename != "meshbridge-console.txt" || len(asked.Filters) != 1 || asked.Filters[0].Pattern != "*.txt" {
		t.Fatalf("dialog options: %+v", asked)
	}
	if b, _ := os.ReadFile(path); string(b) != "hello" {
		t.Fatalf("contents %q", b)
	}
	if ok, err := d.Export("console", "again"); ok || err == nil {
		t.Fatal("overwrote an existing file")
	}
	if b, _ := os.ReadFile(path); string(b) != "hello" {
		t.Fatalf("existing file modified: %q", b)
	}
	if _, err := d.Export("unknown", "x"); err == nil {
		t.Fatal("unsupported export kind accepted")
	}
}

func TestExportCancelAndDialogError(t *testing.T) {
	d := fakeDesktop(nativeDialogs{save: func(context.Context, wruntime.SaveDialogOptions) (string, error) { return "", nil }})
	if ok, err := d.Export("history", "[]"); ok || err != nil {
		t.Fatalf("cancel: %v %v", ok, err)
	}
	d.dialogs.save = func(context.Context, wruntime.SaveDialogOptions) (string, error) { return "", errors.New("boom") }
	if _, err := d.Export("history", "[]"); err == nil {
		t.Fatal("dialog error hidden")
	}
	if _, err := (&Desktop{}).Export("history", "[]"); err == nil {
		t.Fatal("export without window accepted")
	}
}

func TestOpenBackup(t *testing.T) {
	path := writeFile(t, "b.json", `{"bundle":"sealed"}`)
	var asked wruntime.OpenDialogOptions
	d := fakeDesktop(nativeDialogs{open: func(_ context.Context, o wruntime.OpenDialogOptions) (string, error) { asked = o; return path, nil }})
	if got, err := d.OpenBackup(); err != nil || got != "sealed" {
		t.Fatalf("open: %q %v", got, err)
	}
	if len(asked.Filters) != 1 || asked.Filters[0].Pattern != "*.json" {
		t.Fatalf("dialog options: %+v", asked)
	}
	d.dialogs.open = func(context.Context, wruntime.OpenDialogOptions) (string, error) { return "", nil }
	if got, err := d.OpenBackup(); got != "" || err != nil {
		t.Fatalf("cancel: %q %v", got, err)
	}
}

func TestConfirm(t *testing.T) {
	var asked wruntime.MessageDialogOptions
	answer := "Yes"
	d := fakeDesktop(nativeDialogs{message: func(_ context.Context, o wruntime.MessageDialogOptions) (string, error) {
		asked = o
		return answer, nil
	}})
	if ok, err := d.Confirm("Delete?"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	if asked.Type != wruntime.QuestionDialog || asked.DefaultButton != "No" || asked.Message != "Delete?" {
		t.Fatalf("dialog options: %+v", asked)
	}
	answer = "No"
	if ok, err := d.Confirm("Delete?"); ok || err != nil {
		t.Fatalf("no: %v %v", ok, err)
	}
	for _, bad := range []string{"", strings.Repeat("x", maxConfirmMessage+1), "\xff"} {
		if _, err := d.Confirm(bad); err == nil {
			t.Errorf("accepted invalid message %q", bad)
		}
	}
}

func TestUnreadTitle(t *testing.T) {
	if unreadTitle("MeshBridge 1", 0) != "MeshBridge 1" || unreadTitle("MeshBridge 1", 3) != "MeshBridge 1 · 3 unread" {
		t.Fatal("unexpected title")
	}
	if err := fakeDesktop(nativeDialogs{}).SetUnreadTitle(-1); err == nil {
		t.Fatal("negative total accepted")
	}
}

func TestExportFormatObservations(t *testing.T) {
	for kind, want := range map[string]string{"observe-geojson": "meshbridge-observations.geojson", "observe-kml": "meshbridge-observations.kml", "observe-csv": "meshbridge-observations.csv"} {
		if name, pattern, err := exportFormat(kind, "x"); err != nil || name != want || pattern != "*"+want[strings.LastIndex(want, "."):] {
			t.Errorf("%s: %q %q %v", kind, name, pattern, err)
		}
	}
	for _, bad := range []string{"", "\xff"} {
		if _, _, err := exportFormat("observe-csv", bad); err == nil {
			t.Errorf("accepted observation export %q", bad)
		}
	}
	if _, _, err := exportFormat("observe-exe", "x"); err == nil {
		t.Error("unknown observation export kind accepted")
	}
}

func TestExportFormatMeshCoreAdvert(t *testing.T) {
	if name, pattern, err := exportFormat("meshcore-advert", "11aabb\n"); err != nil || name != "meshcore-advert.txt" || pattern != "*.txt" {
		t.Fatalf("advert card: %q %q %v", name, pattern, err)
	}
	for _, bad := range []string{"", "not hex", "<b>11</b>", strings.Repeat("a", 4097)} {
		if _, _, err := exportFormat("meshcore-advert", bad); err == nil {
			t.Errorf("accepted advert card %q", bad)
		}
	}
	if name, _, err := exportFormat("console", "x"); err != nil || name != "meshbridge-console.txt" {
		t.Fatalf("core kinds must still resolve: %q %v", name, err)
	}
}
