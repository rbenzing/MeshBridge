package radios

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/diagnostics"
	"github.com/rbenzing/meshbridge/internal/transport"
)

// captureOwner reserves a port in h.owners during a diagnostic capture. It
// does not match idPattern, so it can never be a radio ID.
const captureOwner = "#diagnostic-capture"

// DiagnosticRedactor builds the report redactor: radio IDs and names the hub
// knows are identifiers; the OS user name and host name are always removed.
func (h *Hub) DiagnosticRedactor(include bool) *diagnostics.Redactor {
	var ids []string
	for _, e := range h.entriesCopy() {
		if e.ID != "default" {
			ids = append(ids, e.ID)
		}
	}
	return diagnostics.NewRedactor(diagnostics.RedactOptions{IncludeIdentifiers: include, Identifiers: ids, Private: privateNames()})
}

func privateNames() []string {
	var out []string
	if u, err := user.Current(); err == nil {
		out = append(out, u.Username)
		if _, name, ok := strings.Cut(u.Username, `\`); ok {
			out = append(out, name) // DOMAIN\name on Windows
		}
		if u.HomeDir != "" {
			out = append(out, filepath.Base(u.HomeDir))
		}
	}
	for _, k := range []string{"USERNAME", "USER"} {
		out = append(out, os.Getenv(k))
	}
	if host, err := os.Hostname(); err == nil {
		out = append(out, host)
	}
	return out
}

// reserveCapture refuses a port that a radio session (or another capture)
// owns, and otherwise reserves it so Connect cannot take it mid-capture.
func (h *Hub) reserveCapture(port string) (string, error) {
	k := key(transport.Spec{Kind: "serial", Address: port})
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return "", fmt.Errorf("hub closed")
	}
	for owned, id := range h.owners {
		if owned == k || samePort(owned, k) {
			if id == captureOwner {
				return "", fmt.Errorf("%w (a capture is already running on this port)", diagnostics.ErrPortOwned)
			}
			return "", fmt.Errorf("%w (radio %s)", diagnostics.ErrPortOwned, id)
		}
	}
	h.owners[k] = captureOwner
	return k, nil
}

func (h *Hub) releaseCapture(k string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.owners[k] == captureOwner {
		delete(h.owners, k)
	}
}

// samePort compares two serial keys after resolving symbolic links, so a
// /dev/serial/by-id/ name and its /dev/ttyUSBn target are the same port.
func samePort(a, b string) bool {
	pa, oka := strings.CutPrefix(a, "serial:")
	pb, okb := strings.CutPrefix(b, "serial:")
	if !oka || !okb || runtime.GOOS == "windows" {
		return false
	}
	ra, ea := filepath.EvalSymlinks(pa)
	rb, eb := filepath.EvalSymlinks(pb)
	return ea == nil && eb == nil && ra == rb
}

// DiagnosticCapture reads raw output from a serial port no radio session
// owns, for a bounded time and size, and decodes it. It never writes to the
// port. A failure to open is returned as a classified result, not an error.
func (h *Hub) DiagnosticCapture(ctx context.Context, req diagnostics.CaptureRequest) (diagnostics.CaptureResult, error) {
	req, err := req.Normalize()
	if err != nil {
		return diagnostics.CaptureResult{}, err
	}
	k, err := h.reserveCapture(req.Port)
	if err != nil {
		return diagnostics.CaptureResult{}, err
	}
	defer h.releaseCapture(k)
	red := h.DiagnosticRedactor(req.IncludeIdentifiers)
	res := diagnostics.CaptureResult{Port: req.Port, Baud: req.Baud, Notes: append([]string(nil), diagnostics.CaptureNotes...)}
	octx, cancel := context.WithTimeout(ctx, transport.OpenTimeout("serial"))
	link, err := h.dial(octx, transport.Spec{Kind: "serial", Address: req.Port, Baud: req.Baud, Protocol: "raw"})
	cancel()
	if err != nil {
		c := diagnostics.Classify(err, red)
		res.Connection = &c
		return res, nil
	}
	res.Opened = true
	d := time.Duration(req.Seconds) * time.Second
	cctx, stop := context.WithTimeout(ctx, d+time.Second)
	defer stop()
	// Close the link shortly after the deadline so a read blocked in the OS
	// returns (the serial links bound each read at about 100 ms).
	closer := context.AfterFunc(cctx, func() { link.Close() })
	start := time.Now()
	data, ended, rerr := diagnostics.Capture(cctx, readOnly{link}, d, req.MaxBytes)
	res.Millis = time.Since(start).Milliseconds()
	closer()
	link.Close()
	if ctx.Err() != nil {
		ended = "cancelled"
	}
	res.Ended, res.Bytes = ended, len(data)
	if rerr != nil {
		c := diagnostics.Classify(rerr, red)
		res.Connection = &c
	}
	decoded := diagnostics.Decode(data, diagnostics.DecodeOptions{Redactor: red, Window: time.Since(start)})
	clear(data)
	res.Decoded = &decoded
	return res, nil
}

// readOnly exposes only Read, so the capture cannot write to the radio.
type readOnly struct{ r io.Reader }

func (o readOnly) Read(p []byte) (int, error) { return o.r.Read(p) }

// DiagnosticRadios describes every radio session for a report. An entry
// whose lock is held by a long operation is reported as busy rather than
// waiting for it.
func (h *Hub) DiagnosticRadios() []diagnostics.RadioInput {
	out := []diagnostics.RadioInput{}
	for _, e := range h.entriesCopy() {
		in := diagnostics.RadioInput{ID: e.ID}
		snap := e.Manager.Snapshot(0)
		in.Connected, in.Ready = snap.Connected, snap.Ready
		for _, ev := range snap.Events {
			if ev.Kind == "system" {
				in.Events = append(in.Events, ev.Text)
			}
		}
		if e.mu.TryLock() {
			if e.removed {
				e.mu.Unlock()
				continue
			}
			in.Kind, in.Protocol, in.Address = e.spec.Kind, e.spec.Protocol, e.spec.Address
			in.LastError = e.lastError
			in.Retrying = e.desired && !snap.Connected && e.auto
			e.mu.Unlock()
		} else {
			in.Busy = true
			in.Kind, in.Protocol, in.Address = snap.Spec.Kind, snap.Spec.Protocol, snap.Spec.Address
		}
		if snap.Connected && snap.Ready {
			if r, err := e.Manager.ConfigurationReport(); err == nil {
				in.Firmware, in.Model = r.Firmware, r.Model
				if r.CoreDevice != nil {
					in.Firmware, in.Model = r.CoreDevice.Firmware, r.CoreDevice.Model
				}
			}
		}
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// DiagnosticReport combines radio state, the environment check and an
// optional pasted log into one redacted report.
func (h *Hub) DiagnosticReport(ctx context.Context, req diagnostics.ReportRequest, version string, env diagnostics.EnvironmentOptions) diagnostics.Report {
	red := h.DiagnosticRedactor(req.IncludeIdentifiers)
	env.Redactor, env.BluetoothProbe = red, req.BluetoothProbe
	in := diagnostics.ReportInput{Version: version, Radios: h.DiagnosticRadios(), Environment: diagnostics.CollectEnvironment(ctx, env), Redactor: red, Now: time.Now()}
	if strings.TrimSpace(req.Text) != "" {
		l := diagnostics.Decode([]byte(req.Text), diagnostics.DecodeOptions{Redactor: red})
		in.Log = &l
	}
	return diagnostics.BuildReport(in)
}
