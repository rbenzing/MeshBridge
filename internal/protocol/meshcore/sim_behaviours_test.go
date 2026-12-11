package meshcore

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Every ACK label and an incoming direct message are reachable from the
// default simulator, through the real client worker and its real deadlines.
func TestDefaultSimulatorBehaviours(t *testing.T) {
	c := Start(Simulate())
	defer c.Close()
	wait(t, c, func(s Snapshot) bool { return s.Ready })
	key := func(b byte) string { return strings.Repeat(fmt.Sprintf("%02x", b), 32) }
	for _, x := range simBehaviours {
		if e := c.Send(key(x.b), nil, "to "+x.name); e != nil {
			t.Fatal(x.name, e)
		}
	}
	status := func(s Snapshot, text string) string {
		for _, m := range s.Messages {
			if m.Outgoing && m.Text == text {
				return m.Status
			}
		}
		return ""
	}
	sawTimeoutBeforeLate := false
	deadline := time.Now().Add(lateAckDelay + 8*time.Second)
	for {
		s := c.Snapshot()
		if s.Error != "" {
			t.Fatal(s.Error)
		}
		late := status(s, "to Sim late-ACK")
		if late == StatusAckTimeout {
			sawTimeoutBeforeLate = true
		}
		if late == StatusLateAck && status(s, "to Sim no-ACK") == StatusAckTimeout {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("labels not reached: %+v", s.Messages)
		}
		time.Sleep(50 * time.Millisecond)
	}
	s := c.Snapshot()
	if !sawTimeoutBeforeLate {
		t.Fatal("late ACK arrived before the timeout label")
	}
	if status(s, "to Sim duplicate-ACK") != StatusAcknowledged || status(s, "to Sim DM reply") != StatusAcknowledged {
		t.Fatalf("%+v", s.Messages)
	}
	if s.Acks.Duplicate != 1 || s.Acks.TimedOut != 2 || s.Acks.Late != 1 || s.Acks.Early != 0 || s.Acks.Unknown != 0 || s.Acks.Ambiguous != 0 {
		t.Fatalf("ack counters %+v", s.Acks)
	}
	replies := 0
	for _, m := range s.Messages {
		if !m.Outgoing {
			if m.Peer != key(0xa4) || m.Text != "Reply: to Sim DM reply" || m.Channel != nil || m.TextType != 0 {
				t.Fatalf("unexpected incoming %+v", m)
			}
			replies++
		}
	}
	if replies != 1 {
		t.Fatal("expected exactly one direct reply", replies)
	}
}

// The minimal protocol-test companion keeps only Demo peer, and the remote-node
// simulator adds its nodes on top of the default contacts.
func TestSimulatorContactSets(t *testing.T) {
	for _, x := range []struct {
		sim  func() (*sim, any)
		want int
	}{
		{func() (*sim, any) { s, l := newSim(pinnedVersion, false); return s, l }, 1},
		{func() (*sim, any) { s, l := newSimWith(pinnedVersion, false, true); return s, l }, 1 + len(simBehaviours)},
		{func() (*sim, any) { s, l := newSimWith(pinnedVersion, true, true); return s, l }, 1 + len(simBehaviours) + 6},
	} {
		s, l := x.sim()
		if len(s.saved) != x.want {
			t.Fatal(len(s.saved), x.want)
		}
		for _, v := range s.saved {
			if v[33] != 1 && len(s.nodes) == 0 {
				t.Fatal("default simulator must not contain remote-node roles")
			}
		}
		l.(interface{ Close() error }).Close()
	}
}
