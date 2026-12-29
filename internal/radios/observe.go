package radios

import (
	"context"
	"errors"

	"github.com/rbenzing/meshbridge/internal/observe"
	"github.com/rbenzing/meshbridge/internal/session"
)

// SetObservations records every radio's observations (existing and later
// added sessions) in o, scoped by radio ID. Call it before radios connect.
func (h *Hub) SetObservations(o *observe.Store) {
	h.mu.Lock()
	h.obs = o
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
	return h.obs
}

// Traceroute runs one Meshtastic traceroute from radio e. It transmits on
// the mesh, so it requires explicit confirmation. The observations hold the
// result when it returns, so a view that reads them next shows it.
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
	res, err := e.Manager.Traceroute(ctx, identity, node)
	if o := h.Observations(); err == nil && o != nil {
		o.Flush()
	}
	return res, err
}

// RequestUserInfo asks a Meshtastic node for its name and public key and
// tells it this radio's (session.Manager.RequestUserInfo).
func (h *Hub) RequestUserInfo(ctx context.Context, e *Entry, identity, node string, confirm bool) (session.UserInfo, error) {
	if !confirm {
		return session.UserInfo{}, errors.New("a name request transmits on the mesh; explicit confirmation required")
	}
	e.mu.Lock()
	removed := e.removed
	e.mu.Unlock()
	if removed {
		return session.UserInfo{}, errors.New("radio removed")
	}
	return e.Manager.RequestUserInfo(ctx, identity, node)
}
