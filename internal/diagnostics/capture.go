package diagnostics

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

// Capture bounds. The whole capture route (open ≤ 8 s plus capture) stays
// within the desktop bridge's 30 s default, so it is not a long route.
const (
	DefaultCaptureSeconds = 8
	MaxCaptureSeconds     = 15
	DefaultCaptureBytes   = 32 << 10
	MaxCaptureBytes       = 64 << 10
	DefaultCaptureBaud    = 115200
	MaxPortNameBytes      = 128
)

// CaptureBauds are the rates the existing serial open accepts
// (internal/transport/serial.go:13-16). ESP32-family ROM logs and the
// Meshtastic and MeshCore consoles use 115200; 74880 (ESP8266 and 26 MHz
// crystal boot ROMs) is not supported by the serial open.
var CaptureBauds = []int{9600, 19200, 38400, 57600, 115200, 230400}

// CaptureRequest asks for a read-only capture of a serial port that no radio
// session owns. Opening a port may reset the board (see docs/DIAGNOSTICS.md),
// so Confirm must be true.
type CaptureRequest struct {
	Port               string `json:"port"`
	Baud               int    `json:"baud"`
	Seconds            int    `json:"seconds"`
	MaxBytes           int    `json:"maxBytes"`
	Confirm            bool   `json:"confirm"`
	IncludeIdentifiers bool   `json:"includeIdentifiers"`
}

// Normalize applies defaults and validates the bounds.
func (r CaptureRequest) Normalize() (CaptureRequest, error) {
	r.Port = strings.TrimSpace(r.Port)
	if r.Port == "" {
		return r, errors.New("select a serial port to capture")
	}
	if len(r.Port) > MaxPortNameBytes {
		return r, errors.New("port name too long")
	}
	if !r.Confirm {
		return r, ErrConfirmRequired
	}
	if r.Baud == 0 {
		r.Baud = DefaultCaptureBaud
	}
	ok := false
	for _, b := range CaptureBauds {
		ok = ok || b == r.Baud
	}
	if !ok {
		return r, errors.New("unsupported capture baud rate; use 115200 for ESP32 boot logs")
	}
	if r.Seconds == 0 {
		r.Seconds = DefaultCaptureSeconds
	}
	if r.Seconds < 1 || r.Seconds > MaxCaptureSeconds {
		return r, errors.New("capture duration must be 1–15 seconds")
	}
	if r.MaxBytes == 0 {
		r.MaxBytes = DefaultCaptureBytes
	}
	if r.MaxBytes < 1 || r.MaxBytes > MaxCaptureBytes {
		return r, errors.New("capture size must be 1–65536 bytes")
	}
	return r, nil
}

// CaptureResult reports one capture. When the port could not be opened,
// Opened is false and Connection classifies the error.
type CaptureResult struct {
	Port       string          `json:"port"`
	Baud       int             `json:"baud"`
	Opened     bool            `json:"opened"`
	Ended      string          `json:"ended,omitempty"` // time, size, closed, cancelled, error
	Millis     int64           `json:"millis"`
	Bytes      int             `json:"bytes"`
	Connection *Classification `json:"connection,omitempty"`
	Decoded    *Result         `json:"decoded,omitempty"`
	Notes      []string        `json:"notes"`
}

// CaptureNotes are shown with every capture result.
var CaptureNotes = []string{
	"Capture is read-only: MeshBridge never writes to the port.",
	"Opening a serial port can restart ESP32 boards whose USB adapter drives the reset pin from DTR/RTS; a power-on or USB reset line at the start of the log may have been caused by the capture itself.",
}

// Capture reads from r until d elapses, max bytes arrive, the reader ends or
// ctx ends. r receives no writes. A reader that returns (0, nil) is polled
// every 10 ms (the Linux serial link is non-blocking).
func Capture(ctx context.Context, r io.Reader, d time.Duration, max int) (data []byte, ended string, err error) {
	deadline := time.Now().Add(d)
	buf := make([]byte, 4096)
	poll := time.NewTimer(0)
	defer poll.Stop()
	<-poll.C
	for {
		if ctx.Err() != nil {
			return data, "cancelled", nil
		}
		if !time.Now().Before(deadline) {
			return data, "time", nil
		}
		want := min(len(buf), max-len(data))
		n, e := r.Read(buf[:want])
		data = append(data, buf[:n]...)
		if len(data) >= max {
			return data, "size", nil
		}
		if e != nil {
			if ctx.Err() != nil {
				return data, "cancelled", nil
			}
			if !time.Now().Before(deadline) {
				return data, "time", nil // the link was closed at the deadline
			}
			if errors.Is(e, io.EOF) || errors.Is(e, io.ErrClosedPipe) {
				return data, "closed", nil
			}
			return data, "error", e
		}
		if n == 0 {
			poll.Reset(10 * time.Millisecond)
			select {
			case <-ctx.Done():
			case <-poll.C:
			}
		}
	}
}
