//go:build !windows && !linux

package diagnostics

import (
	"context"

	"github.com/rbenzing/meshbridge/internal/transport"
)

func platformDevices(ctx context.Context) ([]SerialAdapter, []BluetoothAdapter, bool, error) {
	devs, err := transport.Discover(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	out := []SerialAdapter{}
	for _, d := range devs {
		out = append(out, SerialAdapter{Port: d.Address, Name: d.Name, VID: d.VID, PID: d.PID, Bridge: Bridge(d.VID, d.PID, "")})
	}
	return out, nil, false, nil
}
