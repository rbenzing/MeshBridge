package observe

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxExportBytes caps one export's content.
const MaxExportBytes = 8 << 20

var errExportTooLarge = errors.New("export exceeds 8 MiB; narrow the time window or choose one node")

// ExportRequest is the body of POST observe/export.
type ExportRequest struct {
	Format          string `json:"format"`
	Kind            string `json:"kind"`
	IncludeLocation bool   `json:"includeLocation"`
	From            string `json:"from,omitempty"`
	To              string `json:"to,omitempty"`
	Node            string `json:"node,omitempty"`
}

// Export is a generated file for the user to save.
type Export struct {
	Filename string `json:"filename"`
	Mime     string `json:"mime"`
	Content  string `json:"content"`
}

// ParseTime accepts RFC 3339 or Unix milliseconds; empty is the zero time.
func ParseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if n, e := strconv.ParseInt(s, 10, 64); e == nil {
		return time.UnixMilli(n).UTC(), nil
	}
	t, e := time.Parse(time.RFC3339Nano, s)
	if e != nil {
		return time.Time{}, errors.New("times must be RFC 3339 or Unix milliseconds")
	}
	return t.UTC(), nil
}

// redact shortens MeshCore public keys to their 6-byte prefix, the form
// MeshCore itself uses for message routing; other IDs are unchanged.
func redact(id string) string {
	if len(id) == 64 {
		if _, e := strconv.ParseUint(id[:12], 16, 64); e == nil {
			return id[:12]
		}
	}
	return id
}

type exportData struct {
	nodes     []Node
	positions map[string][]Position
	links     []Link
	samples   []Sample
}

// Export builds a GeoJSON (RFC 7946), KML 2.2 or CSV file. Locations are
// included only when requested; network fingerprints and the observing
// radio's identity are never exported. The output is validated before it
// is returned.
func (s *Store) Export(radio string, r ExportRequest) (Export, error) {
	from, e := ParseTime(r.From)
	if e != nil {
		return Export{}, e
	}
	to, e := ParseTime(r.To)
	if e != nil {
		return Export{}, e
	}
	ext, mime := map[string]string{"geojson": "geojson", "kml": "kml", "csv": "csv"}[r.Format], map[string]string{"geojson": "application/geo+json", "kml": "application/vnd.google-earth.kml+xml", "csv": "text/csv"}[r.Format]
	if ext == "" {
		return Export{}, errors.New("format must be geojson, kml or csv")
	}
	switch r.Kind {
	case "nodes", "links":
	case "positions":
		if !r.IncludeLocation {
			return Export{}, errors.New("a positions export contains locations; set includeLocation to export it")
		}
	case "telemetry":
		if r.Format == "kml" {
			return Export{}, errors.New("KML export supports nodes, positions and links")
		}
	default:
		return Export{}, errors.New("kind must be nodes, positions, links or telemetry")
	}
	if r.Node != "" && !validNodeID(r.Node) {
		return Export{}, errors.New("invalid node")
	}
	d, err := s.gather(radio, r, from, to)
	if err != nil {
		return Export{}, err
	}
	var content []byte
	switch r.Format {
	case "geojson":
		content, err = d.geojson(r.Kind, r.IncludeLocation)
		if err == nil {
			err = ValidateGeoJSON(content)
		}
	case "kml":
		content, err = d.kml(r.Kind, r.IncludeLocation)
		if err == nil {
			err = ValidateKML(content)
		}
	case "csv":
		content, err = d.csv(r.Kind, r.IncludeLocation)
	}
	if err != nil {
		return Export{}, err
	}
	if len(content) > MaxExportBytes {
		return Export{}, errExportTooLarge
	}
	name := fmt.Sprintf("meshbridge-%s-%s-%s.%s", r.Kind, safeName(radio), s.now().UTC().Format("20060102-150405"), ext)
	return Export{Filename: name, Mime: mime, Content: string(content)}, nil
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

func (s *Store) gather(radio string, r ExportRequest, from, to time.Time) (exportData, error) {
	d := exportData{positions: map[string][]Position{}}
	nodes, e := s.Nodes(radio, "", MaxNodes)
	if e != nil {
		return d, e
	}
	for _, n := range nodes {
		if r.Node == "" || n.Node == r.Node {
			d.nodes = append(d.nodes, n)
		}
	}
	size := 0
	switch r.Kind {
	case "positions":
		for _, n := range d.nodes {
			p, e := s.Positions(radio, n.Node, from, to, MaxPositions)
			if e != nil {
				return d, e
			}
			if size += len(p) * 160; size > MaxExportBytes {
				return d, errExportTooLarge
			}
			if len(p) > 0 {
				d.positions[n.Node] = p
			}
		}
	case "links":
		links, e := s.Links(radio, from, to, MaxLinks)
		if e != nil {
			return d, e
		}
		for _, l := range links {
			if r.Node == "" || l.A == r.Node || l.B == r.Node {
				d.links = append(d.links, l)
			}
		}
		if r.Node != "" {
			// Endpoint positions for link geometry come from all nodes.
			d.nodes = nodes
		}
	case "telemetry":
		for _, n := range d.nodes {
			metrics, e := s.Metrics(radio, n.Node)
			if e != nil {
				return d, e
			}
			for _, m := range metrics {
				series, e := s.Series(radio, n.Node, m.Metric, from, to, MaxPoints)
				if e != nil {
					return d, e
				}
				if size += len(series.Points) * 96; size > MaxExportBytes {
					return d, errExportTooLarge
				}
				for _, p := range series.Points {
					d.samples = append(d.samples, Sample{Node: n.Node, Metric: m.Metric, Unit: series.Unit, T: p.T, V: p.V})
				}
			}
		}
	}
	return d, nil
}

func iso(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func coord(lon, lat float64, alt *float64) []float64 {
	if alt != nil {
		return []float64{lon, lat, *alt}
	}
	return []float64{lon, lat}
}

// SplitAntimeridian splits a track wherever consecutive points are more than
// 180° of longitude apart, inserting the interpolated crossing point on both
// sides (RFC 7946 §3.1.9). Each segment is [][lon, lat].
func SplitAntimeridian(pts [][2]float64) [][][2]float64 {
	if len(pts) == 0 {
		return nil
	}
	out := [][][2]float64{{pts[0]}}
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if math.Abs(b[0]-a[0]) > 180 {
			edge, lon2 := 180.0, b[0]+360
			if a[0] < 0 {
				edge, lon2 = -180, b[0]-360
			}
			t := (edge - a[0]) / (lon2 - a[0])
			lat := a[1] + t*(b[1]-a[1])
			last := len(out) - 1
			out[last] = append(out[last], [2]float64{edge, lat})
			out = append(out, [][2]float64{{-edge, lat}})
		}
		last := len(out) - 1
		out[last] = append(out[last], b)
	}
	return out
}

func trackPoints(ps []Position) [][2]float64 {
	out := make([][2]float64, len(ps))
	for i, p := range ps {
		out[i] = [2]float64{p.Lon, p.Lat}
	}
	return out
}

type gjGeometry struct {
	Type        string `json:"type"`
	Coordinates any    `json:"coordinates"`
}
type gjFeature struct {
	Type       string         `json:"type"`
	Geometry   *gjGeometry    `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

func nodeProps(n Node) map[string]any {
	p := map[string]any{"node": redact(n.Node), "firmware": n.Firmware, "name": n.Name, "shortName": n.ShortName, "role": n.Role, "lastHeard": iso(n.LastHeard), "stale": n.Stale}
	for k, v := range map[string]*float64{"battery": n.Battery, "voltage": n.Voltage, "snr": n.SNR, "rssi": n.RSSI} {
		if v != nil {
			p[k] = *v
		}
	}
	if n.Hops != nil {
		p["hops"] = *n.Hops
	}
	return p
}

func linkProps(l Link) map[string]any {
	p := map[string]any{"a": redact(l.A), "b": redact(l.B), "kind": l.Kind, "observedAt": iso(l.ObservedAt), "source": l.Source, "confirmed": l.Confirmed}
	if l.SNR != nil {
		p["snr"] = *l.SNR
	}
	if l.RSSI != nil {
		p["rssi"] = *l.RSSI
	}
	return p
}

func lineGeometry(pts [][2]float64) *gjGeometry {
	segs := SplitAntimeridian(pts)
	if len(segs) == 1 {
		return &gjGeometry{Type: "LineString", Coordinates: segs[0]}
	}
	return &gjGeometry{Type: "MultiLineString", Coordinates: segs}
}

func (d exportData) positionOf() map[string]*Position {
	m := map[string]*Position{}
	for _, n := range d.nodes {
		m[n.Node] = n.Position
	}
	return m
}

func sortedKeys(m map[string][]Position) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (d exportData) geojson(kind string, loc bool) ([]byte, error) {
	features := []gjFeature{}
	switch kind {
	case "nodes":
		for _, n := range d.nodes {
			f := gjFeature{Type: "Feature", Properties: nodeProps(n)}
			if loc && n.Position != nil {
				f.Geometry = &gjGeometry{Type: "Point", Coordinates: coord(n.Position.Lon, n.Position.Lat, n.Position.Alt)}
				f.Properties["positionObservedAt"] = iso(n.Position.ObservedAt)
				f.Properties["positionSource"] = n.Position.Source
			}
			features = append(features, f)
		}
	case "positions":
		for _, node := range sortedKeys(d.positions) {
			ps := d.positions[node]
			for _, p := range ps {
				props := map[string]any{"node": redact(node), "observedAt": iso(p.ObservedAt), "source": p.Source}
				if p.PrecisionBits != nil {
					props["precisionBits"] = *p.PrecisionBits
				}
				features = append(features, gjFeature{Type: "Feature", Geometry: &gjGeometry{Type: "Point", Coordinates: coord(p.Lon, p.Lat, p.Alt)}, Properties: props})
			}
			if len(ps) > 1 {
				features = append(features, gjFeature{Type: "Feature", Geometry: lineGeometry(trackPoints(ps)), Properties: map[string]any{"node": redact(node), "track": true, "from": iso(ps[0].ObservedAt), "to": iso(ps[len(ps)-1].ObservedAt)}})
			}
		}
	case "links":
		pos := d.positionOf()
		for _, l := range d.links {
			f := gjFeature{Type: "Feature", Properties: linkProps(l)}
			if a, b := pos[l.A], pos[l.B]; loc && a != nil && b != nil {
				f.Geometry = lineGeometry([][2]float64{{a.Lon, a.Lat}, {b.Lon, b.Lat}})
			}
			features = append(features, f)
		}
	case "telemetry":
		for _, x := range d.samples {
			features = append(features, gjFeature{Type: "Feature", Properties: map[string]any{"node": redact(x.Node), "metric": x.Metric, "unit": x.Unit, "t": iso(x.T), "v": x.V}})
		}
	}
	return json.Marshal(map[string]any{"type": "FeatureCollection", "features": features})
}

func kmlText(b *bytes.Buffer, s string) { _ = xml.EscapeText(b, []byte(s)) }

func kmlCoords(pts [][2]float64) string {
	parts := make([]string, len(pts))
	for i, p := range pts {
		parts[i] = strconv.FormatFloat(p[0], 'f', -1, 64) + "," + strconv.FormatFloat(p[1], 'f', -1, 64)
	}
	return strings.Join(parts, " ")
}

func kmlPlacemark(b *bytes.Buffer, name string, data map[string]any, geometry string) {
	b.WriteString("<Placemark><name>")
	kmlText(b, name)
	b.WriteString("</name><ExtendedData>")
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(`<Data name="`)
		kmlText(b, k)
		b.WriteString(`"><value>`)
		kmlText(b, fmt.Sprint(data[k]))
		b.WriteString("</value></Data>")
	}
	b.WriteString("</ExtendedData>")
	b.WriteString(geometry)
	b.WriteString("</Placemark>\n")
}

func kmlLine(pts [][2]float64) string {
	segs := SplitAntimeridian(pts)
	if len(segs) == 1 {
		return "<LineString><coordinates>" + kmlCoords(segs[0]) + "</coordinates></LineString>"
	}
	var s strings.Builder
	s.WriteString("<MultiGeometry>")
	for _, seg := range segs {
		s.WriteString("<LineString><coordinates>" + kmlCoords(seg) + "</coordinates></LineString>")
	}
	s.WriteString("</MultiGeometry>")
	return s.String()
}

func kmlPoint(p *Position) string {
	c := strconv.FormatFloat(p.Lon, 'f', -1, 64) + "," + strconv.FormatFloat(p.Lat, 'f', -1, 64)
	if p.Alt != nil {
		c += "," + strconv.FormatFloat(*p.Alt, 'f', -1, 64)
		return "<Point><altitudeMode>absolute</altitudeMode><coordinates>" + c + "</coordinates></Point>"
	}
	return "<Point><coordinates>" + c + "</coordinates></Point>"
}

func (d exportData) kml(kind string, loc bool) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<kml xmlns="http://www.opengis.net/kml/2.2"><Document><name>MeshBridge ` + kind + "</name>\n")
	switch kind {
	case "nodes":
		for _, n := range d.nodes {
			g := ""
			if loc && n.Position != nil {
				g = kmlPoint(n.Position)
			}
			name := n.Name
			if name == "" {
				name = redact(n.Node)
			}
			kmlPlacemark(&b, name, nodeProps(n), g)
		}
	case "positions":
		for _, node := range sortedKeys(d.positions) {
			ps := d.positions[node]
			for i := range ps {
				kmlPlacemark(&b, redact(node)+" "+iso(ps[i].ObservedAt), map[string]any{"node": redact(node), "observedAt": iso(ps[i].ObservedAt), "source": ps[i].Source}, kmlPoint(&ps[i]))
			}
			if len(ps) > 1 {
				kmlPlacemark(&b, redact(node)+" track", map[string]any{"node": redact(node)}, kmlLine(trackPoints(ps)))
			}
		}
	case "links":
		pos := d.positionOf()
		for _, l := range d.links {
			g := ""
			if a, bb := pos[l.A], pos[l.B]; loc && a != nil && bb != nil {
				g = kmlLine([][2]float64{{a.Lon, a.Lat}, {bb.Lon, bb.Lat}})
			}
			kmlPlacemark(&b, redact(l.A)+" → "+redact(l.B), linkProps(l), g)
		}
	}
	b.WriteString("</Document></kml>\n")
	return b.Bytes(), nil
}

// csvCell neutralizes spreadsheet formulas in text cells.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func num(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func (d exportData) csv(kind string, loc bool) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	write := func(rec ...string) { _ = w.Write(rec) }
	switch kind {
	case "nodes":
		h := []string{"node", "firmware", "name", "shortName", "role", "lastHeard", "stale", "battery", "voltage", "snr", "rssi", "hops"}
		if loc {
			h = append(h, "lat", "lon", "alt", "positionObservedAt", "positionSource")
		}
		write(h...)
		for _, n := range d.nodes {
			hops := ""
			if n.Hops != nil {
				hops = strconv.Itoa(*n.Hops)
			}
			rec := []string{redact(n.Node), n.Firmware, csvCell(n.Name), csvCell(n.ShortName), csvCell(n.Role), iso(n.LastHeard), strconv.FormatBool(n.Stale), num(n.Battery), num(n.Voltage), num(n.SNR), num(n.RSSI), hops}
			if loc {
				if p := n.Position; p != nil {
					rec = append(rec, num(&p.Lat), num(&p.Lon), num(p.Alt), iso(p.ObservedAt), p.Source)
				} else {
					rec = append(rec, "", "", "", "", "")
				}
			}
			write(rec...)
		}
	case "positions":
		write("node", "observedAt", "lat", "lon", "alt", "source", "precisionBits")
		for _, node := range sortedKeys(d.positions) {
			for _, p := range d.positions[node] {
				bits := ""
				if p.PrecisionBits != nil {
					bits = strconv.Itoa(int(*p.PrecisionBits))
				}
				write(redact(node), iso(p.ObservedAt), num(&p.Lat), num(&p.Lon), num(p.Alt), p.Source, bits)
			}
		}
	case "links":
		h := []string{"a", "b", "kind", "snr", "rssi", "observedAt", "source", "confirmed"}
		if loc {
			h = append(h, "aLat", "aLon", "bLat", "bLon")
		}
		write(h...)
		pos := d.positionOf()
		for _, l := range d.links {
			rec := []string{redact(l.A), redact(l.B), l.Kind, num(l.SNR), num(l.RSSI), iso(l.ObservedAt), l.Source, strconv.FormatBool(l.Confirmed)}
			if loc {
				for _, p := range []*Position{pos[l.A], pos[l.B]} {
					if p != nil {
						rec = append(rec, num(&p.Lat), num(&p.Lon))
					} else {
						rec = append(rec, "", "")
					}
				}
			}
			write(rec...)
		}
	case "telemetry":
		write("node", "metric", "unit", "t", "v")
		for _, x := range d.samples {
			v := x.V
			write(redact(x.Node), x.Metric, x.Unit, iso(x.T), num(&v))
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

// ValidateGeoJSON checks the RFC 7946 structure MeshBridge emits: a
// FeatureCollection of Features whose geometry is null, a Point, a
// LineString or a MultiLineString with [lon, lat(, alt)] positions in range.
func ValidateGeoJSON(b []byte) error {
	var fc struct {
		Type     string `json:"type"`
		Features []struct {
			Type     string          `json:"type"`
			Geometry json.RawMessage `json:"geometry"`
			Props    json.RawMessage `json:"properties"`
		} `json:"features"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(&fc); e != nil {
		return fmt.Errorf("invalid GeoJSON: %w", e)
	}
	if fc.Type != "FeatureCollection" || fc.Features == nil {
		return errors.New("invalid GeoJSON: not a FeatureCollection")
	}
	pos := func(c []float64) error {
		if len(c) < 2 || len(c) > 3 || c[0] < -180 || c[0] > 180 || c[1] < -90 || c[1] > 90 {
			return errors.New("invalid GeoJSON position")
		}
		return nil
	}
	line := func(cs [][]float64) error {
		if len(cs) < 2 {
			return errors.New("invalid GeoJSON line")
		}
		for _, c := range cs {
			if e := pos(c); e != nil {
				return e
			}
		}
		return nil
	}
	for _, f := range fc.Features {
		if f.Type != "Feature" || len(f.Props) == 0 || f.Props[0] != '{' {
			return errors.New("invalid GeoJSON feature")
		}
		if string(f.Geometry) == "null" {
			continue
		}
		var g struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		}
		if e := json.Unmarshal(f.Geometry, &g); e != nil {
			return errors.New("invalid GeoJSON geometry")
		}
		var e error
		switch g.Type {
		case "Point":
			var c []float64
			if e = json.Unmarshal(g.Coordinates, &c); e == nil {
				e = pos(c)
			}
		case "LineString":
			var c [][]float64
			if e = json.Unmarshal(g.Coordinates, &c); e == nil {
				e = line(c)
			}
		case "MultiLineString":
			var c [][][]float64
			if e = json.Unmarshal(g.Coordinates, &c); e == nil {
				for _, l := range c {
					if e = line(l); e != nil {
						break
					}
				}
			}
		default:
			e = errors.New("unsupported GeoJSON geometry")
		}
		if e != nil {
			return e
		}
	}
	return nil
}

// ValidateKML checks that b is well-formed XML with a KML 2.2 root element
// and that every coordinate tuple is "lon,lat[,alt]" in range.
func ValidateKML(b []byte) error {
	d := xml.NewDecoder(bytes.NewReader(b))
	root, inCoords := false, false
	for {
		t, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return fmt.Errorf("invalid KML: %w", e)
		}
		switch v := t.(type) {
		case xml.StartElement:
			if !root {
				if v.Name.Local != "kml" || v.Name.Space != "http://www.opengis.net/kml/2.2" {
					return errors.New("invalid KML root element")
				}
				root = true
			}
			inCoords = v.Name.Local == "coordinates"
		case xml.EndElement:
			inCoords = false
		case xml.CharData:
			if !inCoords {
				continue
			}
			for _, tuple := range strings.Fields(string(v)) {
				parts := strings.Split(tuple, ",")
				if len(parts) < 2 || len(parts) > 3 {
					return errors.New("invalid KML coordinates")
				}
				lon, e1 := strconv.ParseFloat(parts[0], 64)
				lat, e2 := strconv.ParseFloat(parts[1], 64)
				if e1 != nil || e2 != nil || lon < -180 || lon > 180 || lat < -90 || lat > 90 {
					return errors.New("invalid KML coordinates")
				}
			}
		}
	}
	if !root {
		return errors.New("invalid KML: empty document")
	}
	return nil
}
