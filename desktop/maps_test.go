package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rbenzing/meshbridge/internal/application"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// BSD-3 synthetic fixture of the PMTiles reference implementation (see its PROVENANCE).
var pmtilesFixture = filepath.Join("..", "internal", "maps", "testdata", "test_fixture_1.pmtiles")

// The package name comes from the fixture's metadata (written by tippecanoe).
const fixtureName = "test_fixture_1.pmtiles"

func openDesktopApp(t *testing.T, open func(context.Context, wruntime.OpenDialogOptions) (string, error)) *Desktop {
	t.Helper()
	a, err := application.Open("", filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	d := fakeDesktop(nativeDialogs{open: open})
	d.app = a
	return d
}

func packages(t *testing.T, d *Desktop) []struct{ ID, Name string } {
	t.Helper()
	b, err := application.NewBridge(d.app)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := b.Request("maps/packages", "default", "")
	if err != nil {
		t.Fatal(err)
	}
	var v []struct{ ID, Name string }
	if err = json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestImportMapPackage(t *testing.T) {
	var asked wruntime.OpenDialogOptions
	choice := pmtilesFixture
	d := openDesktopApp(t, func(_ context.Context, o wruntime.OpenDialogOptions) (string, error) { asked = o; return choice, nil })
	name, err := d.ImportMapPackage()
	if err != nil || name != fixtureName {
		t.Fatalf("import: %q %v", name, err)
	}
	if len(asked.Filters) != 1 || asked.Filters[0].Pattern != "*.pmtiles" {
		t.Fatalf("dialog options: %+v", asked)
	}
	if p := packages(t, d); len(p) != 1 || p[0].Name != fixtureName {
		t.Fatalf("packages after import: %+v", p)
	}
	// A file that is not a PMTiles archive is refused with the store's reason and nothing is stored.
	choice = writeFile(t, "broken.pmtiles", "<script>alert(1)</script>"+strings.Repeat("x", 200))
	if name, err = d.ImportMapPackage(); err == nil || name != "" || !strings.Contains(err.Error(), "invalid PMTiles archive") {
		t.Fatalf("broken import: %q %v", name, err)
	}
	if p := packages(t, d); len(p) != 1 {
		t.Fatalf("a rejected import changed the package list: %+v", p)
	}
	choice = ""
	if name, err = d.ImportMapPackage(); name != "" || err != nil {
		t.Fatalf("cancel: %q %v", name, err)
	}
}

func TestImportMapPackageNotReady(t *testing.T) {
	opened := false
	d := fakeDesktop(nativeDialogs{open: func(context.Context, wruntime.OpenDialogOptions) (string, error) {
		opened = true
		return pmtilesFixture, nil
	}})
	if _, err := d.ImportMapPackage(); err == nil || opened {
		t.Fatalf("import without an application: opened=%v err=%v", opened, err)
	}
}

func TestMapsMiddleware(t *testing.T) {
	d := openDesktopApp(t, func(context.Context, wruntime.OpenDialogOptions) (string, error) { return pmtilesFixture, nil })
	if _, err := d.ImportMapPackage(); err != nil {
		t.Fatal(err)
	}
	id := packages(t, d)[0].ID
	assets := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("asset")) })
	h := d.maps(assets)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://wails.localhost"+path, nil))
		return w
	}
	if w := get("/index.html"); w.Body.String() != "asset" {
		t.Fatalf("assets not served: %d %q", w.Code, w.Body.String())
	}
	// The full path reaches the map handler (no StripPrefix); the style points at the local tile route only.
	w := get("/maps/style/" + id)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/maps/tile/"+id+"/{z}/{x}/{y}") {
		t.Fatalf("style: %d %s", w.Code, w.Body.String())
	}
	// Several maps are asked for as one, with the comma escaped by the page.
	if w = get("/maps/style/" + id + "%2C" + id); w.Code != http.StatusOK {
		t.Fatalf("style of several maps: %d %s", w.Code, w.Body.String())
	}
	if w = get("/maps/tile/" + id + "/0/0/0"); w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Fatalf("tile: %d %d bytes", w.Code, w.Body.Len())
	}
	if w = get("/maps/tile/" + id + "/0/9/9"); w.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range tile: %d", w.Code)
	}
	if w = get("/maps/tile/unknown/0/0/0"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown package: %d", w.Code)
	}
	d.app = nil
	if w = get("/maps/style/" + id); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("map route before startup: %d", w.Code)
	}
}
