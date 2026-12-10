package webapp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/transport"
)

type scanBackend struct{}

func (scanBackend) Scan(ctx context.Context, found func(transport.BLEAdvertisement)) error {
	found(transport.BLEAdvertisement{Address: "01:23:45:67:89:ab", Name: "radio", RSSI: -50, Services: []string{"6e400001-b5a3-f393-e0a9-e50e24dcca9e"}})
	<-ctx.Done()
	return nil
}
func (scanBackend) Connect(context.Context, string) (transport.GATTDevice, error) {
	return nil, transport.ErrBLEUnsupported
}

func TestNativeBLEScanAPI(t *testing.T) {
	s := transport.NewBLEScanner(scanBackend{})
	prev := bleScanner
	bleScanner = func() *transport.BLEScanner { return s }
	defer func() { bleScanner = prev }()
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
	if w := call("POST", "ble/scan/start", `{"seconds":0}`); w.Code != 400 {
		t.Fatal(w.Body.String())
	}
	if w := call("POST", "ble/scan/start", `{"seconds":10}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"running":true`) {
		t.Fatal(w.Body.String())
	}
	if w := call("POST", "ble/scan/start", `{"seconds":10}`); w.Code != 400 || !strings.Contains(w.Body.String(), "already running") {
		t.Fatal(w.Body.String())
	}
	var st transport.BLEScanStatus
	for end := time.Now().Add(2 * time.Second); len(st.Results) == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		_ = json.NewDecoder(call("GET", "ble/scan", "").Body).Decode(&st)
	}
	if len(st.Results) != 1 || st.Results[0].Address != "01:23:45:67:89:AB" || st.Results[0].Protocol != "meshcore" {
		t.Fatalf("%+v", st)
	}
	w := call("POST", "ble/scan/cancel", `{}`)
	if err := json.NewDecoder(w.Body).Decode(&st); err != nil || w.Code != 200 || st.Running || !st.Cancelled {
		t.Fatalf("%d %+v %v", w.Code, st, err)
	}
	// Connecting goes through the normal radio path; an invalid endpoint fails closed.
	if w := call("POST", "connect", `{"kind":"ble-native","address":"nope","protocol":"meshcore"}`); w.Code != 400 {
		t.Fatal(w.Body.String())
	}
}
