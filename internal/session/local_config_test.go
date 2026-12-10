package session

import (
	"context"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/transport"
	"testing"
	"time"
)

func TestLocalConfigRoundTrip(t *testing.T) {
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
	for _, tc := range []struct {
		section, name string
		value         uint32
	}{{"device", "nodeInfoInterval", 7200}, {"position", "gpsInterval", 300}, {"power", "minimumWake", 20}} {
		before, e := m.LocalConfig(tc.section, nil)
		if e != nil {
			t.Fatal(e)
		}
		edit := mt.LocalConfigEdit{Local: before.Local, Section: tc.section, Revision: before.Revision, Confirm: true, Changes: map[string]uint32{tc.name: tc.value}}
		wrong := edit
		wrong.Local++
		if _, e = m.LocalConfig(tc.section, &wrong); e == nil {
			t.Fatal("wrong local")
		}
		after, e := m.LocalConfig(tc.section, &edit)
		if e != nil {
			t.Fatal(e)
		}
		for i, f := range after.Fields {
			if f.Name == tc.name {
				if f.Value != tc.value {
					t.Fatal(f)
				}
			} else if f != before.Fields[i] {
				t.Fatal("unrelated setting changed", f)
			}
		}
		if _, e = m.LocalConfig(tc.section, &edit); e == nil {
			t.Fatal("stale edit")
		}
		if e = m.Disconnect(); e != nil {
			t.Fatal(e)
		}
		connect()
		if _, e = m.LocalConfig(tc.section, &edit); e == nil {
			t.Fatal("old session accepted")
		}
	}
}
func TestLocalConfigWrongVariant(t *testing.T) {
	m := &Manager{local: 1, generation: 2}
	p := &displayPending{id: 3, local: 1, generation: 2, variant: 2, result: make(chan displayResult, 1)}
	m.displayPending = p
	for _, cfg := range [][]byte{{0x0a, 0}, {0x2a, 0}} {
		m.receiveDisplayLocked(mt.Update{AdminDisplay: &mt.AdminDisplayReply{RequestID: 3, From: 1, To: 1, Config: cfg}})
		if len(p.result) != 0 {
			t.Fatal("wrong variant accepted")
		}
	}
	m.receiveDisplayLocked(mt.Update{AdminDisplay: &mt.AdminDisplayReply{RequestID: 3, From: 1, To: 1, Config: []byte{0x12, 0}}})
	if len(p.result) != 1 {
		t.Fatal("right variant rejected")
	}
}
