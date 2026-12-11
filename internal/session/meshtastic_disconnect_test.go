package session

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"github.com/rbenzing/meshbridge/internal/transport"
	"google.golang.org/protobuf/proto"
)

// recordingLink records the ToRadio messages written and when the link closed.
type recordingLink struct {
	net.Conn
	mu     sync.Mutex
	dec    mt.Decoder
	sent   []*pb.ToRadio
	closed int // len(sent) at Close, -1 before
}

func (l *recordingLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.dec.Feed(p, func(f []byte) {
		var m pb.ToRadio
		if proto.Unmarshal(f, &m) == nil {
			l.sent = append(l.sent, &m)
		}
	})
	l.mu.Unlock()
	return l.Conn.Write(p)
}

func (l *recordingLink) Close() error {
	l.mu.Lock()
	if l.closed < 0 {
		l.closed = len(l.sent)
	}
	l.mu.Unlock()
	return l.Conn.Close()
}

// disconnects counts ToRadio.disconnect messages and reports whether the
// last message before Close was one.
func (l *recordingLink) disconnects() (n int, lastBeforeClose bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range l.sent {
		if m.GetDisconnect() {
			n++
		}
	}
	return n, l.closed > 0 && l.closed == len(l.sent) && l.sent[l.closed-1].GetDisconnect()
}

func connectRecorded(t *testing.T, dev *mt.SimDevice, api string) (*Manager, *recordingLink) {
	t.Helper()
	m := new(Manager)
	var rec *recordingLink
	open := func(context.Context, transport.Spec) (transport.Link, error) {
		c, e := dev.OpenClient(api)
		for until := time.Now().Add(time.Second); e != nil && time.Now().Before(until); c, e = dev.OpenClient(api) {
			time.Sleep(5 * time.Millisecond) // the previous connection is still closing
		}
		if e != nil {
			return nil, e
		}
		rec = &recordingLink{Conn: c.(net.Conn), closed: -1}
		return rec, nil
	}
	if e := m.ConnectUsing(context.Background(), transport.Spec{Kind: "serial", Address: "SIM", Protocol: "meshtastic"}, open); e != nil {
		t.Fatal(e)
	}
	(&simRadio{t: t, m: m}).waitReady()
	t.Cleanup(func() { m.Disconnect() })
	return m, rec
}

// Every deliberate end of a Meshtastic session sends exactly one
// ToRadio.disconnect before closing; a lost link gets none.
func TestMeshtasticSessionEndSendsDisconnect(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	m, rec := connectRecorded(t, dev, "serial")
	if e := m.Disconnect(); e != nil {
		t.Fatal(e)
	}
	if n, last := rec.disconnects(); n != 1 || !last {
		t.Fatalf("Disconnect: %d disconnect frames, last before close %v", n, last)
	}
	m, rec = connectRecorded(t, dev, "serial")
	m.mu.Lock()
	g := m.generation
	m.mu.Unlock()
	m.closeGeneration(g)
	if n, last := rec.disconnects(); n != 1 || !last {
		t.Fatalf("closeGeneration: %d disconnect frames, last before close %v", n, last)
	}
	m, rec = connectRecorded(t, dev, "serial")
	m.mu.Lock()
	g = m.generation
	m.mu.Unlock()
	m.closeLost(g)
	if n, _ := rec.disconnects(); n != 0 {
		t.Fatal("a lost link was sent a disconnect")
	}
	if wire := mt.DisconnectRequest(); !proto.Equal(mustToRadio(t, wire), &pb.ToRadio{PayloadVariant: &pb.ToRadio_Disconnect{Disconnect: true}}) {
		t.Fatal("builder")
	}
}

func mustToRadio(t *testing.T, b []byte) *pb.ToRadio {
	t.Helper()
	var m pb.ToRadio
	if e := proto.Unmarshal(b, &m); e != nil {
		t.Fatal(e)
	}
	return &m
}

// Hardware finding (Heltec V3, 2.7.26): a serial client that ends without
// ToRadio.disconnect keeps draining the shared to-phone queue, so a later
// Bluetooth session's admin replies are lost. With the disconnect they are not.
func TestMeshtasticSequentialClientsKeepAdminReplies(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	first, _ := connectRecorded(t, dev, "serial")
	first.Disconnect()
	second, _ := connectRecorded(t, dev, "ble")
	if _, e := second.MeshtasticSection("config.lora", false); e != nil {
		t.Fatal("admin reply lost after a clean disconnect:", e)
	}
	second.Disconnect()

	// Control: the first client's link drops without a disconnect.
	dev = mt.NewSimDevice(mt.SimOptions{})
	first, rec := connectRecorded(t, dev, "serial")
	rec.Conn.Close() // link loss: the firmware still counts the client as connected
	deadline := time.Now().Add(2 * time.Second)
	for first.Snapshot(0).Connected {
		if time.Now().After(deadline) {
			t.Fatal("link loss not noticed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	second, _ = connectRecorded(t, dev, "ble")
	_, e := second.MeshtasticSection("config.lora", false)
	if e == nil || !strings.Contains(e.Error(), "another client may be connected") {
		t.Fatal("expected the stale client to take the reply:", e)
	}
}
