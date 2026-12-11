package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

const remoteNode = 0x0a0b0c0d

func remoteKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(0x40 + i)
	}
	return k
}

// newRemoteRadio connects to a simulated radio that knows a remote node; the
// remote accepts the local radio's key as admin key when authorised.
func newRemoteRadio(t *testing.T, authorised bool, configure func(*mt.SimRemote)) (*simRadio, mt.RemoteTarget) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	rem := &mt.SimRemote{Node: remoteNode, PublicKey: remoteKey()}
	if authorised {
		rem.AdminKeys = [][]byte{mt.SimPublicKey(0x12345678, 1)}
	}
	if configure != nil {
		configure(rem)
	}
	dev.AddRemote(rem)
	r := &simRadio{t: t, m: new(Manager), dev: dev, stop: make(chan struct{})}
	r.reconnect.Store(true)
	r.connect()
	go r.loop()
	t.Cleanup(func() { close(r.stop); r.m.Disconnect() })
	r.m.SetMeshtasticRemoteTiming(time.Second, 50*time.Millisecond)
	return r, mt.RemoteTarget{Node: remoteNode, PublicKey: remoteKey()}
}

func remoteEdit(t *testing.T, r *simRadio, target mt.RemoteTarget, section string, expected, changes map[string]any) MeshtasticRemoteEdit {
	t.Helper()
	v, e := r.m.MeshtasticRemoteSection(target, section)
	if e != nil {
		t.Fatal(e)
	}
	return MeshtasticRemoteEdit{Local: v.Local, Target: target, Section: section, Revision: v.Revision, Confirm: true, Expected: expected, Changes: changes}
}

func TestMeshtasticRemoteAdministration(t *testing.T) {
	r, target := newRemoteRadio(t, true, nil)
	st, e := r.m.MeshtasticRemoteState(target)
	if e != nil || !st.Support.InRange || st.Firmware != mt.SimulatorFirmware {
		t.Fatal(st, e)
	}
	// Direct write, verified by a second read.
	edit := remoteEdit(t, r, target, "config.display", map[string]any{"heading_bold": false}, map[string]any{"heading_bold": true})
	res, e := r.m.WriteMeshtasticRemote(edit)
	if e != nil || res.Status != "verified" || res.Rebooted || sectionValue(*res.After, "heading_bold") != true || res.Risk != mt.RiskWrite {
		t.Fatal(res, e)
	}
	if _, e = r.m.WriteMeshtasticRemote(edit); e == nil || !strings.Contains(e.Error(), "refresh") {
		t.Fatal("stale remote revision accepted", e)
	}
	// Strand risk: LoRa changes need the acknowledgement.
	lora := remoteEdit(t, r, target, "config.lora", map[string]any{"hop_limit": 3}, map[string]any{"hop_limit": 4})
	if plan, e := r.m.PlanMeshtasticRemote(lora); e != nil || !plan.StrandRisk || plan.Strategy != "remote" {
		t.Fatal(plan, e)
	}
	_, e = r.m.WriteMeshtasticRemote(lora)
	expectErr(t, e, "confirmStrandRisk")
	lora.ConfirmStrandRisk = true
	if res, e = r.m.WriteMeshtasticRemote(lora); e != nil || sectionValue(*res.After, "hop_limit") != uint32(4) {
		t.Fatal(res, e)
	}
	// A set that restarts the remote: confirmReboot, then readback after the settle time.
	owner := remoteEdit(t, r, target, "owner", map[string]any{"long_name": "Remote node"}, map[string]any{"long_name": "Hilltop"})
	_, e = r.m.WriteMeshtasticRemote(owner)
	expectErr(t, e, "confirmReboot")
	owner.ConfirmReboot = true
	if res, e = r.m.WriteMeshtasticRemote(owner); e != nil || !res.Rebooted || sectionValue(*res.After, "long_name") != "Hilltop" {
		t.Fatal(res, e)
	}
	if reboots, _ := r.dev.RemoteStats(remoteNode, "owner"); reboots != 1 {
		t.Fatal("remote restarts", reboots)
	}
	// Remote reboot.
	_, e = r.m.RebootMeshtasticRemote(MeshtasticRemoteCommand{Local: edit.Local, Target: target, Confirm: true})
	expectErr(t, e, "disruptive")
	rb, e := r.m.RebootMeshtasticRemote(MeshtasticRemoteCommand{Local: edit.Local, Target: target, Confirm: true, Acknowledge: mt.RiskDisruptive})
	if e != nil || rb.Status != "reachable" || rb.Risk != mt.RiskDisruptive {
		t.Fatal(rb, e)
	}
	if reboots, _ := r.dev.RemoteStats(remoteNode, "owner"); reboots != 2 {
		t.Fatal("remote reboot not applied", reboots)
	}
	// Results carry no passkeys or secrets.
	b, _ := json.Marshal([]any{res, rb})
	for _, bad := range []string{"passkey", "Passkey", "CQgHBgUE"} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("result exposes %q", bad)
		}
	}
}

func TestMeshtasticRemoteRefusals(t *testing.T) {
	// The remote does not list the local key as admin key.
	r, target := newRemoteRadio(t, false, nil)
	_, e := r.m.MeshtasticRemoteSection(target, "config.display")
	expectErr(t, e, "ADMIN_PUBLIC_KEY_UNAUTHORIZED")

	// A target key that differs from the one the radio stores.
	r, target = newRemoteRadio(t, true, nil)
	wrong := mt.RemoteTarget{Node: target.Node, PublicKey: append([]byte{1}, target.PublicKey[1:]...)}
	_, e = r.m.MeshtasticRemoteSection(wrong, "config.display")
	expectErr(t, e, "differs")
	_, e = r.m.MeshtasticRemoteSection(mt.RemoteTarget{Node: 0x01010101, PublicKey: target.PublicKey}, "config.display")
	expectErr(t, e, "not in the radio's node database")
	_, e = r.m.MeshtasticRemoteSection(mt.RemoteTarget{Node: 0x12345678, PublicKey: target.PublicKey}, "config.display")
	expectErr(t, e, "another node")

	// An expired session passkey: the set is rejected, nothing written.
	r, target = newRemoteRadio(t, true, func(s *mt.SimRemote) { s.PasskeyExpired = true })
	edit := remoteEdit(t, r, target, "config.display", map[string]any{"heading_bold": false}, map[string]any{"heading_bold": true})
	_, e = r.m.WriteMeshtasticRemote(edit)
	expectErr(t, e, "ADMIN_BAD_SESSION_KEY")
	if !strings.HasPrefix(e.Error(), "not written") || errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}

	// No answer at all: reads time out; a lost set is unverified.
	r, target = newRemoteRadio(t, true, func(s *mt.SimRemote) { s.Silent = true })
	_, e = r.m.MeshtasticRemoteSection(target, "config.display")
	expectErr(t, e, "no response from node 0a0b0c0d")
	r, target = newRemoteRadio(t, true, func(s *mt.SimRemote) { s.DropSets = true })
	edit = remoteEdit(t, r, target, "config.display", map[string]any{"heading_bold": false}, map[string]any{"heading_bold": true})
	if _, e = r.m.WriteMeshtasticRemote(edit); !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}
	_, e = r.m.RebootMeshtasticRemote(MeshtasticRemoteCommand{Local: edit.Local, Target: target, Confirm: true, Acknowledge: mt.RiskDisruptive})
	if !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}

	// Remote firmware outside the validated range: reads work, writes refused.
	r, target = newRemoteRadio(t, true, func(s *mt.SimRemote) { s.Firmware = "2.6.11.60ec05e" })
	edit = remoteEdit(t, r, target, "config.display", map[string]any{"heading_bold": false}, map[string]any{"heading_bold": true})
	_, e = r.m.WriteMeshtasticRemote(edit)
	expectErr(t, e, "writes are refused")
	_, e = r.m.RebootMeshtasticRemote(MeshtasticRemoteCommand{Local: edit.Local, Target: target, Confirm: true, Acknowledge: mt.RiskDisruptive})
	expectErr(t, e, "writes are refused")
	if reboots, payload := r.dev.RemoteStats(remoteNode, "config.display"); reboots != 0 || len(payload) == 0 {
		t.Fatal("command reached unvalidated remote firmware")
	}
}
