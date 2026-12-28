package webapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/session"
)

func TestBoundedLongRoute(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/meshcore/remote/login", nil)
	v, e := bounded(httptest.NewRecorder(), r, time.Second, func() (int, error) { return 7, nil })
	if e != nil || v != 7 {
		t.Fatal(v, e)
	}
	start := time.Now()
	_, e = bounded(httptest.NewRecorder(), r, 20*time.Millisecond, func() (int, error) { time.Sleep(300 * time.Millisecond); return 1, nil })
	if e == nil || !strings.Contains(e.Error(), "timed out") || time.Since(start) > 200*time.Millisecond {
		t.Fatal("bound not enforced", e)
	}
}

// Only routes that wait on a remote mesh node, or on a Meshtastic radio's
// reboot after a committed settings write, may exceed the default timeouts.
func TestLongRoutesAreRemoteOnly(t *testing.T) {
	meshtastic := map[string]bool{"meshtastic/section/set": true, "meshtastic/display/set": true, "meshtastic/config/set": true,
		"meshtastic/backup": true, "meshtastic/restore": true, "settings/restore": true,
		// These wait for a reply relayed across the mesh.
		"observe/traceroute": true, "meshtastic/request-user": true,
		// A privileged operation (reboot, reset) waits for the radio to return.
		"admin/execute": true,
		// Meshtastic remote administration waits for replies over the mesh.
		"meshtastic/remote/state": true, "meshtastic/remote/section": true, "meshtastic/remote/plan": true, "meshtastic/remote/set": true}
	for path := range LongRoutes {
		if meshtastic[path] {
			continue
		}
		if !strings.HasPrefix(path, "meshcore/remote/") || path == "meshcore/remote/logout" {
			t.Fatal("unexpected long route", path)
		}
	}
	if len(LongRoutes) != 7+len(meshtastic) || LongRouteTimeout <= 150*time.Second {
		t.Fatal("long route bound must exceed the protocol's 150 s operation bound")
	}
	if LongRouteTimeout <= session.TracerouteTimeout {
		t.Fatal("long route bound must exceed the traceroute reply timeout")
	}
	if LongRouteTimeout <= session.DefaultRebootWait+2*time.Minute/10 {
		t.Fatal("long route bound must exceed the Meshtastic reboot wait plus reads")
	}
}
