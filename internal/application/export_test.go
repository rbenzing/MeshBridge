package application

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportFormat(t *testing.T) {
	for _, tc := range []struct{ kind, name, pattern string }{{"console", "meshbridge-console.txt", "*.txt"}, {"history", "meshbridge-history.json", "*.json"}, {"settings", "meshbridge-settings-report.json", "*.json"}} {
		n, p, e := ExportFormat(tc.kind, "sample")
		if e != nil || n != tc.name || p != tc.pattern {
			t.Fatal(n, p, e)
		}
	}
	if _, _, e := ExportFormat("unknown", ""); e == nil {
		t.Fatal("unknown kind")
	}
	if _, _, e := ExportFormat("console", strings.Repeat("x", MaxExportSize+1)); e == nil {
		t.Fatal("oversize")
	}
}
func TestWriteNewExport(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "sample.txt")
	text := "hello π 🌎\n"
	if e := WriteNewExport(p, text); e != nil {
		t.Fatal(e)
	}
	if e := WriteNewExport(p, "replacement"); e == nil {
		t.Fatal("overwrote file")
	}
	if b, e := os.ReadFile(p); e != nil || string(b) != text {
		t.Fatal(string(b), e)
	}
	if e := WriteNewExport(d, "x"); e == nil {
		t.Fatal("directory accepted")
	}
	if e := WriteNewExport("", "x"); e == nil {
		t.Fatal("empty path accepted")
	}
	q := filepath.Join(d, "oversize")
	if e := WriteNewExport(q, strings.Repeat("x", MaxExportSize+1)); e == nil {
		t.Fatal("oversize accepted")
	}
	if _, e := os.Stat(q); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
