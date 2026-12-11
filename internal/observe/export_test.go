package observe

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func exportFixture(t *testing.T) *Store {
	s, _, _ := openTest(t)
	snr := 4.5
	alt := 30.0
	mcKey := strings.Repeat("ab", 32)
	b := Batch{Network: "secret-network-fingerprint",
		Nodes: []NodeObs{{Node: "!00000001", Name: "=HYPERLINK(\"x\")", ShortName: "+1", Heard: t0}, {Node: mcKey, Name: "Core <node> & co", Heard: t0}},
		Positions: []PositionObs{pos("!00000001", -16.5, 179.9, t0.Add(-2*time.Minute)), pos("!00000001", -16.6, -179.9, t0.Add(-time.Minute)),
			{Node: mcKey, Position: Position{Lat: 89.9, Lon: 10, Alt: &alt, ObservedAt: t0, Source: SourceAdvert}}},
		Links:   []Link{{A: "!00000001", B: mcKey, Kind: KindNeighbor, SNR: &snr, ObservedAt: t0, Source: SourceSelfReport, Confirmed: true}},
		Samples: []Sample{{Node: "!00000001", Metric: "device.voltage", Unit: "V", T: t0, V: 3.9, Source: SourceSelfReport}}}
	ingest(s, b)
	return s
}

func TestExportPrivacyAndFormats(t *testing.T) {
	s := exportFixture(t)
	for _, kind := range []string{"nodes", "positions", "links", "telemetry"} {
		for _, format := range []string{"geojson", "kml", "csv"} {
			for _, loc := range []bool{false, true} {
				x, e := s.Export("r1", ExportRequest{Format: format, Kind: kind, IncludeLocation: loc})
				switch {
				case kind == "positions" && !loc, kind == "telemetry" && format == "kml":
					if e == nil {
						t.Fatal("accepted", kind, format, loc)
					}
					continue
				case e != nil:
					t.Fatal(kind, format, loc, e)
				}
				if !strings.HasPrefix(x.Filename, "meshbridge-"+kind+"-r1-20261201-120000.") || !strings.HasSuffix(x.Filename, "."+format) {
					t.Fatal(x.Filename)
				}
				if want := map[string]string{"geojson": "application/geo+json", "kml": "application/vnd.google-earth.kml+xml", "csv": "text/csv"}[format]; x.Mime != want {
					t.Fatal(x.Mime)
				}
				c := x.Content
				for _, never := range []string{"secret-network-fingerprint", strings.Repeat("ab", 32)} {
					if strings.Contains(c, never) {
						t.Fatalf("%s/%s exported %q", kind, format, never)
					}
				}
				hasCoords := strings.Contains(c, "179.9") || strings.Contains(c, "89.9")
				if hasCoords != (loc && kind != "telemetry") {
					t.Fatalf("%s/%s includeLocation=%v coordinates present=%v\n%s", kind, format, loc, hasCoords, c)
				}
				switch format {
				case "geojson":
					if e = ValidateGeoJSON([]byte(c)); e != nil {
						t.Fatal(e)
					}
				case "kml":
					if e = ValidateKML([]byte(c)); e != nil {
						t.Fatal(e)
					}
				case "csv":
					rows, e := csv.NewReader(strings.NewReader(c)).ReadAll()
					if e != nil || len(rows) < 2 {
						t.Fatal(e, rows)
					}
					for _, row := range rows {
						for _, cell := range row {
							if strings.HasPrefix(cell, "=") || strings.HasPrefix(cell, "+") || strings.HasPrefix(cell, "@") {
								t.Fatal("formula cell:", cell)
							}
						}
					}
				}
			}
		}
	}
	if _, e := s.Export("r1", ExportRequest{Format: "shp", Kind: "nodes"}); e == nil {
		t.Fatal("unknown format accepted")
	}
	if _, e := s.Export("r1", ExportRequest{Format: "csv", Kind: "secrets"}); e == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, e := s.Export("r1", ExportRequest{Format: "csv", Kind: "nodes", From: "yesterday"}); e == nil {
		t.Fatal("bad time accepted")
	}
	// Another radio exports nothing of r1's.
	x, _ := s.Export("other", ExportRequest{Format: "geojson", Kind: "nodes", IncludeLocation: true})
	if strings.Contains(x.Content, "HYPERLINK") {
		t.Fatal("cross-radio export")
	}
}

func TestExportGeoJSONDateline(t *testing.T) {
	s := exportFixture(t)
	x, e := s.Export("r1", ExportRequest{Format: "geojson", Kind: "positions", IncludeLocation: true, Node: "!00000001"})
	if e != nil {
		t.Fatal(e)
	}
	var fc struct {
		Features []struct {
			Geometry *struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if e = json.Unmarshal([]byte(x.Content), &fc); e != nil || len(fc.Features) != 3 {
		t.Fatal(e, x.Content)
	}
	var first []float64
	json.Unmarshal(fc.Features[0].Geometry.Coordinates, &first)
	if first[0] != 179.9 || first[1] != -16.5 {
		t.Fatal("GeoJSON positions are [lon, lat]:", first)
	}
	track := fc.Features[2].Geometry
	var segs [][][]float64
	if track.Type != "MultiLineString" || json.Unmarshal(track.Coordinates, &segs) != nil || len(segs) != 2 {
		t.Fatal("track across the antimeridian must be split:", track.Type, string(track.Coordinates))
	}
	if segs[0][1][0] != 180 || segs[1][0][0] != -180 || segs[0][1][1] != segs[1][0][1] || segs[0][1][1] > -16.5 || segs[0][1][1] < -16.6 {
		t.Fatal("crossing point:", segs)
	}
	k, _ := s.Export("r1", ExportRequest{Format: "kml", Kind: "positions", IncludeLocation: true, Node: "!00000001"})
	if !strings.Contains(k.Content, "<MultiGeometry>") || ValidateKML([]byte(k.Content)) != nil {
		t.Fatal(k.Content)
	}
	n, _ := s.Export("r1", ExportRequest{Format: "kml", Kind: "nodes", IncludeLocation: true})
	if !strings.Contains(n.Content, "Core &lt;node&gt; &amp; co") || !strings.Contains(n.Content, "<altitudeMode>absolute</altitudeMode>") {
		t.Fatal("KML escaping/altitude:", n.Content)
	}
}

func TestSplitAntimeridian(t *testing.T) {
	segs := SplitAntimeridian([][2]float64{{170, 0}, {-170, 10}, {-175, 10}, {175, 20}})
	if len(segs) != 3 || segs[0][1] != [2]float64{180, 5} || segs[1][0] != [2]float64{-180, 5} || segs[1][3] != [2]float64{-180, 15} || segs[2][0] != [2]float64{180, 15} {
		t.Fatal(segs)
	}
	if segs = SplitAntimeridian([][2]float64{{10, 0}, {20, 0}}); len(segs) != 1 {
		t.Fatal(segs)
	}
}

func TestValidators(t *testing.T) {
	for _, bad := range []string{``, `{}`, `{"type":"FeatureCollection"}`, `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[200,0]},"properties":{}}]}`,
		`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[0,95]},"properties":{}}]}`,
		`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[[0,0]]},"properties":{}}]}`,
		`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Polygon","coordinates":[]},"properties":{}}]}`} {
		if ValidateGeoJSON([]byte(bad)) == nil {
			t.Fatal("accepted", bad)
		}
	}
	for _, bad := range []string{``, `<kml>`, `<kml xmlns="http://www.opengis.net/kml/2.2"><coordinates>200,0</coordinates></kml>`, `<x xmlns="http://www.opengis.net/kml/2.2"/>`,
		`<kml xmlns="http://www.opengis.net/kml/2.2"><a></b></kml>`} {
		if ValidateKML([]byte(bad)) == nil {
			t.Fatal("accepted", bad)
		}
	}
}
