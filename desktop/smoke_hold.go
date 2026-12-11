//go:build meshbridge_native_smoke

package main

import (
	"errors"
	"io"
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// simulatorHold keeps a named Meshtastic simulator unreachable for the hub, to
// drive the "written, unverified" path of a rebooting write. A named simulator
// accepts one connection at a time (like a serial port), so once the radio has
// rebooted this test-only poller takes the connection before the hub can
// reconnect, and keeps it until released. Uses only the exported simulator API.
type simulatorHold struct {
	mu   sync.Mutex
	stop chan struct{}
	link io.Closer
}

// HoldMeshtasticSimulator starts taking the named simulator's connection as soon
// as it is free (after the next reboot) and keeps it until released.
func (c *SmokeControl) HoldMeshtasticSimulator(address string) error {
	h := &c.hold
	h.mu.Lock()
	defer h.mu.Unlock()
	if address == "" {
		return errors.New("a named simulator is required")
	}
	if h.stop != nil {
		return errors.New("already holding a simulator")
	}
	stop := make(chan struct{})
	h.stop = stop
	go func() {
		for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			select {
			case <-stop:
				return
			default:
			}
			if l, err := meshtastic.SimulateAt(address); err == nil {
				h.mu.Lock()
				if h.stop == stop {
					h.link = l
				} else {
					_ = l.Close()
				}
				h.mu.Unlock()
				return
			}
		}
	}()
	return nil
}

// ReleaseMeshtasticSimulator lets the hub reconnect. It reports whether the
// poller had taken the connection (false means the hold never engaged).
func (c *SmokeControl) ReleaseMeshtasticSimulator() bool {
	h := &c.hold
	h.mu.Lock()
	defer h.mu.Unlock()
	held := h.link != nil
	if h.stop != nil {
		close(h.stop)
		h.stop = nil
	}
	if h.link != nil {
		_ = h.link.Close()
		h.link = nil
	}
	return held
}
