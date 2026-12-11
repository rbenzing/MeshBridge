package meshtastic

import (
	"testing"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

func TestSimulatorChatTraffic(t *testing.T) {
	c := newSimClient(t, NewSimDevice(SimOptions{}))
	expect := func(match func(Update) bool) Update {
		t.Helper()
		timeout := time.After(2 * time.Second)
		for {
			select {
			case u := <-c.updates:
				if match(u) {
					return u
				}
			case <-timeout:
				t.Fatal("expected update missing")
			}
		}
	}
	text := func(from, to uint32, body string) func(Update) bool {
		return func(u Update) bool {
			return u.Type == "text" && u.Message.From == from && u.Message.To == to && u.Message.Text == body
		}
	}
	routing := func(id uint32) func(Update) bool {
		return func(u Update) bool { return u.Type == "routing" && u.RequestID == id }
	}
	send := func(to, id uint32, body string) {
		t.Helper()
		p, e := TextRequest(to, id, 0, body)
		if e != nil {
			t.Fatal(e)
		}
		f, _ := Frame(p)
		c.send(f, nil)
	}
	send(simPeer, 1000, "hi") // want_ack: destination ACK, then the echo
	if u := expect(routing(1000)); u.RoutingCode != 0 || u.RoutingFrom != simPeer || u.RoutingTo != simLocal {
		t.Fatalf("%+v", u)
	}
	expect(text(simPeer, simLocal, "Echo: hi"))
	send(SimOffline, 2000, "lost")
	if u := expect(routing(2000)); u.RoutingCode != uint64(pb.Routing_MAX_RETRANSMIT) || u.RoutingFrom != simLocal || u.RoutingTo != simLocal {
		t.Fatalf("%+v", u)
	}
	send(SimDistant, 2500, "far") // implicit ACK from the local node only
	if u := expect(routing(2500)); u.RoutingCode != 0 || u.RoutingFrom != simLocal || u.RoutingTo != simLocal {
		t.Fatalf("%+v", u)
	}
	send(Broadcast, 3000, "all") // no ACK for broadcasts
	expect(text(simPeer, simLocal, "Echo: all"))
	expect(text(SimChatty, Broadcast, "Chatty peer heard: all"))
	expect(text(SimChatty, simLocal, "Unsolicited #1 from Chatty peer")) // fourth text on this connection
	send(SimChatty, 4000, "five")
	if u := expect(routing(4000)); u.RoutingFrom != SimChatty || u.RoutingCode != 0 {
		t.Fatalf("%+v", u)
	}
	expect(text(SimChatty, simLocal, "Echo: five"))
	select {
	case u := <-c.updates:
		t.Fatalf("unexpected extra traffic %+v", u)
	case <-time.After(100 * time.Millisecond):
	}
}
