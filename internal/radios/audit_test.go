package radios

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
)

func auditStore(t *testing.T) (*audit.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.sqlite3")
	s, err := audit.Open(path, audit.Options{AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func allReceipts(t *testing.T, s *audit.Store) []audit.Receipt {
	t.Helper()
	p, err := s.List(audit.Query{Limit: audit.MaxLimit, Identifiers: true})
	if err != nil {
		t.Fatal(err)
	}
	return p.Receipts
}

// latest checks the newest receipt's operation, outcome and error class.
func latest(t *testing.T, s *audit.Store, op string, outcome audit.Outcome, class string) audit.Receipt {
	t.Helper()
	r := allReceipts(t, s)
	if len(r) == 0 {
		t.Fatal("no receipt")
	}
	if r[0].Operation != op || r[0].Outcome != outcome || r[0].ErrorClass != class {
		t.Fatalf("receipt %s/%s/%s, want %s/%s/%s", r[0].Operation, r[0].Outcome, r[0].ErrorClass, op, outcome, class)
	}
	return r[0]
}

func receiptCount(t *testing.T, s *audit.Store) int { t.Helper(); return len(allReceipts(t, s)) }

func verified(t *testing.T, s *audit.Store) {
	t.Helper()
	r, err := s.Verify()
	if err != nil || !r.OK {
		t.Fatalf("chain: %+v %v", r, err)
	}
}

func TestMeshtasticWriteReceipts(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	s, _ := auditStore(t)
	h.SetAudit(s)
	identity := fmt.Sprintf("%08x", e.Manager.Snapshot(0).Local)
	lora := current(t, h, e, "config.lora")
	hop := func(rev string, from, to int) session.MeshtasticEdit {
		return session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: rev, Confirm: true,
			Expected: map[string]any{"hop_limit": from}, Changes: map[string]any{"hop_limit": to}}
	}
	// Refused before sending: stale revision, missing reboot confirmation.
	if _, err := h.EditMeshtastic(e, hop("stale", 3, 5)); err == nil {
		t.Fatal("stale revision accepted")
	}
	r := latest(t, s, "meshtastic.section.set", audit.Refused, "stale")
	if r.Target != "config.lora" || r.Identity != identity || r.Device != s.DeviceID("meshtastic", identity) || r.Protocol != "meshtastic" ||
		strings.Join(r.Changes, ",") != "hop_limit" || r.Risk != "write" || r.Radio != "default" || r.Finished == nil {
		t.Fatalf("%+v", r)
	}
	preset := session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true,
		Expected: map[string]any{"modem_preset": "LONG_FAST"}, Changes: map[string]any{"modem_preset": "MEDIUM_FAST"}}
	if _, err := h.EditMeshtastic(e, preset); err == nil {
		t.Fatal("reboot without confirmation")
	}
	latest(t, s, "meshtastic.section.set", audit.Refused, "confirmation")
	// Verified direct write: digests and plan.
	res, err := h.EditMeshtastic(e, hop(lora.Revision, 3, 5))
	if err != nil {
		t.Fatal(err)
	}
	r = latest(t, s, "meshtastic.section.set", audit.Verified, "")
	if r.Plan == nil || r.Plan.Strategy != "direct" || r.Plan.Rebooted || r.Before == "" || r.After == "" || r.Before == r.After || res.Status != "verified" {
		t.Fatalf("%+v", r)
	}
	// The radio rejects the set: failed.
	lora = current(t, h, e, "config.lora")
	dev.FailNextSet(32) // BAD_REQUEST
	if _, err = h.EditMeshtastic(e, hop(lora.Revision, 5, 6)); err == nil {
		t.Fatal("rejected set reported success")
	}
	latest(t, s, "meshtastic.section.set", audit.Failed, "radio-rejected")
	// The set is lost: unverified.
	lora = current(t, h, e, "config.lora")
	dev.FailNextSet(0)
	if _, err = h.EditMeshtastic(e, hop(lora.Revision, 5, 6)); !errors.Is(err, session.ErrUnverified) {
		t.Fatal(err)
	}
	latest(t, s, "meshtastic.section.set", audit.Unverified, "unverified")
	// Verified transactional write: reboot, reconnect, readback.
	lora = current(t, h, e, "config.lora")
	preset.Revision, preset.ConfirmReboot = lora.Revision, true
	if _, err = h.EditMeshtastic(e, preset); err != nil {
		t.Fatal(err)
	}
	r = latest(t, s, "meshtastic.section.set", audit.Verified, "")
	if r.Plan == nil || r.Plan.Strategy != "transaction" || !r.Plan.Reboot || !r.Plan.Rebooted || strings.Join(r.Acknowledged, ",") != "confirmReboot" {
		t.Fatalf("%+v", r.Plan)
	}
	// The radio does not come back after the commit: unverified.
	e.Manager.SetMeshtasticRebootWait(time.Second)
	d := current(t, h, e, "config.display")
	dev.SetDown(true)
	_, err = h.EditMeshtastic(e, session.MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"screen_on_secs": 60}, Changes: map[string]any{"screen_on_secs": 120}})
	if !errors.Is(err, session.ErrUnverified) {
		t.Fatal(err)
	}
	latest(t, s, "meshtastic.section.set", audit.Unverified, "unverified")
	dev.SetDown(false)
	waitFor(t, func() bool { return e.Manager.Snapshot(0).Ready })
	e.Manager.SetMeshtasticRebootWait(0)
	// Legacy display and local-config routes.
	live, err := h.DisplaySettings(e, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := uint32(240)
	if _, err = h.DisplaySettings(e, &mt.DisplayEdit{Local: live.Local, Revision: live.Revision, Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &n}); err != nil {
		t.Fatal(err)
	}
	r = latest(t, s, "meshtastic.display.set", audit.Verified, "")
	if r.Target != "display" || strings.Join(r.Changes, ",") != "screenOnSeconds" || r.Plan == nil || !r.Plan.Rebooted || r.After == "" {
		t.Fatalf("%+v", r)
	}
	if _, err = h.DisplaySettings(e, &mt.DisplayEdit{Local: live.Local, Revision: "stale", Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &n}); err == nil {
		t.Fatal("stale display edit accepted")
	}
	latest(t, s, "meshtastic.display.set", audit.Refused, "stale")
	cfg, err := h.LocalConfig(e, "device", nil)
	if err != nil {
		t.Fatal(err)
	}
	var field mt.ConfigField
	for _, f := range cfg.Fields {
		if f.Editable {
			field = f
			break
		}
	}
	if _, err = h.LocalConfig(e, "device", &mt.LocalConfigEdit{Local: cfg.Local, Section: "device", Revision: "stale", Confirm: true, Changes: map[string]uint32{field.Name: field.Value}}); err == nil {
		t.Fatal("stale local-config edit accepted")
	}
	if r = allReceipts(t, s)[0]; r.Operation != "meshtastic.config.set" || r.Outcome != audit.Refused || r.Target != "device" || strings.Join(r.Changes, ",") != field.Name {
		t.Fatalf("%+v", r)
	}
	// Reads and plans write no receipt.
	before := receiptCount(t, s)
	if _, err = h.PlanMeshtastic(e, hop(lora.Revision, 5, 7)); err != nil {
		t.Fatal(err)
	}
	current(t, h, e, "config.lora")
	if receiptCount(t, s) != before {
		t.Fatal("a read or plan wrote a receipt")
	}
	verified(t, s)
}

func TestMeshtasticRestoreReceipts(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	s, _ := auditStore(t)
	h.SetAudit(s)
	pass := "a lengthy meshtastic test passphrase"
	bundle, err := h.BackupMeshtastic(e, MeshtasticBackupRequest{Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	lora := current(t, h, e, "config.lora")
	if _, err = h.EditMeshtastic(e, session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true,
		Expected: map[string]any{"hop_limit": 3}, Changes: map[string]any{"hop_limit": 6}}); err != nil {
		t.Fatal(err)
	}
	n := receiptCount(t, s)
	preview, err := h.RestoreMeshtastic(e, MeshtasticRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass})
	if err != nil || receiptCount(t, s) != n {
		t.Fatal("preview wrote a receipt", err)
	}
	write := MeshtasticRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass, Section: "config.lora", Revision: "stale", Confirm: true}
	if _, err = h.RestoreMeshtastic(e, write); err == nil {
		t.Fatal("stale preview accepted")
	}
	latest(t, s, "meshtastic.restore", audit.Refused, "stale")
	write.Revision = preview.Revision
	if _, err = h.RestoreMeshtastic(e, write); err != nil {
		t.Fatal(err)
	}
	r := latest(t, s, "meshtastic.restore", audit.Verified, "")
	if r.Target != "config.lora" || r.Plan == nil || r.Plan.Strategy != "direct" || r.After == "" {
		t.Fatalf("%+v", r)
	}
	// Legacy local-settings restore (display section).
	old, err := h.BackupSettings(e, SettingsBackupRequest{Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	live, _ := h.DisplaySettings(e, nil)
	sec := uint32(90)
	if _, err = h.DisplaySettings(e, &mt.DisplayEdit{Local: live.Local, Revision: live.Revision, Confirm: true, ConfirmReboot: true, ScreenOnSeconds: &sec}); err != nil {
		t.Fatal(err)
	}
	p, err := h.RestoreSettings(e, SettingsRestoreRequest{Bundle: old.Bundle, Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.RestoreSettings(e, SettingsRestoreRequest{Bundle: old.Bundle, Passphrase: pass, Section: "display", Revision: p.Revision, Confirm: true}); err == nil {
		t.Fatal("restart without confirmation")
	}
	latest(t, s, "settings.restore", audit.Refused, "confirmation")
	p, _ = h.RestoreSettings(e, SettingsRestoreRequest{Bundle: old.Bundle, Passphrase: pass})
	if _, err = h.RestoreSettings(e, SettingsRestoreRequest{Bundle: old.Bundle, Passphrase: pass, Section: "display", Revision: p.Revision, Confirm: true, ConfirmReboot: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "settings.restore", audit.Verified, ""); r.Target != "display" || r.Protocol != "meshtastic" {
		t.Fatalf("%+v", r)
	}
	verified(t, s)
}

// Fail closed: without a pending receipt nothing is sent. If the receipt
// cannot be finalised, the caller gets the result and a ReceiptError.
func TestReceiptFailuresFailClosed(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	s, _ := auditStore(t)
	h.SetAudit(s)
	d := current(t, h, e, "config.display")
	edit := session.MeshtasticEdit{Local: d.Local, Section: "config.display", Revision: d.Revision, Confirm: true, ConfirmReboot: true,
		Expected: map[string]any{"screen_on_secs": 60}, Changes: map[string]any{"screen_on_secs": 120}}
	// The receipt is finalised after the reboot: close the store while the
	// write waits for the radio to return.
	go func() {
		for {
			if _, commits := dev.Stats(); commits > 0 {
				s.Close()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	res, err := h.EditMeshtastic(e, edit)
	var re *ReceiptError
	if !errors.As(err, &re) || re.Op != nil || re.Outcome != audit.Verified || res.Status != "verified" || !strings.Contains(err.Error(), "remains pending") {
		t.Fatalf("%+v %v", res, err)
	}
	// Now the store is closed: the next write is refused and nothing is sent.
	_, commits := dev.Stats()
	d = current(t, h, e, "config.display")
	edit.Revision, edit.Expected, edit.Changes = d.Revision, map[string]any{"screen_on_secs": 120}, map[string]any{"screen_on_secs": 300}
	if _, err = h.EditMeshtastic(e, edit); !errors.Is(err, ErrNoReceipt) {
		t.Fatal(err)
	}
	if _, now := dev.Stats(); now != commits {
		t.Fatal("a write without a receipt reached the radio")
	}
	if v := current(t, h, e, "config.display"); value(v, "screen_on_secs") != uint32(120) {
		t.Fatal("settings changed without a receipt")
	}
	if o, c := classify(err, "meshtastic"); o != audit.Refused || c != "audit" {
		t.Fatal(o, c)
	}
}

// cutLink forwards one framed MeshCore command, then closes the link, so
// the command reaches the radio but its reply and readback never arrive.
type cutLink struct {
	io.ReadWriteCloser
	cmd *atomic.Int32 // command byte to cut after; -1 disarmed
}

func (c *cutLink) Write(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Write(p)
	if v := c.cmd.Load(); v >= 0 && len(p) >= 4 && p[0] == '<' && p[3] == byte(v) && c.cmd.CompareAndSwap(v, -1) {
		c.ReadWriteCloser.Close()
	}
	return n, err
}

// meshcoreHub connects the default entry to a fresh simulated companion
// (with remote nodes) on every dial; cut arms a cutLink.
func meshcoreHub(t *testing.T) (*Hub, *Entry, *audit.Store, *atomic.Int32) {
	t.Helper()
	h := New(nil)
	t.Cleanup(h.Close)
	cut := new(atomic.Int32)
	cut.Store(-1)
	h.dial = func(context.Context, transport.Spec) (transport.Link, error) {
		return &cutLink{ReadWriteCloser: mc.SimulateWithRemoteNodes(), cmd: cut}, nil
	}
	s, _ := auditStore(t)
	h.SetAudit(s)
	e, _ := h.Get("")
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "simulator", Protocol: "meshcore"}, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.Manager.Snapshot(0).Ready })
	return h, e, s, cut
}

const (
	simRepeaterKey = "4444444444444444444444444444444444444444444444444444444444444444"
)

func TestMeshCoreWriteReceipts(t *testing.T) {
	h, e, s, cut := meshcoreHub(t)
	id := e.Manager.Snapshot(0).MeshCore.Self.Key
	dev := s.DeviceID("meshcore", id)
	wrong := strings.Repeat("ab", 32)
	tu, err := h.CoreTuning(e, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := mc.Tuning{RxDelayBaseMilli: 2000, AirtimeFactorMilli: 1500}
	if _, err = h.CoreTuning(e, &mc.TuningChange{Identity: wrong, Expected: tu, Tuning: want, Confirm: true}); err == nil {
		t.Fatal("wrong identity accepted")
	}
	latest(t, s, "meshcore.tuning.set", audit.Refused, "identity")
	if _, err = h.CoreTuning(e, &mc.TuningChange{Identity: id, Expected: tu, Tuning: want}); err == nil {
		t.Fatal("unconfirmed")
	}
	latest(t, s, "meshcore.tuning.set", audit.Refused, "confirmation")
	if _, err = h.CoreTuning(e, &mc.TuningChange{Identity: id, Expected: tu, Tuning: want, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	r := latest(t, s, "meshcore.tuning.set", audit.Verified, "")
	if r.Device != dev || r.Identity != id || r.Before == "" || r.After == "" || strings.Join(r.Changes, ",") != "rxDelayBaseMilli,airtimeFactorMilli" {
		t.Fatalf("%+v", r)
	}
	aa, _ := h.CoreAutoAdd(e, nil)
	hops := byte(5)
	if _, err = h.CoreAutoAdd(e, &mc.AutoAddChange{Identity: id, Expected: aa, Config: mc.AutoAddConfig{Flags: 0x06, MaxHops: &hops}, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	latest(t, s, "meshcore.autoadd.set", audit.Verified, "")
	if _, err = h.CoreCustomVars(e, &mc.CustomVarChange{Identity: id, Name: "missing", Value: "1", Confirm: true}); err == nil {
		t.Fatal("unknown variable accepted")
	}
	latest(t, s, "meshcore.customvar.set", audit.Refused, "validation")
	if _, err = h.CoreCustomVars(e, &mc.CustomVarChange{Identity: id, Name: "gps", Expected: "0", Value: "1", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.customvar.set", audit.Verified, ""); r.Target != "gps" {
		t.Fatalf("%+v", r)
	}
	ro, _ := h.CoreRadioOptions(e, nil)
	mode := byte(2)
	if _, err = h.CoreRadioOptions(e, &mc.RadioOptionsChange{Identity: id, PathHashMode: &mode, ExpectedPathHashMode: ro.PathHashMode, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.radio-options.set", audit.Verified, ""); strings.Join(r.Changes, ",") != "pathHashMode" {
		t.Fatalf("%+v", r)
	}
	if err = h.CoreSendAdvert(e, mc.AdvertRequest{Identity: id, Flood: true, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.advert", audit.Verified, ""); r.Target != "flood" {
		t.Fatalf("%+v", r)
	}
	if _, err = h.CoreContactOperation(e, mc.ContactOperation{Identity: id, Key: simRepeaterKey, Action: "reset-path", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.contact.operation", audit.Verified, ""); r.Target != "reset-path" || r.Subject != simRepeaterKey {
		t.Fatalf("%+v", r)
	}
	ds, err := h.CoreDeviceSettings(e, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.CoreDeviceSettings(e, &mc.DeviceChange{Identity: id, ExpectedName: ds.Self.Name, Name: "Audited", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.device.set", audit.Verified, ""); strings.Join(r.Changes, ",") != "name" {
		t.Fatalf("%+v", r)
	}
	// Channel with a secret: the receipt names the change, never the key.
	slot, err := h.CoreChannel(e, 1)
	if err != nil {
		t.Fatal(err)
	}
	secret := hex.EncodeToString([]byte("CANARY-audit-key"))
	if _, err = h.CoreSetChannel(e, id, mc.ChannelChange{Index: 1, Name: "Ops", Secret: secret, Confirm: true, ExpectedName: slot.Name, Revision: slot.Revision}); err != nil {
		t.Fatal(err)
	}
	r = latest(t, s, "meshcore.channel.set", audit.Verified, "")
	if r.Target != "channel:1" || strings.Join(r.Changes, ",") != "name,secret" {
		t.Fatalf("%+v", r)
	}
	if _, err = h.CoreSetChannel(e, wrong, mc.ChannelChange{Index: 1, Name: "Ops2", Confirm: true, ExpectedName: "Ops", Revision: slot.Revision}); err == nil {
		t.Fatal("wrong identity accepted")
	}
	latest(t, s, "meshcore.channel.set", audit.Refused, "identity")
	// Remote administration: login (not a write), a set, a password change.
	if _, err = h.CoreRemoteSet(e, mc.RemoteSetRequest{Identity: id, Key: simRepeaterKey, Name: "advert.interval", Expected: "0", Value: "180", Confirm: true}); err == nil {
		t.Fatal("remote set before login")
	}
	latest(t, s, "meshcore.remote.set", audit.Refused, "unavailable")
	if _, err = h.CoreRemoteLogin(e, mc.RemoteLoginRequest{Identity: id, Key: simRepeaterKey, Password: "sim-admin", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	v, err := h.CoreRemoteGet(e, mc.RemoteGetRequest{Identity: id, Key: simRepeaterKey, Name: "advert.interval"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.CoreRemoteSet(e, mc.RemoteSetRequest{Identity: id, Key: simRepeaterKey, Name: "advert.interval", Expected: v.Value, Value: "180", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.remote.set", audit.Verified, ""); r.Target != "advert.interval" || r.Subject != simRepeaterKey {
		t.Fatalf("%+v", r)
	}
	if _, err = h.CoreRemoteSet(e, mc.RemoteSetRequest{Identity: id, Key: simRepeaterKey, Name: "tx", Expected: "20", Value: "12", Confirm: true}); err == nil {
		t.Fatal("strand risk without acknowledgement")
	}
	latest(t, s, "meshcore.remote.set", audit.Refused, "confirmation")
	if err = h.CoreRemotePassword(e, mc.RemotePasswordRequest{Identity: id, Key: simRepeaterKey, Kind: "admin", Password: "sim-guest", Confirm: true}); err == nil {
		t.Fatal("password equal to another accepted")
	}
	latest(t, s, "meshcore.remote.password", audit.Failed, "radio-rejected")
	if err = h.CoreRemotePassword(e, mc.RemotePasswordRequest{Identity: id, Key: simRepeaterKey, Kind: "admin", Password: "CANARYpw-new", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, "meshcore.remote.password", audit.Verified, ""); r.Target != "admin" || strings.Join(r.Changes, ",") != "password" {
		t.Fatalf("%+v", r)
	}
	// The set command reaches the radio but the link drops before its reply:
	// the outcome is unknown.
	tu, _ = h.CoreTuning(e, nil)
	cut.Store(21) // CMD_SET_TUNING_PARAMS
	if _, err = h.CoreTuning(e, &mc.TuningChange{Identity: id, Expected: tu, Tuning: mc.Tuning{RxDelayBaseMilli: 3000, AirtimeFactorMilli: 2000}, Confirm: true}); err == nil {
		t.Fatal("cut write reported success")
	}
	latest(t, s, "meshcore.tuning.set", audit.Unverified, "unverified")
	// No receipt holds a secret: export everything with identifiers.
	for _, f := range []string{"json", "csv"} {
		x, err := s.Export(audit.ExportRequest{Format: f, IncludeIdentifiers: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []string{"CANARY", secret, "sim-admin", "sim-guest", hex.EncodeToString([]byte("CANARYpw-new"))} {
			if strings.Contains(x.Content, c) {
				t.Fatalf("%s export contains a secret", f)
			}
		}
	}
	verified(t, s)
}

func TestInventoryOnConnect(t *testing.T) {
	h, e, s, _ := meshcoreHub(t)
	id := e.Manager.Snapshot(0).MeshCore.Self.Key
	var devs []audit.Device
	waitFor(t, func() bool { devs, _ = s.Devices(0, 0, true); return len(devs) == 1 })
	d := devs[0]
	snap := e.Manager.Snapshot(0).MeshCore.Device
	if d.Identity != id || d.Protocol != "meshcore" || d.Firmware != snap.Firmware || d.Model != snap.Model || d.Transport != "simulator" || d.Radio != "default" {
		t.Fatalf("%+v", d)
	}
	ev, _ := s.Firmware(d.ID, 0, 0, false)
	if len(ev) != 1 || ev[0].Source != audit.SourceFirstSeen || ev[0].To != snap.Firmware {
		t.Fatalf("%+v", ev)
	}
	// A reconnect updates last seen; an unchanged firmware adds no event.
	if err := h.Disconnect(e); err != nil {
		t.Fatal(err)
	}
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "simulator", Protocol: "meshcore"}, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		devs, _ = s.Devices(0, 0, false)
		return len(devs) == 1 && devs[0].LastSeen.After(d.LastSeen)
	})
	if ev, _ = s.Firmware(d.ID, 0, 0, false); len(ev) != 1 {
		t.Fatal("unchanged firmware recorded as a change", ev)
	}
	if cur, err := h.CurrentDevice(e); err != nil || cur != d.ID {
		t.Fatal(cur, err)
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		err      error
		protocol string
		outcome  audit.Outcome
		class    string
	}{
		{nil, "meshcore", audit.Verified, ""},
		{fmt.Errorf("%w: radio rebooting/unreachable (x)", session.ErrUnverified), "meshtastic", audit.Unverified, "unverified"},
		{errors.New("not written: radio NAK BAD_REQUEST"), "meshtastic", audit.Failed, "radio-rejected"},
		{errors.New("not committed: set failed (timeout); the firmware edit transaction may still be open"), "meshtastic", audit.Failed, "radio-rejected"},
		{errors.New("set applied to the running configuration but the commit was rejected (x)"), "meshtastic", audit.Unverified, "unverified"},
		{errors.New("written, but the radio reports a different hop_limit; read the settings before retrying"), "meshtastic", audit.Failed, "readback-mismatch"},
		{errors.New("module.serial: timeout must be at most 60"), "meshtastic", audit.Refused, "validation"},
		{errors.New("a committed settings write is waiting for the radio to reboot; try again after it reconnects"), "meshtastic", audit.Refused, "unavailable"},
		{errors.New("this change restarts the radio (firmware reboots; AdminModule.cpp:1); confirmReboot required"), "meshtastic", audit.Refused, "confirmation"},
		{&refreshError{errors.New("Meshtastic not synchronized")}, "meshtastic", audit.Verified, "refresh-failed"},
		{fmt.Errorf("restore not verified; read live settings before retrying: %w", errors.New("x changed since it was read; refresh before editing")), "meshtastic", audit.Refused, "stale"},
		{errors.New("tuning readback mismatch; refresh before retry"), "meshcore", audit.Failed, "readback-mismatch"},
		{errors.New("RF readback mismatch; reconnect and verify"), "meshcore", audit.Failed, "readback-mismatch"},
		{errors.New("write accepted but readback failed; verify before retry"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("operation outcome uncertain; reconnect and verify"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("operation interrupted; refresh before retrying"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("MeshCore response timeout; reconnect to avoid mismatched replies"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("invalid tuning parameters response"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("MeshCore session closed"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("io: read/write on closed pipe"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("unexpected EOF"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("remote node did not confirm the admin password; log in again to verify"), "meshcore", audit.Unverified, "unverified"},
		{errors.New("radio rejected tuning change (illegal argument)"), "meshcore", audit.Failed, "radio-rejected"},
		{errors.New("remote node rejected the password (it must differ from the node's other passwords)"), "meshcore", audit.Failed, "radio-rejected"},
		{errors.New("explicit confirmation required"), "meshcore", audit.Refused, "confirmation"},
		{errors.New("this change can make the node unreachable over RF; explicit strand-risk acknowledgement required"), "meshcore", audit.Refused, "confirmation"},
		{errors.New("radio identity changed"), "meshcore", audit.Refused, "identity"},
		{errors.New("tuning parameters changed; refresh before editing"), "meshcore", audit.Refused, "stale"},
		{errors.New("radio busy; try again"), "meshcore", audit.Refused, "unavailable"},
		{errors.New("login to this node first"), "meshcore", audit.Refused, "unavailable"},
		{errors.New("setting not allowlisted for this node type"), "meshcore", audit.Refused, "unsupported"},
		{errors.New("tuning parameters require companion protocol v7-v14"), "meshcore", audit.Refused, "unsupported"},
		{errors.New("undefined auto-add flag bits"), "meshcore", audit.Refused, "validation"},
		{errors.New("something new"), "meshcore", audit.Unverified, "unclassified"},
		{fmt.Errorf("%w: closed", ErrNoReceipt), "meshcore", audit.Refused, "audit"},
		{approval.ErrMismatch, "meshtastic", audit.Refused, "approval"},
	} {
		o, class := classify(c.err, c.protocol)
		if o != c.outcome || class != c.class {
			t.Errorf("%v (%s): %s/%s, want %s/%s", c.err, c.protocol, o, class, c.outcome, c.class)
		}
	}
}

func testOperation(id string, risk approval.Risk, ack string, ran *atomic.Int32) AdminOperation {
	return AdminOperation{ID: id, Protocol: "meshtastic", Area: "maintenance", Risk: risk, Acknowledgement: ack,
		Available: func(OperationContext) (bool, string) { return true, "" },
		Plan: func(ctx OperationContext, p json.RawMessage) (string, error) {
			if ctx.Session.Local == 0 {
				return "", errors.New("no session")
			}
			return "The test operation runs once (" + string(p) + ").", nil
		},
		Execute: func(OperationContext, json.RawMessage) (any, error) {
			ran.Add(1)
			return map[string]bool{"done": true}, nil
		},
		Target: func(json.RawMessage) string { return "all" },
	}
}

func TestPrivilegedOperations(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	var ran atomic.Int32
	reboot := testOperation("meshtastic.test-restart", approval.Disruptive, "", &ran)
	wipe := testOperation("meshtastic.test-wipe", approval.Destructive, "WIPE TEST", &ran)
	for _, op := range []AdminOperation{reboot, wipe} {
		if err := h.RegisterOperation(op); err != nil {
			t.Fatal(err)
		}
	}
	for name, bad := range map[string]AdminOperation{
		"duplicate":           reboot,
		"builtin ID":          testOperation("meshtastic.section.set", approval.Disruptive, "", &ran),
		"invalid ID":          testOperation("Reboot Now", approval.Disruptive, "", &ran),
		"write risk":          testOperation("meshtastic.x", approval.Write, "", &ran),
		"destructive no ack":  testOperation("meshtastic.y", approval.Destructive, "", &ran),
		"disruptive with ack": testOperation("meshtastic.z", approval.Disruptive, "ACK", &ran),
		"no execute": func() AdminOperation {
			o := testOperation("meshtastic.w", approval.Disruptive, "", &ran)
			o.Execute = nil
			return o
		}(),
		"protocol": func() AdminOperation {
			o := testOperation("meshtastic.v", approval.Disruptive, "", &ran)
			o.Protocol = "raw"
			return o
		}(),
	} {
		if err := h.RegisterOperation(bad); err == nil {
			t.Error(name, "registered")
		}
	}
	params := json.RawMessage(`{"b":2,"a":1}`)
	// Without an audit store privileged operations are refused.
	ap, err := h.PlanOperation(e, reboot.ID, params)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.ExecuteOperation(e, reboot.ID, params, ap.Token, ""); !errors.Is(err, ErrNoReceipt) || ran.Load() != 0 {
		t.Fatal(err)
	}
	s, _ := auditStore(t)
	h.SetAudit(s)
	if ap, err = h.PlanOperation(e, reboot.ID, params); err != nil {
		t.Fatal(err)
	}
	if ap.Risk != approval.Disruptive || ap.Acknowledgement != "" || !strings.Contains(ap.Impact, `{"a":1,"b":2}`) {
		t.Fatalf("%+v", ap)
	}
	// Equal parameters in another order bind to the same approval.
	if _, err = h.ExecuteOperation(e, reboot.ID, json.RawMessage(`{"a":1,"b":2}`), ap.Token, ""); err != nil || ran.Load() != 1 {
		t.Fatal(err)
	}
	r := latest(t, s, reboot.ID, audit.Verified, "")
	if !r.Approved || r.Risk != "disruptive" || r.Target != "all" {
		t.Fatalf("%+v", r)
	}
	if _, err = h.ExecuteOperation(e, reboot.ID, params, ap.Token, ""); !errors.Is(err, approval.ErrUnknown) {
		t.Fatal("replay:", err)
	}
	latest(t, s, reboot.ID, audit.Refused, "approval")
	// Parameter tamper and a different operation.
	ap, _ = h.PlanOperation(e, reboot.ID, params)
	if _, err = h.ExecuteOperation(e, reboot.ID, json.RawMessage(`{"a":1,"b":3}`), ap.Token, ""); !errors.Is(err, approval.ErrMismatch) {
		t.Fatal(err)
	}
	ap, _ = h.PlanOperation(e, reboot.ID, params)
	if _, err = h.ExecuteOperation(e, wipe.ID, params, ap.Token, "WIPE TEST"); !errors.Is(err, approval.ErrMismatch) {
		t.Fatal(err)
	}
	// A reconnect (new session generation) invalidates an approval.
	ap, _ = h.PlanOperation(e, reboot.ID, params)
	epoch := func() uint64 { e.mu.Lock(); defer e.mu.Unlock(); return e.epoch }
	old := epoch()
	dev.Reboot() // the link drops; the hub reconnects automatically
	waitFor(t, func() bool { return epoch() > old && e.Manager.Snapshot(0).Ready })
	if _, err = h.ExecuteOperation(e, reboot.ID, params, ap.Token, ""); !errors.Is(err, approval.ErrMismatch) {
		t.Fatal("approval survived a reconnect:", err)
	}
	// Destructive: the typed acknowledgement is checked.
	ap, _ = h.PlanOperation(e, wipe.ID, nil)
	if ap.Acknowledgement != "WIPE TEST" {
		t.Fatalf("%+v", ap)
	}
	if _, err = h.ExecuteOperation(e, wipe.ID, nil, ap.Token, "wipe test"); !errors.Is(err, approval.ErrAcknowledgement) {
		t.Fatal(err)
	}
	ap, _ = h.PlanOperation(e, wipe.ID, nil)
	if _, err = h.ExecuteOperation(e, wipe.ID, json.RawMessage(`{}`), ap.Token, "WIPE TEST"); err != nil {
		t.Fatal(err)
	}
	if r = latest(t, s, wipe.ID, audit.Verified, ""); r.Risk != "destructive" || strings.Join(r.Acknowledged, ",") != "typedAcknowledgement" {
		t.Fatalf("%+v", r)
	}
	if ran.Load() != 2 {
		t.Fatal("operations ran", ran.Load())
	}
	for _, bad := range []json.RawMessage{json.RawMessage(`[1]`), json.RawMessage(`{"a":`), json.RawMessage(`{} {}`), json.RawMessage(`"x"`)} {
		if _, err = h.PlanOperation(e, reboot.ID, bad); err == nil {
			t.Fatalf("parameters %s accepted", bad)
		}
	}
	if _, err = h.PlanOperation(e, "meshtastic.unknown", nil); err == nil {
		t.Fatal("unknown operation planned")
	}
	// The registered operations appear in the capability document.
	c, err := h.Capabilities(e, "")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, a := range c.Areas {
		if a.ID != "maintenance" {
			continue
		}
		for _, it := range a.Items {
			if (it.ID == reboot.ID || it.ID == wipe.ID) && it.Write && it.Unavailable == "" {
				found++
			}
			if it.ID == wipe.ID && strings.Join(it.Requires, ",") != "approval,typedAcknowledgement" {
				t.Fatalf("%+v", it)
			}
		}
	}
	if found != 2 {
		t.Fatalf("operations missing from capabilities: %+v", c.Areas)
	}
	verified(t, s)
}

func TestCapabilities(t *testing.T) {
	h := New(nil)
	t.Cleanup(h.Close)
	e, _ := h.Get("")
	c, err := h.Capabilities(e, "")
	if err != nil || c.Version != CapabilitiesVersion || c.Ready || len(c.Areas) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e = meshtasticHub(t, dev, serialSpec, true)
	if c, err = h.Capabilities(e, ""); err != nil {
		t.Fatal(err)
	}
	if c.Protocol != "meshtastic" || !c.Ready || !c.Firmware.InRange || c.Firmware.Validated.Min != mt.ValidatedFirmware().Min || c.Firmware.Reported != mt.SimulatorFirmware {
		t.Fatalf("%+v", c.Firmware)
	}
	items := map[string]Capability{}
	sections := 0
	for _, a := range c.Areas {
		for _, it := range a.Items {
			items[it.ID] = it
			if a.ID != "backup" && a.ID != "maintenance" && a.ID != "remote-admin" {
				sections++
			}
		}
	}
	if sections != len(mt.Sections()) {
		t.Fatal("capabilities do not cover every section", sections)
	}
	if l := items["config.lora"]; !l.Read || !l.Write || l.Risk != approval.Write || l.Reboot != "when-changed" {
		t.Fatalf("%+v", l)
	}
	if n := items["config.network"]; n.Reboot != "always" || strings.Join(n.Requires, ",") != "confirmReboot,autoReconnect" {
		t.Fatalf("%+v", n)
	}
	if u := items["config.device_ui"]; u.Read || u.Write || u.Unavailable == "" {
		t.Fatalf("%+v", u)
	}
	if _, err = h.Capabilities(e, simRepeaterKey); err == nil {
		t.Fatal("remote capabilities on Meshtastic")
	}
	for _, id := range []string{"meshtastic.remove-node", "meshtastic.set-fixed-position", "meshtastic.reboot", "meshtastic.factory-reset-device", "meshtastic.remote-reboot"} {
		if it, ok := items[id]; !ok || !it.Write || it.Unavailable != "" {
			t.Fatalf("%s: %+v", id, it)
		}
	}
	if it := items["meshtastic.factory-reset-device"]; it.Risk != approval.Destructive || strings.Join(it.Requires, ",") != "approval,typedAcknowledgement" {
		t.Fatalf("%+v", it)
	}
	// Firmware outside the validated range: reported from the device state,
	// and every write is unavailable with the session's reason.
	h2, e2 := meshtasticHub(t, mt.NewSimDevice(mt.SimOptions{Firmware: "2.6.11.abc"}), serialSpec, true)
	c2, err := h2.Capabilities(e2, "")
	if err != nil || c2.Firmware.InRange || c2.Firmware.Reported != "2.6.11.abc" || !strings.Contains(c2.Firmware.Note, "outside the validated range") {
		t.Fatalf("%+v %v", c2.Firmware, err)
	}
	for _, a := range c2.Areas {
		for _, it := range a.Items {
			if it.Write {
				t.Fatalf("%s writable on unvalidated firmware", it.ID)
			}
		}
	}

	h, e, _, _ = meshcoreHub(t)
	if c, err = h.Capabilities(e, ""); err != nil {
		t.Fatal(err)
	}
	if c.Protocol != "meshcore" || !c.Firmware.InRange || c.Firmware.Code == nil || *c.Firmware.Code != 14 || c.Firmware.Validated.Min != "3" || c.Firmware.Validated.Max != "14" {
		t.Fatalf("%+v", c.Firmware)
	}
	items = map[string]Capability{}
	for _, a := range c.Areas {
		for _, it := range a.Items {
			items[a.ID+"/"+it.ID] = it
		}
	}
	if it := items["local-admin/tuning"]; !it.Read || !it.Write || it.Risk != approval.Write {
		t.Fatalf("%+v", it)
	}
	if it := items["remote-admin/remote.cli"]; !it.Write {
		t.Fatalf("%+v", it)
	}
	// A contact's remote capabilities before and after an admin login.
	if c, err = h.Capabilities(e, simRepeaterKey); err != nil {
		t.Fatal(err)
	}
	remote := map[string]Capability{}
	for _, a := range c.Areas {
		if a.ID == "remote-admin" {
			for _, it := range a.Items {
				remote[it.ID] = it
			}
		}
	}
	if !remote["remote.login"].Write || remote["remote.cli"].Write || remote["remote:tx"].Write || remote["remote:tx"].Unavailable == "" {
		t.Fatalf("%+v", remote)
	}
	id := e.Manager.Snapshot(0).MeshCore.Self.Key
	if _, err = h.CoreRemoteLogin(e, mc.RemoteLoginRequest{Identity: id, Key: simRepeaterKey, Password: "sim-admin", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	c, _ = h.Capabilities(e, simRepeaterKey)
	for _, a := range c.Areas {
		if a.ID == "remote-admin" {
			for _, it := range a.Items {
				remote[it.ID] = it
			}
		}
	}
	if tx := remote["remote:tx"]; !tx.Write || strings.Join(tx.Requires, ",") != "acceptStrandRisk" {
		t.Fatalf("%+v", tx)
	}
	if room := remote["remote:allow.read.only"]; room.Write || !strings.Contains(room.Unavailable, "repeater") {
		t.Fatalf("%+v", room)
	}
	if _, err = h.Capabilities(e, "zz"); err == nil {
		t.Fatal("invalid key accepted")
	}
	// Version gates come from mc.CapabilitiesFor.
	if v := firstVersion(func(x mc.Capabilities) bool { return x.Tuning }); v != 7 {
		t.Fatal(v)
	}
}
