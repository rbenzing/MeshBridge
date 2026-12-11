package session

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/transport"
	"github.com/rbenzing/meshbridge/internal/vault"
)

func connectDevice(t *testing.T, m *Manager, dev *mc.SimulatedDevice) string {
	t.Helper()
	if e := m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}, func(context.Context, transport.Spec) (transport.Link, error) {
		return dev.Connect(), nil
	}); e != nil {
		t.Fatal(e)
	}
	for deadline := time.Now().Add(5 * time.Second); !m.Snapshot(0).Ready; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not ready")
		}
	}
	return m.Snapshot(0).MeshCore.Self.Key
}

func waitDisconnected(t *testing.T, m *Manager) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); m.Snapshot(0).Connected; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("session did not end")
		}
	}
}

// The session API ends the session after maintenance, reconnects through the
// normal connect path, re-verifies identity and never exposes the key or PIN.
func TestCoreMaintenanceSession(t *testing.T) {
	m := new(Manager)
	defer m.Disconnect()
	if _, e := m.CoreReboot(mc.RebootRequest{Confirm: true}); e == nil {
		t.Fatal("reboot without a radio")
	}
	dev := mc.NewSimulatedDevice(false)
	id := connectDevice(t, m, dev)

	key, e := m.CoreExportIdentityKey(mc.IdentityExportRequest{Identity: id, Confirm: true})
	if e != nil || key.PublicKey() != id {
		t.Fatal(key, e)
	}
	sealed, e := key.Seal([]byte("operator passphrase 0123"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.CoreSetDevicePIN(mc.DevicePINRequest{Identity: id, PIN: "481516", Confirm: true}); e != nil {
		t.Fatal(e)
	}

	res, e := m.CoreReboot(mc.RebootRequest{Identity: id, Confirm: true})
	if e != nil || !res.Sent || !res.SessionEnded {
		t.Fatalf("%+v %v", res, e)
	}
	waitDisconnected(t, m)
	if again := connectDevice(t, m, dev); again != id {
		t.Fatal("identity changed across reboot")
	}
	if chk, e := m.CoreCheckReconnect(res.Reconnect); e != nil || chk.IdentityChanged {
		t.Fatal(chk, e)
	}

	reset, e := m.CoreFactoryReset(mc.FactoryResetRequest{Identity: id, Confirm: true, AcceptDataLoss: true})
	if e != nil || !reset.Sent {
		t.Fatalf("%+v %v", reset, e)
	}
	waitDisconnected(t, m)
	dev.ClearCommands()
	fresh := connectDevice(t, m, dev)
	chk, e := m.CoreCheckReconnect(reset.Reconnect)
	if e != nil || !chk.Fresh || !chk.IdentityChanged || fresh == id {
		t.Fatal(chk, e)
	}
	risk := map[byte]mc.RiskClass{}
	for _, e := range mc.CodeMatrix() {
		if e.Kind == mc.KindCommand {
			risk[e.Code] = e.Risk
		}
	}
	for _, code := range dev.Commands() {
		if risk[code] != mc.RiskRead {
			t.Fatalf("reconnect after a factory reset sent command %d (%s)", code, risk[code])
		}
	}

	// Restore the identity from the sealed backup.
	restored, e := mc.OpenIdentityKey(sealed, []byte("operator passphrase 0123"))
	if e != nil {
		t.Fatal(e)
	}
	imp, e := m.CoreImportIdentityKey(mc.IdentityImportRequest{Identity: fresh, Key: restored, Confirm: true, AcceptIdentityReplace: true})
	if e != nil || !imp.Verified || imp.Identity != id {
		t.Fatalf("%+v %v", imp, e)
	}
	waitDisconnected(t, m)
	if back := connectDevice(t, m, dev); back != id {
		t.Fatal("identity not restored")
	}
	if _, e := m.CoreCheckReconnect(imp.Reconnect); e != nil {
		t.Fatal(e)
	}

	snap := m.Snapshot(0)
	j, _ := json.Marshal(snap)
	var events strings.Builder
	for _, ev := range snap.Events {
		events.WriteString(ev.Text + "\n")
	}
	for _, want := range []string{"reboot sent", "factory reset sent", "identity key imported", "BLE pairing PIN changed"} {
		if !strings.Contains(events.String(), want) {
			t.Fatalf("missing event %q in %s", want, events.String())
		}
	}
	// The test opens its own sealed backup to know the private key bytes.
	payload, e := vault.OpenSettings(sealed, []byte("operator passphrase 0123"))
	if e != nil || len(payload) != 104 {
		t.Fatal(e)
	}
	secret := hex.EncodeToString(payload[40:])
	for _, out := range []string{string(j), events.String(), fmt.Sprintf("%+v %v", snap, key), fmt.Sprint(imp, reset, res)} {
		if strings.Contains(out, "481516") || strings.Contains(out, secret) || strings.Contains(out, secret[:32]) {
			t.Fatal("secret surfaced in the session snapshot or events")
		}
	}
	restored.Destroy()
	key.Destroy()
}

func TestCoreRemoteMaintenanceSession(t *testing.T) {
	m := new(Manager)
	defer m.Disconnect()
	dev := mc.NewSimulatedDevice(true)
	id := connectDevice(t, m, dev)
	repeater := strings.Repeat("44", 32)
	if _, e := m.CoreRemoteReboot(mc.RemoteRebootRequest{Identity: id, Key: repeater, Confirm: true, AcceptStrandRisk: true}); e == nil {
		t.Fatal("remote reboot without a login")
	}
	if _, e := m.CoreRemoteLogin(mc.RemoteLoginRequest{Identity: id, Key: repeater, Password: "sim-admin", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	if r, e := m.CoreRemoteClearStats(mc.RemoteClearStatsRequest{Identity: id, Key: repeater, Confirm: true}); e != nil || !r.Confirmed {
		t.Fatal(r, e)
	}
	r, e := m.CoreRemoteReboot(mc.RemoteRebootRequest{Identity: id, Key: repeater, Confirm: true, AcceptStrandRisk: true})
	if e != nil || !r.Dispatched || r.Verified {
		t.Fatal(r, e)
	}
	if s, _ := m.CoreRemoteSessions(); len(s) != 0 || !m.Snapshot(0).Ready {
		t.Fatal("remote session kept or companion session lost")
	}
}
