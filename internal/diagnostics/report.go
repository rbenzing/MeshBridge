package diagnostics

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"
)

// Report bounds.
const (
	MaxReportBytes = 256 << 10
	MaxRadios      = 16
	MaxRadioEvents = 20
	ReportFormat   = "meshbridge-diagnostic-report-v1"
)

// ReportRequest is the body of the report route. Text is optional pasted log
// output to decode into the report.
type ReportRequest struct {
	Text               string `json:"text"`
	BluetoothProbe     bool   `json:"bluetoothProbe"`
	IncludeIdentifiers bool   `json:"includeIdentifiers"`
}

// RadioInput is what the hub knows about one radio session.
type RadioInput struct {
	ID, Kind, Protocol, Address string
	Connected, Ready, Retrying  bool
	Busy                        bool // an operation held the radio; state fields may be empty
	LastError                   string
	Firmware, Model             string
	Events                      []string // recent session system events, oldest first
}

// RadioDiagnostic is one radio in the report.
type RadioDiagnostic struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind,omitempty"`
	Protocol   string          `json:"protocol,omitempty"`
	Address    string          `json:"address,omitempty"`
	Connected  bool            `json:"connected"`
	Ready      bool            `json:"ready"`
	Retrying   bool            `json:"retrying"`
	Busy       bool            `json:"busy"`
	Firmware   string          `json:"firmware,omitempty"`
	Model      string          `json:"model,omitempty"`
	Connection *Classification `json:"connection,omitempty"`
}

// Application describes the MeshBridge build.
type Application struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Go      string `json:"go"`
}

// Report is the combined, redacted diagnostic report.
type Report struct {
	Format      string            `json:"format"`
	GeneratedAt time.Time         `json:"generatedAt"`
	Application Application       `json:"application"`
	Redaction   RedactionSummary  `json:"redaction"`
	Severity    Severity          `json:"severity"`
	Radios      []RadioDiagnostic `json:"radios"`
	Environment Environment       `json:"environment"`
	Log         *Result           `json:"log,omitempty"`
	Truncated   bool              `json:"truncated"`
	Text        string            `json:"text"`
}

// RedactionSummary states what the report removed.
type RedactionSummary struct {
	IncludeIdentifiers bool     `json:"includeIdentifiers"`
	Removed            []string `json:"removed"`
}

// ReportInput collects the parts of a report.
type ReportInput struct {
	Version     string
	Radios      []RadioInput
	Environment Environment
	Log         *Result
	Redactor    *Redactor
	Now         time.Time
}

func redactionSummary(include bool) RedactionSummary {
	removed := []string{"coordinates", "Wi-Fi SSIDs and passwords", "IP addresses", "user names", "file-system paths"}
	if !include {
		removed = append([]string{"MAC addresses", "mesh node identifiers", "public keys", "device and radio names", "USB serial numbers"}, removed...)
	}
	return RedactionSummary{IncludeIdentifiers: include, Removed: removed}
}

// BuildReport assembles a bounded report. The environment and log must
// already have been produced with the same Redactor.
func BuildReport(in ReportInput) Report {
	red := nilSafe(in.Redactor)
	rep := Report{Format: ReportFormat, GeneratedAt: in.Now.UTC(), Application: Application{Version: in.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, Go: runtime.Version()},
		Redaction: redactionSummary(red.IncludesIdentifiers()), Radios: []RadioDiagnostic{}, Environment: in.Environment, Log: in.Log}
	radios := in.Radios
	if len(radios) > MaxRadios {
		radios, rep.Truncated = radios[:MaxRadios], true
	}
	for i, r := range radios {
		d := RadioDiagnostic{ID: red.String(r.ID), Kind: r.Kind, Protocol: r.Protocol, Address: red.String(r.Address), Connected: r.Connected, Ready: r.Ready,
			Retrying: r.Retrying, Busy: r.Busy, Firmware: red.String(r.Firmware), Model: red.String(r.Model)}
		if !red.IncludesIdentifiers() {
			if r.ID != "default" {
				d.ID = fmt.Sprintf("radio-%d", i+1) // radio IDs are user-chosen names
			}
			if r.Kind == "tcp" && r.Address != "" {
				d.Address = "<host>"
			}
		}
		events := r.Events
		if len(events) > MaxRadioEvents {
			events = events[len(events)-MaxRadioEvents:]
		}
		if c, ok := ClassifyEvents(events, red); ok && !r.Ready {
			d.Connection = &c
		} else if r.LastError != "" {
			c := ClassifyMessage(r.LastError, red)
			d.Connection = &c
		}
		rep.Radios = append(rep.Radios, d)
	}
	rep.Severity = Information
	for _, f := range rep.Environment.Findings {
		rep.Severity = rep.Severity.Max(f.Severity)
	}
	if rep.Log != nil {
		rep.Severity = rep.Severity.Max(rep.Log.Severity)
	}
	for _, r := range rep.Radios {
		if r.Connection != nil {
			rep.Severity = rep.Severity.Max(r.Connection.Severity)
		}
	}
	rep.Text = renderText(rep)
	if b, err := json.Marshal(rep); err == nil && len(b) > MaxReportBytes {
		rep.Truncated = true
		if rep.Log != nil {
			l := *rep.Log
			l.Resets, l.Panics, l.Truncated = []Reset{}, []Panic{}, true
			rep.Log = &l
		}
		rep.Text = renderText(rep)
	}
	return rep
}

// renderText is a plain-text rendering of the report for pasting into an
// issue or e-mail. It contains only fields that are already redacted.
func renderText(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "MeshBridge diagnostic report (%s)\n", r.Format)
	fmt.Fprintf(&b, "Generated: %s\n", r.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "Application: %s on %s/%s (%s)\n", r.Application.Version, r.Application.OS, r.Application.Arch, r.Application.Go)
	fmt.Fprintf(&b, "Overall severity: %s\n", r.Severity)
	fmt.Fprintf(&b, "Redacted: %s\n", strings.Join(r.Redaction.Removed, ", "))
	b.WriteString("\nRadios:\n")
	if len(r.Radios) == 0 {
		b.WriteString("  none\n")
	}
	for _, d := range r.Radios {
		fmt.Fprintf(&b, "  %s: %s %s %s connected=%t ready=%t", d.ID, d.Kind, d.Protocol, d.Address, d.Connected, d.Ready)
		if d.Firmware != "" || d.Model != "" {
			fmt.Fprintf(&b, " firmware=%s model=%s", d.Firmware, d.Model)
		}
		b.WriteString("\n")
		if c := d.Connection; c != nil {
			fmt.Fprintf(&b, "    [%s] %s: %s\n    %s\n", c.Severity, c.Code, c.Title, c.Guidance)
			if c.Detail != "" {
				fmt.Fprintf(&b, "    detail: %s\n", c.Detail)
			}
		}
	}
	e := r.Environment
	b.WriteString("\nSerial adapters:\n")
	if len(e.SerialAdapters) == 0 {
		b.WriteString("  none listed\n")
	}
	for _, a := range e.SerialAdapters {
		fmt.Fprintf(&b, "  %s\n", adapterLabel(a))
	}
	fmt.Fprintf(&b, "\nBluetooth: %s", e.Bluetooth.State)
	if e.Bluetooth.WindowsError != "" {
		fmt.Fprintf(&b, " (Windows error %s)", e.Bluetooth.WindowsError)
	}
	b.WriteString("\n")
	for _, a := range e.Bluetooth.Adapters {
		fmt.Fprintf(&b, "  adapter: %s %s\n", a.Name, a.Status)
	}
	writeFindings(&b, "Environment findings", e.Findings)
	if r.Log != nil {
		fmt.Fprintf(&b, "\nLog: %d bytes, %d lines, %d resets, %d crash reports\n", r.Log.Bytes, r.Log.Lines, len(r.Log.Resets), len(r.Log.Panics))
		for _, p := range r.Log.Panics {
			fmt.Fprintf(&b, "  crash (%s) %s line %d; backtrace %s (not symbolised: needs the firmware ELF", p.Kind, p.Reason, p.Line, strings.Join(p.Backtrace, " "))
			if p.ELFSHA256 != "" {
				fmt.Fprintf(&b, " with SHA-256 %s", p.ELFSHA256)
			}
			b.WriteString(")\n")
		}
		writeFindings(&b, "Log findings", r.Log.Findings)
	}
	if r.Truncated {
		b.WriteString("\nThis report was truncated to stay within its size bound.\n")
	}
	return b.String()
}

func writeFindings(b *strings.Builder, title string, f []Finding) {
	if len(f) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s:\n", title)
	for _, x := range f {
		fmt.Fprintf(b, "  [%s] %s: %s (x%d)\n    %s\n", x.Severity, x.Code, x.Title, x.Count, x.Guidance)
		if x.Detail != "" {
			fmt.Fprintf(b, "    detail: %s\n", x.Detail)
		}
		if x.Evidence != "" {
			fmt.Fprintf(b, "    line %d: %s\n", x.Line, x.Evidence)
		}
	}
}
