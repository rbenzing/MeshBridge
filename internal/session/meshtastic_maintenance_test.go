package session

import (
	"errors"
	"strings"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// newSimRadioWith is newSimRadio for a radio with options.
func newSimRadioWith(t *testing.T, o mt.SimOptions) *simRadio {
	r := &simRadio{t: t, m: new(Manager), dev: mt.NewSimDevice(o), stop: make(chan struct{})}
	r.reconnect.Store(true)
	r.connect()
	go r.loop()
	t.Cleanup(func() { close(r.stop); r.m.Disconnect() })
	return r
}

func (r *simRadio) state() MeshtasticDeviceState {
	r.t.Helper()
	st, e := r.m.MeshtasticDeviceState()
	if e != nil {
		r.t.Fatal(e)
	}
	return st
}

func (r *simRadio) command(c MeshtasticCommand) MeshtasticCommand {
	st := r.state()
	c.Local, c.Revision, c.Confirm = st.Local, st.Revision, true
	return c
}

func expectErr(t *testing.T, e error, want string) {
	t.Helper()
	if e == nil || !strings.Contains(e.Error(), want) {
		t.Fatalf("expected an error containing %q, got %v", want, e)
	}
}

func TestMeshtasticDeviceStateAndFirmwareGate(t *testing.T) {
	r := newSimRadio(t)
	st := r.state()
	if !st.Support.InRange || st.Firmware != mt.SimulatorFirmware || st.Revision == "" || len(st.Operations) == 0 || len(st.Regions) != 27 || st.Support.Range.Min != "2.7.26" {
		t.Fatalf("%+v", st)
	}
	for _, fw := range []string{"2.7.15.567b8ea", "2.8.0.0", "unknown"} {
		o := newSimRadioWith(t, mt.SimOptions{Firmware: fw})
		st := o.state()
		if st.Support.InRange {
			t.Fatalf("%s accepted", fw)
		}
		d, e := o.m.MeshtasticSection("config.display", false) // reads keep working
		if e != nil {
			t.Fatal(e)
		}
		edit := MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true,
			Expected: map[string]any{"heading_bold": false}, Changes: map[string]any{"heading_bold": true}}
		_, e = o.m.EditMeshtastic(edit)
		expectErr(t, e, "writes are refused")
		_, e = o.m.RunMeshtasticOperation(mt.OpRemoveNode, o.command(MeshtasticCommand{Node: mt.SimOffline}))
		expectErr(t, e, "writes are refused")
		if _, commits := o.dev.Stats(); commits != 0 || len(o.dev.NodeNumbers()) != 4 {
			t.Fatal("a command reached unvalidated firmware")
		}
	}
}

func TestMeshtasticOperationRefusals(t *testing.T) {
	r := newSimRadio(t)
	pos := mt.FixedPosition{LatitudeI: 265620000, LongitudeI: -818620000, Altitude: 5}
	cases := []struct {
		name, op string
		c        func() MeshtasticCommand
		recon    bool
		want     string
	}{
		{"no confirm", mt.OpRemoveNode, func() MeshtasticCommand {
			c := r.command(MeshtasticCommand{Node: mt.SimOffline})
			c.Confirm = false
			return c
		}, true, "confirmation"},
		{"wrong node", mt.OpRemoveNode, func() MeshtasticCommand { c := r.command(MeshtasticCommand{Node: mt.SimOffline}); c.Local++; return c }, true, "identity"},
		{"stale revision", mt.OpRemoveNode, func() MeshtasticCommand {
			c := r.command(MeshtasticCommand{Node: mt.SimOffline})
			c.Revision += "x"
			return c
		}, true, "refresh"},
		{"no acknowledgement", mt.OpReboot, func() MeshtasticCommand { return r.command(MeshtasticCommand{}) }, true, `acknowledge "disruptive"`},
		{"wrong acknowledgement", mt.OpFactoryResetDevice, func() MeshtasticCommand { return r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}) }, true, `acknowledge "destructive"`},
		{"no reconnect", mt.OpReboot, func() MeshtasticCommand { return r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}) }, false, "automatic reconnect"},
		{"local node target", mt.OpRemoveNode, func() MeshtasticCommand { c := r.command(MeshtasticCommand{}); c.Node = c.Local; return c }, true, "local node"},
		{"broadcast target", mt.OpSetIgnoredNode, func() MeshtasticCommand { return r.command(MeshtasticCommand{Node: mt.Broadcast}) }, true, "broadcast"},
		{"no position", mt.OpSetFixedPosition, func() MeshtasticCommand { return r.command(MeshtasticCommand{}) }, true, "position is required"},
		{"0/0 position", mt.OpSetFixedPosition, func() MeshtasticCommand { return r.command(MeshtasticCommand{Position: &mt.FixedPosition{}}) }, true, "no position"},
		{"latitude", mt.OpSetFixedPosition, func() MeshtasticCommand {
			p := pos
			p.LatitudeI = 900000001
			return r.command(MeshtasticCommand{Position: &p})
		}, true, "±90"},
		{"unknown op", "format-flash", func() MeshtasticCommand { return r.command(MeshtasticCommand{}) }, true, "unknown"},
	}
	for _, c := range cases {
		_, e := r.m.MeshtasticOperation(c.op, c.c(), c.recon)
		if e == nil || !strings.Contains(e.Error(), c.want) {
			t.Errorf("%s: %v", c.name, e)
		}
	}
	if reboots, _ := r.dev.Stats(); reboots != 0 || len(r.dev.NodeNumbers()) != 4 {
		t.Fatal("a refused command reached the radio")
	}
	// Revisions are bound to the session: a reconnect makes them stale.
	c := r.command(MeshtasticCommand{Node: mt.SimOffline})
	r.m.Disconnect()
	r.waitReady()
	_, e := r.m.MeshtasticOperation(mt.OpRemoveNode, c, true)
	expectErr(t, e, "refresh")
}

func TestMeshtasticReboot(t *testing.T) {
	r := newSimRadio(t)
	before := r.state()
	res, e := r.m.RunMeshtasticOperation(mt.OpReboot, r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}))
	if e != nil || res.Status != "verified" || !res.Rebooted || res.Risk != mt.RiskDisruptive || res.Local != before.Local {
		t.Fatal(res, e)
	}
	after := r.state()
	if reboots, _ := r.dev.Stats(); reboots != 1 || after.RebootCount != before.RebootCount+1 || after.Revision == before.Revision {
		t.Fatal(reboots, after)
	}
	// A lost command: no restart follows, the wait ends unverified.
	r.m.SetMeshtasticRebootWait(400 * time.Millisecond)
	r.dev.FailNextSet(0)
	_, e = r.m.RunMeshtasticOperation(mt.OpReboot, r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}))
	if !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}
	r.waitReady()
	// A NAK: not executed, nothing pending.
	r.dev.FailNextSet(32)
	_, e = r.m.RunMeshtasticOperation(mt.OpReboot, r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}))
	expectErr(t, e, "not executed")
	if _, e = r.m.MeshtasticSection("config.display", false); e != nil {
		t.Fatal("reads blocked after a rejected command", e)
	}
}

func TestMeshtasticShutdown(t *testing.T) {
	r := newSimRadio(t)
	r.reconnect.Store(false) // the result tells the caller not to reconnect
	res, e := r.m.RunMeshtasticOperation(mt.OpShutdown, r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive}))
	if e != nil || res.Status != "acknowledged" || !res.SessionEnded || !res.StopReconnect || res.Rebooted {
		t.Fatal(res, e)
	}
	if r.m.Snapshot(0).Connected {
		t.Fatal("session still connected after shutdown")
	}
	deadline := time.Now().Add(2 * time.Second)
	for r.dev.Shutdowns() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("simulated radio did not power off")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, e = r.dev.Open(); e == nil {
		t.Fatal("a powered-off radio accepted a connection")
	}
}

func TestMeshtasticFactoryReset(t *testing.T) {
	for _, op := range []string{mt.OpFactoryResetConfig, mt.OpFactoryResetDevice} {
		t.Run(op, func(t *testing.T) {
			r := newSimRadio(t)
			r.m.SetNetworkKey([32]byte{7})
			r.m.Disconnect()
			r.waitReady()
			proof := r.m.Snapshot(0).Network
			oldKey := sectionValue(mustSection(t, r.m, "owner"), "public_key")
			if proof == "" {
				t.Fatal("no network proof")
			}
			res, e := r.m.RunMeshtasticOperation(op, r.command(MeshtasticCommand{Acknowledge: mt.RiskDestructive}))
			if e != nil || res.Status != "verified" || !res.NewDevice || !res.NetworkInvalidated || res.NewLocal == 0 {
				t.Fatal(res, e)
			}
			if lora := mustSection(t, r.m, "config.lora"); sectionValue(lora, "region") != "UNSET" {
				t.Fatal("not in factory state")
			}
			if len(r.dev.NodeNumbers()) != 0 {
				t.Fatal("node database kept")
			}
			if e = r.m.ChatTrackedVerified(mt.Broadcast, 0, "old network", "", proof); e == nil {
				t.Fatal("the pre-reset network proof was accepted")
			}
			// First-run setup: the region set regenerates (config reset) or
			// creates (device reset) the PKI key pair.
			setRegion(t, r, "EU_868")
			newKey := sectionValue(mustSection(t, r.m, "owner"), "public_key")
			if same := string(newKey.([]byte)) == string(oldKey.([]byte)); same != (op == mt.OpFactoryResetConfig) {
				t.Fatalf("%s: public key kept = %v", op, same)
			}
		})
	}
	// factory_reset_device erases the ESP32 reboot counter: after an earlier
	// restart the counter is 1 again, so the restart cannot be proven.
	r := newSimRadio(t)
	if _, e := r.m.RunMeshtasticOperation(mt.OpReboot, r.command(MeshtasticCommand{Acknowledge: mt.RiskDisruptive})); e != nil {
		t.Fatal(e)
	}
	r.m.SetMeshtasticRebootWait(time.Second)
	_, e := r.m.RunMeshtasticOperation(mt.OpFactoryResetDevice, r.command(MeshtasticCommand{Acknowledge: mt.RiskDestructive}))
	if !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}
}

func mustSection(t *testing.T, m *Manager, id string) MeshtasticSection {
	t.Helper()
	v, e := m.MeshtasticSection(id, false)
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func setRegion(t *testing.T, r *simRadio, region string) MeshtasticEditResult {
	t.Helper()
	lora := mustSection(t, r.m, "config.lora")
	res, e := r.m.EditMeshtastic(MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"region": sectionValue(lora, "region")}, Changes: map[string]any{"region": region}})
	if e != nil {
		t.Fatal(e)
	}
	return res
}

// The essential first-run step: a factory radio (region UNSET, not
// transmitting) gets its region; firmware enables tx, applies the region's
// power limit and duty-cycle MQTT default, and reboots; the network proof
// follows the new RF identity.
func TestMeshtasticFirstRunRegion(t *testing.T) {
	r := newSimRadioWith(t, mt.SimOptions{Factory: true})
	r.m.SetNetworkKey([32]byte{3})
	r.m.Disconnect()
	r.waitReady()
	proof := r.m.Snapshot(0).Network
	lora := mustSection(t, r.m, "config.lora")
	if sectionValue(lora, "region") != "UNSET" || sectionValue(lora, "tx_power") != int32(30) {
		t.Fatalf("%+v", lora.Fields)
	}
	plan, e := r.m.PlanMeshtastic(MeshtasticEdit{Local: lora.Local, Section: "config.lora", Changes: map[string]any{"region": "EU_868"}})
	if e != nil || plan.Strategy != "transaction" || !plan.Reboot {
		t.Fatal(plan, e)
	}
	res := setRegion(t, r, "EU_868")
	after := res.After
	if !res.Rebooted || sectionValue(after, "region") != "EU_868" || sectionValue(after, "tx_power") != int32(27) ||
		sectionValue(after, "ignore_mqtt") != true || sectionValue(after, "tx_enabled") != true {
		t.Fatalf("%+v", after.Fields)
	}
	if now := r.m.Snapshot(0).Network; now == proof || now == "" {
		t.Fatal("network proof not renewed for the new region")
	}
	if e = r.m.ChatTrackedVerified(mt.Broadcast, 0, "old", "", proof); e == nil {
		t.Fatal("pre-region proof accepted")
	}
	// Regional refusals end to end: power, slot, region.
	for _, c := range []map[string]any{{"tx_power": 28}, {"channel_num": 2}, {"region": "LORA_24"}, {"region": "UNSET"}, {"modem_preset": "SHORT_TURBO"}} {
		lora = mustSection(t, r.m, "config.lora")
		exp := map[string]any{}
		for k := range c {
			exp[k] = sectionValue(lora, k)
		}
		if _, e = r.m.EditMeshtastic(MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true, ConfirmReboot: true,
			Expected: exp, Changes: c}); e == nil {
			t.Errorf("%v accepted", c)
		}
	}
	// A valid change within the region limits.
	lora = mustSection(t, r.m, "config.lora")
	if res, e = r.m.EditMeshtastic(MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"tx_power": int32(27), "ignore_incoming": []any{}}, Changes: map[string]any{"tx_power": 14, "ignore_incoming": []any{mt.SimOffline}}}); e != nil ||
		sectionValue(res.After, "tx_power") != int32(14) {
		t.Fatal(res, e)
	}
}

func TestMeshtasticNodeCommands(t *testing.T) {
	r := newSimRadio(t)
	run := func(op string, node uint32) (MeshtasticOperationResult, error) {
		return r.m.RunMeshtasticOperation(op, r.command(MeshtasticCommand{Node: node}))
	}
	for _, c := range []struct {
		op   string
		want [2]bool
	}{
		{mt.OpSetFavoriteNode, [2]bool{true, false}}, {mt.OpRemoveFavoriteNode, [2]bool{false, false}},
		{mt.OpSetIgnoredNode, [2]bool{false, true}}, {mt.OpRemoveIgnoredNode, [2]bool{false, false}},
	} {
		res, e := run(c.op, mt.SimChatty)
		if e != nil || res.Status != "verified" || r.dev.NodeNumbers()[mt.SimChatty] != c.want {
			t.Fatal(c.op, res, e)
		}
	}
	res, e := run(mt.OpRemoveNode, mt.SimOffline)
	if e != nil || res.Status != "verified" {
		t.Fatal(res, e)
	}
	for _, n := range r.m.Snapshot(0).Nodes {
		if n.ID == mt.SimOffline {
			t.Fatal("removed node still listed by the session")
		}
	}
	// Firmware ignores unknown nodes: the readback shows it.
	_, e = run(mt.OpSetFavoriteNode, 0x01020304)
	if !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}
	// Lost request and NAK.
	r.dev.FailNextSet(0)
	if _, e = run(mt.OpRemoveNode, mt.SimDistant); !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}
	r.dev.FailNextSet(32)
	_, e = run(mt.OpRemoveNode, mt.SimDistant)
	expectErr(t, e, "not executed")
	if _, ok := r.dev.NodeNumbers()[mt.SimDistant]; !ok {
		t.Fatal("failed commands changed the node database")
	}
}

func TestMeshtasticNodeDBReset(t *testing.T) {
	r := newSimRadio(t)
	if _, e := r.m.RunMeshtasticOperation(mt.OpSetFavoriteNode, r.command(MeshtasticCommand{Node: mt.SimChatty})); e != nil {
		t.Fatal(e)
	}
	res, e := r.m.RunMeshtasticOperation(mt.OpNodeDBReset, r.command(MeshtasticCommand{Acknowledge: mt.RiskDestructive, KeepFavorites: true}))
	if e != nil || !res.Rebooted || res.Status != "verified" {
		t.Fatal(res, e)
	}
	if n := r.dev.NodeNumbers(); len(n) != 1 || !n[mt.SimChatty][0] {
		t.Fatal(n)
	}
	if res, e = r.m.RunMeshtasticOperation(mt.OpNodeDBReset, r.command(MeshtasticCommand{Acknowledge: mt.RiskDestructive})); e != nil || len(r.dev.NodeNumbers()) != 0 {
		t.Fatal(res, e)
	}
}

func TestMeshtasticFixedPosition(t *testing.T) {
	r := newSimRadio(t)
	pos := &mt.FixedPosition{LatitudeI: 265620000, LongitudeI: -818620000, Altitude: 5}
	res, e := r.m.RunMeshtasticOperation(mt.OpSetFixedPosition, r.command(MeshtasticCommand{Position: pos}))
	if e != nil || res.Status != "verified" || strings.Contains(res.Detail, "26562") {
		t.Fatal(res, e)
	}
	if sectionValue(mustSection(t, r.m, "config.position"), "fixed_position") != true {
		t.Fatal("fixed_position not set")
	}
	if strings.Contains(pos.String()+(*pos).GoString(), "26562") {
		t.Fatal("coordinates printed")
	}
	if res, e = r.m.RunMeshtasticOperation(mt.OpRemoveFixedPosition, r.command(MeshtasticCommand{})); e != nil || res.Status != "verified" {
		t.Fatal(res, e)
	}
}
