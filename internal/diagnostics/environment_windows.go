//go:build windows

package diagnostics

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"time"
)

// pnpQuery lists present COM ports, Bluetooth-class devices and USB devices
// (so a bridge chip without a driver, which has no Ports class yet, is seen).
// It uses the same read-only CIM query approach as transport.Discover
// (internal/transport/serial_windows.go:117) with the status fields added.
const pnpQuery = `Get-CimInstance Win32_PnPEntity -Filter "PNPClass='Ports' OR PNPClass='Bluetooth' OR PNPDeviceID LIKE 'USB%'" | Select-Object Name,PNPDeviceID,PNPClass,Status,ConfigManagerErrorCode,Service | ConvertTo-Json -Compress`

const maxPnPOutput = 4 << 20

func platformDevices(ctx context.Context) ([]SerialAdapter, []BluetoothAdapter, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", pnpQuery)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, false, err
	}
	if err = cmd.Start(); err != nil {
		return nil, nil, false, err
	}
	raw, rerr := io.ReadAll(io.LimitReader(out, maxPnPOutput+1))
	werr := cmd.Wait()
	if rerr != nil {
		return nil, nil, false, rerr
	}
	if werr != nil {
		return nil, nil, false, werr
	}
	if len(raw) > maxPnPOutput {
		return nil, nil, false, errors.New("device list too large")
	}
	serial, bt, err := parsePnP(raw)
	if err != nil {
		return nil, nil, false, err
	}
	return serial, bt, true, nil
}
