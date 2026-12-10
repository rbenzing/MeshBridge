//go:build !windows

package transport

import "context"

// Native BLE is implemented for Windows only. The pinned
// tinygo.org/x/bluetooth macOS backend requires cgo (CoreBluetooth via cbgo)
// and app entitlements; its Linux (BlueZ) backend exposes no characteristic
// properties, so the profile cannot be verified fail-closed. Native BLE
// therefore reports ErrBLEUnsupported here; serial and TCP still work.
type unsupportedBLE struct{}

func DefaultBLEBackend() BLEBackend { return unsupportedBLE{} }

func (unsupportedBLE) Scan(context.Context, func(BLEAdvertisement)) error { return ErrBLEUnsupported }
func (unsupportedBLE) Connect(context.Context, string) (GATTDevice, error) {
	return nil, ErrBLEUnsupported
}
