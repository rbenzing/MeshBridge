package maps

// Protomaps basemaps say what their features are: a road is a highway, a minor
// road or a path. This file draws such a package as a street map. Every other
// vector package gets the generic layers of vectorLayers, because the meaning
// of its layers is unknown.
//
// Layers and kinds: https://docs.protomaps.com/basemaps/layers (version 4).

const (
	landColor      = "#f4f2ec"
	builtColor     = "#ebe8e0"
	greenColor     = "#d5e6c6"
	waterColor     = "#a5cbe4"
	buildingColor  = "#dcd6cb"
	boundaryColor  = "#8a7ba3"
	railColor      = "#8f8f96"
	pathColor      = "#a08763"
	highwayColor   = "#f0a04b"
	majorRoadColor = "#fbdc83"
	minorRoadColor = "#ffffff"
	highwayEdge    = "#b5651d"
	majorRoadEdge  = "#b8923a"
	minorRoadEdge  = "#a9a598"
)

// greenKinds are the kinds of landcover and landuse that are mostly plants.
var greenKinds = []string{
	"allotments", "cemetery", "farmland", "forest", "garden", "golf_course", "grass", "grassland", "meadow",
	"national_park", "nature_reserve", "orchard", "park", "playground", "protected_area", "recreation_ground",
	"scrub", "village_green", "vineyard", "wetland", "wood",
}

// isBasemap reports whether the layers are those of a Protomaps basemap.
func isBasemap(layers []VectorLayer) bool {
	var earth, water, roads bool
	for _, l := range layers {
		earth = earth || l.ID == "earth"
		water = water || l.ID == "water"
		roads = roads || l.ID == "roads"
	}
	return earth && water && roads
}

// basemapLayers draws a Protomaps basemap from the ground up. Places and
// points of interest are left out: without glyphs they have no names, and dots
// without names say nothing.
func basemapLayers(prefix, source string) []map[string]any {
	const (
		square = "butt"
		round  = "round"
	)
	kind := []any{"get", "kind"}
	is := func(kinds ...string) []any { return []any{"match", kind, kinds, true, false} }
	all := func(filters ...any) []any { return append([]any{"all"}, filters...) }
	// byRoad picks a value by the importance of a road.
	byRoad := func(highway, major, minor any) []any {
		return []any{"match", kind, "highway", highway, "major_road", major, minor}
	}
	// width grows with the zoom; stops are pairs of a zoom and a width.
	width := func(stops ...any) []any {
		return append([]any{"interpolate", []any{"exponential", 1.6}, []any{"zoom"}}, stops...)
	}
	fill := func(suffix, id string, filter []any, color any) map[string]any {
		return mapLayer(prefix, source, id, suffix, "fill", filter, map[string]any{"fill-color": color})
	}
	line := func(suffix, id, ends string, filter []any, paint, layout map[string]any) map[string]any {
		l := mapLayer(prefix, source, id, suffix, "line", filter, paint)
		if layout == nil {
			layout = map[string]any{}
		}
		layout["line-cap"], layout["line-join"] = ends, round
		l["layout"] = layout
		return l
	}
	from := func(zoom int, l map[string]any) map[string]any { l["minzoom"] = zoom; return l }

	green := []any{"match", kind, greenKinds, greenColor, builtColor}
	roads := is("highway", "major_road", "minor_road")
	// Important roads are drawn above the others where they cross.
	order := func() map[string]any { return map[string]any{"line-sort-key": byRoad(3, 2, 1)} }

	return []map[string]any{
		fill("fill", "earth", polygons, landColor),
		fill("fill", "landcover", all(polygons, is(greenKinds...)), greenColor),
		fill("fill", "landuse", polygons, green),
		fill("fill", "water", polygons, waterColor),
		line("line", "water", round, lines, map[string]any{
			"line-color": waterColor, "line-width": width(8, 0.8, 14, 2, 18, 8),
		}, nil),
		from(13, fill("fill", "buildings", polygons, buildingColor)),
		line("line", "boundaries", square, lines, map[string]any{
			"line-color":     boundaryColor,
			"line-width":     []any{"match", kind, []string{"country", "region"}, 1.6, 0.8},
			"line-dasharray": []any{4, 2},
		}, nil),
		line("ferry", "roads", square, all(lines, is("ferry")), map[string]any{
			"line-color": boundaryColor, "line-width": 1, "line-dasharray": []any{2, 3},
		}, nil),
		from(13, line("path", "roads", square, all(lines, is("path", "other")), map[string]any{
			"line-color": pathColor, "line-width": width(13, 0.8, 18, 3), "line-dasharray": []any{3, 1.5},
		}, nil)),
		line("rail", "roads", square, all(lines, is("rail")), map[string]any{
			"line-color": railColor, "line-width": width(8, 0.8, 18, 3), "line-dasharray": []any{5, 2},
		}, nil),
		// An outline below every road keeps it visible on any ground.
		line("edge", "roads", round, all(lines, roads), map[string]any{
			"line-color": byRoad(highwayEdge, majorRoadEdge, minorRoadEdge),
			"line-width": width(
				4, byRoad(1.2, 0.6, 0.4), 8, byRoad(2.4, 1.4, 0.8), 12, byRoad(4, 3, 1.8),
				15, byRoad(9, 8, 5.5), 18, byRoad(28, 23, 17)),
		}, order()),
		line("line", "roads", round, all(lines, roads), map[string]any{
			"line-color": byRoad(highwayColor, majorRoadColor, minorRoadColor),
			"line-width": width(
				4, byRoad(0.6, 0, 0), 8, byRoad(1.4, 0.6, 0), 12, byRoad(2.6, 1.8, 0.7),
				15, byRoad(7, 6, 3.8), 18, byRoad(25, 20, 14.5)),
		}, order()),
	}
}
