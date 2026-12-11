package transport

import (
	"context"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"io"
	"net"
	"time"
)

type Spec struct {
	Kind     string `json:"kind"`
	Address  string `json:"address"`
	Baud     int    `json:"baud"`
	Protocol string `json:"protocol"`
}
type Device struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	VID     string `json:"vid,omitempty"`
	PID     string `json:"pid,omitempty"`
}
type Link interface{ io.ReadWriteCloser }

// OpenTimeout bounds one connection attempt. A native BLE open includes the
// OS link, uncached GATT discovery and the notification subscription.
func OpenTimeout(kind string) time.Duration {
	if kind == KindNativeBLE {
		return 20 * time.Second
	}
	return 8 * time.Second
}

func Open(ctx context.Context, s Spec) (Link, error) {
	switch s.Kind {
	case "serial":
		return OpenSerial(ctx, s)
	case KindNativeBLE:
		return OpenNativeBLE(ctx, DefaultBLEBackend(), s)
	case "tcp":
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", s.Address)
	case "simulator":
		if s.Protocol == "meshcore" {
			return meshcore.Simulate(), nil
		}
		if s.Protocol == "meshtastic" {
			return meshtastic.SimulateAt(s.Address)
		}
		a, b := net.Pipe()
		go func() { defer b.Close(); _, _ = io.Copy(b, b) }()
		return a, nil
	default:
		return nil, fmt.Errorf("unsupported transport %q", s.Kind)
	}
}
