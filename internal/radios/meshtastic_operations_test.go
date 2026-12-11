package radios

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
)

func deviceParams(t *testing.T, h *Hub, e *Entry, extra map[string]any) (session.MeshtasticDeviceState, json.RawMessage) {
	t.Helper()
	st, err := h.MeshtasticDeviceState(e)
	if err != nil {
		t.Fatal(err)
	}
	p := map[string]any{"local": st.Local, "revision": st.Revision}
	for k, v := range extra {
		p[k] = v
	}
	b, _ := json.Marshal(p)
	return st, b
}

// planAndExecute runs a registered operation with its approval.
func planAndExecute(t *testing.T, h *Hub, e *Entry, id string, params json.RawMessage, ack string) (approval.Approval, any, error) {
	t.Helper()
	ap, err := h.PlanOperation(e, id, params)
	if err != nil {
		t.Fatal(id, err)
	}
	v, err := h.ExecuteOperation(e, id, params, ap.Token, ack)
	return ap, v, err
}

func command(t *testing.T, h *Hub, e *Entry, c session.MeshtasticCommand) session.MeshtasticCommand {
	t.Helper()
	st, err := h.MeshtasticDeviceState(e)
	if err != nil {
		t.Fatal(err)
	}
	c.Local, c.Revision, c.Confirm = st.Local, st.Revision, true
	return c
}

func TestMeshtasticMaintenanceOperations(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	s, _ := auditStore(t)
	h.SetAudit(s)
	// Write-class operations: confirm + revision, receipts with the node as subject.
	if _, err := h.MeshtasticNodeOperation(e, mt.OpSetFavoriteNode, session.MeshtasticCommand{Node: mt.SimOffline, Local: e.Manager.Snapshot(0).Local, Revision: "stale", Confirm: true}); err == nil {
		t.Fatal("stale revision accepted")
	}
	if r := latest(t, s, "meshtastic.set-favorite-node", audit.Refused, "stale"); r.Subject != fmt.Sprintf("%08x", mt.SimOffline) || r.Risk != "write" {
		t.Fatalf("%+v", r)
	}
	res, err := h.MeshtasticNodeOperation(e, mt.OpSetFavoriteNode, command(t, h, e, session.MeshtasticCommand{Node: mt.SimOffline}))
	if err != nil || res.Status != "verified" || !dev.NodeNumbers()[mt.SimOffline][0] {
		t.Fatalf("%+v %v", res, err)
	}
	latest(t, s, "meshtastic.set-favorite-node", audit.Verified, "")
	pos := mt.FixedPosition{LatitudeI: 265620000, LongitudeI: -818620000, Altitude: 5}
	if _, err = h.MeshtasticNodeOperation(e, mt.OpSetFixedPosition, command(t, h, e, session.MeshtasticCommand{Position: &pos})); err != nil {
		t.Fatal(err)
	}
	if r := latest(t, s, "meshtastic.set-fixed-position", audit.Verified, ""); r.Target != "fixed-position" || strings.Join(r.Changes, ",") != "position" {
		t.Fatalf("%+v", r)
	}
	if _, err = h.MeshtasticNodeOperation(e, mt.OpRemoveNode, command(t, h, e, session.MeshtasticCommand{Node: mt.SimOffline})); err != nil {
		t.Fatal(err)
	}
	latest(t, s, "meshtastic.remove-node", audit.Verified, "")
	// Disruptive operations are not accepted on the write route.
	n := receiptCount(t, s)
	if _, err = h.MeshtasticNodeOperation(e, mt.OpReboot, command(t, h, e, session.MeshtasticCommand{})); err == nil || !strings.Contains(err.Error(), "admin/plan") {
		t.Fatal(err)
	}
	if receiptCount(t, s) != n {
		t.Fatal("refused route wrote a receipt")
	}
	// Reboot: approval, impact, restart verified, receipt disruptive.
	_, params := deviceParams(t, h, e, nil)
	ap, v, err := planAndExecute(t, h, e, "meshtastic.reboot", params, "")
	if err != nil || ap.Risk != approval.Disruptive || !strings.Contains(ap.Impact, "restarts") {
		t.Fatalf("%+v %v", ap, err)
	}
	if r, _ := v.(session.MeshtasticOperationResult); !r.Rebooted || r.Status != "verified" {
		t.Fatalf("%+v", v)
	}
	if r := latest(t, s, "meshtastic.reboot", audit.Verified, ""); r.Risk != "disruptive" || !r.Approved {
		t.Fatalf("%+v", r)
	}
	// A stale revision in the parameters is refused at plan time.
	if _, err = h.PlanOperation(e, "meshtastic.reboot", params); err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatal("stale device revision planned", err)
	}
	// The radio does not come back after the reboot: unverified.
	e.Manager.SetMeshtasticRebootWait(time.Second)
	_, params = deviceParams(t, h, e, nil)
	ap, err = h.PlanOperation(e, "meshtastic.reboot", params)
	if err != nil {
		t.Fatal(err)
	}
	dev.SetDown(true)
	if _, err = h.ExecuteOperation(e, "meshtastic.reboot", params, ap.Token, ""); !errors.Is(err, session.ErrUnverified) {
		t.Fatal(err)
	}
	latest(t, s, "meshtastic.reboot", audit.Unverified, "unverified")
	dev.SetDown(false)
	waitFor(t, func() bool { return e.Manager.Snapshot(0).Ready })
	e.Manager.SetMeshtasticRebootWait(0)
	// Node database reset: destructive, typed acknowledgement.
	_, params = deviceParams(t, h, e, map[string]any{"keepFavorites": true})
	ap, err = h.PlanOperation(e, "meshtastic.nodedb-reset", params)
	if err != nil || ap.Acknowledgement != AckNodeDBReset || !strings.Contains(ap.Impact, "favourite") {
		t.Fatalf("%+v %v", ap, err)
	}
	if _, err = h.ExecuteOperation(e, "meshtastic.nodedb-reset", params, ap.Token, "reset node database"); !errors.Is(err, approval.ErrAcknowledgement) {
		t.Fatal(err)
	}
	latest(t, s, "meshtastic.nodedb-reset", audit.Refused, "approval")
	if _, _, err = planAndExecute(t, h, e, "meshtastic.nodedb-reset", params, AckNodeDBReset); err != nil {
		t.Fatal(err)
	}
	if r := latest(t, s, "meshtastic.nodedb-reset", audit.Verified, ""); r.Target != "keep-favorites" || r.Risk != "destructive" {
		t.Fatalf("%+v", r)
	}
	bad, _ := json.Marshal(map[string]any{"local": 1, "revision": "x", "keepFavorites": true})
	if _, err = h.PlanOperation(e, "meshtastic.reboot", bad); err == nil || !strings.Contains(err.Error(), "keepFavorites") {
		t.Fatal(err)
	}
	if _, err = h.PlanOperation(e, "meshtastic.reboot", json.RawMessage(`{"local":1,"bogus":2}`)); err == nil {
		t.Fatal("unknown parameter accepted")
	}
	// Factory reset (device): a new device in the inventory.
	var devs []audit.Device
	waitFor(t, func() bool { devs, _ = s.Devices(0, 0, true); return len(devs) == 1 })
	old := devs[0]
	_, params = deviceParams(t, h, e, nil)
	_, v, err = planAndExecute(t, h, e, "meshtastic.factory-reset-device", params, AckFactoryResetDevice)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := v.(session.MeshtasticOperationResult); !r.NewDevice || r.Status != "verified" {
		t.Fatalf("%+v", v)
	}
	latest(t, s, "meshtastic.factory-reset-device", audit.Verified, "")
	waitFor(t, func() bool {
		devs, _ = s.Devices(0, 0, true)
		return len(devs) == 2
	})
	var retired, fresh *audit.Device
	for i := range devs {
		if devs[i].Retired != nil {
			retired = &devs[i]
		} else {
			fresh = &devs[i]
		}
	}
	if retired == nil || fresh == nil || retired.RetiredBy != mt.OpFactoryResetDevice || retired.FirstSeen != old.FirstSeen || !fresh.FirstSeen.After(old.FirstSeen) {
		t.Fatalf("%+v", devs)
	}
	ev, _ := s.Firmware(retired.ID, 0, 0, false)
	if len(ev) != 2 || ev[0].Source != audit.SourceReset || ev[1].Source != audit.SourceFirstSeen {
		t.Fatalf("%+v", ev)
	}
	if ev, _ = s.Firmware(fresh.ID, 0, 0, false); len(ev) != 1 || ev[0].Source != audit.SourceFirstSeen {
		t.Fatalf("%+v", ev)
	}
	// Shutdown: acknowledged, the session ends and the hub stops reconnecting.
	_, params = deviceParams(t, h, e, nil)
	_, v, err = planAndExecute(t, h, e, "meshtastic.shutdown", params, "")
	if r, _ := v.(session.MeshtasticOperationResult); err != nil || !r.StopReconnect || r.Status != "acknowledged" {
		t.Fatalf("%+v %v", v, err)
	}
	latest(t, s, "meshtastic.shutdown", audit.Verified, "")
	e.mu.Lock()
	desired, auto := e.desired, e.auto
	e.mu.Unlock()
	if desired || auto {
		t.Fatal("automatic reconnect still enabled after shutdown")
	}
	time.Sleep(1500 * time.Millisecond) // three hub loop ticks
	if e.Manager.Snapshot(0).Connected {
		t.Fatal("the hub reconnected a radio that was shut down")
	}
	verified(t, s)
}

// Restarting operations need automatic reconnect; unvalidated firmware
// refuses every operation before anything is sent.
func TestMeshtasticOperationAvailability(t *testing.T) {
	h, e := meshtasticHub(t, mt.NewSimDevice(mt.SimOptions{}), serialSpec, false)
	_, params := deviceParams(t, h, e, nil)
	if _, err := h.PlanOperation(e, "meshtastic.reboot", params); err == nil || !strings.Contains(err.Error(), "automatic reconnect") {
		t.Fatal(err)
	}
	if _, err := h.PlanOperation(e, "meshtastic.shutdown", params); err != nil {
		t.Fatal("shutdown needs no reconnect:", err)
	}
	dev := mt.NewSimDevice(mt.SimOptions{Firmware: "2.6.11.abc"})
	h2, e2 := meshtasticHub(t, dev, serialSpec, true)
	_, params = deviceParams(t, h2, e2, nil)
	if _, err := h2.PlanOperation(e2, "meshtastic.reboot", params); err == nil || !strings.Contains(err.Error(), "outside the validated range") {
		t.Fatal(err)
	}
	if _, err := h2.MeshtasticNodeOperation(e2, mt.OpRemoveNode, command(t, h2, e2, session.MeshtasticCommand{Node: mt.SimOffline})); err == nil {
		t.Fatal("write on unvalidated firmware")
	}
	if reboots, commits := dev.Stats(); reboots != 0 || commits != 0 || len(dev.NodeNumbers()) != 4 {
		t.Fatal("a command reached unvalidated firmware")
	}
}

const remoteTestNode = 0x0a0b0c0d

func remoteTestKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(0x40 + i)
	}
	return k
}

func TestMeshtasticRemoteAdministration(t *testing.T) {
	dev := mt.NewSimDevice(mt.SimOptions{})
	dev.AddRemote(&mt.SimRemote{Node: remoteTestNode, PublicKey: remoteTestKey(), AdminKeys: [][]byte{mt.SimPublicKey(0x12345678, 1)}})
	h, e := meshtasticHub(t, dev, serialSpec, true)
	e.Manager.SetMeshtasticRemoteTiming(time.Second, 50*time.Millisecond)
	s, _ := auditStore(t)
	h.SetAudit(s)
	target := mt.RemoteTarget{Node: remoteTestNode, PublicKey: remoteTestKey()}
	st, err := h.MeshtasticRemoteState(e, target)
	if err != nil || !st.Support.InRange {
		t.Fatal(st, err)
	}
	n := receiptCount(t, s)
	lora, err := h.MeshtasticRemoteSection(e, target, "config.lora")
	if err != nil {
		t.Fatal(err)
	}
	edit := session.MeshtasticRemoteEdit{Local: lora.Local, Target: target, Section: "config.lora", Revision: lora.Revision, Confirm: true,
		Expected: map[string]any{"hop_limit": 3}, Changes: map[string]any{"hop_limit": 4}}
	if plan, err := h.PlanMeshtasticRemote(e, edit); err != nil || !plan.StrandRisk {
		t.Fatal(plan, err)
	}
	if receiptCount(t, s) != n {
		t.Fatal("remote reads or plans wrote a receipt")
	}
	if _, err = h.WriteMeshtasticRemote(e, edit); err == nil {
		t.Fatal("strand risk without acknowledgement")
	}
	r := latest(t, s, "meshtastic.remote.set", audit.Refused, "confirmation")
	if r.Subject != "0a0b0c0d" || r.Target != "config.lora" {
		t.Fatalf("%+v", r)
	}
	edit.ConfirmStrandRisk = true
	res, err := h.WriteMeshtasticRemote(e, edit)
	if err != nil || res.Status != "verified" {
		t.Fatal(res, err)
	}
	r = latest(t, s, "meshtastic.remote.set", audit.Verified, "")
	if r.Plan == nil || r.Plan.Strategy != "remote" || r.Before == "" || r.After == "" || strings.Join(r.Acknowledged, ",") != "confirmStrandRisk" {
		t.Fatalf("%+v", r)
	}
	// Remote reboot: a registered disruptive operation.
	params, _ := json.Marshal(map[string]any{"local": lora.Local, "target": target})
	ap, v, err := planAndExecute(t, h, e, "meshtastic.remote-reboot", params, "")
	if err != nil || !strings.Contains(ap.Impact, "0a0b0c0d") {
		t.Fatalf("%+v %v", ap, err)
	}
	if rr, _ := v.(session.MeshtasticRemoteResult); rr.Status != "reachable" {
		t.Fatalf("%+v", v)
	}
	if r = latest(t, s, "meshtastic.remote-reboot", audit.Verified, ""); r.Subject != "0a0b0c0d" || r.Risk != "disruptive" {
		t.Fatalf("%+v", r)
	}
	// The remote node stops answering: the reboot outcome is unknown.
	ap, err = h.PlanOperation(e, "meshtastic.remote-reboot", params)
	if err != nil {
		t.Fatal(err)
	}
	dev.SetRemoteSilent(remoteTestNode, true)
	if _, err = h.ExecuteOperation(e, "meshtastic.remote-reboot", params, ap.Token, ""); err == nil {
		t.Fatal("silent remote reboot reported success")
	}
	if r = allReceipts(t, s)[0]; r.Operation != "meshtastic.remote-reboot" || r.Outcome == audit.Verified || r.Outcome == audit.Pending {
		t.Fatalf("%+v", r)
	}
	verified(t, s)
}
