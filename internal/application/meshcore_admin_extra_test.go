package application

import (
	"encoding/json"
	"strings"
	"testing"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
)

// passwordBody builds the body by hand: RemotePasswordRequest.MarshalJSON
// redacts the password by design.
func passwordBody(identity, key, kind, password string) string {
	p, _ := json.Marshal(map[string]any{"identity": identity, "key": key, "kind": kind, "password": password, "confirm": true})
	return string(p)
}

func TestBridgeMeshCoreExtendedAdmin(t *testing.T) {
	h := startAdmin(t, 0)
	id := h.identity
	var tm mc.Telemetry
	h.call("meshcore/telemetry", nil, &tm)
	if len(tm.Records) != 2 || tm.Records[0].Name != "voltage" {
		t.Fatal(tm)
	}
	h.rejected("meshcore/remote/password", passwordBody(id, simRepeater, "admin", "new-admin"), "login")
	h.call("meshcore/remote/login", login(id, simRepeater, "sim-admin"), nil)
	h.rejected("meshcore/remote/set", mc.RemoteSetRequest{Identity: id, Key: simRepeater, Name: "tx", Expected: "20", Value: "12", Confirm: true}, "strand-risk")
	var v mc.RemoteValue
	h.call("meshcore/remote/set", mc.RemoteSetRequest{Identity: id, Key: simRepeater, Name: "radio", Expected: "910.525,62.5,7,5", Value: "918,125,9,5", Confirm: true, AcceptStrandRisk: true}, &v)
	if v.Pending == "" || !strings.HasPrefix(v.Value, "918") {
		t.Fatal(v)
	}
	h.call("meshcore/remote/set", mc.RemoteSetRequest{Identity: id, Key: simRepeater, Name: "lat", Expected: "0.0", Value: "-33.5", Confirm: true}, &v)
	h.rejected("meshcore/remote/password", passwordBody(id, simRepeater, "admin", "sim-guest"), "differ")
	raw := h.call("meshcore/remote/password", passwordBody(id, simRepeater, "admin", "admin-77"), nil)
	if strings.Contains(raw, "admin-77") {
		t.Fatal("password echoed", raw)
	}
	h.rejected("meshcore/remote/login", login(id, simRepeater, "sim-admin"), "rejected the login")
	h.call("meshcore/remote/login", login(id, simRepeater, "admin-77"), nil)
	// Sensors: CLI allowed, status has no firmware reply.
	h.call("meshcore/remote/login", login(id, simSensor, "sim-admin"), nil)
	h.call("meshcore/remote/get", mc.RemoteGetRequest{Identity: id, Key: simSensor, Name: "role"}, &v)
	if v.Value != "sensor" {
		t.Fatal(v)
	}
	h.rejected("meshcore/remote/status", mc.RemoteRequest{Identity: id, Key: simSensor}, "not supported")
}
