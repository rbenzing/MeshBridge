package session

import (
	"context"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestLocalDisplayAdmin(t *testing.T) {
	m := new(Manager)
	defer m.Disconnect()
	connect := func() {
		t.Helper()
		if e := m.Connect(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshtastic"}); e != nil {
			t.Fatal(e)
		}
		until := time.Now().Add(time.Second)
		for !m.Snapshot(0).Ready && time.Now().Before(until) {
			time.Sleep(time.Millisecond)
		}
	}
	connect()
	before, e := m.DisplaySettings(nil)
	if e != nil || before.Revision == "" || before.Display.ScreenOnSeconds != 60 {
		t.Fatalf("%+v %v", before, e)
	}
	seconds := uint32(120)
	flip := true
	carousel := uint32(90)
	edit := mt.DisplayEdit{Local: before.Local, Revision: before.Revision, Confirm: true, ScreenOnSeconds: &seconds, Flip: &flip, CarouselSeconds: &carousel, Bold: &flip, WakeOnMotion: &flip}
	wrong := edit
	wrong.Local++
	if _, e = m.DisplaySettings(&wrong); e == nil {
		t.Fatal("wrong radio accepted")
	}
	unconfirmed := edit
	unconfirmed.Confirm = false
	if _, e = m.DisplaySettings(&unconfirmed); e == nil {
		t.Fatal("unconfirmed write")
	}
	after, e := m.DisplaySettings(&edit)
	if e != nil || after.Display.ScreenOnSeconds != 120 || !after.Display.Flip || after.Display.OLED != 1 || after.Display.CarouselSeconds != carousel || !after.Display.Bold || !after.Display.WakeOnMotion {
		t.Fatalf("%+v %v", after, e)
	}
	if _, e = m.DisplaySettings(&edit); e == nil {
		t.Fatal("stale revision accepted")
	}
	if e = m.Disconnect(); e != nil {
		t.Fatal(e)
	}
	connect()
	if _, e = m.DisplaySettings(&edit); e == nil {
		t.Fatal("prior session revision accepted")
	}
}
func TestDisplayCorrelation(t *testing.T) {
	m := &Manager{local: 1, generation: 2}
	p := &displayPending{id: 3, local: 1, generation: 2, result: make(chan displayResult, 1)}
	m.displayPending = p
	for _, a := range []mt.AdminDisplayReply{{RequestID: 4, From: 1, To: 1}, {RequestID: 3, From: 9, To: 1}, {RequestID: 3, From: 1, To: 9}} {
		m.receiveDisplayLocked(mt.Update{AdminDisplay: &a})
		if len(p.result) != 0 {
			t.Fatal("unrelated response matched")
		}
	}
	m.receiveDisplayLocked(mt.Update{AdminDisplay: &mt.AdminDisplayReply{RequestID: 3, From: 1, To: 1}})
	if len(p.result) != 1 {
		t.Fatal("matching response lost")
	}
}

func TestDisplayAdminTimeout(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	m := &Manager{link: a, ready: true, local: 1, generation: 1, spec: transport.Spec{Protocol: "meshtastic"}}
	go io.Copy(io.Discard, b)
	start := time.Now()
	_, e := m.displayExchange(1, 1, nil, nil)
	if e == nil || !strings.Contains(e.Error(), "timed out") || time.Since(start) < 4*time.Second {
		t.Fatalf("unexpected timeout result %v", e)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.displayPending != nil {
		t.Fatal("pending exchange leaked")
	}
}
