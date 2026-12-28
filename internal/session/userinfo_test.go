package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/observe"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// The three ways a name request ends are told apart: an answer (with or
// without a key), a confirmation without an answer, and a node out of reach.
func TestRequestUserInfo(t *testing.T) {
	m, _ := connectRecorded(t, mt.NewSimDevice(mt.SimOptions{}), "serial")
	self := observe.MeshtasticNode(m.Snapshot(0).Local)
	ask := func(node uint32) (UserInfo, error) {
		m.mu.Lock()
		m.obs.user.last = time.Time{} // the rate limit is tested below
		m.mu.Unlock()
		return m.RequestUserInfo(context.Background(), self, observe.MeshtasticNode(node))
	}
	if u, e := ask(mt.SimChatty); e != nil || !u.Answered || u.Name != "Chatty peer" || !u.HasKey {
		t.Fatalf("answer: %+v %v", u, e)
	}
	if u, e := ask(mt.SimChatty); e != nil || u.Answered || u.Name != "" || u.HasKey {
		t.Fatalf("confirmed only: %+v %v", u, e)
	}
	if u, e := ask(mt.SimDistant); e != nil || !u.Answered || u.Name != "Distant node" || u.HasKey {
		t.Fatalf("without a key: %+v %v", u, e)
	}
	if _, e := ask(mt.SimOffline); e == nil || e.Error() != "name request failed: MAX_RETRANSMIT" {
		t.Fatal("out of reach:", e)
	}
	if _, e := m.RequestUserInfo(context.Background(), self, observe.MeshtasticNode(mt.SimChatty)); e == nil || !strings.Contains(e.Error(), "name request rate limit") {
		t.Fatal("rate limit:", e)
	}
	if _, e := m.Traceroute(context.Background(), self, observe.MeshtasticNode(mt.SimDistant)); e != nil {
		t.Fatal("a name request used up the traceroute limit:", e)
	}
}

// Only the asked node can confirm: a relay's implicit acknowledgment and
// packets of other nodes leave the request pending.
func TestUserInfoIgnoresOthers(t *testing.T) {
	const node, other, id = 0x22222222, 0x33333333, 7
	m := &Manager{local: 0x11111111}
	p := &pendingReply[userReply]{id: id, to: node, reply: make(chan userReply, 1)}
	m.obs.user.pending = p
	for name, u := range map[string]mt.Update{
		"relay":           {Type: "routing", RequestID: id, RoutingFrom: m.local},
		"another request": {Type: "routing", RequestID: id + 1, RoutingFrom: node},
		"another node":    {Type: "packet", Observed: &mt.Observed{From: other, User: &pb.User{}}},
	} {
		if m.userInfoLocked(u); m.obs.user.pending != p {
			t.Fatal(name, "ended the request")
		}
	}
	m.userInfoLocked(mt.Update{Type: "routing", RequestID: id, RoutingFrom: node})
	if m.obs.user.pending != nil || len(p.reply) != 1 {
		t.Fatal("the node's confirmation was not taken")
	}
}
