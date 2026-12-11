package webapp

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
)

type adminServer struct {
	t     *testing.T
	h     http.Handler
	hub   *radios.Hub
	m     *session.Manager
	store *audit.Store
	path  string
}

func newAdminServer(t *testing.T, withAudit bool) *adminServer {
	t.Helper()
	m := new(session.Manager)
	hub := radios.New(m)
	t.Cleanup(hub.Close)
	a := &adminServer{t: t, hub: hub, m: m}
	if withAudit {
		a.path = filepath.Join(t.TempDir(), "audit.sqlite3")
		s, err := audit.Open(a.path, audit.Options{AppVersion: "test"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		hub.SetAudit(s)
		a.store = s
	}
	p, _ := radios.OpenProfiles("")
	a.h = HandlerHub(hub, p, "secret", "localhost", "test")
	return a
}

func (a *adminServer) do(method, path, body string, header map[string]string) (int, string) {
	a.t.Helper()
	r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer secret")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (a *adminServer) ok(method, path, body string, out any) string {
	a.t.Helper()
	code, s := a.do(method, path, body, nil)
	if code != 200 {
		a.t.Fatalf("%s %s: %d %s", method, path, code, s)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(s), out); err != nil {
			a.t.Fatal(err)
		}
	}
	return s
}

func (a *adminServer) refused(method, path, body, needle string) {
	a.t.Helper()
	code, s := a.do(method, path, body, nil)
	if code == 200 || !strings.Contains(s, needle) {
		a.t.Fatalf("%s %s: %d %s, want %q", method, path, code, s, needle)
	}
}

func (a *adminServer) connectMeshtastic() {
	a.t.Helper()
	a.ok("POST", "connect", fmt.Sprintf(`{"kind":"simulator","protocol":"meshtastic","address":"admin-routes-%d","auto":true}`, time.Now().UnixNano()), nil)
	waitReady(a.t, a.m)
}

var adminGets = []string{"capabilities", "audit/receipts", "audit/verify", "audit/devices", "audit/firmware", "audit/retention"}
var adminPosts = []string{"audit/export", "audit/retention", "audit/delete", "admin/plan", "admin/execute"}

func TestAdminRoutesRequireAuthOriginAndHost(t *testing.T) {
	a := newAdminServer(t, true)
	for _, path := range append(append([]string{}, adminGets...), adminPosts...) {
		method := "GET"
		for _, p := range adminPosts {
			if p == path {
				method = "POST"
			}
		}
		if code, _ := a.do(method, path, "{}", map[string]string{"Authorization": ""}); code != 401 {
			t.Fatalf("%s without token: %d", path, code)
		}
		if code, _ := a.do(method, path, "{}", map[string]string{"Authorization": "Bearer wrong"}); code != 401 {
			t.Fatalf("%s with a wrong token: %d", path, code)
		}
		if code, _ := a.do(method, path, "{}", map[string]string{"Origin": "http://evil.example"}); code != 403 {
			t.Fatalf("%s from another origin: %d", path, code)
		}
		r := httptest.NewRequest(method, "http://evil.example/api/"+path, strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer secret")
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%s with another host: %d", path, w.Code)
		}
	}
	if !LongRoutes["admin/execute"] {
		t.Fatal("admin/execute must be a long route")
	}
}

func TestAdminRoutesValidateInput(t *testing.T) {
	a := newAdminServer(t, true)
	for _, c := range []struct{ path, needle string }{
		{"audit/receipts?bogus=1", "unknown query parameter"},
		{"audit/receipts?limit=1&limit=2", "repeated"},
		{"audit/receipts?limit=-1", "invalid limit"},
		{"audit/receipts?limit=99999999", "invalid limit"},
		{"audit/receipts?limit=x", "invalid limit"},
		{"audit/receipts?before=-4", "invalid before"},
		{"audit/receipts?identifiers=yes", "invalid identifiers"},
		{"audit/receipts?outcome=lost", "outcome must be"},
		{"audit/receipts?device=zz", "invalid device"},
		{"audit/receipts?from=yesterday", "RFC 3339"},
		{"audit/receipts?current=1", "no synchronized radio"},
		{"audit/receipts?current=1&device=" + strings.Repeat("a", 64), "not both"},
		{"audit/devices?offset=99999", "invalid offset"},
		{"audit/devices?bogus=1", "unknown query parameter"},
		{"audit/firmware?device=xyz", "invalid device"},
		{"audit/verify?x=1", "unknown query parameter"},
		{"audit/retention?x=1", "unknown query parameter"},
		{"capabilities?bogus=1", "unknown query parameter"},
	} {
		a.refused("GET", c.path, "", c.needle)
	}
	for _, c := range []struct{ path, body, needle string }{
		{"audit/delete", `{"all":true,"bogus":1}`, "unknown field"},
		{"audit/delete", `{"all":true}`, "explicit confirmation"},
		{"audit/delete", `{"confirm":true}`, "exactly one"},
		{"audit/delete", `{"all":true,"confirm":true} {}`, "trailing"},
		{"audit/retention", `{"receiptDays":0,"maxReceipts":1000,"deviceDays":1}`, "retention days"},
		{"audit/retention", `{"receiptDays":30,"maxReceipts":1000,"deviceDays":30,"x":1}`, "unknown field"},
		{"audit/export", `{"format":"xml"}`, "format must be"},
		{"audit/export", `{"format":"json","extra":1}`, "unknown field"},
		{"admin/plan", `{"operation":"x","bogus":1}`, "unknown field"},
		{"admin/plan", `{"operation":"meshtastic.none"}`, "unknown operation"},
		{"admin/execute", `{"operation":"meshtastic.none","approval":"x"}`, "unknown operation"},
	} {
		a.refused("POST", c.path, c.body, c.needle)
	}
	// Bounds: a large limit is capped, not refused.
	var p audit.Page
	a.ok("GET", "audit/receipts?limit=100000", "", &p)
	// Without an audit store the audit routes say so.
	b := newAdminServer(t, false)
	for _, path := range []string{"audit/receipts", "audit/verify", "audit/devices", "audit/firmware", "audit/retention"} {
		b.refused("GET", path, "", "audit store unavailable")
	}
	b.refused("POST", "audit/delete", `{"all":true,"confirm":true}`, "audit store unavailable")
}

func TestAdminRoutesFlow(t *testing.T) {
	a := newAdminServer(t, true)
	a.connectMeshtastic()
	var lora session.MeshtasticSection
	a.ok("GET", "meshtastic/section?section=config.lora", "", &lora)
	set := jsonString(session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true,
		Expected: map[string]any{"hop_limit": 3}, Changes: map[string]any{"hop_limit": 5}})
	a.ok("POST", "meshtastic/section/set", set, nil)
	a.refused("POST", "meshtastic/section/set", set, "refresh") // stale revision: refused receipt
	identity := fmt.Sprintf("%08x", lora.Local)
	var page audit.Page
	raw := a.ok("GET", "audit/receipts?current=1", "", &page)
	if len(page.Receipts) != 2 || page.Receipts[0].Outcome != audit.Refused || page.Receipts[1].Outcome != audit.Verified || strings.Contains(raw, identity) {
		t.Fatalf("%s", raw)
	}
	a.ok("GET", "audit/receipts?identifiers=1&outcome=verified&operation=meshtastic.section.set&limit=1", "", &page)
	if len(page.Receipts) != 1 || page.Receipts[0].Identity != identity || page.Next != 0 {
		t.Fatalf("%+v", page)
	}
	device := page.Receipts[0].Device
	var rep audit.VerifyReport
	a.ok("GET", "audit/verify", "", &rep)
	if !rep.OK || rep.Entries != 4 {
		t.Fatalf("%+v", rep)
	}
	var x audit.Export
	a.ok("POST", "audit/export", `{"format":"csv","current":true}`, &x)
	if !strings.HasPrefix(x.Content, "seq,id,time") || strings.Contains(x.Content, identity) || strings.Count(x.Content, "\n") != 3 {
		t.Fatalf("%+v", x)
	}
	a.ok("POST", "audit/export", `{"format":"json","includeIdentifiers":true}`, &x)
	if !strings.Contains(x.Content, identity) || !strings.Contains(x.Content, `"ok": true`) {
		t.Fatal(x.Content)
	}
	// Inventory and firmware history (recorded by the hub on connect).
	var devs struct {
		Devices []audit.Device `json:"devices"`
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(devs.Devices) == 0 && time.Now().Before(deadline) {
		a.ok("GET", "audit/devices", "", &devs)
		time.Sleep(20 * time.Millisecond)
	}
	if len(devs.Devices) != 1 || devs.Devices[0].ID != device || devs.Devices[0].Identity != "" || devs.Devices[0].Firmware == "" {
		t.Fatalf("%+v", devs)
	}
	var fw []audit.FirmwareEvent
	a.ok("GET", "audit/firmware?current=1&identifiers=1", "", &fw)
	if len(fw) != 1 || fw[0].Identity != identity || fw[0].Source != audit.SourceFirstSeen {
		t.Fatalf("%+v", fw)
	}
	// Capabilities of the connected radio.
	var c radios.Capabilities
	a.ok("GET", "capabilities", "", &c)
	if c.Protocol != "meshtastic" || !c.Ready || !c.Firmware.InRange || len(c.Areas) == 0 {
		t.Fatalf("%+v", c)
	}
	// Retention and deletion.
	var r audit.Retention
	a.ok("GET", "audit/retention", "", &r)
	if r != audit.DefaultRetention {
		t.Fatal(r)
	}
	a.ok("POST", "audit/retention", `{"receiptDays":90,"maxReceipts":5000,"deviceDays":365}`, &r)
	if r.ReceiptDays != 90 {
		t.Fatal(r)
	}
	var del audit.Deleted
	a.ok("POST", "audit/delete", `{"current":true,"confirm":true}`, &del)
	if del.Entries != 4 || del.Devices != 1 || del.FirmwareEvents != 1 {
		t.Fatalf("%+v", del)
	}
	a.ok("GET", "audit/receipts?current=1", "", &page)
	if len(page.Receipts) != 0 {
		t.Fatal("device receipts kept")
	}
	a.ok("GET", "audit/verify", "", &rep)
	if !rep.OK || rep.Deleted != 4 {
		t.Fatalf("%+v", rep)
	}
}

// Plan and execute of a registered privileged operation over HTTP.
func TestAdminRoutesPrivilegedOperation(t *testing.T) {
	a := newAdminServer(t, true)
	a.connectMeshtastic()
	ran := 0
	op := radios.AdminOperation{ID: "meshtastic.test-erase", Protocol: "meshtastic", Area: "maintenance", Risk: approval.Destructive, Acknowledgement: "ERASE TEST",
		Available: func(radios.OperationContext) (bool, string) { return true, "" },
		Plan:      func(radios.OperationContext, json.RawMessage) (string, error) { return "Erases the test data.", nil },
		Execute: func(radios.OperationContext, json.RawMessage) (any, error) {
			ran++
			return map[string]string{"erased": "test"}, nil
		}}
	if err := a.hub.RegisterOperation(op); err != nil {
		t.Fatal(err)
	}
	var ap approval.Approval
	a.ok("POST", "admin/plan", `{"operation":"meshtastic.test-erase","params":{"scope":"all"}}`, &ap)
	if ap.Risk != approval.Destructive || ap.Acknowledgement != "ERASE TEST" || ap.Impact != "Erases the test data." || ap.Token == "" {
		t.Fatalf("%+v", ap)
	}
	exec := func(token, ack, params string) string {
		return jsonString(map[string]any{"operation": op.ID, "params": json.RawMessage(params), "approval": token, "acknowledgement": ack})
	}
	a.refused("POST", "admin/execute", exec(ap.Token, "erase test", `{"scope":"all"}`), "acknowledgement")
	a.refused("POST", "admin/execute", exec(ap.Token, "ERASE TEST", `{"scope":"all"}`), "already used")
	a.ok("POST", "admin/plan", `{"operation":"meshtastic.test-erase","params":{"scope":"all"}}`, &ap)
	a.refused("POST", "admin/execute", exec(ap.Token, "ERASE TEST", `{"scope":"one"}`), "does not match")
	a.ok("POST", "admin/plan", `{"operation":"meshtastic.test-erase","params":{"scope":"all"}}`, &ap)
	var res struct {
		Operation string            `json:"operation"`
		Result    map[string]string `json:"result"`
	}
	a.ok("POST", "admin/execute", exec(ap.Token, "ERASE TEST", `{"scope":"all"}`), &res)
	if res.Operation != op.ID || res.Result["erased"] != "test" || ran != 1 {
		t.Fatalf("%+v", res)
	}
	var page audit.Page
	a.ok("GET", "audit/receipts?operation=meshtastic.test-erase", "", &page)
	if len(page.Receipts) != 4 || page.Receipts[0].Outcome != audit.Verified || page.Receipts[1].Outcome != audit.Refused || !page.Receipts[0].Approved {
		t.Fatalf("%+v", page.Receipts)
	}
	var c radios.Capabilities
	a.ok("GET", "capabilities", "", &c)
	found := false
	for _, area := range c.Areas {
		for _, it := range area.Items {
			found = found || (area.ID == "maintenance" && it.ID == op.ID && it.Write)
		}
	}
	if !found {
		t.Fatal("registered operation missing from capabilities")
	}
}

// An operation whose receipt cannot be finalised reports both facts.
func TestRespondReceiptError(t *testing.T) {
	w := httptest.NewRecorder()
	respond(w, map[string]int{"value": 7}, &radios.ReceiptError{Receipt: "r", Outcome: audit.Verified, Err: errors.New("database closed")})
	var body struct {
		Error        string         `json:"error"`
		ReceiptError bool           `json:"receiptError"`
		Outcome      string         `json:"outcome"`
		Result       map[string]int `json:"result"`
	}
	if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &body) != nil || !body.ReceiptError || body.Outcome != "verified" || body.Result["value"] != 7 ||
		!strings.Contains(body.Error, "remains pending") {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	respond(w, map[string]int{"value": 0}, &radios.ReceiptError{Receipt: "r", Outcome: audit.Failed, Op: errors.New("radio rejected x"), Err: errors.New("closed")})
	if strings.Contains(w.Body.String(), `"result"`) || !strings.Contains(w.Body.String(), "radio rejected x") {
		t.Fatal("a failed operation's zero result was reported", w.Body.String())
	}
}

// The secret-leak audit extended to the administration routes: secrets
// written through the API never appear in receipts, listings, exports,
// verification, inventory, capabilities or the database file.
func TestAdminRoutesNeverEchoSecrets(t *testing.T) {
	m := new(session.Manager)
	defer m.Disconnect()
	a := newSecretAudit(t, m)
	srv := newAdminServer(t, true)
	srv.m = m
	hub := radios.New(m)
	t.Cleanup(hub.Close)
	hub.SetAudit(srv.store)
	p, _ := radios.OpenProfiles("")
	a.h = HandlerHub(hub, p, "secret", "localhost", "test")
	a.must("POST", "connect", fmt.Sprintf(`{"kind":"simulator","protocol":"meshtastic","address":"admin-secret-%d"}`, time.Now().UnixNano()))
	waitReady(t, m)
	var ch session.MeshtasticSection
	if err := json.Unmarshal([]byte(a.must("GET", "meshtastic/section?section=channel.1", "")), &ch); err != nil {
		t.Fatal(err)
	}
	psk := base64.StdEncoding.EncodeToString(canaryPSK)
	edit := func(revision string) string {
		return jsonString(map[string]any{"local": ch.Local, "section": "channel.1", "revision": revision, "confirm": true, "allowSecrets": true,
			"expected": map[string]any{"settings.name": "", "role": "DISABLED"}, "changes": map[string]any{"settings.name": "Ops", "role": "SECONDARY", "settings.psk": psk}})
	}
	a.fail("POST", "meshtastic/section/set", edit("stale"))
	a.must("POST", "meshtastic/section/set", edit(ch.Revision))
	bundle := a.must("POST", "meshtastic/backup", jsonString(map[string]any{"passphrase": canaryPassphrase, "includeSecrets": true}))
	var b struct {
		Bundle string `json:"bundle"`
	}
	if err := json.Unmarshal([]byte(bundle), &b); err != nil {
		t.Fatal(err)
	}
	a.fail("POST", "meshtastic/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase, "section": "channel.1", "revision": "x", "confirm": true, "allowSecrets": true}))
	m.Disconnect()
	// MeshCore: channel secret, remote password, remote login.
	open := func(context.Context, transport.Spec) (transport.Link, error) {
		return mc.SimulateWithRemoteNodes().(transport.Link), nil
	}
	if err := m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}, open); err != nil {
		t.Fatal(err)
	}
	waitReady(t, m)
	identity := m.Snapshot(0).MeshCore.Self.Key
	var slot mc.ChannelInfo
	if err := json.Unmarshal([]byte(a.must("GET", "meshcore/channel?index=1", "")), &slot); err != nil {
		t.Fatal(err)
	}
	secret := hex.EncodeToString(canaryCoreSecret)
	a.fail("POST", "meshcore/channel/set", jsonString(map[string]any{"identity": identity, "index": 1, "name": "Ops", "secret": secret, "confirm": true, "expectedName": slot.Name, "revision": "stale"}))
	a.must("POST", "meshcore/channel/set", jsonString(map[string]any{"identity": identity, "index": 1, "name": "Ops", "secret": secret, "confirm": true, "expectedName": slot.Name, "revision": slot.Revision}))
	repeater := strings.Repeat("44", 32)
	a.secrets = append(a.secrets, "sim-admin")
	a.must("POST", "meshcore/remote/login", jsonString(map[string]any{"identity": identity, "key": repeater, "password": "sim-admin", "confirm": true}))
	a.must("POST", "meshcore/remote/password", jsonString(map[string]any{"identity": identity, "key": repeater, "kind": "admin", "password": canaryPassword, "confirm": true}))
	a.fail("POST", "meshcore/remote/password", jsonString(map[string]any{"identity": identity, "key": repeater, "kind": "admin", "password": canaryPassword + canaryPassword, "confirm": true}))
	// Every administration route, with identifiers where offered.
	for _, path := range []string{"audit/receipts?identifiers=1&limit=500", "audit/verify", "audit/devices?identifiers=1", "audit/firmware?identifiers=1",
		"audit/retention", "capabilities", "capabilities?key=" + repeater} {
		a.must("GET", path, "")
	}
	for _, f := range []string{"json", "csv"} {
		a.must("POST", "audit/export", jsonString(map[string]any{"format": f, "includeIdentifiers": true}))
	}
	var page audit.Page
	if err := json.Unmarshal([]byte(a.must("GET", "audit/receipts?limit=500", "")), &page); err != nil || len(page.Receipts) < 7 {
		t.Fatalf("receipts missing: %d %v", len(page.Receipts), err)
	}
	a.finish()
	srv.store.Close()
	raw, err := os.ReadFile(srv.path)
	if err != nil {
		t.Fatal(err)
	}
	a.check("audit database", string(raw))
}
