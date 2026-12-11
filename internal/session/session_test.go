package session

import (
	"context"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
	"testing"
	"time"
)

func TestEcho(t *testing.T) {
	m := new(Manager)
	defer m.Disconnect()
	if e := m.Connect(context.Background(), transport.Spec{Kind: "simulator"}); e != nil {
		t.Fatal(e)
	}
	if e := m.Send([]byte("hello")); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(time.Second)
	for time.Now().Before(until) {
		for _, e := range m.Snapshot(0).Events {
			if e.Kind == "rx" && e.Text == "hello" {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no echo")
}
func TestMeshtasticSimulator(t *testing.T) {
	m := new(Manager)
	defer m.Disconnect()
	if e := m.Connect(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshtastic"}); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(time.Second)
	for !m.Snapshot(0).Ready && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	s := m.Snapshot(0)
	// Simulated nodes: local, Demo peer, Chatty peer, Offline node and Distant node.
	if !s.Ready || len(s.Nodes) != 5 || len(s.Channels) != 1 || s.Channels[0].Name != "Demo" || len(s.ConfigSections) != 3 || s.Display == nil || s.Display.OLED != 1 {
		t.Fatalf("%+v", s)
	}
	if e := m.Send([]byte("raw")); e == nil {
		t.Fatal("raw mode not blocked")
	}
	if e := m.Chat(0xffffffff, 0, "hello"); e != nil {
		t.Fatal(e)
	}
	until = time.Now().Add(time.Second)
	for time.Now().Before(until) {
		if len(m.Snapshot(0).Messages) == 3 { // sent, echo and the Chatty peer channel text
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no simulated response")
}
func TestMeshCoreSession(t *testing.T) {
	m := new(Manager)
	defer m.Disconnect()
	if e := m.Connect(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(time.Second)
	for !m.Snapshot(0).Ready && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	s := m.Snapshot(0)
	// The simulator saves "Demo peer" (first by key) plus four ACK-behaviour contacts.
	if !s.Ready || s.MeshCore == nil || len(s.MeshCore.Contacts) != 5 || s.MeshCore.Contacts[0].Name != "Demo peer" {
		t.Fatalf("%+v", s)
	}
	if m.Send([]byte("raw")) == nil {
		t.Fatal("raw send accepted")
	}
	if m.Chat(1, 0, "wrong driver") == nil {
		t.Fatal("wrong protocol accepted")
	}
	if e := m.CoreChat(s.MeshCore.Contacts[0].Key, nil, "hello"); e != nil {
		t.Fatal(e)
	}
	if e := m.Disconnect(); e != nil {
		t.Fatal(e)
	}
	if m.Snapshot(0).Connected {
		t.Fatal("still connected")
	}
	if e := m.Connect(context.Background(), transport.Spec{Kind: "simulator", Protocol: "raw"}); e != nil {
		t.Fatal(e)
	}
}

// Independent, fixed wire fixtures: source 2, destination 1, request ID 99.
func TestRoutingCorrelation(t *testing.T) {
	for _, tc := range []struct {
		name              string
		from, to, channel byte
		want              string
	}{
		{"matching", 2, 1, 0, StatusDestinationAck},
		{"wrong recipient", 2, 3, 0, "submitted to transport"},
		{"other sender is a relay: implicit ACK", 3, 1, 0, StatusImplicitAck},
		{"wrong channel", 2, 1, 1, "submitted to transport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manager{local: 1, messages: []mt.Message{{Outgoing: true, ID: 99, From: 1, To: 2, Status: "submitted to transport"}}}
			m.updateLocked([]byte{0x12, 0x19, 0x0d, tc.from, 0, 0, 0, 0x15, tc.to, 0, 0, 0, 0x18, tc.channel, 0x22, 0x0b, 0x08, 0x05, 0x12, 0x02, 0x18, 0x00, 0x35, 99, 0, 0, 0})
			if m.messages[0].Status != tc.want {
				t.Fatalf("got %q want %q", m.messages[0].Status, tc.want)
			}
		})
	}
}

func TestMeshtasticNetworkChanges(t *testing.T) {
	m := new(Manager)
	m.SetNetworkKey([32]byte{1})
	defer m.Disconnect()
	if err := m.Connect(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshtastic"}); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Second)
	for !m.Snapshot(0).Ready && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	before := m.Snapshot(0).Network
	if len(before) != 64 {
		t.Fatal("missing network proof")
	}
	// FromRadio config field 5; Config LoRa oneof field 6; LoRa region field 7.
	m.mu.Lock()
	m.updateLocked([]byte{0x2a, 4, 0x32, 2, 0x38, 2})
	m.mu.Unlock()
	after := m.Snapshot(0).Network
	if len(after) != 64 || after == before {
		t.Fatal("RF change not detected")
	}
	if err := m.ChatTrackedVerified(0xffffffff, 0, "old", "", before); err == nil {
		t.Fatal("stale network proof accepted")
	}
	// Primary channel without a reported PSK must invalidate the proof.
	m.mu.Lock()
	m.updateLocked([]byte{0x52, 4, 0x12, 0, 0x18, 1})
	m.mu.Unlock()
	if m.Snapshot(0).Network != "" {
		t.Fatal("unreported active channel key accepted")
	}
}
