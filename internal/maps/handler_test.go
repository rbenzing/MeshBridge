package maps

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func serve(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestHandlerTiles(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	vec, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(1, 2), archiveOpts{tileType: TileTypeMVT, tileComp: CompressionGzip})), "")
	if err != nil {
		t.Fatal(err)
	}
	png, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler("/api/maps") // trailing slash added

	rec := serve(h, "GET", "/api/maps/tile/"+vec.ID+"/2/1/3")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/vnd.mapbox-vector-tile" ||
		rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Content-Length") != strconv.Itoa(rec.Body.Len()) || !bytes.Equal(gunzip(t, rec.Body.Bytes()), tileBytes(2, 1, 3)) {
		t.Fatalf("vector tile: %d %v %x", rec.Code, rec.Header(), rec.Body.Bytes())
	}
	rec = serve(h, "GET", "/api/maps/tile/"+png.ID+"/1/1/0")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Content-Encoding") != "" ||
		!bytes.Equal(rec.Body.Bytes(), tileBytes(1, 1, 0)) {
		t.Fatalf("png tile: %d %v", rec.Code, rec.Header())
	}

	statuses := []struct {
		method, path string
		code         int
	}{
		{"GET", "/api/maps/tile/" + vec.ID + "/0/0/0", 400},           // below min zoom
		{"GET", "/api/maps/tile/" + vec.ID + "/3/0/0", 400},           // above max zoom
		{"GET", "/api/maps/tile/" + vec.ID + "/2/4/0", 400},           // x >= 2^z
		{"GET", "/api/maps/tile/" + vec.ID + "/2/-1/0", 400},          // malformed
		{"GET", "/api/maps/tile/" + vec.ID + "/2/1/0.png", 400},       // malformed
		{"GET", "/api/maps/tile/" + vec.ID + "/300/0/0", 400},         // z overflows uint8
		{"GET", "/api/maps/tile/" + vec.ID + "/2/99999999999/0", 400}, // overflows uint32
		{"GET", "/api/maps/tile/" + vec.ID + "/2//0", 400},
		{"GET", "/api/maps/tile/" + strings.Repeat("0", 32) + "/1/0/0", 404},
		{"GET", "/api/maps/tile/../1/0/0", 404},
		{"GET", "/api/maps/tile/" + vec.ID + "/1/0", 404},
		{"GET", "/api/maps/style/" + strings.Repeat("0", 32), 404},
		{"GET", "/api/maps/style/", 404},
		{"GET", "/api/maps/style/" + vec.ID + "," + png.ID, 200},
		{"GET", "/api/maps/style/" + vec.ID + "," + strings.Repeat("0", 32), 404},
		{"GET", "/api/maps/other", 404},
		{"GET", "/elsewhere/tile/" + vec.ID + "/1/0/0", 404},
		{"POST", "/api/maps/tile/" + vec.ID + "/1/0/0", 405},
		{"DELETE", "/api/maps/style/" + vec.ID, 405},
		{"HEAD", "/api/maps/style/" + vec.ID, 405},
	}
	for _, c := range statuses {
		if rec := serve(h, c.method, c.path); rec.Code != c.code {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.code)
		} else if c.code == 405 && rec.Header().Get("Allow") != "GET" {
			t.Errorf("405 without Allow header")
		}
	}

	// A tile inside the zoom range that the package does not contain is 204.
	sparse, err := s.ImportReader(bytes.NewReader(buildArchive(t, []testTile{{2, 0, 0, []byte("a")}, {2, 3, 3, []byte("b")}}, archiveOpts{})), "")
	if err != nil {
		t.Fatal(err)
	}
	rec = serve(h, "GET", "/api/maps/tile/"+sparse.ID+"/2/1/1")
	if rec.Code != 204 || rec.Body.Len() != 0 {
		t.Fatalf("missing tile: %d %q", rec.Code, rec.Body.String())
	}
}

// TestDecodedHandlerTiles covers the in-process (desktop WebView2) route: WebView2 does not apply
// Content-Encoding to responses the host supplies, so gzip tiles must arrive already decoded.
func TestDecodedHandlerTiles(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	vec, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(1, 2), archiveOpts{tileType: TileTypeMVT, tileComp: CompressionGzip})), "")
	if err != nil {
		t.Fatal(err)
	}
	png, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "")
	if err != nil {
		t.Fatal(err)
	}
	// Decodes to one byte past the cap; compresses to a few kilobytes, so the package itself is valid.
	bomb, err := s.ImportReader(bytes.NewReader(buildArchive(t, []testTile{{0, 0, 0, make([]byte, MaxDecodedTileBytes+1)}}, archiveOpts{tileType: TileTypeMVT, tileComp: CompressionGzip})), "")
	if err != nil {
		t.Fatal(err)
	}
	h := s.DecodedHandler("/maps/")

	rec := serve(h, "GET", "/maps/tile/"+vec.ID+"/2/1/3")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/vnd.mapbox-vector-tile" ||
		rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Content-Length") != strconv.Itoa(rec.Body.Len()) || !bytes.Equal(rec.Body.Bytes(), tileBytes(2, 1, 3)) {
		t.Fatalf("decoded vector tile: %d %v %x", rec.Code, rec.Header(), rec.Body.Bytes())
	}
	rec = serve(h, "GET", "/maps/tile/"+png.ID+"/1/1/0")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Content-Encoding") != "" ||
		!bytes.Equal(rec.Body.Bytes(), tileBytes(1, 1, 0)) {
		t.Fatalf("png tile: %d %v", rec.Code, rec.Header())
	}
	rec = serve(h, "GET", "/maps/tile/"+bomb.ID+"/0/0/0")
	if rec.Code != 500 || rec.Header().Get("Content-Encoding") != "" || strings.Contains(rec.Body.String(), "\x00\x00") {
		t.Fatalf("over-cap tile: %d %v (%d bytes)", rec.Code, rec.Header(), rec.Body.Len())
	}
	// The same routes and status codes as Handler.
	if rec := serve(h, "GET", "/maps/style/"+vec.ID); rec.Code != 200 {
		t.Fatalf("style: %d", rec.Code)
	}
	if rec := serve(h, "POST", "/maps/tile/"+vec.ID+"/1/0/0"); rec.Code != 405 {
		t.Fatalf("POST: %d", rec.Code)
	}
}

// urlPattern finds absolute and scheme-relative URLs in a style document.
var urlPattern = regexp.MustCompile(`(?:[a-zA-Z][a-zA-Z0-9+.-]*:)?//[^"\s]*`)

func TestHandlerStyles(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	xss := `{"name":"<img src=x onerror=alert(1)>Evil","attribution":"<script>alert('x')</script><a href=\"javascript:alert(1)\" onclick=\"steal()\">&copy; OSM &amp; \"friends\"</a> &lt;b&gt;","vector_layers":[{"id":"water"},{"id":"roads"},{"id":"water"}]}`
	vec, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 2), archiveOpts{tileType: TileTypeMVT, meta: xss})), "")
	if err != nil {
		t.Fatal(err)
	}
	ras, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 2), archiveOpts{})), "Imagery")
	if err != nil {
		t.Fatal(err)
	}
	if vec.Name != "Evil" || vec.Attribution != `alert('x')© OSM & "friends" <b>` {
		t.Fatalf("sanitized package = %q / %q", vec.Name, vec.Attribution)
	}

	h := s.Handler("/maps/")
	get := func(id string) map[string]any {
		t.Helper()
		req := httptest.NewRequest("GET", "/maps/style/"+id, nil)
		req.Host = "wails.localhost"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("style %s: %d %v", id, rec.Code, rec.Header())
		}
		body := rec.Body.String()
		for _, banned := range []string{"glyphs", "sprite", `"symbol"`, "<", ">", "javascript:"} {
			if strings.Contains(body, banned) {
				t.Errorf("style contains %q: %s", banned, body)
			}
		}
		tileURL := "//wails.localhost/maps/tile/" + id + "/{z}/{x}/{y}"
		for _, u := range urlPattern.FindAllString(body, -1) {
			if u != tileURL {
				t.Errorf("style references %q; only %q is allowed", u, tileURL)
			}
		}
		var style map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &style); err != nil {
			t.Fatalf("style is not JSON: %v", err)
		}
		return style
	}

	style := get(vec.ID)
	src := style["sources"].(map[string]any)["package"].(map[string]any)
	if style["version"].(float64) != 8 || src["type"] != "vector" || src["minzoom"].(float64) != 0 || src["maxzoom"].(float64) != 2 {
		t.Fatalf("vector style = %v", style)
	}
	if got := src["attribution"]; got != `alert(&#39;x&#39;)© OSM &amp; &#34;friends&#34; &lt;b&gt;` {
		t.Fatalf("attribution = %q", got)
	}
	if !jsonEqual(src["bounds"], []any{-180.0, -85.0, 180.0, 85.0}) {
		t.Fatalf("bounds = %v", src["bounds"])
	}
	layers := style["layers"].([]any)
	var ids []string
	for _, l := range layers {
		ids = append(ids, l.(map[string]any)["id"].(string))
	}
	if strings.Join(ids, ",") != "background,water-fill,water-line,water-circle,roads-fill,roads-line,roads-circle" {
		t.Fatalf("layers = %v", ids)
	}
	fill := layers[1].(map[string]any)
	if fill["type"] != "fill" || fill["source"] != "package" || fill["source-layer"] != "water" ||
		!jsonEqual(fill["filter"], []any{"match", []any{"geometry-type"}, []any{"Polygon", "MultiPolygon"}, true, false}) ||
		fill["paint"].(map[string]any)["fill-opacity"].(float64) != 0.6 {
		t.Fatalf("fill layer = %v", fill)
	}
	if layers[3].(map[string]any)["paint"].(map[string]any)["circle-radius"].(float64) != 2 {
		t.Fatalf("circle layer = %v", layers[3])
	}

	style = get(ras.ID)
	src = style["sources"].(map[string]any)["package"].(map[string]any)
	layers = style["layers"].([]any)
	if src["type"] != "raster" || src["tileSize"].(float64) != 256 || len(layers) != 2 ||
		layers[0].(map[string]any)["paint"].(map[string]any)["background-color"] != "#dfe4e8" ||
		layers[1].(map[string]any)["type"] != "raster" || style["name"] != "Imagery" {
		t.Fatalf("raster style = %v", style)
	}

	// Styles are deterministic.
	tileURL := func(id string) string { return "http://h/" + id + "/{z}/{x}/{y}" }
	a, _ := s.Style([]string{vec.ID, ras.ID}, tileURL)
	b, _ := s.Style([]string{ras.ID, vec.ID, ras.ID}, tileURL)
	if len(a) == 0 || !bytes.Equal(a, b) {
		t.Fatal("style output is not deterministic")
	}

	// The tile URL is scheme-relative whatever the request scheme: the page's
	// own scheme (http, https or a custom Wails scheme) applies.
	req := httptest.NewRequest("GET", "/maps/style/"+ras.ID, nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"//example.com/maps/tile/`+ras.ID+`/{z}/{x}/{y}"`) || strings.Contains(rec.Body.String(), "http") {
		t.Fatalf("TLS style: %s", rec.Body.String())
	}
}

func TestStyleCapsVectorLayers(t *testing.T) {
	var layers []VectorLayer
	for i := 0; i < 100; i++ {
		layers = append(layers, VectorLayer{ID: "l" + strconv.Itoa(i)})
	}
	b, err := buildStyle([]stylePart{{Package{Kind: "vector", Bounds: [4]float64{0, 0, 0, 0}}, Metadata{VectorLayers: layers}, "http://h/{z}/{x}/{y}"}})
	if err != nil {
		t.Fatal(err)
	}
	var style struct {
		Sources map[string]map[string]any
		Layers  []any
	}
	if err := json.Unmarshal(b, &style); err != nil {
		t.Fatal(err)
	}
	if len(style.Layers) != 1+3*maxStyleLayers {
		t.Fatalf("%d layers", len(style.Layers))
	}
	if _, ok := style.Sources["package"]["bounds"]; ok {
		t.Fatal("degenerate bounds were included")
	}
	if _, ok := style.Sources["package"]["attribution"]; ok {
		t.Fatal("empty attribution was included")
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
