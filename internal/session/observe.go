package session

import (
	"context"
	"errors"
	"time"

	"github.com/rbenzing/meshbridge/internal/observe"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// Traceroute limits. Firmware also rate-limits traceroutes; one outstanding
// request per radio and one per TracerouteInterval keep RF use deliberate.
const (
	TracerouteInterval = 30 * time.Second
	TracerouteTimeout  = 60 * time.Second
)

// observation is the Manager's observation-history wiring (guarded by mu).
type observation struct {
	sink      func(observe.Batch) // must not block (observe.Store.Ingest)
	radio     string
	trace     meshRequest[*pb.RouteDiscovery] // Meshtastic traceroute
	user      meshRequest[userReply]          // Meshtastic name and key (userinfo.go)
	coreTrace bool                            // a MeshCore trace is running
}

// SetObservations routes this radio's observations to sink (nil disables).
// It applies to frames received after the call and to the next MeshCore
// connection.
func (m *Manager) SetObservations(radio string, sink func(observe.Batch)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.obs.sink, m.obs.radio = sink, radio
}

// topologyLocked records a decoded Meshtastic frame and completes a pending
// traceroute whose reply it carries.
func (m *Manager) topologyLocked(u mt.Update) {
	if o := u.Observed; o != nil {
		if p := m.obs.trace.pending; o.Route != nil && p != nil && o.RequestID == p.id && o.From == p.to {
			m.obs.trace.complete(o.Route)
		}
	}
	m.userInfoLocked(u)
	if m.obs.sink == nil {
		return
	}
	b := observe.FromMeshtastic(u, m.local, time.Now().UTC())
	b.Radio, b.Network = m.obs.radio, m.network
	m.obs.sink(b)
}

// meshCoreTopologyLocked returns the MeshCore client's topology callback.
func (m *Manager) meshCoreTopologyLocked() func(mc.TopologyEvent) {
	sink, radio := m.obs.sink, m.obs.radio
	if sink == nil {
		return nil
	}
	return func(ev mc.TopologyEvent) {
		b := observe.FromMeshCore(ev, time.Now().UTC())
		b.Radio = radio
		sink(b)
	}
}

// Traceroute traces node from this radio and waits for the result. identity
// must be this radio's own ID, so a stale client cannot trace from the wrong
// radio. Meshtastic sends one TRACEROUTE_APP request; MeshCore traces a saved
// repeater along its stored path (mc.Client.TracePath). The result is also
// recorded as a route and as traceroute links.
func (m *Manager) Traceroute(ctx context.Context, identity, node string) (observe.Route, error) {
	m.mu.Lock()
	core := m.core
	m.mu.Unlock()
	if core != nil {
		return m.coreTrace(core, identity, node)
	}
	x, e := exchange(ctx, m, &m.obs.trace, "traceroute", identity, node, func(target, id uint32) ([]byte, error) {
		return mt.TracerouteRequest(target, id, 0)
	})
	if e != nil {
		return observe.Route{}, e
	}
	now := time.Now().UTC()
	route, back := observe.TracerouteHops(x.local, x.target, x.reply)
	res := observe.Route{Node: node, Route: route, Back: back, ObservedAt: now, DurationMS: x.took.Milliseconds()}
	m.mu.Lock()
	sink, radio, network := m.obs.sink, m.obs.radio, m.network
	m.mu.Unlock()
	if sink != nil {
		sink(observe.Batch{Radio: radio, Firmware: "meshtastic", Network: network, Received: now, Routes: []observe.Route{res},
			Links: append(observe.RouteLinks(route, now), observe.RouteLinks(back, now)...)})
	}
	return res, nil
}

// coreTrace runs a MeshCore trace of a saved repeater. Requests refused from
// the snapshot (unknown contact, not a repeater, no stored path) transmit
// nothing and do not consume the rate limit; the client rechecks them
// against a fresh contact read before transmitting.
func (m *Manager) coreTrace(c *mc.Client, identity, node string) (observe.Route, error) {
	snap := c.Snapshot()
	var contact *mc.Contact
	for i := range snap.Contacts {
		if snap.Contacts[i].Key == node {
			contact = &snap.Contacts[i]
		}
	}
	switch {
	case identity == "" || identity != snap.Self.Key:
		return observe.Route{}, errors.New("identity does not match the connected radio; refresh")
	case contact == nil:
		return observe.Route{}, errors.New("node must be a saved MeshCore contact (full public key)")
	case contact.Role != 2:
		return observe.Route{}, errors.New("MeshCore trace needs a repeater: only repeaters forward trace packets")
	case byte(contact.PathLen) == 0xFF:
		return observe.Route{}, errors.New("no stored path to this repeater (it is reached by flood); nothing to trace")
	}
	m.mu.Lock()
	switch {
	case m.obs.coreTrace:
		m.mu.Unlock()
		return observe.Route{}, errors.New("a traceroute is already running on this radio")
	case !m.obs.trace.last.IsZero() && time.Since(m.obs.trace.last) < TracerouteInterval:
		m.mu.Unlock()
		return observe.Route{}, errors.New("traceroute rate limit: wait 30 s between traceroutes on one radio")
	}
	m.obs.coreTrace, m.obs.trace.last = true, time.Now()
	sink, radio := m.obs.sink, m.obs.radio
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.obs.coreTrace = false
		m.mu.Unlock()
	}()
	start := time.Now()
	r, e := c.TracePath(identity, node)
	if e != nil {
		return observe.Route{}, e
	}
	now := time.Now().UTC()
	snap = c.Snapshot()
	route, back := observe.MeshCoreTraceHops(snap.Self.Key, r, snap.Contacts)
	res := observe.Route{Node: node, Route: route, Back: back, ObservedAt: now, DurationMS: now.Sub(start).Milliseconds()}
	if sink != nil {
		sink(observe.Batch{Radio: radio, Firmware: "meshcore", Network: snap.Self.Network, Received: now, Routes: []observe.Route{res},
			Links: append(observe.RouteLinks(route, now), observe.RouteLinks(back, now)...)})
	}
	return res, nil
}
