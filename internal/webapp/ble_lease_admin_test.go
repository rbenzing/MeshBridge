package webapp

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/radios"
)

// Settings routes hold the radio entry lock for a whole device round trip.
// Over a browser BLE lease that round trip is carried by ble/next and
// ble/push, which must stay reachable, or every admin route deadlocks.
func TestAdminRouteOverBrowserBLELease(t *testing.T) {
	h := radios.New(nil)
	defer h.Close()
	p, _ := radios.OpenProfiles("")
	handler := HandlerHub(h, p, "secret", "localhost", "test")
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := call("POST", "connect", `{"kind":"ble","address":"lease-sim","protocol":"meshcore"}`)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var lease struct{ Lease string }
	if err := json.Unmarshal(w.Body.Bytes(), &lease); err != nil || lease.Lease == "" {
		t.Fatal("no lease", w.Body.String())
	}
	q := "lease=" + url.QueryEscape(lease.Lease)
	sim := meshcore.Simulate()
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // host -> companion: one GATT write per USB '<' frame
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			w := call("GET", "ble/next?"+q, "")
			var v struct{ Hex string }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
				return
			}
			if v.Hex == "" {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			b, err := hex.DecodeString(v.Hex)
			if err != nil {
				return
			}
			if _, err = sim.Write(append([]byte{'<', byte(len(b)), byte(len(b) >> 8)}, b...)); err != nil {
				return
			}
		}
	}()
	go func() { // companion -> host: one GATT notification per '>' frame
		defer wg.Done()
		dec := meshcore.Decoder{Marker: '>'}
		buf := make([]byte, 512)
		for {
			n, err := sim.Read(buf)
			if err != nil {
				return
			}
			dec.Feed(buf[:n], func(f []byte) {
				call("POST", "ble/push?"+q, fmt.Sprintf(`{"hex":%q}`, hex.EncodeToString(f)))
			})
		}
	}()
	defer func() {
		close(done)
		sim.Close()
		wg.Wait()
	}()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if w = call("GET", "state", ""); strings.Contains(w.Body.String(), `"ready":true`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("companion never synchronized over the lease: ", w.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- call("GET", "meshcore/diagnostics", "") }()
	select {
	case w = <-result:
		if w.Code != 200 || !strings.Contains(w.Body.String(), "batteryMV") {
			t.Fatal(w.Code, w.Body.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("admin route over the BLE lease deadlocked")
	}
}
