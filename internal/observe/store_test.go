package observe

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

func openTest(t *testing.T) (*Store, string, *clock) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "observations.sqlite3")
	c := &clock{t: t0}
	s, e := open(path, c.now)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s, path, c
}

func pos(node string, lat, lon float64, at time.Time) PositionObs {
	return PositionObs{Node: node, Position: Position{Lat: lat, Lon: lon, ObservedAt: at, Source: SourceSelfReport}}
}

func ingest(s *Store, b Batch) {
	if b.Radio == "" {
		b.Radio = "r1"
	}
	if b.Firmware == "" {
		b.Firmware = "meshtastic"
	}
	if b.Received.IsZero() {
		b.Received = t0
	}
	s.Ingest(b)
	s.Flush()
}

func TestSchemaLifecycle(t *testing.T) {
	s, path, _ := openTest(t)
	ingest(s, Batch{Nodes: []NodeObs{{Node: "!00000001", Name: "Alpha", Heard: t0}}})
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	// Reopen with the same key.
	s2, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	if n, _ := s2.Nodes("r1", "", 0); len(n) != 1 || n[0].Name != "Alpha" {
		t.Fatal(n)
	}
	s2.Close()

	// Missing key: refused, never replaced.
	key, _ := os.ReadFile(path + ".key")
	os.Remove(path + ".key")
	if _, e = Open(path); e == nil {
		t.Fatal("opened without key")
	}
	if _, e = os.Stat(path + ".key"); !os.IsNotExist(e) {
		t.Fatal("key recreated for an existing database")
	}
	// Wrong key: a key from another database.
	other := filepath.Join(t.TempDir(), "other.sqlite3")
	o, e := Open(other)
	if e != nil {
		t.Fatal(e)
	}
	o.Close()
	wrong, _ := os.ReadFile(other + ".key")
	os.WriteFile(path+".key", wrong, 0600)
	if _, e = Open(path); e == nil || !strings.Contains(e.Error(), "key does not match") {
		t.Fatal("wrong key accepted:", e)
	}
	os.WriteFile(path+".key", key, 0600)

	// Newer schema version: refused.
	db, _ := storage.OpenDatabase(path)
	db.Transaction(func(tx *storage.Tx) error { return tx.Exec(`UPDATE observe_schema SET version=2`) })
	db.Close()
	if _, e = Open(path); e == nil || !strings.Contains(e.Error(), "newer MeshBridge") {
		t.Fatal("newer schema accepted:", e)
	}

	// Another store's database: refused.
	foreign := filepath.Join(t.TempDir(), "foreign.sqlite3")
	db, _ = storage.OpenDatabase(foreign)
	db.Transaction(func(tx *storage.Tx) error { return tx.Exec(`CREATE TABLE messages(id TEXT)`) })
	db.Close()
	if _, e = Open(foreign); e == nil || !strings.Contains(e.Error(), "not an observation database") {
		t.Fatal("foreign database accepted:", e)
	}
	// A key without its database: refused (do not pair a stray key with a new store).
	stray := filepath.Join(t.TempDir(), "stray.sqlite3")
	os.WriteFile(stray+".key", key, 0600)
	if _, e = Open(stray); e == nil {
		t.Fatal("stray key adopted")
	}
}

func TestPositionValidation(t *testing.T) {
	p := func(lat, lon float64) Position {
		return Position{Lat: lat, Lon: lon, ObservedAt: t0, Source: SourceSelfReport}
	}
	alt := math.NaN()
	bits := uint32(0)
	bad := []Position{p(math.NaN(), 1), p(1, math.Inf(1)), p(90.0001, 1), p(-90.5, 1), p(1, 180.01), p(1, -181), p(0, 0),
		{Lat: 1, Lon: 1, ObservedAt: t0, Source: "guess"}, {Lat: 1, Lon: 1, Source: SourceAdvert},
		{Lat: 1, Lon: 1, ObservedAt: t0, Source: SourceAdvert, Alt: &alt}, {Lat: 1, Lon: 1, ObservedAt: t0, Source: SourceAdvert, PrecisionBits: &bits}}
	for _, v := range bad {
		if ValidatePosition(v) == nil {
			t.Fatalf("accepted %+v", v)
		}
	}
	for _, v := range []Position{p(90, 0), p(-90, 45), p(0, 180), p(0, -180), p(-16.5, 179.99999), p(0, 0.0000001)} {
		if e := ValidatePosition(v); e != nil {
			t.Fatal(v, e)
		}
	}
	s, _, _ := openTest(t)
	ingest(s, Batch{Positions: []PositionObs{pos("!00000001", 91, 0, t0), pos("!00000001", math.NaN(), 0, t0), pos("!00000001", 0, 0, t0),
		pos("!00000001", 10, 10, t0.Add(time.Hour)), pos("!00000001", 90, 180, t0)}})
	got, _ := s.Positions("r1", "!00000001", time.Time{}, time.Time{}, 0)
	if len(got) != 1 || got[0].Lat != 90 || got[0].Lon != 180 {
		t.Fatal("only the pole/antimeridian position is valid:", got)
	}
	if st := s.Stats(); st.Rejected != 4 {
		t.Fatal("rejections not counted:", st)
	}
}

func TestDuplicatesAndOutOfOrder(t *testing.T) {
	s, _, _ := openTest(t)
	newer, older := pos("!00000001", 10, 20, t0.Add(-time.Minute)), pos("!00000001", 11, 21, t0.Add(-time.Hour))
	ingest(s, Batch{Positions: []PositionObs{newer}, Nodes: []NodeObs{{Node: "!00000001", Name: "New name", Heard: t0.Add(-time.Minute)}}})
	// The same packet heard again, then an older position and name arriving late.
	ingest(s, Batch{Positions: []PositionObs{newer}})
	ingest(s, Batch{Positions: []PositionObs{older}, Nodes: []NodeObs{{Node: "!00000001", Name: "Old name", Heard: t0.Add(-time.Hour)}}})
	trail, _ := s.Positions("r1", "!00000001", time.Time{}, time.Time{}, 0)
	if len(trail) != 2 || !trail[0].ObservedAt.Equal(older.ObservedAt) || !trail[1].ObservedAt.Equal(newer.ObservedAt) {
		t.Fatal("trail must hold each observation once, oldest first:", trail)
	}
	n, _ := s.Nodes("r1", "", 0)
	if len(n) != 1 || n[0].Position.Lat != 10 || n[0].Name != "New name" || !n[0].LastHeard.Equal(t0.Add(-time.Minute)) {
		t.Fatal("late data overwrote newer data:", n)
	}
	// Telemetry duplicates collapse; a value is absent unless reported.
	x := Sample{Node: "!00000001", Metric: "device.voltage", Unit: "V", T: t0, V: 4.1, Source: SourceSelfReport}
	ingest(s, Batch{Samples: []Sample{x, x}})
	ingest(s, Batch{Samples: []Sample{x}})
	m, _ := s.Metrics("r1", "!00000001")
	if len(m) != 1 || m[0].Count != 1 || m[0].Unit != "V" {
		t.Fatal(m)
	}
	if n, _ = s.Nodes("r1", "", 0); n[0].Battery != nil || n[0].Voltage == nil || *n[0].Voltage != 4.1 {
		t.Fatal("battery must stay absent:", n[0])
	}
	if ser, _ := s.Series("r1", "!00000001", "device.battery_level", time.Time{}, time.Time{}, 0); len(ser.Points) != 0 {
		t.Fatal("absent metric returned points:", ser)
	}
}

func TestStaleAndSearch(t *testing.T) {
	s, _, c := openTest(t)
	ingest(s, Batch{Nodes: []NodeObs{{Node: "!0000000a", Name: "Fresh", ShortName: "FR", Heard: t0.Add(-time.Minute)},
		{Node: "!0000000b", Name: "Old", Heard: t0.Add(-3 * time.Hour)}, {Node: "!0000000c", Name: "Never"}}})
	n, _ := s.Nodes("r1", "", 0)
	if len(n) != 3 || n[0].Node != "!0000000a" || n[0].Stale || !n[1].Stale || !n[2].Stale {
		t.Fatal(n)
	}
	if n, _ = s.Nodes("r1", "fr", 0); len(n) != 1 || n[0].Name != "Fresh" {
		t.Fatal(n)
	}
	if n, _ = s.Nodes("r1", "", 1); len(n) != 1 {
		t.Fatal("limit ignored")
	}
	c.set(t0.Add(3 * time.Hour))
	if n, _ = s.Nodes("r1", "fresh", 0); !n[0].Stale {
		t.Fatal("not stale after 3 h")
	}
	// A device clock ahead of the receive time is clamped, never in the future.
	ingest(s, Batch{Nodes: []NodeObs{{Node: "!0000000d", Heard: t0.Add(time.Hour)}}})
	if n, _ = s.Nodes("r1", "!0000000d", 0); !n[0].LastHeard.Equal(t0) {
		t.Fatal(n[0].LastHeard)
	}
}

func TestMultiRadioSeparation(t *testing.T) {
	s, _, _ := openTest(t)
	snr := 5.0
	ingest(s, Batch{Radio: "a", Nodes: []NodeObs{{Node: "!00000001", Name: "Seen by A", Heard: t0}}, Positions: []PositionObs{pos("!00000001", 1, 1, t0)},
		Links:   []Link{{A: "!00000001", B: "!00000002", Kind: KindNeighbor, SNR: &snr, ObservedAt: t0, Source: SourceSelfReport, Confirmed: true}},
		Samples: []Sample{{Node: "!00000001", Metric: "device.voltage", T: t0, V: 4, Source: SourceSelfReport}},
		Routes:  []Route{{Node: "!00000001", Route: []Hop{{Node: "!00000002"}, {Node: "!00000001"}}, ObservedAt: t0}}})
	ingest(s, Batch{Radio: "b", Nodes: []NodeObs{{Node: "!00000001", Name: "Seen by B", Heard: t0}}})
	a, _ := s.Nodes("a", "", 0)
	b, _ := s.Nodes("b", "", 0)
	if len(a) != 1 || a[0].Name != "Seen by A" || len(b) != 1 || b[0].Name != "Seen by B" || b[0].Position != nil {
		t.Fatal(a, b)
	}
	if p, _ := s.Positions("b", "!00000001", time.Time{}, time.Time{}, 0); len(p) != 0 {
		t.Fatal("positions leaked")
	}
	if l, _ := s.Links("b", time.Time{}, time.Time{}, 0); len(l) != 0 {
		t.Fatal("links leaked")
	}
	if m, _ := s.Metrics("b", "!00000001"); len(m) != 0 {
		t.Fatal("telemetry leaked")
	}
	if r, _ := s.Routes("b", "!00000001", time.Time{}, time.Time{}, 0); len(r) != 0 {
		t.Fatal("routes leaked")
	}
	if n, _ := s.Delete("b", "", true); n != 1 {
		t.Fatal("deleted", n)
	}
	if a, _ = s.Nodes("a", "", 0); len(a) != 1 {
		t.Fatal("deleting radio b removed radio a's data")
	}
}

func TestLinks(t *testing.T) {
	s, _, _ := openTest(t)
	snr1, snr2 := 1.0, 2.0
	l := func(snr *float64, at time.Time) Link {
		return Link{A: "!00000001", B: "!00000002", Kind: KindNeighbor, SNR: snr, ObservedAt: at, Source: SourceSelfReport, Confirmed: true}
	}
	ingest(s, Batch{Links: []Link{l(&snr1, t0.Add(-time.Hour)), l(&snr2, t0),
		{A: "self", B: "hash:ab", Kind: KindRoutePath, ObservedAt: t0, Source: SourceAdvert, Confirmed: true},
		{A: "x", B: "x", Kind: KindNeighbor, ObservedAt: t0}, {A: "x", B: "y", Kind: "inferred", ObservedAt: t0}}})
	ingest(s, Batch{Links: []Link{{A: "self", B: "hash:ab", Kind: KindRoutePath, ObservedAt: t0.Add(time.Second), Source: SourceAdvert}}})
	got, _ := s.Links("r1", time.Time{}, time.Time{}, 0)
	if len(got) != 2 {
		t.Fatal(got)
	}
	for _, v := range got {
		switch v.Kind {
		case KindNeighbor:
			if *v.SNR != 2 || !v.Confirmed {
				t.Fatal("newest neighbor observation expected:", v)
			}
		case KindRoutePath:
			if v.Confirmed || !v.ObservedAt.Equal(t0.Add(time.Second)) {
				t.Fatal("route-path must be unconfirmed and refreshed in place:", v)
			}
		}
	}
	if got, _ = s.Links("r1", t0.Add(-2*time.Hour), t0.Add(-30*time.Minute), 0); len(got) != 1 || *got[0].SNR != 1 {
		t.Fatal("window not applied:", got)
	}
	if _, e := s.Links("r1", t0, t0.Add(-time.Hour), 0); e == nil {
		t.Fatal("inverted window accepted")
	}
	if n, _ := s.Delete("r1", "!00000002", false); n != 2 {
		t.Fatal("node delete removed", n)
	}
	if got, _ = s.Links("r1", time.Time{}, time.Time{}, 0); len(got) != 1 || got[0].Kind != KindRoutePath {
		t.Fatal(got)
	}
	if _, e := s.Delete("r1", "", false); e == nil {
		t.Fatal("delete without scope accepted")
	}
}

func TestRetention(t *testing.T) {
	s, path, c := openTest(t)
	if r := s.Retention(); r != DefaultRetention {
		t.Fatal(r)
	}
	for _, bad := range []Retention{{0, 1, 1, 1000}, {1, 3651, 1, 1000}, {1, 1, 1, 999}, {1, 1, 1, 2000001}} {
		if _, e := s.SetRetention(bad); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	var batch Batch
	for i := 0; i < 1500; i++ {
		at := t0.Add(-time.Duration(i) * time.Hour)
		batch.Positions = append(batch.Positions, pos("!00000001", 1, float64(i)/100, at))
		batch.Samples = append(batch.Samples, Sample{Node: "!00000001", Metric: "device.voltage", T: at, V: 4, Source: SourceSelfReport})
		if len(batch.Positions) == 250 {
			ingest(s, batch)
			batch = Batch{}
		}
	}
	if _, e := s.SetRetention(Retention{PositionDays: 10, TelemetryDays: 50, LinkDays: 1, MaxRowsPerRadio: 1000}); e != nil {
		t.Fatal(e)
	}
	p, _ := s.Positions("r1", "!00000001", time.Time{}, time.Time{}, MaxPositions)
	if len(p) != 241 || p[0].ObservedAt.Before(t0.Add(-240*time.Hour)) {
		t.Fatal("position age limit:", len(p))
	}
	m, _ := s.Metrics("r1", "!00000001")
	if m[0].Count != 1000 || m[0].First.Before(t0.Add(-1000*time.Hour)) {
		t.Fatal("row cap must keep the newest 1000:", m)
	}
	// Settings persist and time advances the window.
	s.Close()
	s2, e := open(path, c.now)
	if e != nil {
		t.Fatal(e)
	}
	defer s2.Close()
	if r := s2.Retention(); r.PositionDays != 10 {
		t.Fatal(r)
	}
	c.set(t0.Add(5 * 24 * time.Hour))
	s2.Enforce()
	if p, _ = s2.Positions("r1", "!00000001", time.Time{}, time.Time{}, MaxPositions); len(p) != 121 {
		t.Fatal("window not re-applied:", len(p))
	}
}

func TestEncryptionAtRest(t *testing.T) {
	s, path, _ := openTest(t)
	snr := 7.25
	ingest(s, Batch{Radio: "radio-alpha-7", Network: "fingerprint-0123", Nodes: []NodeObs{{Node: "!cafef00d", Name: "Secret Hilltop", ShortName: "SHT", Role: "ROUTER", Heard: t0}},
		Positions: []PositionObs{pos("!cafef00d", 47.6062095, -122.3320708, t0)},
		Links:     []Link{{A: "!cafef00d", B: "!beefbeef", Kind: KindNeighbor, SNR: &snr, ObservedAt: t0, Source: SourceSelfReport, Confirmed: true}},
		Samples:   []Sample{{Node: "!cafef00d", Metric: "environment.temperature", Unit: "°C", T: t0, V: 21.75, Source: SourceSelfReport}},
		Routes:    []Route{{Node: "!beefbeef", Route: []Hop{{Node: "!cafef00d"}, {Node: "!beefbeef", SNR: &snr}}, ObservedAt: t0}}})
	s.Close()
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	// Long markers only: short strings can occur by chance inside base64 ciphertext.
	for _, secret := range []string{"Secret Hilltop", "ROUTER", "cafef00d", "beefbeef", "47.606", "122.332", "fingerprint-0123", "temperature", "21.75", "radio-alpha"} {
		if bytes.Contains(bytes.ToLower(raw), []byte(strings.ToLower(secret))) {
			t.Fatalf("plaintext %q in database file", secret)
		}
	}
	// Tampering with a ciphertext or moving a row is detected.
	db, _ := storage.OpenDatabase(path)
	db.Transaction(func(tx *storage.Tx) error {
		return tx.Exec(`UPDATE obs_positions SET payload=(SELECT payload FROM obs_telemetry LIMIT 1)`)
	})
	db.Close()
	s2, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s2.Close()
	if _, e = s2.Positions("radio-alpha-7", "!cafef00d", time.Time{}, time.Time{}, 0); e == nil {
		t.Fatal("swapped ciphertext accepted")
	}
}

func TestClosedStoreCountsDrops(t *testing.T) {
	s, _, _ := openTest(t)
	s.Close()
	s.Ingest(Batch{Radio: "r1", Nodes: []NodeObs{{Node: "!00000001"}}})
	s.Flush()
	if st := s.Stats(); st.Dropped != 1 {
		t.Fatal(st)
	}
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
}

// TestLargeHistory ingests 100,000 observations (50,000 positions and
// 50,000 telemetry values on one node, plus 400 nodes) and checks that the
// bounded queries stay fast. Timings are logged for the evidence record.
func TestLargeHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("large dataset")
	}
	s, _, _ := openTest(t)
	if _, e := s.SetRetention(Retention{PositionDays: 3650, TelemetryDays: 3650, LinkDays: 3650, MaxRowsPerRadio: 200000}); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	const n = 50000
	var b Batch
	for i := 0; i < n; i++ {
		at := t0.Add(-time.Duration(i) * time.Minute)
		lon := 179.9 + float64(i%200)*0.001
		if lon > 180 {
			lon -= 360
		}
		b.Positions = append(b.Positions, pos("!00000001", -16.5, lon, at))
		b.Samples = append(b.Samples, Sample{Node: "!00000001", Metric: "device.battery_level", Unit: "%", T: at, V: float64(i % 100), Source: SourceSelfReport})
		if len(b.Positions) == 250 {
			ingest(s, b)
			b = Batch{}
		}
	}
	for i := 0; i < 400; i++ {
		b.Nodes = append(b.Nodes, NodeObs{Node: MeshtasticNode(uint32(1000 + i)), Name: "node", Heard: t0.Add(-time.Duration(i) * time.Second)})
	}
	ingest(s, b)
	if st := s.Stats(); st.Failed != 0 || st.Dropped != 0 {
		t.Fatal(st)
	}
	t.Logf("ingested %d observations in %v", 2*n+400, time.Since(start).Round(time.Millisecond))
	measure := func(name string, max time.Duration, f func() int) {
		start := time.Now()
		got := f()
		d := time.Since(start)
		t.Logf("%-28s %6d rows %10v", name, got, d.Round(time.Microsecond))
		if d > max {
			t.Errorf("%s took %v (bound %v)", name, d, max)
		}
	}
	measure("nodes (401)", 2*time.Second, func() int { v, _ := s.Nodes("r1", "", MaxNodes); return len(v) })
	measure("positions limit 1000", time.Second, func() int {
		v, _ := s.Positions("r1", "!00000001", time.Time{}, time.Time{}, 0)
		return len(v)
	})
	measure("positions max 10000", 3*time.Second, func() int {
		v, _ := s.Positions("r1", "!00000001", time.Time{}, time.Time{}, MaxPositions)
		return len(v)
	})
	measure("positions 1 h window", time.Second, func() int {
		v, _ := s.Positions("r1", "!00000001", t0.Add(-time.Hour), t0, 0)
		return len(v)
	})
	measure("telemetry metrics", time.Second, func() int { v, _ := s.Metrics("r1", "!00000001"); return len(v) })
	measure("telemetry series 1000", time.Second, func() int {
		v, _ := s.Series("r1", "!00000001", "device.battery_level", time.Time{}, time.Time{}, 0)
		return len(v.Points)
	})
	measure("retention enforce", 5*time.Second, func() int { s.Enforce(); return 0 })
}
