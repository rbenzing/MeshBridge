package session

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/chat"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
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
		{simPeerID, "dm-ok", "radio routing acknowledgment", []string{"Echo: dm-ok"}},
		{mt.SimOffline, "dm-offline", "routing error 5", nil},                                    // MAX_RETRANSMIT
		{0x01020304, "dm-unknown", "routing error 5", nil},                                       // nobody answers
		{mt.Broadcast, "channel-post", "submitted to transport", []string{"Echo: channel-post"}}, // broadcasts are not acknowledged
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
	for _, text := range []string{"Echo: dm-offline", "Echo: dm-unknown"} {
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
	if n := len(r.m.Snapshot(0).Messages); n != 4+2+2 {
		t.Fatalf("unexpected message count %d", n) // 4 sent, 2 echoes, channel text, unsolicited DM
	}
}
