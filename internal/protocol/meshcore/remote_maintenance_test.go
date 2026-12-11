package meshcore

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRemoteReboot(t *testing.T) {
	fastRemoteTimeouts(t)
	c, s := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	login := func(key, pw string) {
		t.Helper()
		if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: key, Password: pw, Confirm: true}); e != nil {
			t.Fatal(e)
		}
	}
	req := RemoteRebootRequest{Identity: id, Key: repeaterKey, Confirm: true, AcceptStrandRisk: true}
	if _, e := c.RemoteReboot(req); e == nil || !strings.Contains(e.Error(), "login") {
		t.Fatal("reboot without a session", e)
	}
	login(repeaterKey, "sim-guest")
	if rc, _ := c.RemoteCapabilities(repeaterKey); rc.Reboot || rc.ClearStats {
		t.Fatal("guest session offers reboot")
	}
	if _, e := c.RemoteReboot(req); e == nil || !strings.Contains(e.Error(), "admin") {
		t.Fatal("guest reboot", e)
	}
	login(repeaterKey, "sim-admin")
	if rc, _ := c.RemoteCapabilities(repeaterKey); !rc.Reboot || !rc.ClearStats {
		t.Fatalf("%+v", rc)
	}
	for _, bad := range []RemoteRebootRequest{
		{Identity: id, Key: repeaterKey, AcceptStrandRisk: true},
		{Identity: id, Key: repeaterKey, Confirm: true},
		{Identity: strings.Repeat("ab", 32), Key: repeaterKey, Confirm: true, AcceptStrandRisk: true},
		{Identity: id, Key: id, Confirm: true, AcceptStrandRisk: true},
	} {
		if _, e := c.RemoteReboot(bad); e == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	node := s.nodes[string(mustHex(repeaterKey))]
	s.mu.Lock()
	reboots := node.reboots
	s.mu.Unlock()
	if reboots != 0 {
		t.Fatal("refused reboot reached the node")
	}
	// A node that answers did not restart: reported as an error, session kept.
	s.rebootAnswers.Store(true)
	if _, e := c.RemoteReboot(req); e == nil || !strings.Contains(e.Error(), "not rebooted") || len(c.RemoteSessions()) != 1 {
		t.Fatal(e)
	}
	s.rebootAnswers.Store(false)
	res, e := c.RemoteReboot(req)
	if e != nil || !res.Dispatched || res.Verified || !res.SessionDropped || res.Risk != RiskDisruptive || res.StoredRadio != "910.525,62.5,7,5" || !res.RadioMatchesCompanion || res.SentAt.IsZero() {
		t.Fatalf("%+v %v", res, e)
	}
	if _, e = json.Marshal(res); e != nil {
		t.Fatal(e)
	}
	s.mu.Lock()
	reboots = node.reboots
	s.mu.Unlock()
	if reboots != 1 || len(c.RemoteSessions()) != 0 || !c.Snapshot().Ready {
		t.Fatal("reboot not sent once, session kept, or companion session lost")
	}
	if _, e = c.RemoteGet(RemoteGetRequest{id, repeaterKey, "name"}); e == nil {
		t.Fatal("remote session survived the reboot")
	}
	// A stored radio change takes effect at the reboot: the result says the
	// node will not come back on the companion's modem.
	login(repeaterKey, "sim-admin")
	if _, e = c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "radio", Expected: "910.525,62.5,7,5", Value: "918.25,125,9,5", Confirm: true, AcceptStrandRisk: true}); e != nil {
		t.Fatal(e)
	}
	if res, e = c.RemoteReboot(req); e != nil || res.RadioMatchesCompanion || !strings.HasPrefix(res.StoredRadio, "918.25") {
		t.Fatalf("%+v %v", res, e)
	}
	// Sensors share CommonCLI and can be rebooted.
	login(sensorKey, "sim-admin")
	if _, e = c.RemoteReboot(RemoteRebootRequest{Identity: id, Key: sensorKey, Confirm: true, AcceptStrandRisk: true}); e != nil {
		t.Fatal(e)
	}
}

func TestRemoteClearStats(t *testing.T) {
	fastRemoteTimeouts(t)
	c, _ := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	for _, key := range []string{repeaterKey, roomKey, sensorKey} {
		if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: key, Password: "sim-admin", Confirm: true}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := c.RemoteClearStats(RemoteClearStatsRequest{Identity: id, Key: repeaterKey}); e == nil {
		t.Fatal("unconfirmed")
	}
	for _, key := range []string{repeaterKey, roomKey} {
		r, e := c.RemoteClearStats(RemoteClearStatsRequest{Identity: id, Key: key, Confirm: true})
		if e != nil || !r.Confirmed || r.Risk != RiskWrite {
			t.Fatalf("%s: %+v %v", key[:2], r, e)
		}
	}
	// SensorMesh::clearStats is a no-op although the CLI replies OK.
	if rc, _ := c.RemoteCapabilities(sensorKey); !rc.Reboot || rc.ClearStats {
		t.Fatalf("%+v", rc)
	}
	if _, e := c.RemoteClearStats(RemoteClearStatsRequest{Identity: id, Key: sensorKey, Confirm: true}); e == nil || !strings.Contains(e.Error(), "repeaters and room servers") {
		t.Fatal(e)
	}
}
