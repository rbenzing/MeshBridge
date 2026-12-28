package session

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/chat"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

const simPeerID = 0x87654321

// The simulator answers like firmware v2.7.26 (see its text method); the
// session must label each outcome: destination ACK, MAX_RETRANSMIT NAK, no
// ACK for broadcasts, and incoming channel and unsolicited direct traffic.
func TestMeshtasticDeliveryLabels(t *testing.T) {
	r := newSimRadio(t)
	var mu sync.Mutex
	records := map[string]chat.Record{}
	r.m.SetHistory("mt", func(rec chat.Record) error {
		mu.Lock()
		defer mu.Unlock()
		records[rec.ID] = rec
		return nil
	})
	sends := []struct {
		to      uint32
		text    string
		status  string
		replies []string
	}{
		{simPeerID, "dm-ok", StatusDestinationAck, []string{"Echo: dm-ok"}},
		{mt.SimOffline, "dm-offline", "routing failed: MAX_RETRANSMIT", nil},
		{0x01020304, "dm-unknown", "routing failed: PKI_SEND_FAIL_PUBLIC_KEY", nil},              // no key: firmware refuses to send
		{mt.Broadcast, "channel-post", "submitted to transport", []string{"Echo: channel-post"}}, // broadcasts are not acknowledged
		{mt.SimDistant, "dm-distant", StatusImplicitAck, nil},                                    // relay heard, destination silent
	}
	for _, s := range sends {
		if e := r.m.ChatTracked(s.to, 0, s.text, "track-"+s.text); e != nil {
			t.Fatal(e)
		}
	}
	message := func(text string) (mt.Message, bool) {
		for _, m := range r.m.Snapshot(0).Messages {
			if m.Text == text {
				return m, true
			}
		}
		return mt.Message{}, false
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, r.m.Snapshot(0).Messages)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	for _, s := range sends {
		waitFor(s.text, func() bool { m, ok := message(s.text); return ok && m.Status == s.status })
		mu.Lock()
		rec := records["track-"+s.text]
		mu.Unlock()
		if rec.Status != s.status {
			t.Fatalf("history record for %s has status %q", s.text, rec.Status)
		}
		for _, reply := range s.replies {
			waitFor(reply, func() bool { _, ok := message(reply); return ok })
		}
	}
	for _, text := range []string{"Echo: dm-offline", "Echo: dm-unknown", "Echo: dm-distant"} {
		if _, ok := message(text); ok {
			t.Fatalf("unreachable node answered: %s", text)
		}
	}
	// Incoming channel text from Chatty peer, distinct from the echo.
	waitFor("channel text", func() bool {
		m, ok := message("Chatty peer heard: channel-post")
		return ok && m.From == mt.SimChatty && m.To == mt.Broadcast && m.Channel == 0 && !m.Outgoing && m.Status == "received"
	})
	// The fourth text triggers one unsolicited direct message.
	waitFor("unsolicited DM", func() bool {
		m, ok := message("Unsolicited #1 from Chatty peer")
		return ok && m.From == mt.SimChatty && m.To != mt.Broadcast
	})
	mu.Lock()
	defer mu.Unlock()
	conversations := map[string]string{}
	for _, rec := range records {
		if !rec.Outgoing {
			conversations[rec.Draft.Text] = rec.Conversation
		}
	}
	if c := conversations["Unsolicited #1 from Chatty peer"]; c != fmt.Sprintf("node:%08x", mt.SimChatty) {
		t.Fatalf("unsolicited DM filed under %q", c)
	}
	if c := conversations["Chatty peer heard: channel-post"]; c == "" || c == fmt.Sprintf("node:%08x", mt.SimChatty) {
		t.Fatalf("channel text filed under %q", c)
	}
	if n := len(r.m.Snapshot(0).Messages); n != 5+2+2 {
		t.Fatalf("unexpected message count %d", n) // 5 sent, 2 echoes, channel text, unsolicited DM
	}
}

// Every routing transition, including the ones the simulator does not
// produce on its own (upgrades, late errors, unknown codes).
func TestMeshtasticDeliveryTransitions(t *testing.T) {
	const local, dest, relay = 0x12345678, 0x87654321, 0x0d15ea5e
	// A FromRadio routing packet as firmware sends it (MeshModule.cpp:48-74).
	routing := func(from uint32, code uint64) []byte {
		payload, _ := proto.Marshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: pb.Routing_Error(code)}})
		b, _ := proto.Marshal(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: from, To: local,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_ROUTING_APP, RequestId: 99, Payload: payload}}}}})
		return b
	}
	for _, tc := range []struct {
		name    string
		to      uint32
		updates [][]byte
		want    string
	}{
		{"destination ACK", dest, [][]byte{routing(dest, 0)}, StatusDestinationAck},
		{"implicit ACK from local node", dest, [][]byte{routing(local, 0)}, StatusImplicitAck},
		{"implicit ACK from a relay", dest, [][]byte{routing(relay, 0)}, StatusImplicitAck},
		{"implicit then destination ACK upgrades", dest, [][]byte{routing(local, 0), routing(dest, 0)}, StatusDestinationAck},
		{"destination ACK never downgraded by implicit", dest, [][]byte{routing(dest, 0), routing(local, 0)}, StatusDestinationAck},
		{"destination ACK never downgraded by error", dest, [][]byte{routing(dest, 0), routing(local, 5)}, StatusDestinationAck},
		{"error after implicit ACK", dest, [][]byte{routing(local, 0), routing(dest, 35)}, "routing failed: PKI_UNKNOWN_PUBKEY"},
		{"implicit ACK does not hide an error", dest, [][]byte{routing(local, 5), routing(local, 0)}, "routing failed: MAX_RETRANSMIT"},
		{"first error kept", dest, [][]byte{routing(local, 5), routing(local, 3)}, "routing failed: MAX_RETRANSMIT"},
		{"late destination ACK proves delivery", dest, [][]byte{routing(local, 5), routing(dest, 0)}, StatusDestinationAck},
		{"unknown code keeps the number", dest, [][]byte{routing(local, 99)}, "routing failed: unknown error code 99"},
		{"broadcasts stay submitted", mt.Broadcast, [][]byte{routing(local, 0), routing(dest, 0), routing(local, 5)}, "submitted to transport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var observed []string
			m := &Manager{local: local, observer: func(r chat.Record) error { observed = append(observed, r.Status); return nil }, historyRadio: "r"}
			m.messages = []mt.Message{{Track: "t", Outgoing: true, From: local, To: tc.to, ID: 99, Status: "submitted to transport"}}
			for _, u := range tc.updates {
				m.updateLocked(u)
			}
			if got := m.messages[0].Status; got != tc.want {
				t.Fatalf("status %q, want %q", got, tc.want)
			}
			if len(observed) > 0 && observed[len(observed)-1] != tc.want {
				t.Fatalf("history carries %q, session %q", observed[len(observed)-1], tc.want)
			}
		})
	}
}
