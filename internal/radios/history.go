package radios

import (
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/session"
)

func target(s session.Snapshot) chat.Target {
	if !s.Connected || !s.Ready {
		return chat.Target{}
	}
	t := chat.Target{Protocol: s.Spec.Protocol, Kind: s.Spec.Kind, Address: s.Spec.Address, Network: s.Network}
	switch s.Spec.Protocol {
	case "meshtastic":
		if s.Local != 0 {
			t.Identity = fmt.Sprintf("%08x", s.Local)
		}
	case "meshcore":
		if s.MeshCore != nil {
			t.Identity = s.MeshCore.Self.Key
		}
	}
	return t
}
func (h *Hub) History() *chat.Store { return h.history }

// Binding and dispatch are serialized with connect/disconnect. No automatic RF retry.
func (h *Hub) HistoryTarget(e *Entry) (chat.Target, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return chat.Target{}, false, errors.New("radio removed")
	}
	if h.history == nil {
		return chat.Target{}, false, errors.New("history unavailable")
	}
	t := target(e.Manager.Snapshot(0))
	if t.Valid() {
		return t, true, h.history.Bind(e.ID, t)
	}
	return h.history.Target(e.ID), false, nil
}
func (h *Hub) Queue(e *Entry, t chat.Target, d chat.Draft) (chat.Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed || h.history == nil {
		return chat.Record{}, errors.New("history unavailable")
	}
	actual := target(e.Manager.Snapshot(0))
	if actual.Valid() {
		if actual != t {
			return chat.Record{}, errors.New("radio identity changed; refresh")
		}
		if err := h.history.Bind(e.ID, actual); err != nil {
			return chat.Record{}, err
		}
	}
	if !t.NetworkVerified() {
		return chat.Record{}, errors.New("network configuration unavailable; reconnect before saving an outbox draft")
	}
	return h.history.Queue(e.ID, t, d)
}
func (h *Hub) Dispatch(e *Entry, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed || h.history == nil {
		return errors.New("history unavailable")
	}
	t := target(e.Manager.Snapshot(0))
	if !t.Valid() || !t.NetworkVerified() {
		return errors.New("radio network not verified; message remains queued")
	}
	return h.dispatchLocked(e, id, t)
}

// Submit saves an outbox record before any transmission is attempted.
func (h *Hub) Submit(e *Entry, protocol string, d chat.Draft) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed || h.history == nil {
		return errors.New("history unavailable")
	}
	t := target(e.Manager.Snapshot(0))
	if !t.Valid() || t.Protocol != protocol {
		return errors.New("radio not synchronized for selected protocol")
	}
	if err := h.history.Bind(e.ID, t); err != nil {
		return err
	}
	r, err := h.history.Queue(e.ID, t, d)
	if err != nil {
		return err
	}
	if err = h.dispatchLocked(e, r.ID, t); err != nil {
		return fmt.Errorf("message saved as %s; check history before resending: %w", r.ID, err)
	}
	return nil
}
func (h *Hub) dispatchLocked(e *Entry, id string, t chat.Target) error {
	r, err := h.history.Begin(e.ID, id, t)
	if err != nil {
		return err
	}
	if t.Protocol == "meshtastic" {
		err = e.Manager.ChatTrackedVerified(r.To, *r.Channel, r.Text, r.ID, t.Network)
	} else {
		err = e.Manager.CoreChatTrackedVerified(r.Peer, r.Channel, r.Text, r.ID, t.Network)
	}
	if finish := h.history.Finish(id, err); finish != nil {
		return fmt.Errorf("history update failed; do not retry blindly: %w", finish)
	}
	return err
}
