package session

import (
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"github.com/rbenzing/meshbridge/internal/transport"
	"google.golang.org/protobuf/proto"
)

// sleepingLink behaves like a USB radio in power-saving light sleep: until wakes, everything written is lost (firmware
// 2.7.26 src/sleep.cpp leaves the UART wake-up disabled). With logs it prints its sleep line every 31 s, as measured
// on a Heltec V3.
type sleepingLink struct {
	net.Conn
	wakes time.Time
	logs  bool

	mu       sync.Mutex
	nextLog  time.Time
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
	l.mu.Unlock()
	if time.Now().Before(l.wakes) {
		return len(p), nil
	}
	return l.Conn.Write(p)
}

// Read returns no data after a short wait, like the serial link's read timeout.
func (l *sleepingLink) Read(p []byte) (int, error) {
	now := time.Now()
	l.mu.Lock()
	log := l.logs && now.Before(l.wakes) && !now.Before(l.nextLog)
	if log {
		l.nextLog = now.Add(31 * time.Second)
	}
	l.mu.Unlock()
	if log {
		return copy(p, "INFO  | ??:??:?? 1844 [PowerFSM] Exit light sleep cause: 4\r\n"), nil
	}
	l.Conn.SetReadDeadline(now.Add(100 * time.Millisecond))
	n, e := l.Conn.Read(p)
	if ne, ok := e.(net.Error); ok && ne.Timeout() {
		e = nil
	}
	return n, e
}

func (l *sleepingLink) configRequests() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.requests
}

var _ io.ReadWriteCloser = (*sleepingLink)(nil)

// A radio that misses the configuration request is asked again until it answers. How long that goes on depends on
// whether the radio says that it is asleep.
func TestSleepingRadio(t *testing.T) {
	const never = 24 * time.Hour
	for _, c := range []struct {
		name            string
		wakes, firstLog time.Duration // firstLog < 0: the radio prints nothing
		ready           bool
		min, max        time.Duration // when the session is ready or gives up
	}{
		{"awake", 0, -1, true, 0, time.Second},
		{"busy for a moment", 3 * time.Second, -1, true, 3 * time.Second, 5 * time.Second},
		{"asleep, wakes as measured", 95 * time.Second, 30 * time.Second, true, 95 * time.Second, 97 * time.Second},
		{"asleep for the default 5 minutes", 5 * time.Minute, 30 * time.Second, true, 5 * time.Minute, 302 * time.Second},
		{"silent", never, -1, false, syncTimeout, syncTimeout + 2*time.Second},
		{"never wakes", never, 30 * time.Second, false, sleepingSyncTimeout, sleepingSyncTimeout + 2*time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				conn, e := mt.NewSimDevice(mt.SimOptions{}).OpenClient("serial")
				if e != nil {
					t.Fatal(e)
				}
				link := &sleepingLink{Conn: conn.(net.Conn), wakes: start.Add(c.wakes), logs: c.firstLog >= 0, nextLog: start.Add(c.firstLog)}
				m := new(Manager)
				defer func() {
					m.Disconnect()
					time.Sleep(2 * time.Second) // maintain ends at its next tick
				}()
				open := func(context.Context, transport.Spec) (transport.Link, error) { return link, nil }
				if e := m.ConnectUsing(t.Context(), transport.Spec{Kind: "serial", Address: "SIM", Protocol: "meshtastic"}, open); e != nil {
					t.Fatal(e)
				}
				sawAsleep := false
				s := m.Snapshot(0)
				for ; s.Connected && !s.Ready; s = m.Snapshot(0) {
					sawAsleep = sawAsleep || s.Asleep
					time.Sleep(50 * time.Millisecond)
				}
				took := time.Since(start)
				if s.Ready != c.ready || took < c.min || took > c.max {
					t.Fatalf("ready %v after %s, want %v between %s and %s", s.Ready, took, c.ready, c.min, c.max)
				}
				if sawAsleep != (c.firstLog >= 0) || s.Asleep {
					t.Fatalf("asleep reported: %v while waiting, %v at the end", sawAsleep, s.Asleep)
				}
				timedOut := false
				for _, e := range s.Events {
					timedOut = timedOut || strings.Contains(e.Text, "sync timed out")
				}
				if timedOut == c.ready {
					t.Fatalf("timeout event: %v", timedOut)
				}
				asked := link.configRequests()
				if c.wakes == 0 && asked != 1 {
					t.Fatalf("an awake radio was asked %d times", asked)
				}
				time.Sleep(10 * time.Second)
				if n := link.configRequests(); n != asked {
					t.Fatalf("still asking afterwards: %d requests, then %d", asked, n)
				}
			})
		})
	}
}
