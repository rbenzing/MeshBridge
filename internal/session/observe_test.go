package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/observe"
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
