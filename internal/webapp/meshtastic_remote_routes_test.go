package webapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
)

const routeRemoteNode = 0x0a0b0c0d

func routeRemoteTarget() mt.RemoteTarget {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(0x40 + i)
	}
	return mt.RemoteTarget{Node: routeRemoteNode, PublicKey: k}
}

// remoteServer connects a simulated radio that knows an authorised remote node.
func remoteServer(t *testing.T) *adminServer {
	t.Helper()
	a := newAdminServer(t, true)
	dev := mt.NewSimDevice(mt.SimOptions{})
	target := routeRemoteTarget()
	dev.AddRemote(&mt.SimRemote{Node: target.Node, PublicKey: target.PublicKey, AdminKeys: [][]byte{mt.SimPublicKey(0x12345678, 1)}})
	open := func(context.Context, transport.Spec) (transport.Link, error) {
		l, err := dev.Open()
		if err != nil {
			return nil, err
		}
		return l.(transport.Link), nil
	}
	if err := a.m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshtastic"}, open); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.m.Disconnect() })
	waitReady(t, a.m)
	a.m.SetMeshtasticRemoteTiming(time.Second, 50*time.Millisecond)
	return a
}

func TestMeshtasticMaintenanceRoutes(t *testing.T) {
	a := remoteServer(t)
	var st session.MeshtasticDeviceState
	a.ok("GET", "meshtastic/device-state", "", &st)
	if !st.Support.InRange || st.Revision == "" || len(st.Operations) == 0 {
		t.Fatalf("%+v", st)
	}
	a.refused("GET", "meshtastic/device-state?x=1", "", "unknown query parameter")
	op := func(operation string, extra map[string]any) string {
		v := map[string]any{"operation": operation, "local": st.Local, "revision": st.Revision, "confirm": true}
		for k, x := range extra {
			v[k] = x
		}
		return jsonString(v)
	}
	a.refused("POST", "meshtastic/operation", op("set-favorite-node", map[string]any{"node": mt.SimOffline, "bogus": 1}), "unknown field")
	a.refused("POST", "meshtastic/operation", op("reboot", nil), "admin/plan")
	a.refused("POST", "meshtastic/operation", op("set-favorite-node", map[string]any{"node": mt.SimOffline, "confirm": false}), "confirmation")
	var res session.MeshtasticOperationResult
	a.ok("POST", "meshtastic/operation", op("set-favorite-node", map[string]any{"node": mt.SimOffline}), &res)
	if res.Status != "verified" {
		t.Fatalf("%+v", res)
	}
	var page audit.Page
	a.ok("GET", "audit/receipts?operation=meshtastic.set-favorite-node", "", &page)
	if len(page.Receipts) != 2 || page.Receipts[0].Outcome != audit.Verified || page.Receipts[1].Outcome != audit.Refused {
		t.Fatalf("%+v", page.Receipts)
	}
	// Remote administration.
	target := routeRemoteTarget()
	var rs session.MeshtasticRemoteState
	a.ok("POST", "meshtastic/remote/state", jsonString(map[string]any{"target": target}), &rs)
	if rs.Node != routeRemoteNode || !rs.Support.InRange {
		t.Fatalf("%+v", rs)
	}
	a.refused("POST", "meshtastic/remote/state", `{"target":{"node":1},"x":1}`, "unknown field")
	var sec session.MeshtasticSection
	a.ok("POST", "meshtastic/remote/section", jsonString(map[string]any{"target": target, "section": "config.display"}), &sec)
	edit := session.MeshtasticRemoteEdit{Local: sec.Local, Target: target, Section: "config.display", Revision: sec.Revision, Confirm: true,
		Expected: map[string]any{"heading_bold": false}, Changes: map[string]any{"heading_bold": true}}
	var plan session.MeshtasticRemotePlan
	a.ok("POST", "meshtastic/remote/plan", jsonString(edit), &plan)
	if plan.Strategy != "remote" {
		t.Fatalf("%+v", plan)
	}
	var wr session.MeshtasticRemoteResult
	a.ok("POST", "meshtastic/remote/set", jsonString(edit), &wr)
	if wr.Status != "verified" {
		t.Fatalf("%+v", wr)
	}
	a.refused("POST", "meshtastic/remote/set", jsonString(edit), "refresh")
	a.ok("GET", "audit/receipts?operation=meshtastic.remote.set&identifiers=1", "", &page)
	if len(page.Receipts) != 2 || page.Receipts[0].Outcome != audit.Refused || page.Receipts[1].Subject != "0a0b0c0d" {
		t.Fatalf("%+v", page.Receipts)
	}
	// Remote reboot through the approval routes.
	var ap approval.Approval
	a.ok("POST", "admin/plan", jsonString(map[string]any{"operation": "meshtastic.remote-reboot", "params": map[string]any{"local": sec.Local, "target": target}}), &ap)
	if ap.Risk != approval.Disruptive {
		t.Fatalf("%+v", ap)
	}
	var ex struct {
		Result session.MeshtasticRemoteResult `json:"result"`
	}
	a.ok("POST", "admin/execute", jsonString(map[string]any{"operation": "meshtastic.remote-reboot", "params": map[string]any{"local": sec.Local, "target": target}, "approval": ap.Token}), &ex)
	if ex.Result.Status != "reachable" {
		t.Fatalf("%+v", ex)
	}
	// Restarting local operations are unavailable without automatic reconnect,
	// and the capability document says so.
	var c radios.Capabilities
	a.ok("GET", "capabilities", "", &c)
	for _, area := range c.Areas {
		for _, it := range area.Items {
			if it.ID == "meshtastic.reboot" && (it.Write || !strings.Contains(it.Unavailable, "automatic reconnect")) {
				t.Fatalf("%+v", it)
			}
			if it.ID == "meshtastic.remove-node" && !it.Write {
				t.Fatalf("%+v", it)
			}
		}
	}
}

// The secret-leak audit extended to Meshtastic maintenance and remote
// administration: a remote channel key and fixed-position coordinates never
// come back in responses, receipts, exports or the audit database.
func TestMeshtasticMaintenanceNeverEchoesSecrets(t *testing.T) {
	srv := remoteServer(t)
	a := newSecretAudit(t, srv.m)
	a.h = srv.h
	lat, lon := int32(265620123), int32(-818620456)
	// Coordinates are location data: the session state may show the node's
	// own position (maps), but receipts, exports and the audit database never.
	coords := []string{"265620123", "818620456", "26.5620123", "81.8620456"}
	noCoords := func(where, s string) {
		t.Helper()
		for _, c := range coords {
			if strings.Contains(s, c) {
				t.Fatalf("%s contains fixed-position coordinates", where)
			}
		}
	}
	var st session.MeshtasticDeviceState
	if err := json.Unmarshal([]byte(a.must("GET", "meshtastic/device-state", "")), &st); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "meshtastic/operation", jsonString(map[string]any{"operation": "set-fixed-position", "local": st.Local, "revision": st.Revision, "confirm": true,
		"position": map[string]any{"latitudeI": lat, "longitudeI": lon, "altitude": 7}}))
	target := routeRemoteTarget()
	var ch session.MeshtasticSection
	if err := json.Unmarshal([]byte(a.must("POST", "meshtastic/remote/section", jsonString(map[string]any{"target": target, "section": "channel.1"}))), &ch); err != nil {
		t.Fatal(err)
	}
	psk := base64.StdEncoding.EncodeToString(canaryPSK)
	edit := func(revision string, strand bool) string {
		return jsonString(map[string]any{"local": ch.Local, "target": target, "section": "channel.1", "revision": revision, "confirm": true, "allowSecrets": true,
			"confirmStrandRisk": strand, "expected": map[string]any{"settings.name": "", "role": "DISABLED"},
			"changes": map[string]any{"settings.name": "Ops", "role": "SECONDARY", "settings.psk": psk}})
	}
	a.fail("POST", "meshtastic/remote/set", edit(ch.Revision, false)) // strand risk not acknowledged
	a.fail("POST", "meshtastic/remote/set", edit("stale", true))
	a.call("POST", "meshtastic/remote/plan", edit(ch.Revision, true))
	a.call("POST", "meshtastic/remote/set", edit(ch.Revision, true))
	a.must("POST", "meshtastic/remote/section", jsonString(map[string]any{"target": target, "section": "channel.1"}))
	for _, path := range []string{"audit/receipts?identifiers=1&limit=500", "audit/verify", "audit/devices?identifiers=1", "capabilities", "meshtastic/device-state"} {
		noCoords(path, a.must("GET", path, ""))
	}
	for _, f := range []string{"json", "csv"} {
		noCoords("export", a.must("POST", "audit/export", jsonString(map[string]any{"format": f, "includeIdentifiers": true})))
	}
	a.finish()
	srv.store.Close()
	raw, err := os.ReadFile(srv.path)
	if err != nil {
		t.Fatal(err)
	}
	a.check("audit database", string(raw))
	noCoords("audit database", string(raw))
}
