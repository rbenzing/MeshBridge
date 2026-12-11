package radios

import (
	"context"
	"errors"

	"github.com/rbenzing/meshbridge/internal/observe"
)

// SetObservations records every radio's observations (existing and later
// added sessions) in o, scoped by radio ID. Call it before radios connect.
func (h *Hub) SetObservations(o *observe.Store) {
	h.mu.Lock()
	h.observations = o
	entries := make([]*Entry, 0, len(h.entries))
	for _, e := range h.entries {
		entries = append(entries, e)
	}
	h.mu.Unlock()
	for _, e := range entries {
		if o != nil {
			e.Manager.SetObservations(e.ID, o.Ingest)
		} else {
			e.Manager.SetObservations(e.ID, nil)
		}
	}
}

// Observations returns the observation store, or nil when none is open.
func (h *Hub) Observations() *observe.Store {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.observations
}

// Traceroute runs one Meshtastic traceroute from radio e. It transmits on
// the mesh, so it requires explicit confirmation.
func (h *Hub) Traceroute(ctx context.Context, e *Entry, identity, node string, confirm bool) (observe.Route, error) {
	if !confirm {
		return observe.Route{}, errors.New("traceroute transmits on the mesh; explicit confirmation required")
	}
	e.mu.Lock()
	removed := e.removed
	e.mu.Unlock()
	if removed {
		return observe.Route{}, errors.New("radio removed")
	}
	return e.Manager.Traceroute(ctx, identity, node)
}
