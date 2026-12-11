package radios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// persistentCoreHub connects the default entry to a simulated companion whose
// state (identity, storage) survives reconnects.
func persistentCoreHub(t *testing.T) (*Hub, *Entry, *audit.Store, *mc.SimulatedDevice) {
	t.Helper()
	dev := mc.NewSimulatedDevice(true)
	h := New(nil)
	t.Cleanup(h.Close)
	h.dial = func(context.Context, transport.Spec) (transport.Link, error) { return dev.Connect(), nil }
	s, _ := auditStore(t)
	h.SetAudit(s)
	e, _ := h.Get("")
	connectCore(t, h, e)
	return h, e, s, dev
}

func connectCore(t *testing.T, h *Hub, e *Entry) {
	t.Helper()
	_ = h.Disconnect(e)
	if err := h.Connect(context.Background(), e, transport.Spec{Kind: "simulator", Protocol: "meshcore"}, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { s := e.Manager.Snapshot(0); return s.Ready && s.MeshCore != nil })
}

func coreParams(v map[string]any) json.RawMessage { b, _ := json.Marshal(v); return b }

func TestMeshCoreMaintenanceOperations(t *testing.T) {
	h, e, s, dev := persistentCoreHub(t)
	id := e.Manager.Snapshot(0).MeshCore.Self.Key
	// BLE PIN: write class; the PIN never appears in receipts or exports.
	if _, err := h.CoreSetDevicePIN(e, mc.DevicePINRequest{Identity: id, PIN: "12345", Confirm: true}); err == nil {
		t.Fatal("short PIN accepted")
	}
	latest(t, s, "meshcore.device-pin", audit.Refused, "validation")
	if _, err := h.CoreSetDevicePIN(e, mc.DevicePINRequest{Identity: id, PIN: "424242", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r := latest(t, s, "meshcore.device-pin", audit.Verified, ""); strings.Join(r.Changes, ",") != "pin" {
		t.Fatalf("%+v", r)
	}
	// Identity export: sealed with the passphrase; recorded with risk "secret".
	pass := "a sealed identity passphrase"
	if _, err := h.CoreExportIdentityKey(e, IdentityExportRequest{Identity: id, Confirm: true, Passphrase: "short"}); err == nil {
		t.Fatal("short passphrase accepted")
	}
	sealed, err := h.CoreExportIdentityKey(e, IdentityExportRequest{Identity: id, Confirm: true, Passphrase: pass})
	if err != nil || sealed.Identity != id || sealed.Bundle == "" {
		t.Fatal(sealed, err)
	}
	if r := latest(t, s, "meshcore.identity-export", audit.Verified, ""); r.Risk != "secret" {
		t.Fatalf("%+v", r)
	}
	// Factory reset: destructive, typed acknowledgement; the session ends and
	// the next connection must show a new identity (a new device).
	var devs []audit.Device
	waitFor(t, func() bool { devs, _ = s.Devices(0, 0, true); return len(devs) == 1 })
	p := coreParams(map[string]any{"identity": id})
	ap, err := h.PlanOperation(e, "meshcore.factory-reset", p)
	if err != nil || ap.Acknowledgement != AckCoreFactoryReset || !strings.Contains(ap.Impact, "identity") {
		t.Fatalf("%+v %v", ap, err)
	}
	if _, err = h.ExecuteOperation(e, "meshcore.factory-reset", p, ap.Token, "factory reset"); !errors.Is(err, approval.ErrAcknowledgement) {
		t.Fatal(err)
	}
	ap, _ = h.PlanOperation(e, "meshcore.factory-reset", p)
	if _, err = h.ExecuteOperation(e, "meshcore.factory-reset", p, ap.Token, AckCoreFactoryReset); err != nil {
		t.Fatal(err)
	}
	latest(t, s, "meshcore.factory-reset", audit.Unverified, "pending-reconnect")
	if st := h.CoreReconnectStatus(e); st.Pending == nil || st.Pending.Operation != "factory-reset" {
		t.Fatalf("%+v", st)
	}
	connectCore(t, h, e)
	waitFor(t, func() bool { return h.CoreReconnectStatus(e).Last != nil })
	st := h.CoreReconnectStatus(e)
	if !st.Last.Fresh || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	latest(t, s, "meshcore.reconnect-check", audit.Verified, "")
	fresh := e.Manager.Snapshot(0).MeshCore.Self.Key
	if fresh == id || dev.Identity() != fresh {
		t.Fatal("identity unchanged by the factory reset")
	}
	waitFor(t, func() bool { devs, _ = s.Devices(0, 0, true); return len(devs) == 2 })
	retired := 0
	for _, d := range devs {
		if d.Retired != nil && d.Identity == id {
			retired++
		}
	}
	if retired != 1 {
		t.Fatalf("old identity not retired: %+v", devs)
	}
	// Identity import of the exported key: the old identity returns.
	imp := coreParams(map[string]any{"identity": fresh, "bundle": sealed.Bundle, "passphrase": pass})
	ap, err = h.PlanOperation(e, "meshcore.identity-import", imp)
	if err != nil || ap.Acknowledgement != AckCoreIdentityImport || strings.Contains(ap.Impact, pass) {
		t.Fatalf("%+v %v", ap, err)
	}
	bad := coreParams(map[string]any{"identity": fresh, "bundle": sealed.Bundle, "passphrase": "a wrong but lengthy passphrase"})
	if _, err = h.PlanOperation(e, "meshcore.identity-import", bad); err == nil {
		t.Fatal("wrong passphrase planned")
	}
	if _, err = h.ExecuteOperation(e, "meshcore.identity-import", imp, ap.Token, AckCoreIdentityImport); err != nil {
		t.Fatal(err)
	}
	latest(t, s, "meshcore.identity-import", audit.Unverified, "pending-reconnect")
	connectCore(t, h, e)
	waitFor(t, func() bool { return h.CoreReconnectStatus(e).Last != nil })
	if st = h.CoreReconnectStatus(e); st.Error != "" || st.Last.Identity != id || e.Manager.Snapshot(0).MeshCore.Self.Key != id {
		t.Fatalf("%+v", st)
	}
	// Reboot: disruptive, session ends, same identity expected.
	p = coreParams(map[string]any{"identity": id})
	before := dev.Reboots()
	if _, _, err = planAndExecute(t, h, e, "meshcore.reboot", p, ""); err != nil {
		t.Fatal(err)
	}
	latest(t, s, "meshcore.reboot", audit.Unverified, "pending-reconnect")
	if dev.Reboots() != before+1 {
		t.Fatal("reboot not sent")
	}
	connectCore(t, h, e)
	waitFor(t, func() bool { return h.CoreReconnectStatus(e).Last != nil })
	if st = h.CoreReconnectStatus(e); st.Error != "" || st.Last.IdentityChanged {
		t.Fatalf("%+v", st)
	}
	// No secret in any receipt or export.
	for _, f := range []string{"json", "csv"} {
		x, err := s.Export(audit.ExportRequest{Format: f, IncludeIdentifiers: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []string{"424242", pass, sealed.Bundle, "sim-admin"} {
			if strings.Contains(x.Content, c) {
				t.Fatalf("%s export contains a secret", f)
			}
		}
	}
	verified(t, s)
}

// Remote administration: statistics reset (write), reboot (disruptive).
func TestMeshCoreRemoteMaintenance(t *testing.T) {
	h, e, s, _ := persistentCoreHub(t)
	id := e.Manager.Snapshot(0).MeshCore.Self.Key
	var err error
	repeater := strings.Repeat("44", 32)
	if _, err = h.CoreRemoteClearStats(e, mc.RemoteClearStatsRequest{Identity: id, Key: repeater, Confirm: true}); err == nil {
		t.Fatal("clear stats without login")
	}
	if r := allReceipts(t, s)[0]; r.Operation != "meshcore.remote.clear-stats" || r.Outcome != audit.Refused {
		t.Fatalf("%+v (%v)", r, err)
	}
	if _, err = h.CoreRemoteLogin(e, mc.RemoteLoginRequest{Identity: id, Key: repeater, Password: "sim-admin", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.CoreRemoteClearStats(e, mc.RemoteClearStatsRequest{Identity: id, Key: repeater, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if r := latest(t, s, "meshcore.remote.clear-stats", audit.Verified, ""); r.Subject != repeater {
		t.Fatalf("%+v", r)
	}
	rp := coreParams(map[string]any{"identity": id, "key": repeater})
	if _, _, err = planAndExecute(t, h, e, "meshcore.remote-reboot", rp, ""); err != nil {
		t.Fatal(err)
	}
	if r := latest(t, s, "meshcore.remote-reboot", audit.Unverified, "not-confirmable"); r.Subject != repeater || !r.Approved {
		t.Fatalf("%+v", r)
	}
	verified(t, s)
}

// A reboot whose radio comes back with another identity fails the check.
func TestMeshCoreReconnectIdentityMismatch(t *testing.T) {
	h, e, s, _ := persistentCoreHub(t)
	e.expectReconnect(mc.ReconnectExpectation{Operation: "reboot", Identity: strings.Repeat("ab", 32)})
	h.checkCoreReconnect(e)
	st := h.CoreReconnectStatus(e)
	if st.Error == "" || st.Last == nil || !st.Last.IdentityChanged {
		t.Fatalf("%+v", st)
	}
	r := allReceipts(t, s)[0]
	if r.Operation != "meshcore.reconnect-check" || r.Outcome == audit.Verified {
		t.Fatalf("%+v", r)
	}
}
