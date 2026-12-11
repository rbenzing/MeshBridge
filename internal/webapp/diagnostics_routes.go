package webapp

import (
	"errors"
	"net/http"

	"github.com/rbenzing/meshbridge/internal/diagnostics"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// diagnosticsBLE is the native BLE backend the environment check probes;
// tests substitute a fake.
var diagnosticsBLE = transport.DefaultBLEBackend

type decodeRequest struct {
	Text               string `json:"text"`
	IncludeIdentifiers bool   `json:"includeIdentifiers"`
}

type environmentRequest struct {
	BluetoothProbe     bool `json:"bluetoothProbe"`
	IncludeIdentifiers bool `json:"includeIdentifiers"`
}

// registerDiagnostics adds the hardware diagnostics API (docs/DIAGNOSTICS.md).
// None of these routes writes to a radio; capture opens a port read-only and
// requires confirmation because opening a port can reset a board.
func registerDiagnostics(api *http.ServeMux, h *radios.Hub, version string) {
	getRoute(api, "diagnostics/codes", func(*http.Request) ([]diagnostics.Definition, error) { return diagnostics.Catalogue(), nil })
	postRoute(api, "diagnostics/decode", func(r *http.Request, v decodeRequest) (diagnostics.Result, error) {
		if v.Text == "" {
			return diagnostics.Result{}, errors.New("paste log text to decode")
		}
		return diagnostics.Decode([]byte(v.Text), diagnostics.DecodeOptions{Redactor: h.DiagnosticRedactor(v.IncludeIdentifiers)}), nil
	})
	postRoute(api, "diagnostics/capture", func(r *http.Request, v diagnostics.CaptureRequest) (diagnostics.CaptureResult, error) {
		return h.DiagnosticCapture(r.Context(), v)
	})
	postRoute(api, "diagnostics/environment", func(r *http.Request, v environmentRequest) (diagnostics.Environment, error) {
		return diagnostics.CollectEnvironment(r.Context(), environmentOptions(h, v.IncludeIdentifiers, v.BluetoothProbe)), nil
	})
	postRoute(api, "diagnostics/report", func(r *http.Request, v diagnostics.ReportRequest) (diagnostics.Report, error) {
		return h.DiagnosticReport(r.Context(), v, version, environmentOptions(h, v.IncludeIdentifiers, v.BluetoothProbe)), nil
	})
}

func environmentOptions(h *radios.Hub, include, probe bool) diagnostics.EnvironmentOptions {
	return diagnostics.EnvironmentOptions{BluetoothProbe: probe, Backend: diagnosticsBLE(), LastScanError: bleScanner().Status().Error,
		Redactor: h.DiagnosticRedactor(include)}
}
