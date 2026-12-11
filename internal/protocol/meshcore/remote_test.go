package meshcore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var (
	repeaterKey = strings.Repeat("44", 32)
	roomKey     = strings.Repeat("55", 32)
	sensorKey   = strings.Repeat("66", 32)
	legacyKey   = strings.Repeat("77", 32)
	silentKey   = strings.Repeat("88", 32)
	unknownKey  = strings.Repeat("99", 32)
)

func fastRemoteTimeouts(t *testing.T) {
	f, m := remoteTimeoutFloor, remoteTimeoutMargin
	remoteTimeoutFloor, remoteTimeoutMargin = 300*time.Millisecond, 0
	t.Cleanup(func() { remoteTimeoutFloor, remoteTimeoutMargin = f, m })
}

// Push layouts from examples/companion_radio/MyMesh.cpp:681-736 at the pin.
func TestRemoteDecoders(t *testing.T) {
	prefix := mustHex("444444444444")
	ext := append(append([]byte{0x85, 1}, prefix...), mustHex("00f15365 03 02")...)
	s, e := decodeLogin(ext)
	if e != nil || !s.Admin || s.AccessLevel != "admin" || *s.FirmwareLevel != 2 || *s.ServerTime != 0x6553f100 || s.Legacy {
		t.Fatal(s, e)
	}
	guest := append(append([]byte{0x85, 0}, prefix...), mustHex("00f15365 00 01")...)
	if s, e := decodeLogin(guest); e != nil || s.Admin || s.AccessLevel != "guest" {
		t.Fatal(s, e)
	}
	if s, e := decodeLogin(append([]byte{0x85, 0}, prefix...)); e != nil || !s.Legacy || s.FirmwareLevel != nil {
		t.Fatal(s, e)
	}
	for _, bad := range [][]byte{append([]byte{0x86, 0}, prefix...), ext[:10], ext[:7], append([]byte{0x87, 0}, prefix...)} {
		if _, e := decodeLogin(bad); e == nil {
			t.Fatalf("accepted %x", bad)
		}
	}

	// RepeaterStats (simple_repeater/MyMesh.h:45-61), 56 bytes LE.
	st := make([]byte, 56)
	for i := range st {
		st[i] = byte(i)
	}
	r, e := decodeStatus(RoleRepeater, st)
	if e != nil || r.BatteryMV != 0x0100 || r.NoiseFloor != 0x0504 || r.PacketsRecv != 0x0b0a0908 || r.UptimeSecs != 0x17161514 ||
		r.ErrEvents != 0x2928 || r.LastSNR != float64(0x2b2a)/4 || r.FloodDups != 0x2f2e || *r.RxAirTimeSecs != 0x33323130 || *r.RecvErrors != 0x37363534 || r.Posted != nil {
		t.Fatalf("%+v %v", r, e)
	}
	if r, e := decodeStatus(RoleRepeater, st[:52]); e != nil || r.RecvErrors != nil || r.RxAirTimeSecs == nil {
		t.Fatal(r, e)
	}
	// ServerStats (simple_room_server/MyMesh.cpp:26-41), 52 bytes.
	if r, e := decodeStatus(RoleRoom, st[:52]); e != nil || *r.Posted != 0x3130 || *r.PostPushes != 0x3332 || r.RxAirTimeSecs != nil {
		t.Fatal(r, e)
	}
	for _, x := range []struct {
		role string
		n    int
	}{{RoleRepeater, 48}, {RoleRoom, 51}, {RoleSensor, 56}, {RoleChat, 56}} {
		if _, e := decodeStatus(x.role, st[:x.n]); e == nil {
			t.Fatal("accepted", x)
		}
	}

	// Cayenne LPP 1.6.1: MSB-first values (CayenneLPP.cpp:593-641).
	tm := decodeTelemetry(mustHex("01 74 019c 01 67 ffe7 02 88 06e2a2 ed4ed8 00041a 03 68 51 04 71 03e8 fc18 0000"))
	want := []TelemetryRecord{{1, 116, "voltage", []float64{4.12}}, {1, 103, "temperature", []float64{-2.5}},
		{2, 136, "gps", []float64{45.1234, -122.5, 10.5}}, {3, 104, "relativeHumidity", []float64{40.5}}, {4, 113, "accelerometer", []float64{1, -1, 0}}}
	if tm.Undecoded != 0 || fmt.Sprint(tm.Records) != fmt.Sprint(want) {
		t.Fatalf("%+v", tm)
	}
	if tm := decodeTelemetry(mustHex("01 74 019c 05 f0 0807")); len(tm.Records) != 1 || tm.Undecoded != 4 {
		t.Fatalf("polyline/unknown: %+v", tm)
	}
	if tm := decodeTelemetry(mustHex("01 74 01")); len(tm.Records) != 0 || tm.Undecoded != 3 {
		t.Fatalf("truncated: %+v", tm)
	}
}

func TestRemoteCLIWire(t *testing.T) {
	k := mustHex(repeaterKey)
	// CMD_SEND_TXT_MSG with TXT_TYPE_CLI_DATA: [2, 1, attempt, ts u32, prefix6, text] (MyMesh.cpp:1121-1145).
	p, e := cliCommand(k, "a7|", "get name")
	if e != nil || !bytes.Equal(p, append(mustHex("02 01 00 00000000 444444444444"), "a7|get name"...)) {
		t.Fatalf("%x %v", p, e)
	}
	for _, bad := range []string{strings.Repeat("x", maxCLIText), "a\nb", "a\x00b", "\xff"} {
		if _, e := cliCommand(k, "a7|", bad); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	spec := func(n string) RemoteSettingSpec { s, _ := remoteSpec(n, RoleRepeater); return s }
	for _, x := range []struct {
		name, value, canon string
		ok                 bool
	}{
		{"name", "Hill top", "Hill top", true}, {"name", "a,b", "", false}, {"name", " pad", "", false}, {"name", strings.Repeat("n", 32), "", false},
		{"advert.interval", "0", "0", true}, {"advert.interval", "120", "120", true}, {"advert.interval", "121", "", false}, {"advert.interval", "30", "", false}, {"advert.interval", "242", "", false},
		{"flood.advert.interval", "3", "3", true}, {"flood.advert.interval", "2", "", false}, {"flood.max", "64", "64", true}, {"flood.max", "65", "", false},
		{"advert.loc", "share", "share", true}, {"advert.loc", "all", "", false}, {"repeat", "off", "off", true}, {"repeat", "no", "", false},
		{"af", "1.5", "1.5", true}, {"af", "9.001", "", false}, {"af", "-1", "", false}, {"rxdelay", "20", "20", true}, {"txdelay", "2.5", "", false},
		{"agc.reset.interval", "8", "8", true}, {"agc.reset.interval", "6", "", false}, {"path.hash.mode", "3", "", false},
		{"loop.detect", "strict", "strict", true}, {"owner.info", "Ops|call 555", "Ops|call 555", true}, {"owner.info", strings.Repeat("o", 120), "", false},
		{"ver", "x", "", false},
	} {
		got, e := spec(x.name).validValue(x.value)
		if (e == nil) != x.ok || got != x.canon {
			t.Fatalf("%s=%q: %q %v", x.name, x.value, got, e)
		}
	}
	if !spec("af").sameValue("1.5", "1.500000") || spec("af").sameValue("1.5", "1.6") || spec("af").sameValue("1", "x") {
		t.Fatal("decimal comparison")
	}
	// Secrets and destructive commands are never allowlisted.
	for _, n := range []string{"password", "guest.password", "ro.password", "prv.key", "reboot", "erase", "freq"} {
		if s, ok := remoteSpec(n, RoleRepeater); ok && s.Writable {
			t.Fatalf("%s writable", n)
		}
	}
	if _, ok := remoteSpec("repeat", RoleRoom); ok {
		t.Fatal("repeat allowed for room")
	}
	if _, ok := remoteSpec("allow.read.only", RoleRepeater); ok {
		t.Fatal("allow.read.only allowed for repeater")
	}
}

func TestRemoteLoginRedaction(t *testing.T) {
	r := RemoteLoginRequest{Identity: "i", Key: "k", Password: "hunter2", Confirm: true}
	j, _ := json.Marshal(r)
	for _, s := range []string{fmt.Sprint(r), fmt.Sprintf("%+v", r), fmt.Sprintf("%#v", r), string(j)} {
		if strings.Contains(s, "hunter2") {
			t.Fatalf("password leaked: %s", s)
		}
	}
	var back RemoteLoginRequest
	if e := json.Unmarshal([]byte(`{"identity":"i","key":"k","password":"pw","confirm":true}`), &back); e != nil || back.Password != "pw" {
		t.Fatal("request must still decode a password", e)
	}
}

func TestRemoteCapabilityMatrix(t *testing.T) {
	lvl := func(b byte) *byte { return &b }
	admin := &RemoteSession{Admin: true, FirmwareLevel: lvl(2)}
	for _, x := range []struct {
		v    byte
		role string
		s    *RemoteSession
		want [5]bool // login status telemetry cli logout
	}{
		{14, RoleRepeater, nil, [5]bool{true, false, false, false, false}},
		{14, RoleRepeater, admin, [5]bool{true, true, true, true, true}},
		{14, RoleRepeater, &RemoteSession{Admin: true, FirmwareLevel: lvl(3)}, [5]bool{true, true, true, false, true}},
		{14, RoleRepeater, &RemoteSession{Legacy: true}, [5]bool{true, true, true, false, true}},
		{14, RoleRepeater, &RemoteSession{FirmwareLevel: lvl(2)}, [5]bool{true, true, true, false, true}},
		{14, RoleRoom, &RemoteSession{Admin: true, FirmwareLevel: lvl(1)}, [5]bool{true, true, true, true, true}},
		{14, RoleRoom, &RemoteSession{Legacy: true}, [5]bool{true, false, true, false, true}},
		// Sensors: CommonCLI over admin CLI_DATA, but no status reply (SensorMesh.cpp:205-319).
		{14, RoleSensor, &RemoteSession{Admin: true, FirmwareLevel: lvl(1)}, [5]bool{true, false, true, true, true}},
		{14, RoleChat, nil, [5]bool{false, false, true, false, false}},
		{14, RoleUnknown, nil, [5]bool{}},
		{5, RoleRepeater, admin, [5]bool{true, true, false, true, true}},
		{15, RoleRepeater, admin, [5]bool{}},
	} {
		r := remoteCapabilities(CapabilitiesFor(x.v), x.role, x.s)
		if got := [5]bool{r.Login, r.Status, r.Telemetry, r.CLI, r.Logout}; got != x.want {
			t.Fatalf("v%d %s %+v: %v (%s)", x.v, x.role, x.s, got, r.Reason)
		}
	}
}

func TestRemoteAdministration(t *testing.T) {
	c, s := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	req := RemoteRequest{id, repeaterKey}

	if caps, e := c.RemoteCapabilities(repeaterKey); e != nil || !caps.Login || caps.CLI || caps.Role != RoleRepeater {
		t.Fatal(caps, e)
	}
	if _, e := c.RemoteStatus(req); e == nil || !strings.Contains(e.Error(), "login") {
		t.Fatal("status without login", e)
	}
	if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: repeaterKey, Password: "wrong", Confirm: true}); e == nil || !strings.Contains(e.Error(), "rejected the login") {
		t.Fatal("bad password", e)
	}
	for _, bad := range []RemoteLoginRequest{{Identity: id, Key: repeaterKey, Password: "sim-admin"}, {Identity: id, Key: repeaterKey, Password: strings.Repeat("p", 16), Confirm: true},
		{Identity: strings.Repeat("ab", 32), Key: repeaterKey, Password: "sim-admin", Confirm: true}, {Identity: id, Key: unknownKey, Password: "sim-admin", Confirm: true},
		{Identity: id, Key: c.Snapshot().Contacts[0].Key, Password: "sim-admin", Confirm: true}, {Identity: id, Key: strings.Repeat("ee", 32), Password: "x", Confirm: true}, {Identity: id, Key: id, Password: "x", Confirm: true}} {
		if _, e := c.RemoteLogin(bad); e == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	sess, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: repeaterKey, Password: "sim-admin", Confirm: true})
	if e != nil || !sess.Admin || sess.Role != RoleRepeater || sess.Name != "Sim repeater" || len(c.RemoteSessions()) != 1 {
		t.Fatal(sess, e)
	}
	if caps, _ := c.RemoteCapabilities(repeaterKey); !caps.CLI || !caps.Status || !caps.Telemetry {
		t.Fatal(caps)
	}

	st, e := c.RemoteStatus(req)
	if e != nil || st.BatteryMV != 4012 || st.NoiseFloor != -120 || st.LastRSSI != -80 || st.LastSNR != -10 || *st.RecvErrors != 3 || st.UptimeSecs != 86400 {
		t.Fatal(st, e)
	}
	tm, e := c.RemoteTelemetry(req)
	if e != nil || len(tm.Records) != 3 || tm.Records[2].Values[0] != 45.1234 {
		t.Fatal(tm, e)
	}

	v, e := c.RemoteGet(RemoteGetRequest{id, repeaterKey, "name"})
	if e != nil || v.Value != "Sim repeater" {
		t.Fatal(v, e)
	}
	if v, e := c.RemoteGet(RemoteGetRequest{id, repeaterKey, "ver"}); e != nil || !strings.HasPrefix(v.Value, "v1.19.0") {
		t.Fatal(v, e)
	}
	for _, n := range []string{"guest.password", "password", "allow.read.only", "prv.key"} {
		if _, e := c.RemoteGet(RemoteGetRequest{id, repeaterKey, n}); e == nil {
			t.Fatalf("read %s", n)
		}
	}
	set := RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "advert.interval", Expected: "120", Value: "180", Confirm: true}
	if _, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "advert.interval", Expected: "120", Value: "180"}); e == nil {
		t.Fatal("unconfirmed set")
	}
	if _, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "advert.interval", Expected: "999", Value: "180", Confirm: true}); e == nil || !strings.Contains(e.Error(), "changed") {
		t.Fatal("stale set", e)
	}
	if v, e := c.RemoteSet(set); e != nil || v.Value != "180" {
		t.Fatal(v, e)
	}
	if v, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "af", Expected: "1.0", Value: "2.25", Confirm: true}); e != nil || v.Value != "2.25" {
		t.Fatal(v, e)
	}
	if _, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "ver", Expected: "", Value: "x", Confirm: true}); e == nil {
		t.Fatal("query written")
	}
	s.ignoreSets.Store(true)
	if _, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "name", Expected: "Sim repeater", Value: "Ridge", Confirm: true}); e == nil || !strings.Contains(e.Error(), "readback") {
		t.Fatal("readback mismatch", e)
	}
	s.ignoreSets.Store(false)
	if _, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: repeaterKey, Name: "name", Expected: "Sim repeater", Value: "a:b", Confirm: true}); e == nil {
		t.Fatal("invalid name sent")
	}

	// CLI replies are never stored as chat messages.
	for _, m := range c.Snapshot().Messages {
		if m.TextType == txtTypeCLIData {
			t.Fatal("CLI reply stored", m)
		}
	}

	if e := c.RemoteLogout(req); e != nil {
		t.Fatal(e)
	}
	if _, e := c.RemoteGet(RemoteGetRequest{id, repeaterKey, "name"}); e == nil {
		t.Fatal("CLI after logout")
	}
	if e := c.RemoteLogout(req); e == nil {
		t.Fatal("double logout")
	}
}

func TestRemoteRolesAndLegacy(t *testing.T) {
	c, _ := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	login := func(key, pw string) (RemoteSession, error) {
		return c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: key, Password: pw, Confirm: true})
	}

	if s, e := login(roomKey, "sim-admin"); e != nil || s.Role != RoleRoom || !s.Admin || *s.FirmwareLevel != 1 {
		t.Fatal(s, e)
	}
	st, e := c.RemoteStatus(RemoteRequest{id, roomKey})
	if e != nil || st.Posted == nil || st.RecvErrors != nil {
		t.Fatal(st, e)
	}
	if v, e := c.RemoteSet(RemoteSetRequest{Identity: id, Key: roomKey, Name: "allow.read.only", Expected: "off", Value: "on", Confirm: true}); e != nil || v.Value != "on" {
		t.Fatal(v, e)
	}
	if _, e := c.RemoteGet(RemoteGetRequest{id, roomKey, "repeat"}); e == nil {
		t.Fatal("repeater-only setting on room")
	}

	if s, e := login(sensorKey, "sim-admin"); e != nil || s.Role != RoleSensor {
		t.Fatal(s, e)
	}
	if _, e := c.RemoteStatus(RemoteRequest{id, sensorKey}); e == nil {
		t.Fatal("sensor status not audited")
	}
	if v, e := c.RemoteGet(RemoteGetRequest{id, sensorKey, "name"}); e != nil || v.Value != "Sim sensor" {
		t.Fatal("sensor CLI", v, e)
	}
	if tm, e := c.RemoteTelemetry(RemoteRequest{id, sensorKey}); e != nil || len(tm.Records) == 0 {
		t.Fatal(tm, e)
	}

	if s, e := login(legacyKey, "sim-admin"); e != nil || !s.Legacy || s.Admin {
		t.Fatal(s, e)
	}
	if _, e := c.RemoteGet(RemoteGetRequest{id, legacyKey, "name"}); e == nil || !strings.Contains(e.Error(), "legacy") {
		t.Fatal("legacy CLI", e)
	}

	if s, e := login(repeaterKey, "sim-guest"); e != nil || s.Admin || s.AccessLevel != "guest" {
		t.Fatal(s, e)
	}
	if _, e := c.RemoteGet(RemoteGetRequest{id, repeaterKey, "name"}); e == nil || !strings.Contains(e.Error(), "admin") {
		t.Fatal("guest CLI", e)
	}
	if _, e := c.RemoteStatus(RemoteRequest{id, repeaterKey}); e != nil {
		t.Fatal("guest status", e)
	}

	// Chat telemetry needs no login.
	if tm, e := c.RemoteTelemetry(RemoteRequest{id, c.Snapshot().Contacts[0].Key}); e != nil || len(tm.Records) != 3 {
		t.Fatal(tm, e)
	}
	if _, e := c.RemoteCapabilities(strings.Repeat("ee", 32)); e == nil {
		t.Fatal("capabilities for unsaved contact")
	}
	if caps, e := c.RemoteCapabilities(unknownKey); e != nil || caps.Login || caps.Telemetry {
		t.Fatal(caps, e)
	}
}

func TestRemoteTimeoutAndLateReply(t *testing.T) {
	fastRemoteTimeouts(t)
	c, _ := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	start := time.Now()
	if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: silentKey, Password: "sim-admin", Confirm: true}); e == nil || !strings.Contains(e.Error(), "timeout") {
		t.Fatal("silent node", e)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("timeout not bounded")
	}
	// The session survives a remote timeout, and an uncorrelated push is ignored.
	if !c.Snapshot().Ready {
		t.Fatal("session closed by remote timeout")
	}
	c.offerRemote(append([]byte{pushLoginSuccess, 1}, mustHex("888888888888 00000000 03 02")...))
	if len(c.RemoteSessions()) != 0 {
		t.Fatal("late login attributed")
	}
	if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: repeaterKey, Password: "sim-admin", Confirm: true}); e != nil {
		t.Fatal(e)
	}
}

func TestRemoteVersionGate(t *testing.T) {
	c, _ := startSim(t, 5, true)
	id := c.Snapshot().Self.Key
	if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: repeaterKey, Password: "sim-admin", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	if _, e := c.RemoteTelemetry(RemoteRequest{id, repeaterKey}); e == nil {
		t.Fatal("telemetry below v6")
	}
	if v, e := c.RemoteGet(RemoteGetRequest{id, repeaterKey, "name"}); e != nil || v.Value != "Sim repeater" {
		t.Fatal(v, e)
	}
}

// Truncated or foreign frames must not complete a request.
func TestRemoteCorrelation(t *testing.T) {
	c := &Client{}
	c.wait = &remoteWait{codes: []byte{pushStatusResponse}, prefix: mustHex("444444444444")}
	for _, p := range [][]byte{{pushStatusResponse, 0, 0x44}, append([]byte{pushStatusResponse, 0}, mustHex("555555555555")...), append([]byte{pushTelemetryResponse, 0}, mustHex("444444444444")...)} {
		c.offerRemote(p)
		if c.wait.done {
			t.Fatalf("accepted %x", p)
		}
	}
	c.wait = &remoteWait{prefix: mustHex("444444444444"), nonce: "ab|"}
	for _, m := range []Message{{Peer: "555555555555", Text: "ab|> x"}, {Peer: "444444444444", Text: "cd|> x"}, {Peer: "444444444444", Text: "> x"}} {
		c.offerCLI(m)
		if c.wait.done {
			t.Fatal("accepted", m)
		}
	}
	c.offerCLI(Message{Peer: "444444444444", Text: "ab|> x"})
	if !c.wait.done || c.wait.text != "> x" {
		t.Fatal(c.wait)
	}
}
