package radios

// Network identity fail-closed audit for every configuration-changing path
// (docs/NETWORK-IDENTITY.md, "Configuration paths and tests"). Each path is
// checked for three properties through the hub, as the UI drives it:
//
//  1. refused: a draft queued under the pre-change fingerprint is not
//     released once the change lands; the attempt transmits nothing, the
//     record stays queued and nothing is retried automatically;
//  2. fresh: the fingerprint after the change is the one computed from the
//     radio's own reported state (a new session on the same radio, or fresh
//     slot reads, yields the same value);
//  3. fail closed: while the radio's state is unknown (lost reply,
//     unreachable radio, invalidated slots) no draft can be queued or
//     released.
//
// Settings that are not network material (Meshtastic owner, MeshCore tuning
// and radio options) keep the fingerprint, recomputed from fresh state, and
// still fail closed while the radio's state is unknown.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/chat"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
	"google.golang.org/protobuf/proto"
)

// tapLink wraps a simulated radio link. It counts host writes and, once
// armed, loses every radio reply after the first host write that matches.
type tapLink struct {
	inner    transport.Link
	mu       sync.Mutex
	writes   int
	lose     func([]byte) bool
	dropping bool
}

func (l *tapLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.writes++
	if l.lose != nil && l.lose(p) {
		l.dropping = true
	}
	l.mu.Unlock()
	return l.inner.Write(p)
}
func (l *tapLink) Read(p []byte) (int, error) {
	n, err := l.inner.Read(p)
	l.mu.Lock()
	drop := l.dropping
	l.mu.Unlock()
	if drop {
		clear(p[:n])
		return 0, err
	}
	return n, err
}
func (l *tapLink) Close() error { return l.inner.Close() }
func (l *tapLink) count() int   { l.mu.Lock(); defer l.mu.Unlock(); return l.writes }
func (l *tapLink) loseRepliesAfter(match func([]byte) bool) {
	l.mu.Lock()
	l.lose = match
	l.mu.Unlock()
}

// meshtasticSet matches a framed ToRadio carrying an admin set request.
func meshtasticSet(p []byte) bool {
	if len(p) < 4 || p[0] != 0x94 || p[1] != 0xc3 || len(p) < 4+(int(p[2])<<8|int(p[3])) {
		return false
	}
	var tr pb.ToRadio
	if proto.Unmarshal(p[4:4+(int(p[2])<<8|int(p[3]))], &tr) != nil {
		return false
	}
	d := tr.GetPacket().GetDecoded()
	if d.GetPortnum() != pb.PortNum_ADMIN_APP {
		return false
	}
	var a pb.AdminMessage
	if proto.Unmarshal(d.GetPayload(), &a) != nil {
		return false
	}
	switch a.PayloadVariant.(type) {
	case *pb.AdminMessage_SetChannel, *pb.AdminMessage_SetConfig, *pb.AdminMessage_SetOwner, *pb.AdminMessage_SetModuleConfig:
		return true
	}
	return false
}

// meshcoreCommand matches a framed companion command ('<', u16 length, code).
func meshcoreCommand(code byte) func([]byte) bool {
	return func(p []byte) bool { return len(p) > 3 && p[0] == '<' && p[3] == code }
}

// identityFixture is one radio entry with a history store; open dials the
// radio currently answering at the endpoint.
type identityFixture struct {
	t     *testing.T
	h     *Hub
	e     *Entry
	store *chat.Store
	spec  transport.Spec
	auto  bool
	mu    sync.Mutex
	open  func() (transport.Link, error)
	links []*tapLink
}

func newIdentityFixture(t *testing.T, spec transport.Spec, auto bool, open func() (transport.Link, error)) *identityFixture {
	t.Helper()
	store, err := chat.Open("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f := &identityFixture{t: t, store: store, spec: spec, auto: auto, open: open}
	f.h = NewWithHistory(nil, store)
	t.Cleanup(f.h.Close)
	f.h.dial = func(context.Context, transport.Spec) (transport.Link, error) {
		f.mu.Lock()
		open := f.open
		f.mu.Unlock()
		l, err := open()
		if err != nil {
			return nil, err
		}
		tl := &tapLink{inner: l}
		f.mu.Lock()
		f.links = append(f.links, tl)
		f.mu.Unlock()
		return tl, nil
	}
	f.e, _ = f.h.Get("default")
	f.connect()
	return f
}

func openDevice(dev *mt.SimDevice) func() (transport.Link, error) {
	return func() (transport.Link, error) {
		l, err := dev.Open()
		if err != nil {
			return nil, err
		}
		return l.(transport.Link), nil
	}
}

func meshtasticFixture(t *testing.T, dev *mt.SimDevice, spec transport.Spec) *identityFixture {
	f := newIdentityFixture(t, spec, true, openDevice(dev))
	f.e.Manager.SetMeshtasticRebootWait(3 * time.Second)
	return f
}

func (f *identityFixture) connect() {
	f.t.Helper()
	if err := f.h.Connect(context.Background(), f.e, f.spec, f.auto); err != nil {
		f.t.Fatal(err)
	}
}

// reconnect starts a new session (the simulated port frees asynchronously).
func (f *identityFixture) reconnect() chat.Target {
	f.t.Helper()
	f.h.Disconnect(f.e)
	end := time.Now().Add(5 * time.Second)
	for {
		err := f.h.Connect(context.Background(), f.e, f.spec, f.auto)
		if err == nil {
			break
		}
		if time.Now().After(end) {
			f.t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return f.verifiedTarget()
}

func (f *identityFixture) link() *tapLink {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.links[len(f.links)-1]
}

// verifiedTarget waits for a ready radio with a network fingerprint.
func (f *identityFixture) verifiedTarget() chat.Target {
	f.t.Helper()
	var tg chat.Target
	end := time.Now().Add(10 * time.Second)
	for {
		var ready bool
		tg, ready, _ = f.h.HistoryTarget(f.e)
		if ready && tg.NetworkVerified() {
			return tg
		}
		if time.Now().After(end) {
			f.t.Fatal("no verified network fingerprint")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *identityFixture) draft() chat.Draft {
	ch := byte(0)
	d := chat.Draft{Channel: &ch, Text: "queued under the old network"}
	if f.spec.Protocol == "meshtastic" {
		d.To = mt.Broadcast
	}
	return d
}

func (f *identityFixture) queue(tg chat.Target) chat.Record {
	f.t.Helper()
	r, err := f.h.Queue(f.e, tg, f.draft())
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *identityFixture) status(id string) string {
	items, _, _ := f.store.List("default", "", "", nil, 500, 0)
	for _, r := range items {
		if r.ID == id {
			return r.Status
		}
	}
	return ""
}

// requireRefused asserts property 1 for record r queued under old.
func (f *identityFixture) requireRefused(r chat.Record, old chat.Target) {
	f.t.Helper()
	arrivals := f.store.UnreadSummary().Arrivals
	writes := f.link().count()
	if err := f.h.Dispatch(f.e, r.ID); err == nil {
		f.t.Fatal("draft queued under the old network fingerprint was released")
	}
	if _, err := f.h.Queue(f.e, old, f.draft()); err == nil {
		f.t.Fatal("stale target accepted for a new draft")
	}
	// Even a caller that bypasses the hub cannot send with the stale proof.
	var err error
	if f.spec.Protocol == "meshtastic" {
		err = f.e.Manager.ChatTrackedVerified(mt.Broadcast, 0, "stale", "", old.Network)
	} else {
		ch := byte(0)
		err = f.e.Manager.CoreChatTrackedVerified("", &ch, "stale", "", old.Network)
	}
	if err == nil {
		f.t.Fatal("session accepted the stale network proof")
	}
	if f.link().count() != writes {
		f.t.Fatal("a refused release wrote to the radio")
	}
	f.requireNotRetried(r, arrivals)
}

// requireNotRetried asserts that r stays queued and nothing was transmitted
// on its behalf (the simulators answer every text with an arrival).
func (f *identityFixture) requireNotRetried(r chat.Record, arrivals uint64) {
	f.t.Helper()
	time.Sleep(200 * time.Millisecond)
	if s := f.status(r.ID); s != "queued" {
		f.t.Fatalf("queued draft changed state without an explicit release: %q", s)
	}
	if a := f.store.UnreadSummary().Arrivals; a != arrivals {
		f.t.Fatal("a message was transmitted without an explicit release")
	}
}

// requireClosed asserts property 3: no fingerprint is published and nothing
// can be released. A connected radio in an unknown state also refuses new
// drafts; a disconnected one may keep an offline draft against its last
// binding, which is re-verified before any release.
func (f *identityFixture) requireClosed(r chat.Record, old chat.Target) {
	f.t.Helper()
	writes := f.link().count()
	tg, ready, _ := f.h.HistoryTarget(f.e)
	if ready && tg.NetworkVerified() {
		f.t.Fatal("fingerprint published while the radio state is unknown")
	}
	if err := f.h.Dispatch(f.e, r.ID); err == nil {
		f.t.Fatal("draft released while the radio state is unknown")
	}
	if ready {
		if _, err := f.h.Queue(f.e, old, f.draft()); err == nil {
			f.t.Fatal("draft queued while the radio state is unknown")
		}
	}
	if f.link().count() != writes {
		f.t.Fatal("a refused release wrote to the radio")
	}
	if s := f.status(r.ID); s != "queued" {
		f.t.Fatalf("draft state changed while closed: %q", s)
	}
}

// ---- Meshtastic ----

var identitySerial = transport.Spec{Kind: "serial", Address: "COM-ID", Protocol: "meshtastic"}

func editSection(t *testing.T, f *identityFixture, section string, expected, changes map[string]any) (session.MeshtasticEditResult, error) {
	t.Helper()
	cur := current(t, f.h, f.e, section)
	return f.h.EditMeshtastic(f.e, session.MeshtasticEdit{Local: cur.Local, Section: section, Revision: cur.Revision, Confirm: true,
		ConfirmReboot: true, AllowSecrets: true, Expected: expected, Changes: changes})
}

type meshtasticPath struct {
	name     string
	network  bool   // the change alters network material
	strategy string // the write plan the firmware table dictates
	change   func(t *testing.T, f *identityFixture) (session.MeshtasticEditResult, error)
}

var meshtasticPaths = []meshtasticPath{
	{"direct channel write", true, "direct", func(t *testing.T, f *identityFixture) (session.MeshtasticEditResult, error) {
		return editSection(t, f, "channel.0", map[string]any{"settings.name": "Demo"}, map[string]any{"settings.psk": []byte{2}})
	}},
	{"direct lora write", true, "direct", func(t *testing.T, f *identityFixture) (session.MeshtasticEditResult, error) {
		return editSection(t, f, "config.lora", map[string]any{"hop_limit": 3}, map[string]any{"hop_limit": 5})
	}},
	{"transactional lora write", true, "transaction", func(t *testing.T, f *identityFixture) (session.MeshtasticEditResult, error) {
		return editSection(t, f, "config.lora", map[string]any{"sx126x_rx_boosted_gain": false}, map[string]any{"sx126x_rx_boosted_gain": true})
	}},
	{"owner write", false, "transaction", func(t *testing.T, f *identityFixture) (session.MeshtasticEditResult, error) {
		return editSection(t, f, "owner", map[string]any{"long_name": "Simulated Heltec"}, map[string]any{"long_name": "Renamed node"})
	}},
}

func TestMeshtasticConfigPathsNetworkIdentity(t *testing.T) {
	for _, p := range meshtasticPaths {
		t.Run(p.name, func(t *testing.T) {
			f := meshtasticFixture(t, mt.NewSimDevice(mt.SimOptions{}), identitySerial)
			before := f.verifiedTarget()
			r := f.queue(before)
			arrivals := f.store.UnreadSummary().Arrivals
			res, err := p.change(t, f)
			if err != nil || res.Status != "verified" || res.Plan.Strategy != p.strategy {
				t.Fatalf("%+v %v", res, err)
			}
			after := f.verifiedTarget()
			if after.Identity != before.Identity {
				t.Fatal("identity changed")
			}
			if p.network {
				if after.Network == before.Network {
					t.Fatal("network change not reflected in the fingerprint")
				}
				f.requireRefused(r, before)
			} else {
				if after.Network != before.Network {
					t.Fatal("non-network setting changed the fingerprint")
				}
				f.requireNotRetried(r, arrivals)
			}
			// A new session on the same radio computes the same value.
			if again := f.reconnect(); again.Network != after.Network {
				t.Fatal("fingerprint differs from the one computed from fresh firmware state")
			}
			if p.network {
				f.requireRefused(r, before)
				return
			}
			// Unchanged network: released only explicitly, exactly once.
			if err = f.h.Dispatch(f.e, r.ID); err != nil {
				t.Fatal(err)
			}
			if err = f.h.Dispatch(f.e, r.ID); err == nil {
				t.Fatal("duplicate release")
			}
		})
	}
}

// Property 3 for Meshtastic writes: the radio applies a set whose
// acknowledgement and readback are lost (outcome unknown), and a radio that
// does not come back after a committed, rebooting write.
func TestMeshtasticConfigPathsFailClosed(t *testing.T) {
	for _, p := range meshtasticPaths {
		t.Run(p.name+"/lost acknowledgement", func(t *testing.T) {
			f := meshtasticFixture(t, mt.NewSimDevice(mt.SimOptions{}), identitySerial)
			before := f.verifiedTarget()
			r := f.queue(before)
			f.link().loseRepliesAfter(meshtasticSet)
			if _, err := p.change(t, f); err == nil {
				t.Fatal("unacknowledged write reported success")
			}
			if p.network {
				f.requireClosed(r, before)
			}
			// A fresh synchronization recomputes from what the radio reports.
			again := f.reconnect()
			if p.strategy == "direct" && again.Network == before.Network {
				t.Fatal("applied set not reflected after resynchronization")
			}
			if again.Network != before.Network {
				f.requireRefused(r, before)
			}
		})
		if p.strategy != "transaction" {
			continue
		}
		t.Run(p.name+"/radio unreachable", func(t *testing.T) {
			dev := mt.NewSimDevice(mt.SimOptions{})
			f := meshtasticFixture(t, dev, identitySerial)
			before := f.verifiedTarget()
			r := f.queue(before)
			arrivals := f.store.UnreadSummary().Arrivals
			f.e.Manager.SetMeshtasticRebootWait(500 * time.Millisecond)
			dev.SetDown(true) // the committed radio reboots and does not return
			_, err := p.change(t, f)
			if !errors.Is(err, session.ErrUnverified) {
				t.Fatalf("expected an unverified outcome: %v", err)
			}
			f.requireClosed(r, before)
			dev.SetDown(false)
			after := f.verifiedTarget() // automatic reconnect, fresh sync
			if p.network {
				if after.Network == before.Network {
					t.Fatal("committed network change not reflected")
				}
				f.requireRefused(r, before)
			} else {
				if after.Network != before.Network {
					t.Fatal("owner change altered the fingerprint")
				}
				f.requireNotRetried(r, arrivals)
			}
		})
	}
}

// Restore uses the same write paths; the fingerprint follows the restored
// firmware state and returns to the original state's value.
func TestMeshtasticRestoreNetworkIdentity(t *testing.T) {
	f := meshtasticFixture(t, mt.NewSimDevice(mt.SimOptions{}), identitySerial)
	original := f.verifiedTarget()
	pass := "a lengthy identity test passphrase"
	full, err := f.h.BackupMeshtastic(f.e, MeshtasticBackupRequest{Passphrase: pass, IncludeSecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	rekey := func() chat.Target {
		t.Helper()
		if _, err := editSection(t, f, "channel.0", map[string]any{"settings.name": "Demo"}, map[string]any{"settings.psk": []byte{2}}); err != nil {
			t.Fatal(err)
		}
		return f.verifiedTarget()
	}
	restore := func() error {
		preview, err := f.h.RestoreMeshtastic(f.e, MeshtasticRestoreRequest{Bundle: full.Bundle, Passphrase: pass})
		if err != nil {
			return err
		}
		_, err = f.h.RestoreMeshtastic(f.e, MeshtasticRestoreRequest{Bundle: full.Bundle, Passphrase: pass, Section: "channel.0",
			Revision: preview.Revision, Confirm: true, ConfirmReboot: true, AllowSecrets: true})
		return err
	}
	changed := rekey()
	if changed.Network == original.Network {
		t.Fatal("edit not reflected")
	}
	r := f.queue(changed)
	// A restore whose acknowledgement is lost fails closed.
	f.link().loseRepliesAfter(meshtasticSet)
	if err = restore(); err == nil {
		t.Fatal("unacknowledged restore reported success")
	}
	f.requireClosed(r, changed)
	if restored := f.reconnect(); restored.Network != original.Network {
		t.Fatal("fingerprint of the restored state differs from the original state's")
	}
	f.requireRefused(r, changed)
	// A verified restore.
	changed = rekey()
	r2 := f.queue(changed)
	if err = restore(); err != nil {
		t.Fatal(err)
	}
	after := f.verifiedTarget()
	if after.Network != original.Network {
		t.Fatal("verified restore did not return to the original fingerprint")
	}
	f.requireRefused(r2, changed)
	if again := f.reconnect(); again.Network != after.Network {
		t.Fatal("restore fingerprint not reproduced by a fresh session")
	}
}

// Native BLE reconnect: every new session recomputes the fingerprint. An
// unchanged radio keeps old drafts releasable only by explicit action; the
// outage fails closed; a configuration changed while disconnected (here: the
// same node, re-keyed by another client) blocks them.
func TestMeshtasticNativeBLEReconnectNetworkIdentity(t *testing.T) {
	original := mt.NewSimDevice(mt.SimOptions{})
	rekeyed := mt.NewSimDevice(mt.SimOptions{})
	g := meshtasticFixture(t, rekeyed, identitySerial)
	g.verifiedTarget()
	if _, err := editSection(t, g, "channel.0", map[string]any{"settings.name": "Demo"}, map[string]any{"settings.psk": []byte{3}}); err != nil {
		t.Fatal(err)
	}
	g.h.Disconnect(g.e)

	ble := transport.Spec{Kind: transport.KindNativeBLE, Address: bleAddr, Protocol: "meshtastic"}
	f := meshtasticFixture(t, original, ble)
	before := f.verifiedTarget()
	r := f.queue(before)
	arrivals := f.store.UnreadSummary().Arrivals

	// Unchanged radio: the link drops and the hub reconnects by itself.
	first := f.link()
	original.Reboot()
	waitFor(t, func() bool { return f.link() != first })
	if after := f.verifiedTarget(); after.Network != before.Network {
		t.Fatal("unchanged radio produced a different fingerprint after reconnect")
	}
	f.requireNotRetried(r, arrivals)

	// Outage: the radio is unreachable; nothing can be queued or released.
	original.SetDown(true)
	second := f.link()
	original.Reboot()
	waitFor(t, func() bool { return !f.e.Manager.Snapshot(0).Connected })
	f.requireClosed(r, before)

	// The endpoint now answers with the re-keyed configuration.
	f.mu.Lock()
	f.open = openDevice(rekeyed)
	f.mu.Unlock()
	waitFor(t, func() bool { return f.link() != second })
	after := f.verifiedTarget()
	if after.Identity != before.Identity || after.Network == before.Network {
		t.Fatal("configuration changed while disconnected not detected")
	}
	f.requireRefused(r, before)
}

// ---- MeshCore ----

func meshcoreFixture(t *testing.T) *identityFixture {
	return newIdentityFixture(t, transport.Spec{Kind: "serial", Address: "COM-MC", Protocol: "meshcore"}, false,
		func() (transport.Link, error) { return mc.Simulate().(transport.Link), nil })
}

// rereadSlots reads every channel slot afresh, from which the client
// recomputes the fingerprint.
func (f *identityFixture) rereadSlots() chat.Target {
	f.t.Helper()
	max := f.e.Manager.Snapshot(0).MeshCore.Device.MaxChannels
	for i := byte(0); i < max; i++ {
		if _, err := f.h.CoreChannel(f.e, i); err != nil {
			f.t.Fatal(err)
		}
	}
	return f.verifiedTarget()
}

func (f *identityFixture) setRF(identity string, next mc.RFSettings) error {
	ds, err := f.h.CoreDeviceSettings(f.e, nil)
	if err != nil {
		return err
	}
	cur := ds.RF
	next.Power = cur.Power
	_, err = f.h.CoreDeviceSettings(f.e, &mc.DeviceChange{Identity: identity, ExpectedName: ds.Self.Name, Confirm: true, RF: &next, ExpectedRF: &cur})
	return err
}

var (
	defaultRF = mc.RFSettings{FrequencyKHz: 910525, BandwidthHz: 62500, SF: 7, CR: 5}
	otherRF   = mc.RFSettings{FrequencyKHz: 915000, BandwidthHz: 125000, SF: 9, CR: 6}
	repeatRF  = mc.RFSettings{FrequencyKHz: 918000, BandwidthHz: 62500, SF: 7, CR: 5}
)

func TestMeshCoreModemChangeNetworkIdentity(t *testing.T) {
	f := meshcoreFixture(t)
	before := f.verifiedTarget()
	r := f.queue(before)
	if err := f.setRF(before.Identity, otherRF); err != nil {
		t.Fatal(err)
	}
	// 3. The old slot proofs were discarded with the modem change: closed
	// until every slot has been read again.
	f.requireClosed(r, before)
	// 2. Fresh slot reads recompute a new fingerprint ...
	after := f.rereadSlots()
	if after.Network == before.Network {
		t.Fatal("modem change not reflected")
	}
	// 1. ... under which the old draft is refused.
	f.requireRefused(r, before)
	// The fingerprint is a function of the reported state: the original
	// modem settings reproduce the original value.
	if err := f.setRF(before.Identity, defaultRF); err != nil {
		t.Fatal(err)
	}
	f.requireClosed(r, before)
	if back := f.rereadSlots(); back.Network != before.Network {
		t.Fatal("original modem settings did not reproduce the original fingerprint")
	}
	// A lost modem reply closes the session: fail closed until reconnect.
	f.link().loseRepliesAfter(meshcoreCommand(11))
	if err := f.setRF(before.Identity, otherRF); err == nil {
		t.Fatal("unacknowledged modem change reported success")
	}
	f.requireClosed(r, before)
	f.reconnect()
}

func TestMeshCoreChannelChangeNetworkIdentity(t *testing.T) {
	f := meshcoreFixture(t)
	before := f.verifiedTarget()
	r := f.queue(before)
	slot, err := f.h.CoreChannel(f.e, 0)
	if err != nil {
		t.Fatal(err)
	}
	change := mc.ChannelChange{Index: 0, Name: slot.Name, Secret: "22222222222222222222222222222222", Confirm: true, ExpectedName: slot.Name, Revision: slot.Revision}
	if _, err = f.h.CoreSetChannel(f.e, before.Identity, change); err != nil {
		t.Fatal(err)
	}
	after := f.verifiedTarget() // recomputed from the verified readback
	if after.Network == before.Network {
		t.Fatal("same-name key change not reflected")
	}
	f.requireRefused(r, before)
	if again := f.rereadSlots(); again.Network != after.Network {
		t.Fatal("fingerprint differs from fresh slot reads")
	}
	// A lost channel write reply closes the session: fail closed.
	slot, _ = f.h.CoreChannel(f.e, 0)
	change.Secret, change.Revision = "33333333333333333333333333333333", slot.Revision
	f.link().loseRepliesAfter(meshcoreCommand(0x20))
	if _, err = f.h.CoreSetChannel(f.e, before.Identity, change); err == nil {
		t.Fatal("unacknowledged channel write reported success")
	}
	f.requireClosed(r, before)
}

// Tuning and radio options are not network material: the fingerprint stays,
// is reproduced by fresh slot reads, and lost replies still fail closed.
func TestMeshCoreLocalOptionsNetworkIdentity(t *testing.T) {
	for _, c := range []struct {
		name   string
		code   byte
		change func(f *identityFixture, identity string) error
	}{
		{"tuning", 21, func(f *identityFixture, identity string) error {
			cur, err := f.h.CoreTuning(f.e, nil)
			if err != nil {
				return err
			}
			next := cur
			next.RxDelayBaseMilli = cur.RxDelayBaseMilli + 1000
			_, err = f.h.CoreTuning(f.e, &mc.TuningChange{Identity: identity, Expected: cur, Tuning: next, Confirm: true})
			return err
		}},
		{"path hash mode", 61, func(f *identityFixture, identity string) error {
			cur, err := f.h.CoreRadioOptions(f.e, nil)
			if err != nil {
				return err
			}
			mode := (*cur.PathHashMode + 1) % 3
			_, err = f.h.CoreRadioOptions(f.e, &mc.RadioOptionsChange{Identity: identity, PathHashMode: &mode, ExpectedPathHashMode: cur.PathHashMode, Confirm: true})
			return err
		}},
		{"client repeat", 11, func(f *identityFixture, identity string) error {
			cur, err := f.h.CoreRadioOptions(f.e, nil)
			if err != nil {
				return err
			}
			on := !*cur.ClientRepeat
			_, err = f.h.CoreRadioOptions(f.e, &mc.RadioOptionsChange{Identity: identity, ClientRepeat: &on, ExpectedClientRepeat: cur.ClientRepeat, Confirm: true})
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := meshcoreFixture(t)
			identity := f.verifiedTarget().Identity
			// Client repeat is only allowed on a repeat frequency.
			if err := f.setRF(identity, repeatRF); err != nil {
				t.Fatal(err)
			}
			before := f.rereadSlots()
			r := f.queue(before)
			arrivals := f.store.UnreadSummary().Arrivals
			if err := c.change(f, identity); err != nil {
				t.Fatal(err)
			}
			after := f.verifiedTarget()
			if after.Network != before.Network {
				t.Fatal("local option changed the network fingerprint")
			}
			f.requireNotRetried(r, arrivals)
			if again := f.rereadSlots(); again.Network != before.Network {
				t.Fatal("fingerprint differs from fresh slot reads")
			}
			f.link().loseRepliesAfter(meshcoreCommand(c.code))
			if err := c.change(f, identity); err == nil {
				t.Fatal("unacknowledged change reported success")
			}
			f.requireClosed(r, before)
		})
	}
}

// Restore of the modem and of a channel slot goes through the same paths.
func TestMeshCoreRestoreNetworkIdentity(t *testing.T) {
	f := meshcoreFixture(t)
	original := f.verifiedTarget()
	pass := "a lengthy identity test passphrase"
	bundle, err := f.h.BackupSettings(f.e, SettingsBackupRequest{Passphrase: pass, AllChannels: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.setRF(original.Identity, otherRF); err != nil {
		t.Fatal(err)
	}
	slot, _ := f.h.CoreChannel(f.e, 0)
	if _, err = f.h.CoreSetChannel(f.e, original.Identity, mc.ChannelChange{Index: 0, Name: slot.Name, Secret: "44444444444444444444444444444444", Confirm: true, ExpectedName: slot.Name, Revision: slot.Revision}); err != nil {
		t.Fatal(err)
	}
	changed := f.rereadSlots()
	r := f.queue(changed)
	apply := func(section string) {
		t.Helper()
		preview, err := f.h.RestoreSettings(f.e, SettingsRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.h.RestoreSettings(f.e, SettingsRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass, Section: section, Revision: preview.Revision, Confirm: true}); err != nil {
			t.Fatal(section, err)
		}
	}
	apply("rf-modem")
	f.requireClosed(r, changed)
	mid := f.rereadSlots()
	if mid.Network == changed.Network || mid.Network == original.Network {
		t.Fatal("partial restore fingerprint not distinct")
	}
	f.requireRefused(r, changed)
	apply("channel:0")
	if restored := f.verifiedTarget(); restored.Network != original.Network {
		t.Fatal("restored state did not reproduce the original fingerprint")
	}
	f.requireRefused(r, changed)
}
