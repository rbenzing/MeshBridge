package maps

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

type styleLayer struct {
	ID, Type, Source string
	MinZoom, MaxZoom *int
	Paint            map[string]any
}

type builtStyle struct {
	Name    string
	Sources map[string]struct {
		Type  string
		Tiles []string
		Data  struct {
			Features []struct {
				Properties struct{ Zoom int }
				Geometry   struct{ Coordinates [][][2]float64 }
			}
		}
	}
	Layers []styleLayer
}

func styleOf(t *testing.T, parts ...stylePart) builtStyle {
	t.Helper()
	b, err := buildStyle(parts)
	if err != nil {
		t.Fatal(err)
	}
	var s builtStyle
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s builtStyle) layer(t *testing.T, id string) styleLayer {
	t.Helper()
	i := slices.IndexFunc(s.Layers, func(l styleLayer) bool { return l.ID == id })
	if i < 0 {
		t.Fatalf("no layer %q", id)
	}
	return s.Layers[i]
}

func part(id, kind string, minZoom, maxZoom int, bounds [4]float64, layers ...string) stylePart {
	p := stylePart{pkg: Package{ID: id, Name: id, Kind: kind, MinZoom: minZoom, MaxZoom: maxZoom, Bounds: bounds}, tileURL: "//h/" + id}
	for _, l := range layers {
		p.meta.VectorLayers = append(p.meta.VectorLayers, VectorLayer{ID: l})
	}
	return p
}

var (
	country = [4]float64{-125, 24.4, -66.9, 49.4}
	state   = [4]float64{-87.7, 24.4, -79.9, 31.1}
)

func TestStyleDrawsDetailWhereTheCoarseMapEnds(t *testing.T) {
	// The order of the packages does not matter; neither does that of their layers for the colors.
	s := styleOf(t, part("state", "vector", 0, 12, state, "roads", "water"), part("country", "vector", 0, 9, country, "water", "roads"))
	if s.Sources["package"].Tiles[0] != "//h/country" || s.Sources["package-2"].Tiles[0] != "//h/state" || s.Name != "All maps" {
		t.Fatalf("sources = %+v", s.Sources)
	}
	var ids []string
	for _, l := range s.Layers {
		ids = append(ids, l.ID)
	}
	want := "background,water-fill,water-line,water-circle,roads-fill,roads-line,roads-circle," +
		"package-2/area-10,package-2/area-11,package-2/area-12," +
		"package-2/roads-fill,package-2/roads-line,package-2/roads-circle,package-2/water-fill,package-2/water-line,package-2/water-circle"
	if got := strings.Join(ids, ","); got != want {
		t.Fatalf("layers = %s", got)
	}
	if l := s.layer(t, "water-fill"); l.MinZoom != nil || l.MaxZoom != nil {
		t.Fatalf("the coarse map is limited to some zooms: %+v", l)
	}
	if l := s.layer(t, "package-2/water-fill"); l.MinZoom == nil || *l.MinZoom != 10 || l.Source != "package-2" ||
		l.Paint["fill-color"] != s.layer(t, "water-fill").Paint["fill-color"] {
		t.Fatalf("detailed water = %+v", l)
	}
	// One area per zoom hides the coarse map; the last one stays when the tiles are only enlarged.
	if l := s.layer(t, "package-2/area-10"); *l.MinZoom != 10 || l.MaxZoom == nil || *l.MaxZoom != 11 || l.Paint["fill-color"] != backgroundColor {
		t.Fatalf("first area = %+v", l)
	}
	if l := s.layer(t, "package-2/area-12"); *l.MinZoom != 12 || l.MaxZoom != nil {
		t.Fatalf("last area = %+v", l)
	}
	areas := s.Sources["package-2-area"].Data.Features
	if len(areas) != 3 || areas[0].Properties.Zoom != 10 {
		t.Fatalf("areas = %+v", areas)
	}
	for _, a := range areas {
		ring := a.Geometry.Coordinates[0]
		if ring[0][0] > state[0] || ring[0][1] > state[1] || ring[2][0] < state[2] || ring[2][1] < state[3] {
			t.Errorf("zoom %d: %v does not cover %v", a.Properties.Zoom, ring, state)
		}
	}
}

func TestStyleStartZooms(t *testing.T) {
	world := [4]float64{-180, -85, 180, 85}
	other := [4]float64{-90, 30, -80, 35} // overlaps the state without containing it
	for _, c := range []struct {
		name  string
		parts []stylePart
		layer string
		want  int // 0: no minzoom
	}{
		{"three levels", []stylePart{part("a", "vector", 0, 4, world, "x"), part("b", "vector", 0, 9, country, "x"), part("c", "vector", 0, 14, state, "x")}, "package-3/x-fill", 10},
		{"neighbors", []stylePart{part("a", "vector", 0, 9, other, "x"), part("b", "vector", 0, 14, state, "x")}, "package-2/x-fill", 0},
		{"the same map twice", []stylePart{part("a", "vector", 0, 9, state, "x"), part("b", "vector", 0, 9, state, "x")}, "package-2/x-fill", 0},
		{"a coarse map without bounds", []stylePart{part("a", "vector", 0, 4, [4]float64{}, "x"), part("b", "vector", 0, 9, state, "x")}, "package-2/x-fill", 0},
		{"detailed images", []stylePart{part("a", "vector", 0, 9, country, "x"), part("b", "raster", 0, 14, state)}, "package-2/package-raster", 10},
		{"coarse images", []stylePart{part("a", "raster", 0, 9, country), part("b", "vector", 0, 14, state, "x")}, "package-2/x-fill", 9},
	} {
		got := 0
		if l := styleOf(t, c.parts...).layer(t, c.layer); l.MinZoom != nil {
			got = *l.MinZoom
		}
		if got != c.want {
			t.Errorf("%s: starts at zoom %d, want %d", c.name, got, c.want)
		}
	}
}

func TestStyleNeverHidesBelowAPackageOfUnknownExtent(t *testing.T) {
	// It has the most detail, but could be anywhere: it goes to the bottom and covers nothing.
	s := styleOf(t, part("somewhere", "vector", 0, 14, [4]float64{}, "x"), part("state", "vector", 0, 9, state, "x"))
	if s.Sources["package"].Tiles[0] != "//h/somewhere" {
		t.Fatalf("sources = %+v", s.Sources)
	}
	if _, ok := s.Sources["package-area"]; ok {
		t.Fatal("the lowest package covers something")
	}
}

func TestTileArea(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	for _, c := range []struct {
		bounds [4]float64
		z      int
		want   [4]float64
	}{
		{state, 0, [4]float64{-180, -maxMercatorLat, 180, maxMercatorLat}},
		{state, 1, [4]float64{-180, 0, 0, maxMercatorLat}},
		{state, 2, [4]float64{-90, 0, 0, 66.51326044311186}},
		{[4]float64{-180, -90, 180, 90}, 3, [4]float64{-180, -maxMercatorLat, 180, maxMercatorLat}},
		{[4]float64{0, 0, 90, 66}, 2, [4]float64{0, 0, 90, 66.51326044311186}}, // on the edge of a tile: no other row or column
	} {
		w, s, e, n := tileArea(c.bounds, c.z)
		if !near(w, c.want[0]) || !near(s, c.want[1]) || !near(e, c.want[2]) || !near(n, c.want[3]) {
			t.Errorf("tileArea(%v, %d) = %v %v %v %v, want %v", c.bounds, c.z, w, s, e, n, c.want)
		}
	}
}
