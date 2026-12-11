package radios

import (
	"context"
	"github.com/rbenzing/meshbridge/internal/chat"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/transport"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readyHistory(t *testing.T, h *Hub, e *Entry) chat.Target {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		target, ready, err := h.HistoryTarget(e)
		if err != nil {
			t.Fatal(err)
		}
		if ready {
			return target
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("radio not ready")
	return chat.Target{}
}
func TestHistoryAcrossReconnectAndRestart(t *testing.T) {
	for _, proto := range []string{"meshtastic", "meshcore"} {
		t.Run(proto, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.json")
			store, err := chat.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			h := NewWithHistory(nil, store)
			e, _ := h.Get("default")
			spec := transport.Spec{Kind: "simulator", Protocol: proto}
			if err = h.Connect(context.Background(), e, spec, false); err != nil {
				t.Fatal(err)
			}
			target := readyHistory(t, h, e)
			ch := byte(0)
			d := chat.Draft{Channel: &ch, Text: "durable test"}
			// Records after the send: the outgoing text and incoming replies. The
			// Meshtastic simulator answers a channel post with an echo and a
			// channel text from its Chatty peer; MeshCore with one echo.
			records, unread := 2, 1
			if proto == "meshtastic" {
				d.To = 0xffffffff
				records, unread = 3, 2
			}
			h.Disconnect(e)
			r, err := h.Queue(e, target, d)
			if err != nil {
				t.Fatal(err)
			}
			if err = h.Dispatch(e, r.ID); err == nil {
				t.Fatal("offline dispatch allowed")
			}
			if err = h.Connect(context.Background(), e, spec, false); err != nil {
				t.Fatal(err)
			}
			if got := readyHistory(t, h, e); got != target {
				t.Fatal("target changed")
			}
			if err = h.Dispatch(e, r.ID); err != nil {
				t.Fatal(err)
			}
			if err = h.Dispatch(e, r.ID); err == nil {
				t.Fatal("duplicate send")
			}
			end := time.Now().Add(4 * time.Second)
			for time.Now().Before(end) {
				p, _, u := store.List("default", "", "", nil, 100, 0)
				if len(p) >= records && u == unread {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			h.Close()
			store.Close()
			store, err = chat.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			p, _, u := store.List("default", "", "", nil, 100, 0)
			if len(p) != records || u != unread {
				t.Fatalf("%+v unread=%d", p, u)
			}
			for _, v := range p {
				if v.Outgoing && (v.ID != r.ID || strings.Contains(v.Status, "dispatching") || v.Status == "queued") {
					t.Fatal(v)
				}
			}
		})
	}
}

func TestChangedMeshCoreNetworkBlocksRelease(t *testing.T) {
	store, _ := chat.Open("")
	defer store.Close()
	h := NewWithHistory(nil, store)
	defer h.Close()
	e, _ := h.Get("default")
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "simulator", Protocol: "meshcore"}, false); err != nil {
		t.Fatal(err)
	}
	before := readyHistory(t, h, e)
	if !before.NetworkVerified() {
		t.Fatal("missing proof")
	}
	ch := byte(0)
	draft := chat.Draft{Channel: &ch, Text: "old network"}
	r, err := h.Queue(e, before, draft)
	if err != nil {
		t.Fatal(err)
	}
	slot, err := h.CoreChannel(e, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.CoreSetChannel(e, before.Identity, mc.ChannelChange{Index: 0, Name: slot.Name, Secret: strings.Repeat("22", 16), Confirm: true, ExpectedName: slot.Name, Revision: slot.Revision})
	if err != nil {
		t.Fatal(err)
	}
	after := readyHistory(t, h, e)
	if !after.NetworkVerified() || after.Identity != before.Identity || after.Network == before.Network {
		t.Fatal("same-name key change not detected")
	}
	if err = h.Dispatch(e, r.ID); err == nil {
		t.Fatal("old draft dispatched")
	}
	items, _, _ := store.List("default", "", "", nil, 10, 0)
	if len(items) != 1 || items[0].Status != "queued" {
		t.Fatal(items)
	}
	if _, err = h.Queue(e, before, draft); err == nil {
		t.Fatal("stale UI target accepted")
	}
	if _, err = h.Queue(e, after, draft); err != nil {
		t.Fatal(err)
	}
}
