package application

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type obsHarness struct {
	t *testing.T
	a *Application
	b *Bridge
}

func (h obsHarness) call(route, radio, body string, out any) error {
	h.t.Helper()
	r, e := h.b.Request(route, radio, body)
	if e == nil && out != nil {
		if e = json.Unmarshal([]byte(r), out); e != nil {
			h.t.Fatal(route, e)
		}
	}
	return e
}

func (h obsHarness) must(route, radio, body string, out any) {
	h.t.Helper()
	if e := h.call(route, radio, body, out); e != nil {
		h.t.Fatal(route, e)
	}
}

func (h obsHarness) fails(route, radio, body, want string) {
	h.t.Helper()
	if e := h.call(route, radio, body, nil); e == nil || !strings.Contains(e.Error(), want) {
		h.t.Fatalf("%s %s: want error %q, got %v", route, body, want, e)
	}
}

func (h obsHarness) connect(radio, protocol, address string) {
	h.t.Helper()
	if radio != "default" {
		h.must("radios/add", "", `{"id":"`+radio+`"}`, nil)
	}
	h.must("connect", radio, `{"kind":"simulator","protocol":"`+protocol+`","address":"`+address+`"}`, nil)
	until := time.Now().Add(10 * time.Second)
	for {
		var s struct {
			Ready bool `json:"ready"`
		}
		h.must("state", radio, "", &s)
		if s.Ready {
			return
		}
		if time.Now().After(until) {
			h.t.Fatal(radio, "not ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type node struct {
	Node     string   `json:"node"`
	Firmware string   `json:"firmware"`
	Name     string   `json:"name"`
	Battery  *float64 `json:"battery"`
	SNR      *float64 `json:"snr"`
	RSSI     *float64 `json:"rssi"`
	Hops     *int     `json:"hops"`
	Stale    bool     `json:"stale"`
	Position *struct {
		Lat, Lon      float64
		Source        string
		PrecisionBits *int
	} `json:"position"`
}

// waitNodes polls until cond holds; ingestion is asynchronous.
func (h obsHarness) waitNodes(radio string, cond func(map[string]node) bool) map[string]node {
	h.t.Helper()
	until := time.Now().Add(10 * time.Second)
	for {
		var list []node
		h.must("observe/nodes", radio, "", &list)
		m := map[string]node{}
		for _, n := range list {
			m[n.Node] = n
		}
		if cond(m) {
			return m
		}
		if time.Now().After(until) {
			h.t.Fatalf("%s nodes: %+v", radio, list)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

const (
	mtLocal   = "!12345678"
	mtPeer    = "!87654321"
	mtChatty  = "!13572468"
	mtDistant = "!0d15ea5e"
	mcPeer    = "2222222222222222222222222222222222222222222222222222222222222222"
	mcSelf    = "1111111111111111111111111111111111111111111111111111111111111111"
)

func TestObservationsEndToEnd(t *testing.T) {
	d := t.TempDir()
	a, err := Open(filepath.Join(d, "messages.json"), filepath.Join(d, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	h := obsHarness{t, a, b}
	h.connect("mt", "meshtastic", "observe-e2e")
	h.connect("mc", "meshcore", "")

	nodes := h.waitNodes("mt", func(m map[string]node) bool {
		p, d := m[mtPeer], m[mtDistant]
		return p.Position != nil && p.Battery != nil && d.Position != nil && d.Position.Lon < 0
	})
	peer := nodes[mtPeer]
	if peer.Name != "Demo peer" || peer.Position.Source != "self-report" || *peer.Battery != 87 || *peer.SNR != 6.25 || *peer.RSSI != -71 || *peer.Hops != 0 || peer.Stale {
		t.Fatalf("peer: %+v", peer)
	}
	if dist := nodes[mtDistant]; dist.Position.Lon != -179.95 || *dist.Position.PrecisionBits != 13 || *dist.Hops != 3 {
		t.Fatalf("distant: %+v %+v", dist, dist.Position)
	}
	if c := nodes[mtChatty]; c.Position != nil {
		t.Fatal("invalid (95°) and unset (0/0) positions must be rejected:", c.Position)
	}
	var stats struct{ Rejected int }
	h.must("observe/stats", "mt", "", &stats)
	if stats.Rejected < 2 {
		t.Fatal("rejections not counted:", stats)
	}
	var trail []struct{ Lat, Lon float64 }
	h.must("observe/positions?node="+mtDistant, "mt", "", &trail)
	if len(trail) != 2 || trail[0].Lon != 179.95 || trail[1].Lon != -179.95 {
		t.Fatal("dateline trail:", trail)
	}
	h.fails("observe/positions", "mt", "", "node required")
	h.fails("observe/positions?node="+mtDistant+"&from=yesterday", "mt", "", "RFC 3339")
	h.fails("observe/nodes?limit=-1", "mt", "", "invalid limit")

	var metrics []struct {
		Metric, Unit string
		Count        int
	}
	h.must("observe/telemetry/metrics?node="+mtPeer, "mt", "", &metrics)
	names := map[string]string{}
	for _, m := range metrics {
		names[m.Metric] = m.Unit
	}
	if names["device.battery_level"] != "%" || names["device.voltage"] != "V" || names["radio.rx_rssi"] != "dBm" || names["environment.temperature"] != "" {
		t.Fatal(metrics)
	}
	var series struct {
		Unit   string
		Points []struct{ V float64 }
	}
	h.must("observe/telemetry?node="+mtChatty+"&metric=environment.temperature", "mt", "", &series)
	if series.Unit != "°C" || len(series.Points) != 1 || series.Points[0].V != 21.5 {
		t.Fatal(series)
	}

	// Traceroute: confirmation, identity, success, rate limit, MeshCore refusal.
	h.fails("observe/traceroute", "mt", `{"identity":"`+mtLocal+`","node":"`+mtDistant+`"}`, "confirmation")
	h.fails("observe/traceroute", "mt", `{"identity":"!00000001","node":"`+mtDistant+`","confirm":true}`, "identity")
	h.fails("observe/traceroute", "mt", `{"identity":"`+mtLocal+`","node":"`+mtLocal+`","confirm":true}`, "local node")
	var route struct {
		Route []struct {
			Node string
			SNR  *float64
		}
		Back       []struct{ Node string }
		DurationMs int64
	}
	h.must("observe/traceroute", "mt", `{"identity":"`+mtLocal+`","node":"`+mtDistant+`","confirm":true}`, &route)
	if len(route.Route) != 4 || route.Route[0].Node != mtLocal || route.Route[1].Node != mtPeer || *route.Route[1].SNR != 6.5 ||
		route.Route[3].Node != mtDistant || route.Route[3].SNR != nil || len(route.Back) != 4 || route.Back[3].Node != mtLocal {
		t.Fatalf("route: %+v", route)
	}
	// The page reads both right after the answer, so they must be stored by then.
	var storedRoutes []struct{ Node string }
	var storedLinks []struct{ Kind string }
	h.must("observe/routes?node="+mtDistant, "mt", "", &storedRoutes)
	h.must("observe/links", "mt", "", &storedLinks)
	if len(storedRoutes) != 1 || !slices.Contains(storedLinks, struct{ Kind string }{"traceroute"}) {
		t.Fatalf("traceroute answered before it was stored: routes %v, links %v", storedRoutes, storedLinks)
	}
	h.fails("observe/traceroute", "mt", `{"identity":"`+mtLocal+`","node":"`+mtPeer+`","confirm":true}`, "rate limit")
	// Name request: confirmation, identity, a node with and one without a key, rate limit, MeshCore refusal.
	h.fails("meshtastic/request-user", "mt", `{"identity":"`+mtLocal+`","node":"`+mtPeer+`"}`, "confirmation")
	h.fails("meshtastic/request-user", "mt", `{"identity":"!00000001","node":"`+mtPeer+`","confirm":true}`, "identity")
	h.fails("meshtastic/request-user", "mt", `{"identity":"`+mtLocal+`","node":"`+mtLocal+`","confirm":true}`, "local node")
	h.fails("meshtastic/request-user", "mc", `{"identity":"`+mcSelf+`","node":"`+mcPeer+`","confirm":true}`, "not synchronized")
	var user struct {
		Answered, HasKey bool
		Name             string
	}
	h.must("meshtastic/request-user", "mt", `{"identity":"`+mtLocal+`","node":"`+mtPeer+`","confirm":true}`, &user)
	if !user.Answered || user.Name != "Demo peer" || !user.HasKey {
		t.Fatal(user)
	}
	h.fails("meshtastic/request-user", "mt", `{"identity":"`+mtLocal+`","node":"`+mtDistant+`","confirm":true}`, "rate limit")
	h.fails("observe/traceroute", "mc", `{"identity":"`+mtLocal+`","node":"`+mcPeer+`","confirm":true}`, "identity")
	// The default MeshCore simulator saves no repeater: a chat contact cannot be traced.
	h.fails("observe/traceroute", "mc", `{"identity":"`+mcSelf+`","node":"`+mcPeer+`","confirm":true}`, "repeater")
	// Companion self telemetry (meshcore/telemetry) is recorded for the companion's own node.
	h.must("meshcore/telemetry", "mc", "", nil)
	deadline := time.Now().Add(5 * time.Second)
	for {
		var self []struct{ Metric, Unit string }
		h.must("observe/telemetry/metrics?node="+mcSelf, "mc", "", &self)
		if len(self) == 2 && self[0].Metric == "lpp.1.temperature" && self[1].Unit == "V" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("self telemetry:", self)
		}
		time.Sleep(50 * time.Millisecond)
	}

	var links []struct {
		A, B, Kind, Source string
		Confirmed          bool
	}
	until := time.Now().Add(5 * time.Second)
	for {
		h.must("observe/links", "mt", "", &links)
		kinds := map[string]int{}
		for _, l := range links {
			kinds[l.Kind]++
			if l.Kind == "neighbor" && (!l.Confirmed || l.B != mtPeer || l.Source != "self-report") {
				t.Fatal(l)
			}
		}
		if kinds["neighbor"] == 2 && kinds["traceroute"] == 6 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("links:", links)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var routes []struct{ Node string }
	h.must("observe/routes?node="+mtDistant, "mt", "", &routes)
	if len(routes) != 1 {
		t.Fatal(routes)
	}

	// MeshCore: advert position and directly heard RX log, separate from mt.
	core := h.waitNodes("mc", func(m map[string]node) bool { return m[mcPeer].RSSI != nil && m[mcPeer].Position != nil })
	if p := core[mcPeer]; p.Firmware != "meshcore" || p.Position.Source != "advert" || *p.RSSI != -68 || *p.SNR != 7.25 || *p.Hops != 0 {
		t.Fatalf("meshcore peer: %+v", p)
	}
	for k := range core {
		if strings.HasPrefix(k, "!") {
			t.Fatal("Meshtastic node in MeshCore radio:", k)
		}
	}
	for k := range h.waitNodes("mt", func(map[string]node) bool { return true }) {
		if !strings.HasPrefix(k, "!") {
			t.Fatal("MeshCore node in Meshtastic radio:", k)
		}
	}

	// Export, retention and deletion.
	var x struct{ Filename, Mime, Content string }
	h.must("observe/export", "mt", `{"format":"geojson","kind":"nodes","includeLocation":false}`, &x)
	if x.Mime != "application/geo+json" || strings.Contains(x.Content, "-81.862") || !strings.Contains(x.Content, `"geometry":null`) {
		t.Fatal(x)
	}
	h.must("observe/export", "mt", `{"format":"kml","kind":"positions","includeLocation":true}`, &x)
	if !strings.Contains(x.Content, "-179.95") {
		t.Fatal(x.Content)
	}
	h.fails("observe/export", "mt", `{"format":"csv","kind":"positions"}`, "includeLocation")
	var ret struct{ PositionDays, MaxRowsPerRadio int }
	h.must("observe/retention", "mt", "", &ret)
	h.must("observe/retention/set", "mt", `{"positionDays":7,"telemetryDays":7,"linkDays":7,"maxRowsPerRadio":5000}`, &ret)
	if ret.PositionDays != 7 || ret.MaxRowsPerRadio != 5000 {
		t.Fatal(ret)
	}
	h.fails("observe/retention/set", "mt", `{"positionDays":0,"telemetryDays":7,"linkDays":7,"maxRowsPerRadio":5000}`, "1–3650")
	h.fails("observe/delete", "mt", `{"node":"`+mtChatty+`"}`, "confirmation")
	var del struct{ Deleted int }
	h.must("observe/delete", "mt", `{"node":"`+mtChatty+`","confirm":true}`, &del)
	if del.Deleted == 0 {
		t.Fatal("nothing deleted")
	}
	h.fails("observe/delete", "mt", `{"confirm":true}`, "exactly one")
	h.must("observe/delete", "mc", `{"all":true,"confirm":true}`, &del)
	if n := h.waitNodes("mt", func(map[string]node) bool { return true }); len(n) == 0 {
		t.Fatal("deleting mc removed mt")
	}
}

func TestMapPackagesEndToEnd(t *testing.T) {
	d := t.TempDir()
	// A package file the index does not list is reported, not served or deleted.
	if err := os.MkdirAll(filepath.Join(d, "maps"), 0700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "maps", "stray.pmtiles"), []byte("x"), 0600)
	a, err := Open(filepath.Join(d, "messages.json"), filepath.Join(d, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	h := obsHarness{t, a, b}
	var list []struct{ ID, Kind, Format, Attribution string }
	h.must("maps/packages", "", "", &list)
	if len(list) != 0 {
		t.Fatal(list)
	}
	var problems []string
	h.must("maps/problems", "", "", &problems)
	if len(problems) != 1 || !strings.Contains(problems[0], "stray.pmtiles is not in the index") || strings.Contains(problems[0], d) {
		t.Fatal("problems:", problems)
	}
	fixture := filepath.Join("..", "maps", "testdata", "test_fixture_1.pmtiles")
	p, err := a.ImportMapPackage(fixture, "Fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.ImportMapPackage(filepath.Join(d, "missing.pmtiles"), ""); err == nil {
		t.Fatal("missing file imported")
	}
	bad := filepath.Join(d, "bad.pmtiles")
	os.WriteFile(bad, []byte("PMTiles\x03 truncated"), 0600)
	if _, err = a.ImportMapPackage(bad, ""); err == nil {
		t.Fatal("truncated package imported")
	}
	h.must("maps/packages", "", "", &list)
	if len(list) != 1 || list[0].ID != p.ID || list[0].Kind != "vector" || list[0].Format != "mvt" {
		t.Fatal(list)
	}
	h.fails("maps/import", "", `{}`, "unsupported desktop operation")

	// Desktop AssetServer handler: the fixture's gzip tiles are served decoded, because WebView2 does not apply
	// Content-Encoding to host-supplied responses (MapLibre would get gzip bytes it cannot parse).
	w := httptest.NewRecorder()
	a.MapHandler().ServeHTTP(w, httptest.NewRequest("GET", "http://wails.localhost/maps/tile/"+p.ID+"/0/0/0", nil))
	if b := w.Body.Bytes(); w.Code != 200 || w.Header().Get("Content-Type") != "application/vnd.mapbox-vector-tile" || w.Header().Get("Content-Encoding") != "" ||
		len(b) < 2 || (b[0] == 0x1f && b[1] == 0x8b) {
		t.Fatal(w.Code, w.Header(), len(b))
	}
	w = httptest.NewRecorder()
	a.MapHandler().ServeHTTP(w, httptest.NewRequest("GET", "http://wails.localhost/maps/style/"+p.ID, nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"//wails.localhost/maps/tile/`+p.ID+`/{z}/{x}/{y}"`) || strings.Contains(w.Body.String(), "glyphs") {
		t.Fatal(w.Code, w.Body.String())
	}

	// Browser host: token required; upload streamed as octet-stream.
	const token, host = "t0ken", "127.0.0.1:9"
	api := a.Handler(token, host)
	req := func(method, path, ctype string, body []byte, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, bytes.NewReader(body))
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		if auth {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	if w = req("GET", "/api/maps/tile/"+p.ID+"/0/0/0", "", nil, false); w.Code != http.StatusUnauthorized {
		t.Fatal("tile served without token:", w.Code)
	}
	if w = req("GET", "/api/maps/tile/"+p.ID+"/0/0/0", "", nil, true); w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal(w.Code)
	}
	if w = req("GET", "/api/maps/tile/"+p.ID+"/1/5/0", "", nil, true); w.Code != 400 {
		t.Fatal("out-of-range tile:", w.Code)
	}
	if w = req("GET", "/api/maps/style/"+p.ID, "", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), `"//`+host+"/api/maps/tile/") {
		t.Fatal(w.Code, w.Body.String())
	}
	raw, _ := os.ReadFile(fixture)
	if w = req("POST", "/api/maps/import?name=Upload", "application/json", raw, true); w.Code != 400 {
		t.Fatal("non-octet upload accepted:", w.Code)
	}
	if w = req("POST", "/api/maps/import?name=Upload", "application/octet-stream", raw[:200], true); w.Code != 400 {
		t.Fatal("truncated upload accepted:", w.Code)
	}
	if w = req("POST", "/api/maps/import?name=Upload", "application/octet-stream", raw, true); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Upload"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	h.fails("maps/delete", "", `{"id":"`+p.ID+`"}`, "confirmation")
	h.must("maps/delete", "", `{"id":"`+p.ID+`","confirm":true}`, nil)
	h.fails("maps/delete", "", `{"id":"`+p.ID+`","confirm":true}`, "")
	h.must("maps/packages", "", "", &list)
	if len(list) != 1 || list[0].ID == p.ID {
		t.Fatal(list)
	}
}
