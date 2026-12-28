package webapp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rbenzing/meshbridge/internal/approval"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// The secret-leak audit extended to MeshCore maintenance: the BLE PIN, the
// identity key passphrase and the remote node password never come back, and
// the identity key leaves only sealed.
func TestMeshCoreMaintenanceNeverEchoesSecrets(t *testing.T) {
	srv := newAdminServer(t, true)
	dev := mc.NewSimulatedDevice(true)
	open := func(context.Context, transport.Spec) (transport.Link, error) {
		return dev.Connect().(transport.Link), nil
	}
	if err := srv.m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}, open); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.m.Disconnect() })
	waitReady(t, srv.m)
	a := newSecretAudit(t, srv.m)
	a.h = srv.h
	const pin, pass = "735193", "CANARY-identity-passphrase"
	a.secrets = append(append(a.secrets, pass, "sim-admin"), encodings([]byte(pin))...)
	id := srv.m.Snapshot(0).MeshCore.Self.Key
	a.fail("POST", "meshcore/device-pin", jsonString(map[string]any{"identity": id, "pin": pin}))                                        // no confirm
	a.fail("POST", "meshcore/device-pin", jsonString(map[string]any{"identity": id, "pin": pin + "9", "confirm": true}))                 // invalid
	a.fail("POST", "meshcore/device-pin", jsonString(map[string]any{"identity": strings.Repeat("ab", 32), "pin": pin, "confirm": true})) // wrong radio
	a.must("POST", "meshcore/device-pin", jsonString(map[string]any{"identity": id, "pin": pin, "confirm": true}))
	a.fail("POST", "meshcore/identity/export", jsonString(map[string]any{"identity": id, "confirm": true, "passphrase": "short"}))
	var sealed radios.SealedIdentity
	if err := json.Unmarshal([]byte(a.must("POST", "meshcore/identity/export", jsonString(map[string]any{"identity": id, "confirm": true, "passphrase": pass}))), &sealed); err != nil || sealed.Bundle == "" {
		t.Fatal(err)
	}
	// The sealed key must not contain the private key in any encoding: it
	// opens only with the passphrase.
	if _, err := mc.OpenIdentityKey([]byte(sealed.Bundle), []byte(pass)); err == nil {
		t.Fatal("base64 text opened as a bundle")
	}
	params := map[string]any{"identity": id, "bundle": sealed.Bundle, "passphrase": pass}
	var ap approval.Approval
	if err := json.Unmarshal([]byte(a.must("POST", "admin/plan", jsonString(map[string]any{"operation": "meshcore.identity-import", "params": params}))), &ap); err != nil {
		t.Fatal(err)
	}
	a.fail("POST", "admin/execute", jsonString(map[string]any{"operation": "meshcore.identity-import", "params": params, "approval": ap.Token, "acknowledgement": "wrong"}))
	repeater := strings.Repeat("44", 32)
	a.must("POST", "meshcore/remote/login", jsonString(map[string]any{"identity": id, "key": repeater, "password": "sim-admin", "confirm": true}))
	a.must("POST", "meshcore/remote/clear-stats", jsonString(map[string]any{"identity": id, "key": repeater, "confirm": true}))
	for _, path := range []string{"audit/receipts?identifiers=1&limit=500", "audit/verify", "meshcore/reconnect-check", "capabilities"} {
		a.must("GET", path, "")
	}
	for _, f := range []string{"json", "csv"} {
		a.must("POST", "audit/export", jsonString(map[string]any{"format": f, "includeIdentifiers": true}))
	}
	a.finish()
}
