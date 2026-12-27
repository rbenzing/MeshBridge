package session

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"github.com/rbenzing/meshbridge/internal/transport"
	"google.golang.org/protobuf/proto"
)

// sleepingLink loses the first writes, like a radio in power-saving light sleep: its UART does not wake it, so
// bytes sent while it sleeps are gone (firmware 2.7.26 src/sleep.cpp leaves the UART wake-up disabled).
type sleepingLink struct {
	net.Conn
	mu       sync.Mutex
	asleep   int // writes still to lose
	requests int // want_config requests written, lost or not
}

func (l *sleepingLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	var dec mt.Decoder
	dec.Feed(p, func(f []byte) {
		var m pb.ToRadio
		if proto.Unmarshal(f, &m) == nil && m.GetWantConfigId() != 0 {
			l.requests++
		}
	})
	lost := l.asleep > 0
	if lost {
		l.asleep--
	}
	l.mu.Unlock()
	if lost {
		return len(p), nil
	}
	return l.Conn.Write(p)
}

func (l *sleepingLink) configRequests() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.requests
}

// A radio that misses the configuration request is asked again until it answers, and no longer after that.
func TestSleepingRadioIsAskedAgain(t *testing.T) {
	for _, c := range []struct {
		name   string
		asleep int
	}{{"awake", 0}, {"asleep for two requests", 2}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dev := mt.NewSimDevice(mt.SimOptions{})
			m := new(Manager)
			defer m.Disconnect()
			var link *sleepingLink
			open := func(context.Context, transport.Spec) (transport.Link, error) {
				conn, e := dev.OpenClient("serial")
				if e != nil {
					return nil, e
				}
				link = &sleepingLink{Conn: conn.(net.Conn), asleep: c.asleep}
				return link, nil
			}
			if e := m.ConnectUsing(context.Background(), transport.Spec{Kind: "serial", Address: "SIM", Protocol: "meshtastic"}, open); e != nil {
				t.Fatal(e)
			}
			for until := time.Now().Add(10 * time.Second); !m.Snapshot(0).Ready; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(until) {
					t.Fatalf("not synchronised; %d configuration requests sent", link.configRequests())
				}
			}
			want := c.asleep + 1
			if n := link.configRequests(); n != want {
				t.Fatalf("%d configuration requests before the answer, want %d", n, want)
			}
			asked := false
			for _, e := range m.Snapshot(0).Events {
				asked = asked || strings.Contains(e.Text, "asking again")
			}
			if asked != (c.asleep > 0) {
				t.Fatalf("event about asking again: %v, want %v", asked, c.asleep > 0)
			}
			time.Sleep(2500 * time.Millisecond)
			if n := link.configRequests(); n != want {
				t.Fatalf("still asking after the radio answered: %d requests, want %d", n, want)
			}
		})
	}
}
