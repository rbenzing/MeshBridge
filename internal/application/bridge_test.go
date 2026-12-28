package application

import (
	"encoding/json"
	"fmt"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridgeLifecycle(t *testing.T) {
	d := t.TempDir()
	hp := filepath.Join(d, "messages.json")
	pp := filepath.Join(d, "profiles.json")
	a, err := Open(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	call := func(route, radio, body string) string {
		t.Helper()
		r, e := b.Request(route, radio, body)
		if e != nil {
			t.Fatal(route, e)
		}
		return r
	}
	if !strings.Contains(call("version", "", ""), Version) {
		t.Fatal("version mismatch")
	}
	call("radios/add", "", `{"id":"second"}`)
	call("profiles/save", "", `{"name":"demo","spec":{"kind":"simulator","protocol":"meshtastic"},"auto":false}`)
	call("connect", "second", `{"kind":"simulator","protocol":"meshtastic","address":"bridge-lifecycle","auto":true}`)
	until := time.Now().Add(5 * time.Second)
	for {
		var s struct {
			Ready bool `json:"ready"`
		}
		if e := json.Unmarshal([]byte(call("state", "second", "")), &s); e != nil {
			t.Fatal(e)
		}
		if s.Ready {
			break
		}
		if time.Now().After(until) {
			t.Fatal("not ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, e := b.Request("settings/report", "default", ""); e == nil {
		t.Fatal("disconnected report accepted")
	}
	report := call("settings/report", "second", "")
	if !strings.Contains(report, `"protocol":"meshtastic"`) || !strings.Contains(report, `"display"`) || strings.Contains(report, `"network"`) || strings.Contains(report, `"events"`) {
		t.Fatal(report)
	}
	var live mt.DisplaySettings
	if err = json.Unmarshal([]byte(call("meshtastic/display", "second", "")), &live); err != nil || live.Revision == "" {
		t.Fatal(live, err)
	}
	edit := fmt.Sprintf(`{"local":%d,"revision":%q,"confirm":true,"confirmReboot":true,"screenOnSeconds":120,"flip":true,"carouselSeconds":90,"bold":true,"wakeOnMotion":true}`, live.Local, live.Revision)
	if _, e := b.Request("meshtastic/display/set", "default", edit); e == nil {
		t.Fatal("wrong radio accepted")
	}
	if got := call("meshtastic/display/set", "second", edit); !strings.Contains(got, `"screenOnSeconds":120`) || !strings.Contains(got, `"carouselSeconds":90`) || !strings.Contains(got, `"bold":true`) || !strings.Contains(got, `"wakeOnMotion":true`) || strings.Contains(got, "passkey") {
		t.Fatal(got)
	}
	if _, e := b.Request("meshtastic/display/set", "second", edit); e == nil {
		t.Fatal("stale edit accepted")
	}
	for _, section := range []string{"device", "position", "power"} {
		var cfg mt.LocalConfig
		if err = json.Unmarshal([]byte(call("meshtastic/config?section="+section, "second", "")), &cfg); err != nil || cfg.Revision == "" {
			t.Fatal(cfg, err)
		}
		name := map[string]string{"device": "disableLED", "position": "smartBroadcast", "power": "minimumWake"}[section]
		payload := fmt.Sprintf(`{"local":%d,"section":%q,"revision":%q,"confirm":true,"confirmReboot":true,"changes":{%q:1}}`, cfg.Local, section, cfg.Revision, name)
		if _, e := b.Request("meshtastic/config/set", "default", payload); e == nil {
			t.Fatal("wrong session accepted")
		}
		got := call("meshtastic/config/set", "second", payload)
		if strings.Contains(got, "passkey") || !strings.Contains(got, `"revision"`) {
			t.Fatal(got)
		}
		if _, e := b.Request("meshtastic/config/set", "second", payload); e == nil {
			t.Fatal("stale config accepted")
		}
	}
	call("chat", "second", `{"to":4294967295,"channel":0,"text":"native-bridge"}`)
	// The archive wait has its own window from the send; the earlier steps
	// (including confirmed settings writes) must not consume it.
	until = time.Now().Add(5 * time.Second)
	for !strings.Contains(call("history", "second", ""), "Echo: native-bridge") {
		if time.Now().After(until) {
			t.Fatal("not archived")
		}
		time.Sleep(20 * time.Millisecond)
	}
	var summary struct {
		Total    int            `json:"total"`
		ByRadio  map[string]int `json:"byRadio"`
		Arrivals uint64         `json:"arrivals"`
	}
	if err = json.Unmarshal([]byte(call("history/unread", "default", "")), &summary); err != nil || summary.Total < 1 || summary.ByRadio["second"] < 1 || summary.Arrivals < 1 {
		t.Fatal("unread feed", summary, err)
	}
	var list struct {
		Ready         bool
		Conversations []struct {
			Conversation string
			Unread       int
			Last         struct{ Text string }
		}
		Hidden struct{ Messages, Unread int }
	}
	// The simulator answers directly first and in the channel after that, so the channel can still be missing or behind.
	until = time.Now().Add(5 * time.Second)
	for {
		list.Conversations = nil
		if err = json.Unmarshal([]byte(call("history/conversations?current=1", "second", "")), &list); err != nil || !list.Ready || len(list.Conversations) == 0 {
			t.Fatalf("conversation list: %+v %v", list, err)
		}
		if c := list.Conversations[0]; c.Conversation == "channel:0" && c.Unread >= 1 && c.Last.Text != "" {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("conversation summary: %+v", list.Conversations)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(call("history", "default", "")+call("history/conversations", "default", ""), "native-bridge") {
		t.Fatal("cross-radio leak")
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Request("version", "", ""); err == nil {
		t.Fatal("use after close")
	}
	a2, err := Open(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	b2, _ := NewBridge(a2)
	r, err := b2.Request("profiles", "", "")
	if err != nil || !strings.Contains(r, "demo") {
		t.Fatal(r, err)
	}
}
func TestBridgeRejectsInvalid(t *testing.T) {
	a, err := Open("", filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range [][3]string{{"../index.html", "", ""}, {"https://example.com", "", ""}, {"ble/next", "", ""}, {"state?radio=other", "", ""}, {"state?%zz", "", ""}, {"connect", "", `{"kind":"ble"}`}, {"connect", "", `{"Kind":"BLE"}`}, {"send", "", `{broken`}, {"version", "", `{}`}, {"send", "", strings.Repeat("a", 16385)}, {"state", strings.Repeat("a", 41), ""}, {"connect", "", `{"kind":"simulator","extra":true}`}} {
		if _, e := b.Request(v[0], v[1], v[2]); e == nil {
			t.Errorf("accepted %q", v[0])
		}
	}
}
func TestBridgeNativeBLERoutes(t *testing.T) {
	a, err := Open("", filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	// Status and cancel never touch the adapter when no scan is running.
	if r, e := b.Request("ble/scan", "", ""); e != nil || !strings.Contains(r, `"running":false`) {
		t.Fatal(r, e)
	}
	if r, e := b.Request("ble/scan/cancel", "", `{}`); e != nil || !strings.Contains(r, `"results":[]`) {
		t.Fatal(r, e)
	}
	if _, e := b.Request("ble/scan/start", "", `{"seconds":99}`); e == nil {
		t.Fatal("unbounded scan accepted")
	}
	// Native BLE connects through the normal radio path, unlike browser leases.
	if _, e := b.Request("connect", "", `{"kind":"ble-native","address":"nope","protocol":"meshtastic"}`); e == nil || strings.Contains(e.Error(), "browser") {
		t.Fatalf("got %v", e)
	}
}
func TestPathCollision(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "same")
	if _, _, e := Paths(p, p); e == nil {
		t.Fatal("path collision")
	}
	if _, _, e := Paths(p+".sqlite3", p); e == nil {
		t.Fatal("derived collision")
	}
}

func TestBridgeRawAndMeshCore(t *testing.T) {
	a, err := Open("", filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	call := func(route, body string) string {
		t.Helper()
		r, e := b.Request(route, "default", body)
		if e != nil {
			t.Fatal(route, e)
		}
		return r
	}
	wait := func(route, fragment string) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for !strings.Contains(call(route, ""), fragment) {
			if time.Now().After(until) {
				t.Fatal("missing", fragment)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	call("connect", `{"kind":"simulator","protocol":"raw"}`)
	call("send", `{"text":"raw-bridge","hex":false}`)
	wait("state", `"kind":"rx","text":"raw-bridge"`)
	call("disconnect", `{}`)
	call("connect", `{"kind":"simulator","protocol":"meshcore"}`)
	wait("history", `"ready":true`)
	call("meshcore/chat", `{"peer":"","channel":0,"text":"core-bridge"}`)
	wait("history", "core-bridge")
	wait("history", "Demo channel reply")
}

func TestBridgeChannelManagement(t *testing.T) {
	a, e := Open("", filepath.Join(t.TempDir(), "profiles.json"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := NewBridge(a)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.Request("connect", "default", `{"kind":"simulator","protocol":"meshcore"}`); e != nil {
		t.Fatal(e)
	}
	end := time.Now().Add(3 * time.Second)
	for {
		r, e := b.Request("state", "default", "")
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(r, `"ready":true`) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not ready")
		}
		time.Sleep(time.Millisecond * 10)
	}
	raw, e := b.Request("meshcore/channel?index=1", "default", "")
	if e != nil {
		t.Fatal(e)
	}
	var slot struct{ Revision string }
	if e = json.Unmarshal([]byte(raw), &slot); e != nil || slot.Revision == "" {
		t.Fatal(raw, e)
	}
	v := map[string]any{"identity": "wrong", "index": 1, "name": "test", "secret": strings.Repeat("ab", 16), "revision": slot.Revision, "expectedName": "", "confirm": true}
	body, _ := json.Marshal(v)
	if _, e = b.Request("meshcore/channel/set", "default", string(body)); e == nil {
		t.Fatal("wrong identity accepted")
	}
	v["identity"] = strings.Repeat("11", 32)
	body, _ = json.Marshal(v)
	r, e := b.Request("meshcore/channel/set", "default", string(body))
	if e != nil || !strings.Contains(r, `"name":"test"`) || strings.Contains(r, strings.Repeat("ab", 16)) {
		t.Fatal(r, e)
	}
	if _, e = b.Request("meshcore/channel/set", "default", string(body)); e == nil {
		t.Fatal("stale revision accepted")
	}
	report, e := b.Request("settings/report", "default", "")
	if e != nil || !strings.Contains(report, `"coreSelf"`) || strings.Contains(report, strings.Repeat("ab", 16)) || strings.Contains(report, `"network"`) || strings.Contains(report, `"contacts"`) {
		t.Fatal(report, e)
	}
}

func TestBridgeDeviceSettings(t *testing.T) {
	a, e := Open(filepath.Join(t.TempDir(), "messages.json"), filepath.Join(t.TempDir(), "profiles.json"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := NewBridge(a)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.Request("connect", "default", `{"kind":"simulator","protocol":"meshcore"}`); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(3 * time.Second)
	var v struct{ Self struct{ Key, Name string } }
	for {
		r, e := b.Request("meshcore/device", "default", "")
		if e == nil {
			if e = json.Unmarshal([]byte(r), &v); e != nil {
				t.Fatal(e)
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal(e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	body, _ := json.Marshal(map[string]any{"identity": v.Self.Key, "expectedName": v.Self.Name, "name": "Bridge Heltec", "confirm": true})
	r, e := b.Request("meshcore/device/set", "default", string(body))
	if e != nil || !strings.Contains(r, "Bridge Heltec") {
		t.Fatal(r, e)
	}
	if _, e = b.Request("meshcore/device/set", "default", string(body)); e == nil {
		t.Fatal("stale edit accepted")
	}
	position := fmt.Sprintf(`{"identity":%q,"expectedName":"Bridge Heltec","confirm":true,"expectedPosition":{"latE6":0,"lonE6":0},"position":{"latE6":12345678,"lonE6":-87654321}}`, v.Self.Key)
	r, e = b.Request("meshcore/device/set", "default", position)
	if e != nil || !strings.Contains(r, `"latE6":12345678`) || !strings.Contains(r, `"lonE6":-87654321`) {
		t.Fatal(r, e)
	}
	if _, e = b.Request("meshcore/device/set", "default", position); e == nil {
		t.Fatal("stale position accepted")
	}
	policy := fmt.Sprintf(`{"identity":%q,"expectedName":"Bridge Heltec","confirm":true,"expectedPolicy":{"multiAck":0,"location":0,"telemetry":0,"manualContacts":0},"policy":{"multiAck":1,"location":0,"telemetry":5,"manualContacts":1}}`, v.Self.Key)
	r, e = b.Request("meshcore/device/set", "default", policy)
	if e != nil || !strings.Contains(r, `"telemetry":5`) {
		t.Fatal(r, e)
	}
	if _, e = b.Request("meshcore/device/set", "default", policy); e == nil {
		t.Fatal("stale policy accepted")
	}
	raw, e := b.Request("meshcore/contacts", "default", "")
	if e != nil {
		t.Fatal(e)
	}
	var inventory struct {
		Identity string
		Pending  []struct {
			Contact  struct{ Key string }
			Revision string
		}
		Saved []json.RawMessage
	}
	if e = json.Unmarshal([]byte(raw), &inventory); e != nil || len(inventory.Pending) != 1 {
		t.Fatal(raw, e)
	}
	p := inventory.Pending[0]
	savedBefore := len(inventory.Saved)
	body, _ = json.Marshal(map[string]any{"identity": inventory.Identity, "key": p.Contact.Key, "revision": p.Revision, "action": "approve", "confirm": true})
	raw, e = b.Request("meshcore/contacts/set", "default", string(body))
	if e != nil {
		t.Fatal(raw, e)
	}
	if e = json.Unmarshal([]byte(raw), &inventory); e != nil || len(inventory.Pending) != 0 || len(inventory.Saved) != savedBefore+1 {
		t.Fatal(raw, e)
	}
	for _, route := range []string{"settings/report", "state"} {
		r, e = b.Request(route, "default", "")
		if e != nil || strings.Contains(r, "12345678") || strings.Contains(r, "-87654321") {
			t.Fatal("position leaked", route, r, e)
		}
	}
}
