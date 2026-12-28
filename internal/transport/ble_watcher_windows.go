//go:build windows

package transport

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/saltosystems/winrt-go"
	winbt "github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth/advertisement"
	"github.com/saltosystems/winrt-go/windows/foundation"
	"github.com/saltosystems/winrt-go/windows/foundation/collections"
	"tinygo.org/x/bluetooth"
)

// scanStopLimit bounds how long a cancelled scan waits for Windows to stop it.
const scanStopLimit = 5 * time.Second

// scanWatcher is one OS discovery. Only one goroutine may use it, and nothing may use it after Close: the OS object
// is freed there, and a call that is still running then crashes the process.
type scanWatcher interface {
	Start() error
	Stop() error
	// Stopped delivers one value when the OS has stopped, with the reason if it was not asked to.
	Stopped() <-chan error
	Close()
}

// watch runs one discovery until ctx is done. Windows can hang in any call, so one goroutine owns the watcher from
// start to end, and watch stops waiting for it after limit. The goroutine then keeps the watcher until Windows
// answers, however long that takes.
//
// This is why the scan of tinygo.org/x/bluetooth is not used: its StopScan has to be called while its Scan may already
// be freeing the same watcher.
func watch(ctx context.Context, open func() (scanWatcher, error), limit time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- runWatcher(ctx, open) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
		//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
		return fmt.Errorf("Bluetooth scan did not stop within %v", limit)
	}
}

func runWatcher(ctx context.Context, open func() (scanWatcher, error)) error {
	w, err := open()
	if err != nil {
		return scanEnded(err)
	}
	defer w.Close()
	if err = w.Start(); err != nil {
		return scanEnded(err)
	}
	select {
	case err = <-w.Stopped():
		if err == nil {
			err = errors.New("watcher stopped")
		}
		return scanEnded(err)
	case <-ctx.Done():
	}
	if err = w.Stop(); err == nil {
		err = <-w.Stopped()
	}
	if err != nil {
		//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
		return fmt.Errorf("Bluetooth scan stop: %w", err)
	}
	return nil
}

func scanEnded(err error) error {
	//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
	return fmt.Errorf("Bluetooth scan ended by the operating system (adapter off or unavailable): %w", err)
}

// winWatcher is an active BluetoothLEAdvertisementWatcher: radios are asked for their scan response, which often holds
// the name.
type winWatcher struct {
	*advertisement.BluetoothLEAdvertisementWatcher
	stopped chan error
	cleanup []func()
}

// openWinWatcher prepares a discovery that reports every packet to found, on threads of Windows.
func openWinWatcher(found func(BLEAdvertisement)) (_ scanWatcher, err error) {
	native, err := advertisement.NewBluetoothLEAdvertisementWatcher()
	if err != nil {
		return nil, err
	}
	w := &winWatcher{BluetoothLEAdvertisementWatcher: native, stopped: make(chan error, 1)}
	w.cleanup = append(w.cleanup, func() { native.Release() })
	defer func() {
		if err != nil {
			w.Close()
		}
	}()
	if err = w.SetScanningMode(advertisement.BluetoothLEScanningModeActive); err != nil {
		return nil, err
	}
	received := watcherHandler(advertisement.SignatureBluetoothLEAdvertisementReceivedEventArgs, func(args unsafe.Pointer) {
		found(readAdvertisement((*advertisement.BluetoothLEAdvertisementReceivedEventArgs)(args)))
	})
	w.cleanup = append(w.cleanup, func() { received.Release() })
	receivedToken, err := w.AddReceived(received)
	if err != nil {
		return nil, err
	}
	w.cleanup = append(w.cleanup, func() { _ = native.RemoveReceived(receivedToken) })

	stopped := watcherHandler(advertisement.SignatureBluetoothLEAdvertisementWatcherStoppedEventArgs, func(args unsafe.Pointer) {
		select {
		case w.stopped <- stopReason((*advertisement.BluetoothLEAdvertisementWatcherStoppedEventArgs)(args)):
		default: // only the first end counts, and a thread of Windows must never wait here
		}
	})
	w.cleanup = append(w.cleanup, func() { stopped.Release() })
	stoppedToken, err := w.AddStopped(stopped)
	if err != nil {
		return nil, err
	}
	w.cleanup = append(w.cleanup, func() { _ = native.RemoveStopped(stoppedToken) })
	return w, nil
}

func (w *winWatcher) Stopped() <-chan error { return w.stopped }

// Close undoes the steps of openWinWatcher, the last one first.
func (w *winWatcher) Close() {
	for i := len(w.cleanup) - 1; i >= 0; i-- {
		w.cleanup[i]()
	}
	w.cleanup = nil
}

// watcherHandler makes the event handler TypedEventHandler<BluetoothLEAdvertisementWatcher, args>; the ID of a generic
// handler is computed from its type arguments.
func watcherHandler(args string, handle func(args unsafe.Pointer)) *foundation.TypedEventHandler {
	id := winrt.ParameterizedInstanceGUID(foundation.GUIDTypedEventHandler, advertisement.SignatureBluetoothLEAdvertisementWatcher, args)
	return foundation.NewTypedEventHandler(ole.NewGUID(id), func(_ *foundation.TypedEventHandler, _, a unsafe.Pointer) { handle(a) })
}

func stopReason(args *advertisement.BluetoothLEAdvertisementWatcherStoppedEventArgs) error {
	code, err := args.GetError()
	if err != nil {
		return fmt.Errorf("reason unknown: %w", err)
	}
	if code != winbt.BluetoothErrorSuccess {
		return fmt.Errorf("error code %d", code) // internal/diagnostics reads the number
	}
	return nil
}

// readAdvertisement copies what MeshBridge uses out of one packet. What cannot be read stays empty; a packet without a
// service of a known firmware is ignored by the scanner.
func readAdvertisement(args *advertisement.BluetoothLEAdvertisementReceivedEventArgs) BLEAdvertisement {
	var out BLEAdvertisement
	if n, err := args.GetBluetoothAddress(); err == nil {
		var mac bluetooth.MAC // little endian
		for i := range mac {
			mac[i] = byte(n >> (8 * i))
		}
		out.Address = mac.String()
	}
	if rssi, err := args.GetRawSignalStrengthInDBm(); err == nil {
		out.RSSI = int(rssi)
	}
	packet, err := args.GetAdvertisement()
	if err != nil || packet == nil {
		return out
	}
	defer packet.Release()
	out.Name, _ = packet.GetLocalName()
	services, err := packet.GetServiceUuids()
	if err != nil || services == nil {
		return out
	}
	defer services.Release()
	n, _ := services.GetSize()
	for i := uint32(0); i < n; i++ {
		if id, ok := guidAt(services, i); ok {
			out.Services = append(out.Services, bluetooth.GUIDToUUID(id).String())
		}
	}
	return out
}

// guidAt reads an element of an IVector<GUID>. IVector.GetAt of winrt-go has room for a pointer only, but Windows
// writes the 16 bytes of the GUID.
func guidAt(v *collections.IVector, i uint32) (id syscall.GUID, ok bool) {
	hr, _, _ := syscall.SyscallN(v.VTable().GetAt, uintptr(unsafe.Pointer(v)), uintptr(i), uintptr(unsafe.Pointer(&id)))
	return id, hr == 0
}
