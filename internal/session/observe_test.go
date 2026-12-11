package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/observe"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// A simulated node streams a long track across the antimeridian through the
// real session reader and decoder; every position must be stored once, with
// no batch dropped, and the trail must cross the dateline.
func TestObservationTrackThroughSession(t *testing.T) {
	const points = 3000
	store, err := observe.Open(filepath.Join(t.TempDir(), "observations.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dev := mt.NewSimDevice(mt.SimOptions{TrackPoints: points})
	m := new(Manager)
	m.SetObservations("track", store.Ingest)
	start := time.Now()
	if err = m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshtastic"}, func(context.Context, transport.Spec) (transport.Link, error) {
		l, e := dev.Open()
		if e != nil {
			return nil, e
		}
		return l.(transport.Link), nil
	}); err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	distant := observe.MeshtasticNode(mt.SimDistant)
	var trail []observe.Position
	for deadline := time.Now().Add(30 * time.Second); ; {
		store.Flush()
		trail, err = store.Positions("track", distant, time.Time{}, time.Time{}, observe.MaxPositions)
		if err != nil {
			t.Fatal(err)
		}
		if len(trail) == points+2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stored %d of %d positions; stats %+v", len(trail), points+2, store.Stats())
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("%d positions through the session in %v; stats %+v", len(trail), time.Since(start).Round(time.Millisecond), store.Stats())
	if st := store.Stats(); st.Dropped != 0 || st.Failed != 0 || st.Rejected != 2 {
		t.Fatal("ingestion stats:", st)
	}
	east, west := 0, 0
	for i, p := range trail {
		if i > 0 && p.ObservedAt.Before(trail[i-1].ObservedAt) {
			t.Fatal("trail not in time order")
		}
		if p.Lon > 0 {
			east++
		} else {
			west++
		}
		if *p.PrecisionBits != 13 || p.Source != observe.SourceSelfReport {
			t.Fatal(p)
		}
	}
	if east == 0 || west == 0 {
		t.Fatal("track does not cross the antimeridian", east, west)
	}
	// Another radio sees nothing.
	if n, _ := store.Nodes("other", "", 0); len(n) != 0 {
		t.Fatal(n)
	}
}

// MeshCore: trace a saved repeater along its stored path and record it; ingest
// the companion's own (self) telemetry under its own node.
func TestMeshCoreTraceAndSelfTelemetry(t *testing.T) {
	store, err := observe.Open(filepath.Join(t.TempDir(), "observations.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := new(Manager)
	m.SetObservations("mc", store.Ingest)
	if err = m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}, func(context.Context, transport.Spec) (transport.Link, error) {
		return mc.SimulateWithRemoteNodes().(transport.Link), nil
	}); err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	for deadline := time.Now().Add(5 * time.Second); !m.Snapshot(0).Ready; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not ready")
		}
	}
	self := m.Snapshot(0).MeshCore.Self.Key
	repeater, peer := strings.Repeat("44", 32), strings.Repeat("22", 32)
	ctx := context.Background()
	// Refusals that transmit nothing do not consume the rate limit.
	for node, want := range map[string]string{peer: "repeater", strings.Repeat("ee", 32): "saved MeshCore contact"} {
		if _, e := m.Traceroute(ctx, self, node); e == nil || !strings.Contains(e.Error(), want) {
			t.Fatalf("%s: %v", node[:4], e)
		}
	}
	if _, e := m.Traceroute(ctx, strings.Repeat("00", 32), repeater); e == nil || !strings.Contains(e.Error(), "identity") {
		t.Fatal("wrong identity accepted:", e)
	}
	r, e := m.Traceroute(ctx, self, repeater)
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Route) != 3 || r.Route[0].Node != self || r.Route[1].Node != "hash:ab" || *r.Route[1].SNR != 6 || r.Route[2].Node != repeater ||
		len(r.Back) != 3 || r.Back[2].Node != self || *r.Back[2].SNR != 7.25 {
		t.Fatalf("%+v", r)
	}
	if _, e = m.Traceroute(ctx, self, repeater); e == nil || !strings.Contains(e.Error(), "rate limit") {
		t.Fatal("rate limit:", e)
	}
	if _, e = m.CoreSelfTelemetry(); e != nil {
		t.Fatal(e)
	}
	store.Flush()
	if routes, _ := store.Routes("mc", repeater, time.Time{}, time.Time{}, 0); len(routes) != 1 {
		t.Fatal("trace not recorded:", routes)
	}
	links, _ := store.Links("mc", time.Time{}, time.Time{}, 0)
	traced := 0
	for _, l := range links {
		if l.Kind == observe.KindTraceroute && l.Confirmed && l.Source == observe.SourceObserver {
			traced++
		}
	}
	if traced != 4 {
		t.Fatal("trace links:", links)
	}
	metrics, _ := store.Metrics("mc", self)
	units := map[string]string{}
	for _, x := range metrics {
		units[x.Metric] = x.Unit
	}
	if units["lpp.1.voltage"] != "V" || units["lpp.1.temperature"] != "°C" {
		t.Fatal("self telemetry not recorded:", metrics)
	}
	nodes, _ := store.Nodes("mc", self[:12], 0)
	if len(nodes) != 1 || nodes[0].Voltage == nil || *nodes[0].Voltage != 4.12 || nodes[0].Name == "" {
		t.Fatalf("self node: %+v", nodes)
	}
}

func TestTracerouteRefusals(t *testing.T) {
	m := new(Manager)
	ctx := context.Background()
	if _, e := m.Traceroute(ctx, "!12345678", "nonsense"); e == nil {
		t.Fatal("bad node accepted")
	}
	if _, e := m.Traceroute(ctx, "!12345678", "!87654321"); e == nil {
		t.Fatal("traceroute while disconnected")
	}
}
