package maps

import (
	"encoding/json"
	"html"
)

const (
	backgroundColor = "#dfe4e8"
	maxStyleLayers  = 64 // vector layers rendered by the generated style
)

// palette is a fixed, muted color cycle so the same package always gets the
// same style.
var palette = []string{"#8da0b3", "#a3b18a", "#c9a77c", "#b08ea2", "#7fa7a3", "#b5a48b", "#9b9fc4", "#a9a9a9"}

// buildStyle returns a MapLibre style (spec v8) whose only source is the
// package's local tile URL template. It never references glyphs, sprites or
// any other URL, and uses no symbol layers (which would need glyphs).
func buildStyle(p Package, meta Metadata, tileURL string) ([]byte, error) {
	src := map[string]any{
		"type":    p.Kind,
		"tiles":   []string{tileURL},
		"minzoom": p.MinZoom,
		"maxzoom": p.MaxZoom,
	}
	// Degenerate bounds (e.g. all zero when the writer did not know them)
	// would hide every tile, so they are left out.
	if p.Bounds[0] < p.Bounds[2] && p.Bounds[1] < p.Bounds[3] {
		src["bounds"] = p.Bounds
	}
	if p.Attribution != "" {
		// MapLibre inserts attribution as HTML; p.Attribution is plain text.
		src["attribution"] = html.EscapeString(p.Attribution)
	}
	layers := []map[string]any{{
		"id":    "background",
		"type":  "background",
		"paint": map[string]any{"background-color": backgroundColor},
	}}
	if p.Kind == "raster" {
		src["tileSize"] = 256
		layers = append(layers, map[string]any{"id": "package-raster", "type": "raster", "source": "package"})
	} else {
		for i, l := range meta.VectorLayers {
			if i == maxStyleLayers {
				break
			}
			layers = append(layers, vectorLayers(l.ID, palette[i%len(palette)])...)
		}
	}
	return json.Marshal(map[string]any{
		"version": 8,
		"name":    p.Name,
		"sources": map[string]any{"package": src},
		"layers":  layers,
	})
}

// vectorLayers draws one source layer as fill, line and circle layers.
// ["geometry-type"] reports Multi* types separately in current MapLibre, so
// each filter matches both the single and the Multi variant.
func vectorLayers(id, color string) []map[string]any {
	geom := func(types ...string) []any {
		return []any{"match", []any{"geometry-type"}, types, true, false}
	}
	layer := func(suffix, typ string, filter []any, paint map[string]any) map[string]any {
		return map[string]any{
			"id":           id + "-" + suffix,
			"type":         typ,
			"source":       "package",
			"source-layer": id,
			"filter":       filter,
			"paint":        paint,
		}
	}
	return []map[string]any{
		layer("fill", "fill", geom("Polygon", "MultiPolygon"), map[string]any{"fill-color": color, "fill-opacity": 0.6}),
		layer("line", "line", geom("LineString", "MultiLineString"), map[string]any{"line-color": color, "line-width": 1}),
		layer("circle", "circle", geom("Point", "MultiPoint"), map[string]any{"circle-color": color, "circle-radius": 2}),
	}
}
