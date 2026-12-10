package meshcore

import (
	"testing"
	"time"
)

func one(t *testing.T, u []ackUpdate, id uint64, status string) {
	t.Helper()
	if len(u) != 1 || u[0].id != id || u[0].status != status {
		t.Fatalf("want %d %q, got %+v", id, status, u)
	}
}

func TestAckTrackerOrderings(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	cases := []struct {
		name string
		run  func(t *testing.T, a *ackTracker)
	}{
		{"normal: SENT then CONFIRMED", func(t *testing.T, a *ackTracker) {
			if u := a.expect(7, 1, time.Minute, t0); u != nil {
				t.Fatal(u)
			}
			u := a.confirm(7, 42, t0.Add(time.Second))
			one(t, u, 1, StatusAcknowledged)
			if u[0].trip != 42 {
				t.Fatal(u)
			}
		}},
		{"early: CONFIRMED buffered before SENT", func(t *testing.T, a *ackTracker) {
			if u := a.confirm(7, 9, t0); u != nil || a.stats.Early != 1 {
				t.Fatal(u, a.stats)
			}
			one(t, a.expect(7, 1, time.Minute, t0.Add(time.Millisecond)), 1, StatusAcknowledged)
			if len(a.early) != 0 || len(a.pending) != 0 {
				t.Fatal("early buffer not consumed")
			}
		}},
		{"duplicate confirmation ignored after match", func(t *testing.T, a *ackTracker) {
			a.expect(7, 1, time.Minute, t0)
			one(t, a.confirm(7, 1, t0), 1, StatusAcknowledged)
			if u := a.confirm(7, 1, t0); u != nil || a.stats.Duplicate != 1 {
				t.Fatal(u, a.stats)
			}
			// A duplicate must not be buffered and then credited to a later message.
			a.expect(8, 2, time.Minute, t0)
			if len(a.early) != 0 {
				t.Fatal("duplicate buffered as early")
			}
		}},
		{"duplicate early confirmations collapse", func(t *testing.T, a *ackTracker) {
			a.confirm(7, 1, t0)
			a.confirm(7, 1, t0)
			if a.stats.Early != 1 || a.stats.Duplicate != 1 || len(a.early) != 1 {
				t.Fatal(a.stats)
			}
		}},
		{"timed out then late confirmation", func(t *testing.T, a *ackTracker) {
			a.expect(7, 1, 10*time.Second, t0)
			if u := a.expire(t0.Add(5 * time.Second)); u != nil {
				t.Fatal("expired early", u)
			}
			one(t, a.expire(t0.Add(11*time.Second)), 1, StatusAckTimeout)
			one(t, a.confirm(7, 5, t0.Add(20*time.Second)), 1, StatusLateAck)
			if u := a.confirm(7, 5, t0.Add(21*time.Second)); u != nil {
				t.Fatal("late duplicate changed status", u)
			}
			if a.stats.TimedOut != 1 || a.stats.Late != 1 || a.stats.Duplicate != 1 {
				t.Fatal(a.stats)
			}
		}},
		{"unknown confirmation expires without attribution", func(t *testing.T, a *ackTracker) {
			a.confirm(99, 1, t0)
			a.expire(t0.Add(earlyAckTTL + time.Second))
			if u := a.expect(99, 1, time.Minute, t0.Add(earlyAckTTL+2*time.Second)); u != nil {
				t.Fatal("stale buffered confirmation attributed", u)
			}
			if a.stats.Unknown != 1 {
				t.Fatal(a.stats)
			}
		}},
		{"same tag on two messages is ambiguous", func(t *testing.T, a *ackTracker) {
			a.expect(7, 1, time.Minute, t0)
			a.expect(7, 2, time.Minute, t0)
			u := a.confirm(7, 1, t0)
			if len(u) != 2 || u[0].status != StatusAckAmbiguous || u[1].status != StatusAckAmbiguous || a.stats.Ambiguous != 1 {
				t.Fatal(u)
			}
		}},
		{"tag zero is not tracked", func(t *testing.T, a *ackTracker) {
			one(t, a.expect(0, 1, time.Minute, t0), 1, StatusAckUntracked)
			if len(a.pending) != 0 {
				t.Fatal("tracked zero tag")
			}
		}},
		{"bounded tables", func(t *testing.T, a *ackTracker) {
			for i := uint32(1); i <= maxPendingAcks; i++ {
				a.expect(i, uint64(i), time.Duration(i)*time.Second, t0)
			}
			one(t, a.expect(1000, 1000, time.Hour, t0), 1, StatusAckUntracked)
			if len(a.pending) != maxPendingAcks || a.stats.Overflowed != 1 {
				t.Fatal(len(a.pending), a.stats)
			}
			for i := uint32(5000); i < 5000+3*maxEarlyAcks; i++ {
				a.confirm(i, 0, t0.Add(time.Duration(i)*time.Millisecond))
			}
			if len(a.early) != maxEarlyAcks {
				t.Fatal(len(a.early))
			}
			for i := uint32(2); i <= maxPendingAcks; i++ {
				a.confirm(i, 0, t0)
			}
			for i := uint32(9000); i < 9000+2*maxSettledAcks; i++ {
				a.expect(i, uint64(i), time.Minute, t0)
				a.confirm(i, 0, t0.Add(time.Duration(i)*time.Millisecond))
			}
			if len(a.settled) > maxSettledAcks {
				t.Fatal(len(a.settled))
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { tc.run(t, newAckTracker()) })
	}
}

func TestAckTimeoutBounds(t *testing.T) {
	for _, x := range []struct {
		est  uint32
		want time.Duration
	}{{0, ackTimeoutFloor}, {1000, ackTimeoutFloor}, {10000, 25 * time.Second}, {1 << 30, ackTimeoutCeil}} {
		if got := ackTimeout(x.est); got != x.want {
			t.Fatalf("%d: %v want %v", x.est, got, x.want)
		}
	}
}

// Client-level orderings through the simulated companion.
func TestClientAckOrderings(t *testing.T) {
	for _, x := range []struct {
		mode   int32
		status string
		stat   func(AckStats) bool
	}{
		{simAckNormal, StatusAcknowledged, func(s AckStats) bool { return s == AckStats{} }},
		{simAckEarly, StatusAcknowledged, func(s AckStats) bool { return s.Early == 1 }},
		{simAckDuplicate, StatusAcknowledged, func(s AckStats) bool { return s.Duplicate == 1 }},
		{simAckUnknown, StatusAwaitingAck, func(s AckStats) bool { return s.Early == 1 }},
		{simAckNone, StatusAwaitingAck, func(s AckStats) bool { return s == AckStats{} }},
	} {
		c, s := startSim(t, pinnedVersion, false)
		s.ackMode.Store(x.mode)
		peer := c.Snapshot().Contacts[0].Key
		if e := c.Send(peer, nil, "ack test"); e != nil {
			t.Fatal(e)
		}
		wait(t, c, func(v Snapshot) bool {
			return len(v.Messages) == 1 && v.Messages[0].Status == x.status && x.stat(v.Acks)
		})
		if m := c.Snapshot().Messages[0]; x.status == StatusAcknowledged && m.AckTripMS != 25 {
			t.Fatalf("mode %d: trip %+v", x.mode, m)
		}
		c.Close()
	}
}
