package application

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/transport"
	"github.com/rbenzing/meshbridge/internal/webapp"
)

var (
	simRepeater = strings.Repeat("44", 32)
	simRoom     = strings.Repeat("55", 32)
	simSensor   = strings.Repeat("66", 32)
	simSilent   = strings.Repeat("88", 32)
	simPeer     = strings.Repeat("22", 32)
)

type adminHarness struct {
	t        *testing.T
	b        *Bridge
	identity string
}

func (h adminHarness) call(route string, body any, out any) string {
	h.t.Helper()
	raw := encodeBody(body)
	v, e := h.b.Request(route, "", raw)
	if e != nil {
		h.t.Fatal(route, e)
	}
	if out != nil {
		if e = json.Unmarshal([]byte(v), out); e != nil {
			h.t.Fatal(route, e)
		}
	}
	return v
}
func (h adminHarness) rejected(route string, body any, needle string) {
	h.t.Helper()
	raw := encodeBody(body)
	_, e := h.b.Request(route, "", raw)
	if e == nil || !strings.Contains(e.Error(), needle) {
		h.t.Fatalf("%s: expected %q rejection, got %v", route, needle, e)
	}
}

// login builds a login body by hand: RemoteLoginRequest.MarshalJSON redacts
// the password by design, so a marshalled request would carry none.
func login(identity, key, password string) string {
	p, _ := json.Marshal(map[string]any{"identity": identity, "key": key, "password": password, "confirm": true})
	return string(p)
}

// encodeBody marshals a request; a string is sent verbatim.
func encodeBody(body any) string {
	if s, ok := body.(string); ok {
		return s
	}
	if body == nil {
		return ""
	}
	p, _ := json.Marshal(body)
	return string(p)
}

// versionRewrite makes the simulated companion report another
// FIRMWARE_VER_CODE in RESP_CODE_DEVICE_INFO, to exercise version gating.
type versionRewrite struct {
	io.ReadWriteCloser
	version byte
}

func (v versionRewrite) Read(p []byte) (int, error) {
	n, e := v.ReadWriteCloser.Read(p)
	if i := bytes.Index(p[:n], []byte{'>', 82, 0, 13}); i >= 0 && i+4 < n {
		p[i+4] = v.version
	}
	return n, e
}

// startAdmin connects the default radio to the simulator with remote nodes.
func startAdmin(t *testing.T, version byte) adminHarness {
	t.Helper()
	dir := t.TempDir()
	a, err := Open(filepath.Join(dir, "messages"), filepath.Join(dir, "profiles"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := a.hub.Get("default")
	dial := func(context.Context, transport.Spec) (transport.Link, error) {
		l := mc.SimulateWithRemoteNodes()
		if version != 0 {
			return versionRewrite{l, version}, nil
		}
		return l, nil
	}
	if err = e.Manager.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}, dial); err != nil {
		t.Fatal(err)
	}
	h := adminHarness{t: t, b: b}
	deadline := time.Now().Add(4 * time.Second)
	for {
		var s struct {
			Ready    bool         `json:"ready"`
			MeshCore *mc.Snapshot `json:"meshcore"`
		}
		h.call("state", nil, &s)
		if s.Ready && s.MeshCore != nil {
			h.identity = s.MeshCore.Self.Key
			return h
		}
		if time.Now().After(deadline) {
			t.Fatal("simulator not ready")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestBridgeRouteTimeouts(t *testing.T) {
	for path := range webapp.LongRoutes {
		if routes[path] != "POST" || bridgeTimeout(path) != webapp.LongRouteTimeout+webapp.LongRouteGrace {
			t.Fatal("long route not bridged with its bound", path)
		}
	}
	for path := range routes {
		if !webapp.LongRoutes[path] && bridgeTimeout(path) != 30*time.Second {
			t.Fatal("timeout raised for", path)
		}
	}
}

func TestBridgeMeshCoreLocalAdmin(t *testing.T) {
	h := startAdmin(t, 0)
	id := h.identity
	wrong := strings.Repeat("ab", 32)

	var caps mc.Capabilities
	h.call("meshcore/capabilities", nil, &caps)
	if caps.Version != 14 || !caps.Tuning || !caps.PathHashMode || !caps.RemoteCLI {
		t.Fatal(caps)
	}

	var tu mc.Tuning
	h.call("meshcore/tuning", nil, &tu)
	want := mc.Tuning{RxDelayBaseMilli: 2000, AirtimeFactorMilli: 1500}
	h.rejected("meshcore/tuning/set", mc.TuningChange{Identity: id, Expected: tu, Tuning: want}, "confirmation")
	h.rejected("meshcore/tuning/set", mc.TuningChange{Identity: wrong, Expected: tu, Tuning: want, Confirm: true}, "identity changed")
	h.rejected("meshcore/tuning/set", mc.TuningChange{Identity: id, Expected: want, Tuning: want, Confirm: true}, "changed; refresh")
	h.rejected("meshcore/tuning/set", `{"identity":"x","bogus":1}`, "unknown field")
	var got mc.Tuning
	h.call("meshcore/tuning/set", mc.TuningChange{Identity: id, Expected: tu, Tuning: want, Confirm: true}, &got)
	if got != want {
		t.Fatal(got)
	}

	var aa mc.AutoAddConfig
	h.call("meshcore/autoadd", nil, &aa)
	hops := byte(5)
	next := mc.AutoAddConfig{Flags: 0x06, MaxHops: &hops}
	h.call("meshcore/autoadd/set", mc.AutoAddChange{Identity: id, Expected: aa, Config: next, Confirm: true}, &aa)
	if aa.Flags != 0x06 || *aa.MaxHops != 5 {
		t.Fatal(aa)
	}

	var vars []mc.CustomVar
	h.call("meshcore/customvars", nil, &vars)
	h.rejected("meshcore/customvars/set", mc.CustomVarChange{Identity: id, Name: "missing", Value: "1", Confirm: true}, "not reported")
	h.call("meshcore/customvars/set", mc.CustomVarChange{Identity: id, Name: "gps", Expected: "0", Value: "1", Confirm: true}, &vars)

	var ro mc.RadioOptions
	h.call("meshcore/radio-options", nil, &ro)
	mode := byte(2)
	h.rejected("meshcore/radio-options/set", mc.RadioOptionsChange{Identity: id, ClientRepeat: &[]bool{true}[0], ExpectedClientRepeat: ro.ClientRepeat, Confirm: true}, "allowed client repeat")
	h.call("meshcore/radio-options/set", mc.RadioOptionsChange{Identity: id, PathHashMode: &mode, ExpectedPathHashMode: ro.PathHashMode, Confirm: true}, &ro)
	if *ro.PathHashMode != 2 {
		t.Fatal(ro)
	}

	var d mc.Diagnostics
	h.call("meshcore/diagnostics", nil, &d)
	if d.Packets == nil || d.StorageTotalKB == nil {
		t.Fatal(d)
	}
	h.rejected("meshcore/advert", mc.AdvertRequest{Identity: id, Flood: true}, "unconfirmed")
	h.call("meshcore/advert", mc.AdvertRequest{Identity: id, Flood: true, Confirm: true}, nil)

	var cd mc.ContactDetail
	h.call("meshcore/contact?key="+simRepeater, nil, &cd)
	if cd.Contact.PathLen != 1 {
		t.Fatal(cd)
	}
	h.rejected("meshcore/contact?key=zz", nil, "public key")
	h.call("meshcore/contact/operation", mc.ContactOperation{Identity: id, Key: simRepeater, Action: "reset-path", Confirm: true}, &cd)
	if cd.Contact.PathLen != -1 {
		t.Fatal(cd)
	}
	var ex map[string]string
	h.call("meshcore/contact/export?identity="+id+"&key="+simPeer, nil, &ex)
	if !strings.HasSuffix(ex["advert"], simPeer) {
		t.Fatal(ex)
	}
	h.rejected("meshcore/contact/export?identity="+wrong, nil, "identity changed")
}

func TestBridgeMeshCoreRemoteAdmin(t *testing.T) {
	h := startAdmin(t, 0)
	id := h.identity
	req := mc.RemoteRequest{Identity: id, Key: simRepeater}

	var specs []mc.RemoteSettingSpec
	h.call("meshcore/remote/settings", nil, &specs)
	if len(specs) == 0 {
		t.Fatal("empty allowlist")
	}
	var rc mc.RemoteCapabilities
	h.call("meshcore/remote/capabilities?key="+simRepeater, nil, &rc)
	if !rc.Login || rc.CLI || rc.Role != "repeater" {
		t.Fatal(rc)
	}

	h.rejected("meshcore/remote/status", req, "login")
	h.rejected("meshcore/remote/login", login(id, simRepeater, "not-it"), "rejected the login")
	h.rejected("meshcore/remote/login", login(id, simPeer, "sim-admin"), "not supported for this node type")
	h.rejected("meshcore/remote/login", login(strings.Repeat("ab", 32), simRepeater, "sim-admin"), "identity changed")
	// A password-bearing body is never echoed, even in errors.
	_, e := h.b.Request("meshcore/remote/login", "", `{"identity":"`+id+`","key":"`+simRepeater+`","password":"too-long-password-x","confirm":true}`)
	if e == nil || strings.Contains(e.Error(), "too-long-password-x") {
		t.Fatal("oversize password accepted or echoed", e)
	}
	raw := h.call("meshcore/remote/login", login(id, simRepeater, "sim-admin"), nil)
	if strings.Contains(raw, "sim-admin") || !strings.Contains(raw, `"admin":true`) {
		t.Fatal("login response", raw)
	}
	var sessions []mc.RemoteSession
	h.call("meshcore/remote/sessions", nil, &sessions)
	if len(sessions) != 1 || sessions[0].Key != simRepeater {
		t.Fatal(sessions)
	}
	if b, _ := json.Marshal(sessions); bytes.Contains(b, []byte("sim-admin")) {
		t.Fatal("password in sessions")
	}

	var st mc.RemoteStatus
	h.call("meshcore/remote/status", req, &st)
	if st.BatteryMV != 4012 || st.RecvErrors == nil {
		t.Fatal(st)
	}
	var tm mc.Telemetry
	h.call("meshcore/remote/telemetry", req, &tm)
	if len(tm.Records) != 3 {
		t.Fatal(tm)
	}
	var v mc.RemoteValue
	h.call("meshcore/remote/get", mc.RemoteGetRequest{Identity: id, Key: simRepeater, Name: "advert.interval"}, &v)
	h.rejected("meshcore/remote/get", mc.RemoteGetRequest{Identity: id, Key: simRepeater, Name: "guest.password"}, "not allowlisted")
	h.rejected("meshcore/remote/set", mc.RemoteSetRequest{Identity: id, Key: simRepeater, Name: "advert.interval", Expected: "999", Value: "180", Confirm: true}, "changed; refresh")
	h.call("meshcore/remote/set", mc.RemoteSetRequest{Identity: id, Key: simRepeater, Name: "advert.interval", Expected: v.Value, Value: "180", Confirm: true}, &v)
	if v.Value != "180" {
		t.Fatal(v)
	}
	// Wrong role: repeater-only setting on a room server; sensor status not audited.
	h.call("meshcore/remote/login", login(id, simRoom, "sim-admin"), nil)
	h.rejected("meshcore/remote/get", mc.RemoteGetRequest{Identity: id, Key: simRoom, Name: "repeat"}, "not allowlisted")
	h.call("meshcore/remote/login", login(id, simSensor, "sim-admin"), nil)
	h.rejected("meshcore/remote/status", mc.RemoteRequest{Identity: id, Key: simSensor}, "not supported")

	h.call("meshcore/remote/logout", req, nil)
	h.rejected("meshcore/remote/get", mc.RemoteGetRequest{Identity: id, Key: simRepeater, Name: "name"}, "login")
	h.rejected("meshcore/remote/logout", req, "not logged in")
}

// A silent node exercises the remote reply timeout through a long route; the
// companion session survives it.
func TestBridgeMeshCoreRemoteTimeout(t *testing.T) {
	h := startAdmin(t, 0)
	start := time.Now()
	h.rejected("meshcore/remote/login", login(h.identity, simSilent, "sim-admin"), "timeout")
	if time.Since(start) > 30*time.Second {
		t.Fatal("remote timeout not bounded")
	}
	var caps mc.Capabilities
	h.call("meshcore/capabilities", nil, &caps)
}

// An older companion version disables features rather than guessing.
func TestBridgeMeshCoreUnsupportedVersion(t *testing.T) {
	h := startAdmin(t, 5)
	var caps mc.Capabilities
	h.call("meshcore/capabilities", nil, &caps)
	if caps.Version != 5 || caps.Tuning || caps.AutoAdd || caps.RemoteTelemetry {
		t.Fatal(caps)
	}
	h.rejected("meshcore/tuning", nil, "require")
	h.rejected("meshcore/autoadd", nil, "require")
	h.rejected("meshcore/radio-options", nil, "require")
	h.call("meshcore/remote/login", login(h.identity, simRepeater, "sim-admin"), nil)
	h.rejected("meshcore/remote/telemetry", mc.RemoteRequest{Identity: h.identity, Key: simRepeater}, "unsupported")
}

func TestMeshCoreAdminBackupSections(t *testing.T) {
	h := startAdmin(t, 0)
	id := h.identity
	pass := "a lengthy test passphrase"
	var bundle radios.SettingsBundle
	h.call("settings/backup", radios.SettingsBackupRequest{Passphrase: pass}, &bundle)
	r := radios.SettingsRestoreRequest{Bundle: bundle.Bundle, Passphrase: pass}
	var preview radios.SettingsPreview
	h.call("settings/restore", r, &preview)
	if len(preview.Sections) != 0 || preview.Current.Tuning == nil || preview.Current.AutoAdd == nil || preview.Current.RadioOptions == nil || len(preview.Current.CustomVars) != 2 {
		t.Fatal("backup coverage", preview)
	}

	var tu mc.Tuning
	h.call("meshcore/tuning", nil, &tu)
	h.call("meshcore/tuning/set", mc.TuningChange{Identity: id, Expected: tu, Tuning: mc.Tuning{RxDelayBaseMilli: 3000, AirtimeFactorMilli: 2000}, Confirm: true}, nil)
	var aa mc.AutoAddConfig
	h.call("meshcore/autoadd", nil, &aa)
	hops := byte(9)
	h.call("meshcore/autoadd/set", mc.AutoAddChange{Identity: id, Expected: aa, Config: mc.AutoAddConfig{Flags: 1, MaxHops: &hops}, Confirm: true}, nil)
	h.call("meshcore/customvars/set", mc.CustomVarChange{Identity: id, Name: "gps_interval", Expected: "0", Value: "60", Confirm: true}, nil)
	var ro mc.RadioOptions
	h.call("meshcore/radio-options", nil, &ro)
	mode := byte(1)
	h.call("meshcore/radio-options/set", mc.RadioOptionsChange{Identity: id, PathHashMode: &mode, ExpectedPathHashMode: ro.PathHashMode, Confirm: true}, nil)
	// Client repeat needs an allowed frequency: move the modem, then enable it.
	var live mc.DeviceSettings
	h.call("meshcore/device", nil, &live)
	modem := live.RF
	modem.FrequencyKHz = 918000
	h.call("meshcore/device/set", mc.DeviceChange{Identity: id, ExpectedName: live.Self.Name, Confirm: true, RF: &modem, ExpectedRF: &live.RF}, nil)
	on, off := true, false
	h.call("meshcore/radio-options/set", mc.RadioOptionsChange{Identity: id, ClientRepeat: &on, ExpectedClientRepeat: &off, Confirm: true}, nil)

	h.call("settings/restore", r, &preview)
	want := "tuning,auto-add,client-repeat,path-hash-mode,custom-var:gps_interval,rf-modem"
	got := map[string]bool{}
	for _, s := range preview.Sections {
		got[s] = true
	}
	for _, s := range strings.Split(want, ",") {
		if !got[s] {
			t.Fatalf("missing section %s in %v", s, preview.Sections)
		}
	}
	// Repeat must be cleared before the modem leaves the allowed frequency.
	for _, section := range []string{"tuning", "auto-add", "client-repeat", "path-hash-mode", "custom-var:gps_interval", "rf-modem"} {
		stale := r
		stale.Section, stale.Revision, stale.Confirm = section, "stale", true
		h.rejected("settings/restore", stale, "preview expired")
		apply := r
		apply.Section, apply.Revision, apply.Confirm = section, preview.Revision, true
		var applied radios.SettingsPreview
		h.call("settings/restore", apply, &applied)
		if applied.Applied != section {
			t.Fatal(applied)
		}
		h.call("settings/restore", r, &preview)
	}
	if len(preview.Sections) != 0 {
		t.Fatal("not fully restored", preview.Sections)
	}
	h.call("meshcore/tuning", nil, &tu)
	if tu != *preview.Desired.Tuning {
		t.Fatal("tuning readback", tu)
	}
}
