package maps

import (
	"encoding/json"
	"html"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxAttributionRunes = 1024
	maxNameRunes        = 80
	maxDescriptionRunes = 1024
	maxLayerIDBytes     = 256
)

// Metadata is the subset of the spec §5 JSON metadata this package uses.
// Text fields are plain text: tags stripped, entities decoded, whitespace
// collapsed and length capped.
type Metadata struct {
	Name         string
	Attribution  string
	Description  string
	VectorLayers []VectorLayer
}

// VectorLayer is one TileJSON 3.0 vector_layers entry. MinZoom and MaxZoom
// default to the archive's zoom range when absent or out of range.
type VectorLayer struct {
	ID      string
	Fields  []string
	MinZoom int
	MaxZoom int
}

// parseMetadata decodes the metadata JSON object (spec §5). Unknown keys and
// mistyped optional keys are ignored. MVT archives must declare at least one
// vector layer with a safe id, because the generated style needs layer ids.
func parseMetadata(b []byte, h Header) (Metadata, error) {
	var m Metadata
	if len(b) > 0 {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
			return Metadata{}, invalidf("metadata is not a JSON object")
		}
		m.Name = plainText(jsonString(raw["name"]), maxNameRunes)
		m.Attribution = plainText(jsonString(raw["attribution"]), maxAttributionRunes)
		m.Description = plainText(jsonString(raw["description"]), maxDescriptionRunes)
		m.VectorLayers = parseVectorLayers(raw["vector_layers"], h)
	}
	if h.TileType == TileTypeMVT && len(m.VectorLayers) == 0 {
		return Metadata{}, invalidf("vector archive has no usable vector_layers in its metadata")
	}
	return m, nil
}

func jsonString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func parseVectorLayers(raw json.RawMessage, h Header) []VectorLayer {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	seen := make(map[string]bool)
	var layers []VectorLayer
	for _, item := range items {
		var v struct {
			ID      string                     `json:"id"`
			Fields  map[string]json.RawMessage `json:"fields"`
			MinZoom *float64                   `json:"minzoom"`
			MaxZoom *float64                   `json:"maxzoom"`
		}
		if json.Unmarshal(item, &v) != nil || !safeLayerID(v.ID) || seen[v.ID] {
			continue
		}
		seen[v.ID] = true
		l := VectorLayer{
			ID:      v.ID,
			MinZoom: zoomOr(v.MinZoom, int(h.MinZoom)),
			MaxZoom: zoomOr(v.MaxZoom, int(h.MaxZoom)),
		}
		for f := range v.Fields {
			l.Fields = append(l.Fields, f)
		}
		sort.Strings(l.Fields)
		layers = append(layers, l)
	}
	return layers
}

func zoomOr(z *float64, def int) int {
	if z == nil || *z < 0 || *z > MaxZoomLevel || *z != float64(int(*z)) {
		return def
	}
	return int(*z)
}

// safeLayerID accepts ids usable as a style source-layer: non-empty, short,
// valid UTF-8 and free of control characters.
func safeLayerID(id string) bool {
	if id == "" || len(id) > maxLayerIDBytes || !utf8.ValidString(id) {
		return false
	}
	return strings.IndexFunc(id, unicode.IsControl) < 0
}

// plainText converts possibly-HTML text to plain text: tags are removed,
// entities decoded, control characters dropped, whitespace collapsed and the
// result capped at maxRunes. MapLibre renders attribution as HTML, so the
// result must still be HTML-escaped before being placed in a style.
func plainText(s string, maxRunes int) string {
	s = strings.ToValidUTF8(s, "�")
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case inTag:
			inTag = r != '>'
		case r == '<':
			inTag = true
		default:
			b.WriteRune(r)
		}
	}
	s = html.UnescapeString(b.String())
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxRunes]))
	}
	return s
}
