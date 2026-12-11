//go:build meshbridge_native_smoke

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/application"
)

// The remote-node adapter used by the native smoke must yield a synchronized
// MeshCore radio with the simulated remote nodes, without a window.
func TestRemoteSimSynchronizes(t *testing.T) {
	a, err := application.Open("", filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := application.NewBridge(a)
	if err != nil {
		t.Fatal(err)
	}
	d := &Desktop{app: a, bridge: b}
	stop, err := startRemoteSim(d)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	deadline := time.Now().Add(20 * time.Second)
	var state string
	for time.Now().Before(deadline) {
		state, err = d.Request("state", "remote", "")
		if err == nil && strings.Contains(state, `"ready":true`) && strings.Contains(state, "Sim repeater") {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.Contains(state, `"ready":true`) {
		t.Fatalf("remote simulator radio not synchronized: %v %.1500s", err, state)
	}
	var s struct {
		Meshcore struct {
			Self struct {
				Key string `json:"key"`
			} `json:"self"`
		} `json:"meshcore"`
	}
	if err = json.Unmarshal([]byte(state), &s); err != nil {
		t.Fatal(err)
	}
	id, key := s.Meshcore.Self.Key, strings.Repeat("44", 32)
	body := func(extra string) string { return `{"identity":"` + id + `","key":"` + key + `"` + extra + `}` }
	for _, step := range []struct{ route, body string }{
		{"meshcore/remote/login", body(`,"password":"sim-admin","confirm":true`)},
		{"meshcore/remote/status", body(``)},
		{"meshcore/remote/telemetry", body(``)},
		{"meshcore/remote/get", body(`,"name":"advert.interval"`)},
		{"meshcore/remote/set", body(`,"name":"advert.interval","expected":"120","value":"240","confirm":true`)},
		// Not exercised here: meshcore/remote/logout and every local admin route. Over a
		// browser-BLE lease they deadlock (radios.coreLocked holds Entry.mu for the whole
		// operation while ble/next needs Entry.BLE(), which takes the same lock), so the
		// command never leaves and the session times out. Reported to the coordinator;
		// covered by internal/application/meshcore_admin_test.go on a direct link.
	} {
		out, err := d.Request(step.route, "remote", step.body)
		if err != nil {
			r, _ := d.Request("radios", "default", "")
			t.Fatalf("%s: %v (radios %s)", step.route, err, r)
		}
		t.Logf("%s -> %.200s", step.route, out)
	}
}
