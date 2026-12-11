package meshcore

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func startSim(t *testing.T, version byte, remote bool) (*Client, *sim) {
	t.Helper()
	s, l := newSim(version, remote)
	c := Start(l)
	t.Cleanup(func() { c.Close() })
	wait(t, c, func(v Snapshot) bool { return v.Ready })
	return c, s
}

func mustHex(s string) []byte {
	b, e := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if e != nil {
		panic(e)
	}
	return b
}

// Byte layouts below are traced to examples/companion_radio/MyMesh.cpp at the pin.
func TestLocalAdminWire(t *testing.T) {
	// CMD_SET_TUNING_PARAMS: [21, rx*1000 u32 LE, af*1000 u32 LE] (1461-1471).
	p, e := tuningCommand(Tuning{1500, 2000})
	if e != nil || !bytes.Equal(p, mustHex("15 dc050000 d0070000")) {
		t.Fatalf("%x %v", p, e)
	}
	for _, bad := range []Tuning{{20001, 0}, {0, 9001}} {
		if _, e := tuningCommand(bad); e == nil {
			t.Fatal("out of range tuning accepted", bad)
		}
	}
	// Values that do not survive the firmware's float32 round trip are refused.
	for v := uint32(0); v <= maxRxDelayBaseMilli; v++ {
		if _, e := tuningCommand(Tuning{v, 0}); (e == nil) != (firmwareMilli(v) == v) {
			t.Fatalf("representability %d", v)
		}
	}
	// RESP_CODE_TUNING_PARAMS: [23, rx u32, af u32] (1472-1478).
	if v, e := decodeTuning(mustHex("17 dc050000 d0070000")); e != nil || v != (Tuning{1500, 2000}) {
		t.Fatal(v, e)
	}
	if _, e := decodeTuning(mustHex("17 dc0500")); e == nil {
		t.Fatal("truncated tuning accepted")
	}
	// CMD_SET_AUTOADD_CONFIG: [58, flags, max hops (v10+)] (2014-2020); GET reply [25, flags, hops] (2021-2026).
	hops := byte(3)
	if p, e := autoAddCommand(14, AutoAddConfig{0x0e, &hops}); e != nil || !bytes.Equal(p, []byte{58, 0x0e, 3}) {
		t.Fatal(p, e)
	}
	if p, e := autoAddCommand(9, AutoAddConfig{Flags: 1}); e != nil || !bytes.Equal(p, []byte{58, 1}) {
		t.Fatal(p, e)
	}
	big := byte(65)
	for _, x := range []struct {
		v byte
		a AutoAddConfig
	}{{14, AutoAddConfig{0x20, &hops}}, {14, AutoAddConfig{1, nil}}, {9, AutoAddConfig{1, &hops}}, {14, AutoAddConfig{1, &big}}} {
		if _, e := autoAddCommand(x.v, x.a); e == nil {
			t.Fatal("invalid auto-add accepted", x)
		}
	}
	if a, e := decodeAutoAdd(14, []byte{25, 0x1f, 64}); e != nil || a.Flags != 0x1f || *a.MaxHops != 64 {
		t.Fatal(a, e)
	}
	if _, e := decodeAutoAdd(14, []byte{25, 1}); e == nil {
		t.Fatal("v10 response without hops accepted")
	}
	// RESP_CODE_CUSTOM_VARS: "name:value,..." (1844-1857).
	vars, e := decodeCustomVars(append([]byte{21}, "gps:1,gps_interval:60"...))
	if e != nil || len(vars) != 2 || vars[1] != (CustomVar{"gps_interval", "60"}) {
		t.Fatal(vars, e)
	}
	if v, e := decodeCustomVars([]byte{21}); e != nil || len(v) != 0 {
		t.Fatal(v, e)
	}
	for _, bad := range []string{"gps", "a:1,a:2", ":1", "x:\x00"} {
		if _, e := decodeCustomVars(append([]byte{21}, bad...)); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	// RESP_ALLOWED_REPEAT_FREQ: [26, (lower u32, upper u32)*] (2027-2035).
	if r, e := decodeRepeatFrequencies(mustHex("1a e89a0600 e89a0600 b7440d00 b7440d00")); e != nil || len(r) != 2 || r[1].LowerKHz != 869559 {
		t.Fatal(r, e)
	}
	if _, e := decodeRepeatFrequencies(mustHex("1a e89a0600")); e == nil {
		t.Fatal("partial range accepted")
	}
	// CMD_SET_RADIO_PARAMS with repeat byte (1415-1450).
	if p := modemCommand(RFSettings{918000, 62500, 7, 5, 0}, true); !bytes.Equal(p, mustHex("0b f0010e00 24f40000 07 05 01")) {
		t.Fatalf("%x", p)
	}
	// RESP_CODE_BATT_AND_STORAGE: [12, mV u16, used u32, total u32] (1508-1518).
	var d Diagnostics
	if e := decodeBattery(true, mustHex("0c 740e 80000000 00040000"), &d); e != nil || d.BatteryMV != 3700 || *d.StorageUsedKB != 128 || *d.StorageTotalKB != 1024 {
		t.Fatal(d, e)
	}
	if e := decodeBattery(true, mustHex("0c 740e"), &d); e == nil {
		t.Fatal("v6 battery without storage accepted")
	}
	// RESP_CODE_STATS core/radio/packets (1905-1955).
	d = Diagnostics{}
	if e := decodeStats(0, mustHex("18 00 740e 100e0000 0100 02"), &d); e != nil || d.Core.UptimeSecs != 3600 || d.Core.ErrFlags != 1 || d.Core.QueueLen != 2 {
		t.Fatal(d.Core, e)
	}
	if e := decodeStats(1, mustHex("18 01 88ff b0 f6 0c000000 22000000"), &d); e != nil || d.Radio.NoiseFloor != -120 || d.Radio.LastRSSI != -80 || d.Radio.LastSNR != -2.5 {
		t.Fatal(d.Radio, e)
	}
	if e := decodeStats(1, mustHex("18 00 88ff b0 f6 0c000000 22000000"), &d); e == nil {
		t.Fatal("mismatched stats sub-type accepted")
	}
	if e := decodeStats(2, mustHex("18 02 01000000"), &d); e == nil {
		t.Fatal("truncated packet stats accepted")
	}
	// RESP_CODE_ADVERT_PATH: [22, ts u32, path_len, path] (1884-1904), Packet::writePath sizes.
	if a, e := decodeAdvertPath(mustHex("16 00f15365 42 aabbccdd")); e != nil || a.PathLen != 0x42 || a.Path != "aabbccdd" {
		t.Fatal(a, e)
	}
	for _, bad := range []string{"16 00f15365 42 aabb", "16 00f15365 c1 aabbccdd", "16 00f15365"} {
		if _, e := decodeAdvertPath(mustHex(bad)); e == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestCapabilityGates(t *testing.T) {
	for _, x := range []struct {
		v    byte
		want Capabilities
	}{
		{2, Capabilities{Version: 2}},
		{15, Capabilities{Version: 15}},
		{5, Capabilities{Version: 5, Known: true, Advert: true, Contacts: true, CustomVars: true, RemoteLogin: true, RemoteStatus: true, RemoteCLI: true, Reboot: true, IdentityExport: true, DevicePIN: true}},
		{8, Capabilities{Version: 8, Known: true, Advert: true, Contacts: true, CustomVars: true, AdvertPath: true, Storage: true, TelemetryEnv: true, Tuning: true, RemoteLogin: true, RemoteStatus: true, RemoteTelemetry: true, RemoteCLI: true, SelfTelemetry: true,
			Reboot: true, FactoryReset: true, IdentityExport: true, IdentityImport: true, DevicePIN: true}},
		{14, Capabilities{14, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true}},
	} {
		if got := CapabilitiesFor(x.v); got != x.want {
			t.Fatalf("v%d: %+v", x.v, got)
		}
	}
}

func TestLocalAdminRoundTrips(t *testing.T) {
	c, s := startSim(t, pinnedVersion, false)
	id := c.Snapshot().Self.Key
	if j, _ := json.Marshal(c.Snapshot().Device); bytes.Contains(j, []byte("123456")) || c.Snapshot().Device.PathHashMode == nil {
		t.Fatalf("device info: %s", j)
	}

	tu, e := c.Tuning(nil)
	if e != nil || tu != (Tuning{0, 1000}) {
		t.Fatal(tu, e)
	}
	want := Tuning{2500, 3000}
	if _, e := c.Tuning(&TuningChange{Identity: id, Expected: tu, Tuning: want}); e == nil {
		t.Fatal("unconfirmed tuning")
	}
	if _, e := c.Tuning(&TuningChange{Identity: strings.Repeat("ab", 32), Expected: tu, Tuning: want, Confirm: true}); e == nil {
		t.Fatal("wrong radio")
	}
	if _, e := c.Tuning(&TuningChange{Identity: id, Expected: Tuning{1, 1}, Tuning: want, Confirm: true}); e == nil {
		t.Fatal("stale tuning")
	}
	if got, e := c.Tuning(&TuningChange{Identity: id, Expected: tu, Tuning: want, Confirm: true}); e != nil || got != want {
		t.Fatal(got, e)
	}

	a, e := c.AutoAdd(nil)
	if e != nil || a.MaxHops == nil {
		t.Fatal(a, e)
	}
	hops := byte(4)
	next := AutoAddConfig{Flags: 0x05, MaxHops: &hops}
	if got, e := c.AutoAdd(&AutoAddChange{Identity: id, Expected: a, Config: next, Confirm: true}); e != nil || !got.equal(next) {
		t.Fatal(got, e)
	}
	if _, e := c.AutoAdd(&AutoAddChange{Identity: id, Expected: a, Config: next, Confirm: true}); e == nil {
		t.Fatal("stale auto-add")
	}

	vars, e := c.CustomVars(nil)
	if e != nil || len(vars) != 2 {
		t.Fatal(vars, e)
	}
	for _, bad := range []CustomVarChange{{Identity: id, Name: "gps", Expected: "0", Value: "1,2", Confirm: true}, {Identity: id, Name: "nope", Value: "1", Confirm: true}, {Identity: id, Name: "gps", Expected: "9", Value: "1", Confirm: true}} {
		if _, e := c.CustomVars(&bad); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	if got, e := c.CustomVars(&CustomVarChange{Identity: id, Name: "gps", Expected: "0", Value: "1", Confirm: true}); e != nil || got[0].Value != "1" {
		t.Fatal(got, e)
	}
	s.ignoreSets.Store(true)
	if _, e := c.CustomVars(&CustomVarChange{Identity: id, Name: "gps", Expected: "1", Value: "0", Confirm: true}); e == nil || !strings.Contains(e.Error(), "readback") {
		t.Fatal("missing readback mismatch", e)
	}
	s.ignoreSets.Store(false)
	if _, e := c.CustomVars(&CustomVarChange{Identity: id, Name: "gps", Expected: "1", Value: "x", Confirm: true}); e == nil || !strings.Contains(e.Error(), "illegal argument") {
		t.Fatal("firmware rejection not reported", e)
	}

	ro, e := c.RadioOptions(nil)
	if e != nil || *ro.ClientRepeat || *ro.PathHashMode != 0 || len(ro.RepeatFrequencies) != 3 {
		t.Fatal(ro, e)
	}
	on, off, mode := true, false, byte(1)
	if _, e := c.RadioOptions(&RadioOptionsChange{Identity: id, ClientRepeat: &on, ExpectedClientRepeat: &off, Confirm: true}); e == nil || !strings.Contains(e.Error(), "allowed client repeat") {
		t.Fatal("repeat on disallowed frequency", e)
	}
	if _, e := c.RadioOptions(&RadioOptionsChange{Identity: id, ClientRepeat: &on, ExpectedClientRepeat: &off, PathHashMode: &mode, ExpectedPathHashMode: ro.PathHashMode, Confirm: true}); e == nil {
		t.Fatal("two options in one change")
	}
	if got, e := c.RadioOptions(&RadioOptionsChange{Identity: id, PathHashMode: &mode, ExpectedPathHashMode: ro.PathHashMode, Confirm: true}); e != nil || *got.PathHashMode != 1 {
		t.Fatal(got, e)
	}
	// Move to an allowed repeat frequency through the existing RF edit, then enable repeat.
	dev, _ := c.DeviceSettings(nil)
	rf := dev.RF
	rf.FrequencyKHz = 918000
	if _, e := c.DeviceSettings(&DeviceChange{Identity: id, ExpectedName: dev.Self.Name, Confirm: true, RF: &rf, ExpectedRF: &dev.RF}); e != nil {
		t.Fatal(e)
	}
	if got, e := c.RadioOptions(&RadioOptionsChange{Identity: id, ClientRepeat: &on, ExpectedClientRepeat: &off, Confirm: true}); e != nil || !*got.ClientRepeat {
		t.Fatal(got, e)
	}
	// A modem edit on v9+ preserves client repeat instead of silently clearing it.
	dev, _ = c.DeviceSettings(nil)
	rf = dev.RF
	rf.SF = 8
	if _, e := c.DeviceSettings(&DeviceChange{Identity: id, ExpectedName: dev.Self.Name, Confirm: true, RF: &rf, ExpectedRF: &dev.RF}); e != nil {
		t.Fatal(e)
	}
	if got, e := c.RadioOptions(nil); e != nil || !*got.ClientRepeat {
		t.Fatal("client repeat lost on modem edit", got, e)
	}

	diag, e := c.Diagnostics()
	if e != nil || diag.BatteryMV != 3700 || diag.Core == nil || diag.Radio == nil || diag.Packets == nil || diag.Packets.RecvErrors != 70 || *diag.StorageTotalKB != 1024 {
		t.Fatal(diag, e)
	}

	if e := c.SendAdvert(AdvertRequest{Identity: id, Flood: true}); e == nil {
		t.Fatal("unconfirmed advert")
	}
	if e := c.SendAdvert(AdvertRequest{Identity: id, Flood: true, Confirm: true}); e != nil {
		t.Fatal(e)
	}

	peer := c.Snapshot().Contacts[0].Key
	if d, e := c.ContactDetail(peer); e != nil || d.Contact.Name != "Demo peer" || d.AdvertPath != nil {
		t.Fatal(d, e)
	}
	if _, e := c.ContactDetail(strings.Repeat("ee", 32)); e == nil {
		t.Fatal("unknown contact detail")
	}
	if _, e := c.ContactOperation(ContactOperation{Identity: id, Key: peer, Action: "share", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []ContactOperation{{Identity: id, Key: peer, Action: "reset-path"}, {Identity: id, Key: peer, Action: "delete", Confirm: true}, {Identity: id, Key: id, Action: "share", Confirm: true}, {Identity: id, Key: strings.Repeat("ee", 32), Action: "share", Confirm: true}} {
		if _, e := c.ContactOperation(bad); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	if x, e := c.ExportContact(id, ""); e != nil || !strings.HasSuffix(x, strings.Repeat("11", 32)) {
		t.Fatal(x, e)
	}
	if x, e := c.ExportContact(id, peer); e != nil || !strings.HasSuffix(x, peer) {
		t.Fatal(x, e)
	}
}

// PUSH_CODE_CONTACT_DELETED (overwrite-oldest) must trigger a contact resync.
func TestContactDeletedPushResyncs(t *testing.T) {
	c := &Client{acks: newAckTracker()}
	c.push(append([]byte{0x8f}, simKey(simPeerByte)...))
	if !c.dirty {
		t.Fatal("contact deletion did not mark inventory dirty")
	}
	c.dirty = false
	c.push([]byte{0x90}) // CONTACTS_FULL is informational
	if c.dirty {
		t.Fatal("contacts-full marked dirty")
	}
}

func TestContactPathReset(t *testing.T) {
	c, _ := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	key := strings.Repeat("44", 32)
	d, e := c.ContactDetail(key)
	if e != nil || d.Contact.PathLen != 1 || d.AdvertPath == nil || d.AdvertPath.Path != "ab" {
		t.Fatal(d, e)
	}
	d, e = c.ContactOperation(ContactOperation{Identity: id, Key: key, Action: "reset-path", Confirm: true})
	if e != nil || d.Contact.PathLen != -1 || d.AdvertPath != nil {
		t.Fatal(d, e)
	}
}

func TestLocalAdminVersionGates(t *testing.T) {
	c, _ := startSim(t, 7, false)
	if _, e := c.AutoAdd(nil); e == nil {
		t.Fatal("auto-add on v7")
	}
	if _, e := c.RadioOptions(nil); e == nil {
		t.Fatal("radio options on v7")
	}
	if d, e := c.Diagnostics(); e != nil || d.Core != nil || d.StorageUsedKB == nil {
		t.Fatal("v7 diagnostics", d, e)
	}
	if _, e := c.Tuning(nil); e != nil {
		t.Fatal(e)
	}
	c5, _ := startSim(t, 5, false)
	if _, e := c5.Tuning(nil); e == nil {
		t.Fatal("tuning on v5")
	}
	if d, e := c5.Diagnostics(); e != nil || d.StorageUsedKB != nil {
		t.Fatal("v5 battery decoded storage", d, e)
	}
	if v, e := c5.CustomVars(nil); e != nil || len(v) != 2 {
		t.Fatal(v, e)
	}
	c9, _ := startSim(t, 9, false)
	ro, e := c9.RadioOptions(nil)
	if e != nil || ro.PathHashMode != nil || ro.ClientRepeat == nil {
		t.Fatal(ro, e)
	}
	mode, zero := byte(1), byte(0)
	if _, e := c9.RadioOptions(&RadioOptionsChange{Identity: c9.Snapshot().Self.Key, PathHashMode: &mode, ExpectedPathHashMode: &zero, Confirm: true}); e == nil {
		t.Fatal("path hash mode on v9")
	}
}
