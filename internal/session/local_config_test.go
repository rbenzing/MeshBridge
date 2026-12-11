package session

import (
	"testing"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

func TestLocalConfigRoundTrip(t *testing.T) {
	r := newSimRadio(t)
	m := r.m
	for _, tc := range []struct {
		section, name string
		value         uint32
	}{{"device", "nodeInfoInterval", 7200}, {"position", "gpsInterval", 300}, {"power", "minimumWake", 20}} {
		before, e := m.LocalConfig(tc.section, nil)
		if e != nil {
			t.Fatal(e)
		}
		edit := mt.LocalConfigEdit{Local: before.Local, Section: tc.section, Revision: before.Revision, Confirm: true, ConfirmReboot: true, Changes: map[string]uint32{tc.name: tc.value}}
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
			t.Fatal("revision from before the reboot accepted")
		}
	}
	// node_info_broadcast_secs is not a reboot field: written directly.
	// Position always reboots and min_wake_secs is a power reboot field.
	if reboots, commits := r.dev.Stats(); reboots != 2 || commits != 2 {
		t.Fatalf("reboots %d commits %d", reboots, commits)
	}
	if rep, e := m.ConfigurationReport(); e != nil || rep.Firmware != mt.SimulatorFirmware || rep.Model != "HELTEC_V3" {
		t.Fatalf("%+v %v", rep, e)
	}
}

func TestLocalConfigWrongSection(t *testing.T) {
	m := &Manager{local: 1, generation: 2}
	p := &displayPending{id: 3, local: 1, generation: 2, section: "config.position", result: make(chan displayResult, 1)}
	m.displayPending = p
	for _, s := range []string{"config.device", "config.display", "owner"} {
		m.receiveDisplayLocked(mt.Update{AdminDisplay: &mt.AdminDisplayReply{RequestID: 3, From: 1, To: 1, Section: s, Config: []byte{0x12, 0}}})
		if len(p.result) != 0 {
			t.Fatal("reply for another section accepted", s)
		}
	}
	m.receiveDisplayLocked(mt.Update{AdminDisplay: &mt.AdminDisplayReply{RequestID: 3, From: 1, To: 1, Section: "config.position", Config: []byte{0x12, 0}}})
	if len(p.result) != 1 {
		t.Fatal("right section rejected")
	}
}
