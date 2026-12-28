package maps

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// basemapPart is a package with the layers of a Protomaps basemap.
func basemapPart(id string, maxZoom int, bounds [4]float64) stylePart {
	return part(id, "vector", 0, maxZoom, bounds,
		"boundaries", "buildings", "earth", "landcover", "landuse", "places", "pois", "roads", "water")
}

func TestBasemapIsDrawnAsAStreetMap(t *testing.T) {
	s := styleOf(t, basemapPart("country", 9, country), basemapPart("state", 14, state))
	at := func(id string) int {
		s.layer(t, id)
		return slices.IndexFunc(s.Layers, func(l styleLayer) bool { return l.ID == id })
	}
	for _, prefix := range []string{"", "package-2/"} {
		for _, order := range [][2]string{
			{"earth-fill", "landuse-fill"}, {"landuse-fill", "water-fill"}, {"water-fill", "roads-edge"}, {"roads-edge", "roads-line"},
		} {
			if at(prefix+order[0]) >= at(prefix+order[1]) {
				t.Errorf("%s%s is not below %s", prefix, order[0], order[1])
			}
		}
	}
	for _, l := range s.Layers {
		if strings.Contains(l.ID, "places") || strings.Contains(l.ID, "pois") {
			t.Errorf("%s: dots without names", l.ID)
		}
	}
	// The detailed map starts at zoom 10; buildings keep their own later start.
	if z := s.layer(t, "package-2/roads-line").MinZoom; z == nil || *z != 10 {
		t.Errorf("detailed roads start at %v", z)
	}
	if z := s.layer(t, "package-2/buildings-fill").MinZoom; z == nil || *z != 13 {
		t.Errorf("detailed buildings start at %v", z)
	}
}

func TestOnlyABasemapIsDrawnAsOne(t *testing.T) {
	for _, c := range []struct {
		layers string
		want   bool
	}{
		{"earth roads water", true},
		{"water places roads earth", true},
		{"roads water", false}, // the names alone say little
		{"transportation water landuse", false},
		{"", false},
	} {
		var layers []VectorLayer
		for _, id := range strings.Fields(c.layers) {
			layers = append(layers, VectorLayer{ID: id})
		}
		if got := isBasemap(layers); got != c.want {
			t.Errorf("isBasemap(%q) = %v", c.layers, got)
		}
	}
}

// TestStyleFixture keeps the style that the frontend tests check against the
// MapLibre specification (src/observe/basemap-style.test.ts).
func TestStyleFixture(t *testing.T) {
	b, err := buildStyle([]stylePart{
		basemapPart("country", 9, country), basemapPart("state", 14, state),
		part("survey", "vector", 0, 12, state, "tracks"), part("photo", "raster", 0, 15, state),
	})
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Indent(&want, b, "", " "); err != nil {
		t.Fatal(err)
	}
	want.WriteByte('\n')
	path := filepath.Join("..", "..", "desktop", "frontend", "src", "observe", "basemap-style.json")
	if os.Getenv("MESHBRIDGE_UPDATE_FIXTURES") == "1" {
		if err := os.WriteFile(path, want.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("%s is out of date (%v); regenerate with MESHBRIDGE_UPDATE_FIXTURES=1 and run the frontend tests", path, err)
	}
}
