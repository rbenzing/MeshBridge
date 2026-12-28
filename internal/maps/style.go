package maps

import (
	"cmp"
	"encoding/json"
	"html"
	"math"
	"slices"
	"strconv"
)

const (
	backgroundColor = "#dfe4e8"
	maxStyleLayers  = 64 // vector layers rendered per package by the generated style
	maxMercatorLat  = 85.0511287798066
)

// palette is a fixed, muted color cycle so the same package always gets the
// same style.
var palette = []string{"#8da0b3", "#a3b18a", "#c9a77c", "#b08ea2", "#7fa7a3", "#b5a48b", "#9b9fc4", "#a9a9a9"}

// stylePart is one package of a style. Several are drawn on top of each other
// in one map: the coarse ones below, the detailed ones above.
type stylePart struct {
	pkg     Package
	meta    Metadata
	tileURL string
}

// buildStyle returns a MapLibre style (spec v8) whose only sources are the
// packages' local tile URL templates. It never references glyphs, sprites or
// any other URL, and uses no symbol layers (which would need glyphs).
//
// A package inside a coarser one appears at the zoom where the coarser one
// runs out of detail. A vector package covers what is below it, so that no
// place is drawn twice.
func buildStyle(parts []stylePart) ([]byte, error) {
	parts = slices.Clone(parts)
	slices.SortFunc(parts, func(a, b stylePart) int { return drawingOrder(a.pkg, b.pkg) })
	sources := map[string]any{}
	layers := []map[string]any{{
		"id":    "background",
		"type":  "background",
		"paint": map[string]any{"background-color": backgroundColor},
	}}
	colors := map[string]string{} // by layer, so that water looks the same in every package
	for i, part := range parts {
		p, source, prefix := part.pkg, "package", ""
		if i > 0 {
			source += "-" + strconv.Itoa(i+1)
			prefix = source + "/"
		}
		sources[source] = tileSource(p, part.tileURL)
		start := startZoom(p, parts[:i])
		var drawn []map[string]any
		if p.Kind == "raster" {
			drawn = append(drawn, map[string]any{"id": prefix + "package-raster", "type": "raster", "source": source})
		} else {
			if i > 0 && hasBounds(p) {
				sources[source+"-area"] = map[string]any{"type": "geojson", "data": coveredAreas(p, start)}
				drawn = append(drawn, coverLayers(prefix, source+"-area", p, start)...)
			}
			if isBasemap(part.meta.VectorLayers) {
				drawn = append(drawn, basemapLayers(prefix, source)...)
			} else {
				for _, l := range part.meta.VectorLayers[:min(maxStyleLayers, len(part.meta.VectorLayers))] {
					if colors[l.ID] == "" {
						colors[l.ID] = palette[len(colors)%len(palette)]
					}
					drawn = append(drawn, vectorLayers(prefix, source, l.ID, colors[l.ID])...)
				}
			}
		}
		for _, l := range drawn {
			if own, _ := l["minzoom"].(int); own < start {
				l["minzoom"] = start
			}
		}
		layers = append(layers, drawn...)
	}
	name := parts[0].pkg.Name
	if len(parts) > 1 {
		name = "All maps"
	}
	return json.Marshal(map[string]any{"version": 8, "name": name, "sources": sources, "layers": layers})
}

func tileSource(p Package, tileURL string) map[string]any {
	src := map[string]any{
		"type":    p.Kind,
		"tiles":   []string{tileURL},
		"minzoom": p.MinZoom,
		"maxzoom": p.MaxZoom,
	}
	// Degenerate bounds (e.g. all zero when the writer did not know them)
	// would hide every tile, so they are left out.
	if hasBounds(p) {
		src["bounds"] = p.Bounds
	}
	if p.Attribution != "" {
		// MapLibre inserts attribution as HTML; p.Attribution is plain text.
		src["attribution"] = html.EscapeString(p.Attribution)
	}
	if p.Kind == "raster" {
		src["tileSize"] = 256
	}
	return src
}

func hasBounds(p Package) bool { return p.Bounds[0] < p.Bounds[2] && p.Bounds[1] < p.Bounds[3] }

// drawingOrder sorts packages from the bottom to the top: first those that do
// not say where they are, because nothing may disappear below them, then from
// coarse to detailed and from large to small.
func drawingOrder(a, b Package) int {
	known := func(p Package) int {
		if hasBounds(p) {
			return 1
		}
		return 0
	}
	area := func(p Package) float64 { return (p.Bounds[2] - p.Bounds[0]) * (p.Bounds[3] - p.Bounds[1]) }
	return cmp.Or(
		cmp.Compare(known(a), known(b)),
		cmp.Compare(detailEnd(a), detailEnd(b)),
		cmp.Compare(area(b), area(a)),
		cmp.Compare(a.ID, b.ID),
	)
}

// detailEnd is the map zoom from which a package has no more detail and its
// last tiles are only enlarged. MapLibre shows vector tiles of zoom z from map
// zoom z on, but 256-pixel raster tiles one zoom earlier.
func detailEnd(p Package) int {
	if p.Kind == "raster" {
		return p.MaxZoom
	}
	return p.MaxZoom + 1
}

// startZoom is the map zoom at which p appears above the packages below it: at
// once, unless one of them contains it and still has detail of its own.
func startZoom(p Package, below []stylePart) int {
	start := 0
	for _, b := range below {
		q := b.pkg
		contains := hasBounds(q) && hasBounds(p) && q.Bounds[0] <= p.Bounds[0] && q.Bounds[1] <= p.Bounds[1] &&
			q.Bounds[2] >= p.Bounds[2] && q.Bounds[3] >= p.Bounds[3]
		if contains && detailEnd(q) < detailEnd(p) {
			start = max(start, detailEnd(q))
		}
	}
	return start
}

// firstCovered is the first zoom at which p has tiles to draw above others.
func firstCovered(p Package, start int) int { return max(start, p.MinZoom) }

// coveredAreas returns, for every zoom, the rectangle that the tiles of p fill.
// It is larger than the bounds of p, because tiles are drawn whole.
func coveredAreas(p Package, start int) map[string]any {
	features := []any{}
	for z := firstCovered(p, start); z <= p.MaxZoom; z++ {
		w, s, e, n := tileArea(p.Bounds, z)
		features = append(features, map[string]any{
			"type":       "Feature",
			"properties": map[string]any{"zoom": z},
			"geometry": map[string]any{
				"type":        "Polygon",
				"coordinates": [][][2]float64{{{w, s}, {e, s}, {e, n}, {w, n}, {w, s}}},
			},
		})
	}
	return map[string]any{"type": "FeatureCollection", "features": features}
}

// coverLayers paints the area of each zoom in the background color, which hides
// the packages below. The last zoom stays, like the tiles that are enlarged.
func coverLayers(prefix, source string, p Package, start int) []map[string]any {
	var layers []map[string]any
	for z := firstCovered(p, start); z <= p.MaxZoom; z++ {
		l := map[string]any{
			"id":      prefix + "area-" + strconv.Itoa(z),
			"type":    "fill",
			"source":  source,
			"minzoom": z,
			"filter":  []any{"==", []any{"get", "zoom"}, z},
			"paint":   map[string]any{"fill-color": backgroundColor, "fill-antialias": false},
		}
		if z < p.MaxZoom {
			l["maxzoom"] = z + 1
		}
		layers = append(layers, l)
	}
	return layers
}

// tileArea returns the rectangle of the tiles of zoom z that touch bounds, in
// degrees.
func tileArea(bounds [4]float64, z int) (w, s, e, n float64) {
	size := math.Exp2(float64(z))
	x := func(lon float64) float64 { return (lon + 180) / 360 * size }
	y := func(lat float64) float64 {
		phi := max(-maxMercatorLat, min(maxMercatorLat, lat)) * math.Pi / 180
		return (1 - math.Asinh(math.Tan(phi))/math.Pi) / 2 * size
	}
	lon := func(x float64) float64 { return max(0, min(size, x))/size*360 - 180 }
	lat := func(y float64) float64 {
		return math.Atan(math.Sinh(math.Pi*(1-2*max(0, min(size, y))/size))) * 180 / math.Pi
	}
	return lon(math.Floor(x(bounds[0]))), lat(math.Ceil(y(bounds[1]))), lon(math.Ceil(x(bounds[2]))), lat(math.Floor(y(bounds[3])))
}

// geometryIs filters by geometry. ["geometry-type"] reports Multi* types
// separately in current MapLibre, so both the single and the Multi variant match.
func geometryIs(geometry string) []any {
	return []any{"match", []any{"geometry-type"}, []string{geometry, "Multi" + geometry}, true, false}
}

var (
	polygons = geometryIs("Polygon")
	lines    = geometryIs("LineString")
	points   = geometryIs("Point")
)

// mapLayer returns one layer of the style. Its ID is unique, because every
// package has its own prefix.
func mapLayer(prefix, source, id, suffix, typ string, filter []any, paint map[string]any) map[string]any {
	return map[string]any{
		"id":           prefix + id + "-" + suffix,
		"type":         typ,
		"source":       source,
		"source-layer": id,
		"filter":       filter,
		"paint":        paint,
	}
}

// vectorLayers draws one source layer of unknown meaning as fill, line and
// circle layers.
func vectorLayers(prefix, source, id, color string) []map[string]any {
	return []map[string]any{
		mapLayer(prefix, source, id, "fill", "fill", polygons, map[string]any{"fill-color": color, "fill-opacity": 0.6}),
		mapLayer(prefix, source, id, "line", "line", lines, map[string]any{"line-color": color, "line-width": 1}),
		mapLayer(prefix, source, id, "circle", "circle", points, map[string]any{"circle-color": color, "circle-radius": 2}),
	}
}
