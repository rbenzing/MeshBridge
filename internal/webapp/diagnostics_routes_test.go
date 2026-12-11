package webapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/rbenzing/meshbridge/internal/diagnostics"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// offBackend reports the adapter as switched off (BluetoothError 1).
type offBackend struct{}

func (offBackend) Scan(context.Context, func(transport.BLEAdvertisement)) error {
	return errors.New("Bluetooth scan ended by the operating system (adapter off or unavailable): failed to stop scanning (error code 1)")
}
func (offBackend) Connect(context.Context, string) (transport.GATTDevice, error) {
	return nil, errors.New("not used")
}

func diagCall(t *testing.T, method, path, token, ctype, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := Handler(new(session.Manager), "secret", "localhost", "9.9.9")
	r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const jsonType = "application/json"

func TestDiagnosticsRoutesAuthAndBounds(t *testing.T) {
	for _, c := range []struct {
		name, method, path, token, ctype, body string
		code                                   int
		contains                               string
	}{
		{"no token", "POST", "diagnostics/decode", "", jsonType, `{"text":"x"}`, 401, ""},
		{"bad token", "GET", "diagnostics/codes", "wrong", "", "", 401, ""},
		{"unknown field", "POST", "diagnostics/decode", "secret", jsonType, `{"text":"x","extra":1}`, 400, "unknown field"},
		{"trailing json", "POST", "diagnostics/decode", "secret", jsonType, `{"text":"x"}{}`, 400, "trailing"},
		{"not json", "POST", "diagnostics/decode", "secret", "text/plain", `x`, 400, "expected JSON"},
		{"empty text", "POST", "diagnostics/decode", "secret", jsonType, `{"text":""}`, 400, "paste log text"},
		{"oversized", "POST", "diagnostics/decode", "secret", jsonType, `{"text":"` + strings.Repeat("a", 17000) + `"}`, 400, "too large"},
		{"capture unconfirmed", "POST", "diagnostics/capture", "secret", jsonType, `{"port":"COM249","seconds":1}`, 400, "confirm"},
		{"capture too long", "POST", "diagnostics/capture", "secret", jsonType, `{"port":"COM249","seconds":99,"confirm":true}`, 400, "1–15 seconds"},
		{"capture unknown field", "POST", "diagnostics/capture", "secret", jsonType, `{"port":"COM249","confirm":true,"write":"x"}`, 400, "unknown field"},
		{"capture bad baud", "POST", "diagnostics/capture", "secret", jsonType, `{"port":"COM249","confirm":true,"baud":74880}`, 400, "baud"},
		{"environment unknown field", "POST", "diagnostics/environment", "secret", jsonType, `{"install":true}`, 400, "unknown field"},
		{"report unknown field", "POST", "diagnostics/report", "secret", jsonType, `{"upload":true}`, 400, "unknown field"},
		{"report get", "GET", "diagnostics/report", "secret", "", "", 405, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := diagCall(t, c.method, c.path, c.token, c.ctype, c.body)
			if w.Code != c.code || !strings.Contains(w.Body.String(), c.contains) {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
	if LongRoutes["diagnostics/capture"] || LongRoutes["diagnostics/report"] {
		t.Fatal("diagnostics routes fit the default bound")
	}
}

func TestDiagnosticsDecodeRoute(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"text": "Guru Meditation Error: Core  0 panic'ed (LoadProhibited). Exception was unhandled. peer 01:23:45:67:89:AB\r\n" +
		"Backtrace: 0x400e14ed:0x3ffb5030 0x400d0802:0x3ffb5050\r\n"})
	w := diagCall(t, "POST", "diagnostics/decode", "secret", jsonType, string(body))
	var r diagnostics.Result
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if r.Severity != diagnostics.Critical || len(r.Panics) != 1 || len(r.Panics[0].Backtrace) != 2 || strings.Contains(w.Body.String(), "89:AB") {
		t.Fatal(w.Body.String())
	}
	body, _ = json.Marshal(map[string]any{"text": "peer 01:23:45:67:89:AB Brownout detector was triggered", "includeIdentifiers": true})
	if w := diagCall(t, "POST", "diagnostics/decode", "secret", jsonType, string(body)); !strings.Contains(w.Body.String(), "01:23:45:67:89:AB") {
		t.Fatal("opt-in identifiers removed:", w.Body.String())
	}
	w = diagCall(t, "GET", "diagnostics/codes", "secret", "", "")
	var defs []diagnostics.Definition
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &defs) != nil || len(defs) < 40 {
		t.Fatal(w.Code, len(defs))
	}
}

func TestDiagnosticsCaptureRouteMissingPort(t *testing.T) {
	port := "COM249"
	switch runtime.GOOS {
	case "windows":
	case "linux":
		port = "/dev/ttyUSB249"
	default:
		t.Skip("native serial is Windows and Linux only")
	}
	// The port does not exist, so nothing is opened; the open error is classified.
	w := diagCall(t, "POST", "diagnostics/capture", "secret", jsonType, `{"port":"`+port+`","seconds":1,"confirm":true}`)
	var r diagnostics.CaptureResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if r.Opened || r.Connection == nil || r.Connection.Code != "CONN_PORT_NOT_FOUND" {
		t.Fatal(w.Body.String())
	}
}

func TestDiagnosticsEnvironmentAndReportRoutes(t *testing.T) {
	prev := diagnosticsBLE
	diagnosticsBLE = func() transport.BLEBackend { return offBackend{} }
	defer func() { diagnosticsBLE = prev }()
	w := diagCall(t, "POST", "diagnostics/environment", "secret", jsonType, `{"bluetoothProbe":true}`)
	var env diagnostics.Environment
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &env) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if env.Bluetooth.State != "unavailable" || env.Bluetooth.WindowsError != "1 (RadioNotAvailable)" {
		t.Fatalf("%+v", env.Bluetooth)
	}
	w = diagCall(t, "POST", "diagnostics/report", "secret", jsonType, `{"text":"rst:0xf (RTCWDT_BROWN_OUT_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)"}`)
	var rep diagnostics.Report
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rep) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if rep.Format != diagnostics.ReportFormat || rep.Application.Version != "9.9.9" || rep.Log == nil || rep.Text == "" || len(rep.Radios) != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep.Environment.Bluetooth.State == "unavailable" {
		t.Fatal("report probed Bluetooth without bluetoothProbe")
	}
}
