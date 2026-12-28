package session

import (
	"context"
	"net"
	"testing"
	"testing/synctest"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// survivingLink stays open when the radio behind it restarts, as a USB serial adapter does: writes are lost and reads
// return nothing.
type survivingLink struct{ transport.Link }

func (l survivingLink) Read(p []byte) (int, error) {
	n, e := l.Link.Read(p)
	if e != nil {
		time.Sleep(100 * time.Millisecond)
	}
	return n, nil
}

func (l survivingLink) Write(p []byte) (int, error) {
	_, _ = l.Link.Write(p)
	return len(p), nil
}

// A restart is confirmed with the timing of real radios: they restart 7 s after the command and then need a moment to
// answer the configuration request, unlike the simulator, which answers at once.
func TestRebootOfASlowRadio(t *testing.T) {
	for _, c := range []struct {
		name     string
		boot     time.Duration
		survives bool // the link does not drop when the radio restarts
	}{
		{"back before the link would be closed", time.Second, false},
		{"answering when the link would be closed", 4 * time.Second, false},
		{"back later", 8 * time.Second, false},
		{"the link survives", 3 * time.Second, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &simRadio{t: t, m: new(Manager), stop: make(chan struct{}),
					dev: mt.NewSimDevice(mt.SimOptions{RebootDelay: mt.FirmwareRebootDelaySeconds * time.Second, BootTime: c.boot})}
				r.reconnect.Store(true)
				first := true
				r.dial = func(context.Context, transport.Spec) (transport.Link, error) {
					conn, e := r.dev.Open()
					if e != nil {
						return nil, e
					}
					link := &sleepingLink{Conn: conn.(net.Conn)}
					if !first {
						link.wakes = time.Now().Add(1500 * time.Millisecond)
					}
					first = false
					if c.survives {
						return survivingLink{link}, nil
					}
					return link, nil
				}
				r.connect()
				go r.loop()
				defer func() {
					close(r.stop)
					r.m.Disconnect()
					time.Sleep(2 * time.Second) // maintain ends at its next tick
				}()
				before, start := r.state(), time.Now()
				res, e := r.m.RunMeshtasticOperation(mt.OpReboot, r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}))
				if e != nil || res.Status != "verified" || !res.Rebooted {
					t.Fatalf("after %s: %+v %v", time.Since(start), res, e)
				}
				if took := time.Since(start); took > 25*time.Second {
					t.Fatalf("confirmed only after %s", took)
				}
				if after := r.state(); after.RebootCount != before.RebootCount+1 {
					t.Fatalf("restart count %d, then %d", before.RebootCount, after.RebootCount)
				}
			})
		})
	}
}
