package meshcore

import "time"

// ACK correlation for PUSH_CODE_SEND_CONFIRMED (0x82). The firmware reports the
// expected ACK tag in RESP_CODE_SENT and later pushes the same tag when the
// recipient acknowledges (companion_radio/MyMesh.cpp:1149-1160, 404-425). The
// push is asynchronous: it can be processed before the RESP_CODE_SENT that
// introduces the tag (for example when it is read while another exchange is in
// flight), repeated (extra ACK transmissions, "the same ACK can be received
// multiple times"), arrive after MeshBridge gave up, or never arrive. All tables
// are bounded and every entry expires.
const (
	maxPendingAcks  = 32
	maxEarlyAcks    = 32
	maxSettledAcks  = 64
	ackTimeoutFloor = 10 * time.Second
	ackTimeoutCeil  = 2 * time.Minute
	earlyAckTTL     = 2 * time.Minute
	settledAckTTL   = 5 * time.Minute
)

// Message statuses produced by ACK correlation.
const (
	StatusAwaitingAck  = "radio accepted; awaiting ACK"
	StatusAcknowledged = "mesh acknowledged"
	StatusAckTimeout   = "ACK timeout; delivery unconfirmed"
	StatusLateAck      = "mesh acknowledged after ACK timeout"
	StatusAckAmbiguous = "ACK received; ambiguous message match"
	StatusAckUntracked = "radio accepted; ACK not tracked"
)

type ackPending struct {
	ids      []uint64
	deadline time.Time
}
type ackEarly struct {
	trip uint32
	at   time.Time
}
type ackSettled struct {
	ids     []uint64
	at      time.Time
	expired bool // true: timed out (a later push is "late"); false: confirmed (a later push is a duplicate)
}

// ackUpdate is a status change for one locally recorded outgoing message.
type ackUpdate struct {
	id     uint64
	status string
	trip   uint32
}

// AckStats counts confirmation outcomes other than an ordinary match, for diagnosis.
type AckStats struct {
	Early      uint64 `json:"early"`
	Duplicate  uint64 `json:"duplicate"`
	Unknown    uint64 `json:"unknown"`
	Late       uint64 `json:"late"`
	TimedOut   uint64 `json:"timedOut"`
	Ambiguous  uint64 `json:"ambiguous"`
	Overflowed uint64 `json:"overflowed"`
}

type ackTracker struct {
	pending map[uint32]*ackPending
	early   map[uint32]ackEarly
	settled map[uint32]ackSettled
	stats   AckStats
}

func newAckTracker() *ackTracker {
	return &ackTracker{pending: map[uint32]*ackPending{}, early: map[uint32]ackEarly{}, settled: map[uint32]ackSettled{}}
}

// ackTimeout derives the wait from the firmware's estimated send timeout (ms).
func ackTimeout(estMillis uint32) time.Duration {
	d := 2*time.Duration(estMillis)*time.Millisecond + 5*time.Second
	if d < ackTimeoutFloor {
		return ackTimeoutFloor
	}
	if d > ackTimeoutCeil {
		return ackTimeoutCeil
	}
	return d
}

// expect registers an outgoing message's ACK tag. A confirmation buffered
// before the tag was known is consumed and reported immediately.
func (t *ackTracker) expect(tag uint32, id uint64, timeout time.Duration, now time.Time) []ackUpdate {
	if tag == 0 {
		return []ackUpdate{{id: id, status: StatusAckUntracked}}
	}
	// A tag cannot be both buffered and pending: confirm() consumes pending first.
	if e, ok := t.early[tag]; ok {
		delete(t.early, tag)
		t.settle(tag, []uint64{id}, false, now)
		return []ackUpdate{{id: id, status: StatusAcknowledged, trip: e.trip}}
	}
	if p, ok := t.pending[tag]; ok {
		p.ids = append(p.ids, id)
		return nil
	}
	var out []ackUpdate
	if len(t.pending) >= maxPendingAcks {
		var oldest uint32
		var first time.Time
		for k, p := range t.pending {
			if first.IsZero() || p.deadline.Before(first) {
				oldest, first = k, p.deadline
			}
		}
		for _, v := range t.pending[oldest].ids {
			out = append(out, ackUpdate{id: v, status: StatusAckUntracked})
		}
		delete(t.pending, oldest)
		t.stats.Overflowed++
	}
	t.pending[tag] = &ackPending{ids: []uint64{id}, deadline: now.Add(timeout)}
	return out
}

// confirm handles a PUSH_CODE_SEND_CONFIRMED tag.
func (t *ackTracker) confirm(tag, trip uint32, now time.Time) []ackUpdate {
	if p, ok := t.pending[tag]; ok {
		delete(t.pending, tag)
		t.settle(tag, p.ids, false, now)
		if len(p.ids) != 1 {
			t.stats.Ambiguous++
			out := make([]ackUpdate, 0, len(p.ids))
			for _, v := range p.ids {
				out = append(out, ackUpdate{id: v, status: StatusAckAmbiguous})
			}
			return out
		}
		return []ackUpdate{{id: p.ids[0], status: StatusAcknowledged, trip: trip}}
	}
	if s, ok := t.settled[tag]; ok {
		if !s.expired {
			t.stats.Duplicate++
			return nil
		}
		t.settle(tag, s.ids, false, now)
		t.stats.Late++
		if len(s.ids) != 1 {
			t.stats.Ambiguous++
			return nil
		}
		return []ackUpdate{{id: s.ids[0], status: StatusLateAck, trip: trip}}
	}
	if _, ok := t.early[tag]; ok {
		t.stats.Duplicate++
		return nil
	}
	if len(t.early) >= maxEarlyAcks {
		evictOldest(t.early, func(v ackEarly) time.Time { return v.at })
	}
	t.early[tag] = ackEarly{trip: trip, at: now}
	t.stats.Early++
	return nil
}

// expire times out pending tags and forgets stale buffered and settled tags.
func (t *ackTracker) expire(now time.Time) []ackUpdate {
	var out []ackUpdate
	for k, p := range t.pending {
		if now.After(p.deadline) {
			delete(t.pending, k)
			t.settle(k, p.ids, true, now)
			t.stats.TimedOut++
			for _, v := range p.ids {
				out = append(out, ackUpdate{id: v, status: StatusAckTimeout})
			}
		}
	}
	for k, e := range t.early {
		if now.Sub(e.at) > earlyAckTTL {
			delete(t.early, k)
			t.stats.Unknown++
		}
	}
	for k, s := range t.settled {
		if now.Sub(s.at) > settledAckTTL {
			delete(t.settled, k)
		}
	}
	return out
}

func (t *ackTracker) settle(tag uint32, ids []uint64, expired bool, now time.Time) {
	if _, ok := t.settled[tag]; !ok && len(t.settled) >= maxSettledAcks {
		evictOldest(t.settled, func(v ackSettled) time.Time { return v.at })
	}
	t.settled[tag] = ackSettled{ids: ids, at: now, expired: expired}
}

func evictOldest[V any](m map[uint32]V, at func(V) time.Time) {
	var key uint32
	var first time.Time
	found := false
	for k, v := range m {
		if !found || at(v).Before(first) {
			key, first, found = k, at(v), true
		}
	}
	if found {
		delete(m, key)
	}
}
