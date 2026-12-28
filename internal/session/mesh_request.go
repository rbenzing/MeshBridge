package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rbenzing/meshbridge/internal/observe"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// meshRequest is one kind of question a Meshtastic radio asks another node
// over the mesh. One may be outstanding per radio, and one is sent per
// TracerouteInterval. The Manager's mu guards it.
type meshRequest[T any] struct {
	pending *pendingReply[T]
	last    time.Time
}

type pendingReply[T any] struct {
	id, to uint32
	reply  chan T // buffered: complete never blocks the reader
}

// complete hands the reply to the waiting exchange and frees the slot.
func (r *meshRequest[T]) complete(v T) {
	r.pending.reply <- v
	r.pending = nil
}

// exchanged is the reply to a meshRequest.
type exchanged[T any] struct {
	local, target uint32
	reply         T
	took          time.Duration
}

// exchange sends the request that build returns to node and waits for the
// reply. identity must be this radio's own ID. what names the request in
// errors. Requests refused before sending do not use the rate limit.
func exchange[T any](ctx context.Context, m *Manager, r *meshRequest[T], what, identity, node string, build func(target, id uint32) ([]byte, error)) (exchanged[T], error) {
	var none exchanged[T]
	target, ok := observe.ParseMeshtasticNode(node)
	if !ok {
		return none, errors.New("node must be a Meshtastic node ID (!xxxxxxxx)")
	}
	self, ok := observe.ParseMeshtasticNode(identity)
	id, e := randomID()
	if e != nil {
		return none, e
	}
	b, e := build(target, id)
	if e != nil {
		return none, e
	}
	f, e := mt.Frame(b)
	if e != nil {
		return none, e
	}
	m.mu.Lock()
	switch {
	case m.spec.Protocol != "meshtastic" || !m.ready || m.link == nil:
		e = errNotSynchronized
	case !ok || self != m.local:
		e = errors.New("identity does not match the connected radio; refresh")
	case target == m.local:
		e = fmt.Errorf("cannot send a %s to the local node", what)
	case r.pending != nil:
		e = fmt.Errorf("a %s is already running on this radio", what)
	case !r.last.IsZero() && time.Since(r.last) < TracerouteInterval:
		e = fmt.Errorf("%s rate limit: wait 30 s between %ss on one radio", what, what)
	}
	if e != nil {
		m.mu.Unlock()
		return none, e
	}
	p := &pendingReply[T]{id: id, to: target, reply: make(chan T, 1)}
	r.pending, r.last = p, time.Now()
	g := m.generation
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if r.pending == p {
			r.pending = nil
		}
		m.mu.Unlock()
	}()
	start := time.Now()
	if e = m.write(g, f, true); e != nil {
		return none, e
	}
	timer := time.NewTimer(TracerouteTimeout)
	defer timer.Stop()
	select {
	case v := <-p.reply:
		return exchanged[T]{local: self, target: target, reply: v, took: time.Since(start)}, nil
	case <-timer.C:
		return none, fmt.Errorf("%s timed out without a reply (the node may be unreachable)", what)
	case <-ctx.Done():
		return none, fmt.Errorf("%s cancelled; a late reply is discarded", what)
	}
}
