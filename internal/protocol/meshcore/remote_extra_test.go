package meshcore

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSelfTelemetry(t *testing.T) {
	c, _ := startSim(t, pinnedVersion, false)
	tm, e := c.SelfTelemetry()
	if e != nil || tm.Undecoded != 0 || len(tm.Records) != 2 || tm.Records[0].Values[0] != 4.12 || tm.Records[1].Values[0] != 21.5 {
		t.Fatal(tm, e)
	}
	c5, _ := startSim(t, 5, false)
	if _, e := c5.SelfTelemetry(); e == nil || !strings.Contains(e.Error(), "v6") {
		t.Fatal("self telemetry below v6", e)
	}
}

// Value parsing and checks traced to CommonCLI.cpp / CommonRadioPrefs.cpp at the pin.
func TestRemoteExtendedValues(t *testing.T) {
	spec := func(n string) RemoteSettingSpec { s, _ := remoteSpec(n, RoleRepeater); return s }
	for _, x := range []struct {
		name, value string
		ok          bool
	}{
		{"lat", "45.123456", true}, {"lat", "-90", true}, {"lat", "90.000001", false}, {"lat", "45.1234567", false}, {"lat", "1e5", false},
		{"lon", "-122.5", true}, {"lon", "180.5", false}, {"lon", "--1", false},
		{"tx", "-9", true}, {"tx", "22", true}, {"tx", "23", false}, {"tx", "-10", false}, {"tx", "-0", false},
		{"radio", "918.0,125,9,5", true}, {"radio", "910.525,62.5,7,5", true}, {"radio", "918,41.7,9,5", false},
		{"radio", "918,125,6,5", false}, {"radio", "918,125,9,9", false}, {"radio", "600,125,9,5", false}, {"radio", "918,125,9", false},
	} {
		if _, e := spec(x.name).validValue(x.value); (e == nil) != x.ok {
			t.Fatalf("%s=%q: %v", x.name, x.value, e)
		}
	}
	if !spec("radio").sameValue("910.525,62.5,7,5", "910.5250244,62.5,7,5") || spec("radio").sameValue("910.525,62.5,7,5", "910.528,62.5,7,5") {
		t.Fatal("radio readback comparison")
	}
	if !spec("lat").sameValue("45.123456", "45.1234550") || spec("lat").sameValue("45.123456", "45.1236") {
		t.Fatal("coordinate readback comparison")
	}
	if !spec("radio").StrandRisk || !spec("tx").StrandRisk || spec("lat").StrandRisk || spec("radio").Pending == "" {
		t.Fatal("strand-risk metadata")
	}
	if s, ok := remoteSpec("repeat", RoleSensor); !ok || !s.Writable {
		t.Fatal("sensor repeat")
	}
	for _, x := range []struct {
		kind, pw, line string
	}{{"admin", "n3w-admin", "password n3w-admin"}, {"guest", "g", "set guest.password g"}, {"read-only", "", "set ro.password"}, {"read-only", "ro pw", "set ro.password ro pw"}} {
		if line, e := passwordCommand(x.kind, []byte(x.pw)); e != nil || line != x.line {
			t.Fatal(x, line, e)
		}
	}
	for _, x := range []struct{ kind, pw string }{{"admin", ""}, {"guest", ""}, {"admin", strings.Repeat("p", 16)}, {"admin", " pad"}, {"admin", "a\nb"}, {"owner", "x"}} {
		if _, e := passwordCommand(x.kind, []byte(x.pw)); e == nil {
			t.Fatal("accepted", x)
		}
	}
	r := RemotePasswordRequest{Identity: "i", Key: "k", Kind: "admin", Password: "s3cret-pw", Confirm: true}
	j, _ := json.Marshal(r)
	for _, s := range []string{fmt.Sprint(r), fmt.Sprintf("%+v", r), fmt.Sprintf("%#v", r), string(j)} {
		if strings.Contains(s, "s3cret-pw") {
			t.Fatal("password leaked", s)
		}
	}
}

func TestRemoteLocationRFAndSensorCLI(t *testing.T) {
	c, s := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	for _, key := range []string{repeaterKey, sensorKey} {
		if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: key, Password: "sim-admin", Confirm: true}); e != nil {
			t.Fatal(e)
		}
	}
	set := func(key, name, expected, value string, strand bool) (RemoteValue, error) {
		return c.RemoteSet(RemoteSetRequest{Identity: id, Key: key, Name: name, Expected: expected, Value: value, Confirm: true, AcceptStrandRisk: strand})
	}
	if v, e := set(repeaterKey, "lat", "0.0", "45.123456", false); e != nil || !strings.HasPrefix(v.Value, "45.12345") {
		t.Fatal(v, e)
	}
	if v, e := set(repeaterKey, "lon", "0.0", "-122.5", false); e != nil || v.Value != "-122.5" {
		t.Fatal(v, e)
	}
	if _, e := set(repeaterKey, "lat", "0.0", "91", false); e == nil {
		t.Fatal("latitude out of range")
	}

	if _, e := set(repeaterKey, "tx", "20", "14", false); e == nil || !strings.Contains(e.Error(), "strand-risk") {
		t.Fatal("tx without strand acknowledgement", e)
	}
	if v, e := set(repeaterKey, "tx", "20", "-5", true); e != nil || v.Value != "-5" || v.Pending != "" {
		t.Fatal(v, e)
	}
	if _, e := set(repeaterKey, "radio", "910.525,62.5,7,5", "918,125,9,5", false); e == nil || !strings.Contains(e.Error(), "strand-risk") {
		t.Fatal("radio without strand acknowledgement", e)
	}
	if _, e := set(repeaterKey, "radio", "910.525,62.5,7,5", "868.5,125,9,5", true); e == nil || !strings.Contains(e.Error(), "band") {
		t.Fatal("cross-band radio change", e)
	}
	if _, e := set(repeaterKey, "radio", "910.525,62.5,7,5", "910.525,62.5,7,5", true); e == nil || !strings.Contains(e.Error(), "unchanged") {
		t.Fatal("unchanged radio", e)
	}
	if _, e := set(repeaterKey, "radio", "918,125,9,5", "915,125,9,5", true); e == nil || !strings.Contains(e.Error(), "changed") {
		t.Fatal("stale radio", e)
	}
	v, e := set(repeaterKey, "radio", "910.525,62.5,7,5", "918.25,125,9,5", true)
	if e != nil || !strings.HasPrefix(v.Value, "918.25,125,9,5") || !strings.Contains(v.Pending, "reboot") {
		t.Fatal(v, e)
	}
	s.ignoreSets.Store(true)
	if _, e := set(repeaterKey, "tx", "-5", "10", true); e == nil || !strings.Contains(e.Error(), "readback") {
		t.Fatal("tx readback mismatch", e)
	}
	s.ignoreSets.Store(false)

	// Sensors use CommonCLI; repeat is allowed, room-only settings are not.
	if v, e := c.RemoteGet(RemoteGetRequest{id, sensorKey, "role"}); e != nil || v.Value != "sensor" {
		t.Fatal(v, e)
	}
	if v, e := set(sensorKey, "repeat", "on", "off", false); e != nil || v.Value != "off" {
		t.Fatal(v, e)
	}
	if _, e := c.RemoteGet(RemoteGetRequest{id, sensorKey, "allow.read.only"}); e == nil {
		t.Fatal("room-only setting on sensor")
	}
	if _, e := c.RemoteStatus(RemoteRequest{id, sensorKey}); e == nil {
		t.Fatal("sensor status has no firmware reply")
	}
}

func TestRemotePasswords(t *testing.T) {
	c, _ := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	login := func(key, pw string) (RemoteSession, error) {
		return c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: key, Password: pw, Confirm: true})
	}
	pw := func(key, kind, value string) error {
		return c.RemotePassword(RemotePasswordRequest{Identity: id, Key: key, Kind: kind, Password: value, Confirm: true})
	}
	if e := pw(repeaterKey, "admin", "new-admin"); e == nil || !strings.Contains(e.Error(), "login") {
		t.Fatal("password without session", e)
	}
	if _, e := login(repeaterKey, "sim-guest"); e != nil {
		t.Fatal(e)
	}
	if e := pw(repeaterKey, "admin", "new-admin"); e == nil || !strings.Contains(e.Error(), "admin") {
		t.Fatal("password from a guest session", e)
	}
	if _, e := login(repeaterKey, "sim-admin"); e != nil {
		t.Fatal(e)
	}
	if e := c.RemotePassword(RemotePasswordRequest{Identity: id, Key: repeaterKey, Kind: "admin", Password: "x"}); e == nil {
		t.Fatal("unconfirmed password change")
	}
	if e := pw(repeaterKey, "admin", "sim-guest"); e == nil || !strings.Contains(e.Error(), "differ") {
		t.Fatal("admin equal to guest", e)
	}
	if e := pw(repeaterKey, "guest", ""); e == nil {
		t.Fatal("blank guest password would admit blank logins")
	}
	if e := pw(repeaterKey, "read-only", "ro-pass"); e != nil {
		t.Fatal(e)
	}
	if e := pw(repeaterKey, "guest", "guest-2"); e != nil {
		t.Fatal(e)
	}
	if e := pw(repeaterKey, "admin", "admin-2"); e != nil {
		t.Fatal(e)
	}
	if _, e := login(repeaterKey, "sim-admin"); e == nil {
		t.Fatal("old admin password still accepted")
	}
	if s, e := login(repeaterKey, "ro-pass"); e != nil || s.AccessLevel != "read-only" {
		t.Fatal(s, e)
	}
	if s, e := login(repeaterKey, "admin-2"); e != nil || !s.Admin {
		t.Fatal(s, e)
	}
	if e := pw(repeaterKey, "read-only", ""); e != nil {
		t.Fatal("clearing the read-only password", e)
	}
	// The room server has no read-only password (simple_room_server/MyMesh.cpp:347-357).
	if _, e := login(roomKey, "sim-admin"); e != nil {
		t.Fatal(e)
	}
	if e := pw(roomKey, "read-only", "x"); e == nil {
		t.Fatal("read-only password on a room server")
	}
	// Nothing about passwords reaches the snapshot or history.
	for _, m := range c.Snapshot().Messages {
		if strings.Contains(m.Text, "admin-2") || strings.Contains(m.Text, "ro-pass") {
			t.Fatal("password stored", m)
		}
	}
}
