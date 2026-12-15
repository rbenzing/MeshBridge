//go:build windows

package transport

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"
)

// winBLE is the Windows WinRT central from tinygo.org/x/bluetooth (pinned in
// go.mod; decision record in docs/BLE.md). The library keeps one process-wide
// adapter with a single connection-state handler, so this backend is a
// singleton that routes link-loss events to the devices it opened.
type winBLE struct {
	adapter *bluetooth.Adapter
	mu      sync.Mutex // guards enabled
	enabled bool
	scanMu  sync.Mutex // the library supports one scan at a time
	devMu   sync.Mutex
	devices map[bluetooth.MAC]map[*winDevice]struct{}
}

var (
	winBackendOnce sync.Once
	winBackend     *winBLE
)

func DefaultBLEBackend() BLEBackend {
	winBackendOnce.Do(func() {
		winBackend = &winBLE{adapter: bluetooth.DefaultAdapter, devices: map[bluetooth.MAC]map[*winDevice]struct{}{}}
	})
	return winBackend
}

// enable initialises the Windows Runtime multithreaded apartment on a
// dedicated OS thread that stays alive, so every other goroutine's thread is
// in the implicit MTA that the WinRT Bluetooth calls require.
func (b *winBLE) enable() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.enabled {
		return nil
	}
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		err := b.adapter.Enable()
		if c, ok := err.(interface{ Code() uintptr }); ok && c.Code() == 1 {
			err = nil // S_FALSE: this thread was already in the MTA
		}
		errc <- err
		if err != nil {
			runtime.UnlockOSThread()
			return
		}
		select {} // keep the MTA thread alive for the process lifetime
	}()
	if err := <-errc; err != nil {
		return fmt.Errorf("enable Bluetooth: %w", err)
	}
	b.adapter.SetConnectionStateHandler(b.onConnection)
	b.enabled = true
	return nil
}

func (b *winBLE) onConnection(d bluetooth.Device, state bluetooth.ConnectionState) {
	if state.Connected {
		return
	}
	b.devMu.Lock()
	defer b.devMu.Unlock()
	for w := range b.devices[d.Address.MAC] {
		go w.checkLink() // the handler is shared by every device with this address
	}
}

func (b *winBLE) Scan(ctx context.Context, found func(BLEAdvertisement)) error {
	if err := b.enable(); err != nil {
		return err
	}
	if !b.scanMu.TryLock() {
		return ErrBLEScanBusy
	}
	defer b.scanMu.Unlock()
	done := make(chan error, 1)
	go func() {
		done <- b.adapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
			if ctx.Err() != nil {
				return
			}
			a := BLEAdvertisement{Address: r.Address.MAC.String(), Name: r.LocalName(), RSSI: int(r.RSSI)}
			for _, u := range r.ServiceUUIDs() {
				a.Services = append(a.Services, u.String())
			}
			found(a)
		})
	}()
	select {
	case err := <-done:
		if err == nil {
			err = errors.New("watcher stopped")
		}
		//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
		return fmt.Errorf("Bluetooth scan ended by the operating system (adapter off or unavailable): %w", err)
	case <-ctx.Done():
	}
	// The library publishes its watcher without synchronisation, so a stop
	// request can arrive before the watcher starts. Repeat until Scan returns.
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	limit := time.NewTimer(5 * time.Second)
	defer limit.Stop()
	for {
		_ = b.adapter.StopScan()
		select {
		case err := <-done:
			if err != nil {
				//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
				return fmt.Errorf("Bluetooth scan stop: %w", err)
			}
			return nil
		case <-tick.C:
		case <-limit.C:
			//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
			return errors.New("Bluetooth scan did not stop within 5 seconds")
		}
	}
}

func (b *winBLE) Connect(ctx context.Context, address string) (GATTDevice, error) {
	if err := b.enable(); err != nil {
		return nil, err
	}
	mac, err := bluetooth.ParseMAC(address)
	if err != nil {
		return nil, err
	}
	var params bluetooth.ConnectionParams
	if dl, ok := ctx.Deadline(); ok {
		params.ConnectionTimeout = bluetooth.NewDuration(min(max(time.Until(dl), time.Second), 40*time.Second))
	}
	type result struct {
		d   bluetooth.Device
		err error
	}
	ch := make(chan result, 1)
	go func() {
		d, e := b.adapter.Connect(bluetooth.Address{MACAddress: bluetooth.MACAddress{MAC: mac}}, params)
		ch <- result{d, e}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, classifyWinBLE(r.err)
		}
		return b.track(r.d, mac), nil
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.err == nil {
				_ = r.d.Disconnect() // completed after the caller gave up
			}
		}()
		return nil, ctx.Err()
	}
}

func (b *winBLE) track(d bluetooth.Device, mac bluetooth.MAC) *winDevice {
	w := &winDevice{b: b, dev: d, mac: mac, gone: make(chan struct{})}
	b.devMu.Lock()
	if b.devices[mac] == nil {
		b.devices[mac] = map[*winDevice]struct{}{}
	}
	b.devices[mac][w] = struct{}{}
	b.devMu.Unlock()
	go w.checkLink() // a drop before registration has no event left to deliver
	return w
}

type winDevice struct {
	b        *winBLE
	dev      bluetooth.Device
	mac      bluetooth.MAC
	gone     chan struct{}
	goneOnce sync.Once
	close    sync.Once
	mu       sync.Mutex
	mtuChar  *bluetooth.DeviceCharacteristic
}

func (w *winDevice) checkLink() {
	if ok, err := w.dev.Connected(); err != nil || !ok {
		w.goneOnce.Do(func() { close(w.gone) })
	}
}

func (w *winDevice) Disconnected() <-chan struct{} { return w.gone }

func (w *winDevice) Close() error {
	var err error
	w.close.Do(func() {
		w.b.devMu.Lock()
		delete(w.b.devices[w.mac], w)
		if len(w.b.devices[w.mac]) == 0 {
			delete(w.b.devices, w.mac)
		}
		w.b.devMu.Unlock()
		err = w.dev.Disconnect()
		w.goneOnce.Do(func() { close(w.gone) })
	})
	return err
}

func (w *winDevice) Characteristics(service string, uuids []string) ([]GATTCharacteristic, error) {
	su, err := bluetooth.ParseUUID(service)
	if err != nil {
		return nil, err
	}
	want := make([]bluetooth.UUID, len(uuids))
	for i, s := range uuids {
		if want[i], err = bluetooth.ParseUUID(s); err != nil {
			return nil, err
		}
	}
	svcs, err := w.dev.DiscoverServices([]bluetooth.UUID{su})
	if errors.Is(err, bluetooth.ErrServiceNotFound) {
		return nil, ErrGATTServiceMissing
	}
	if err != nil {
		return nil, classifyWinBLE(err)
	}
	chars, err := svcs[0].DiscoverCharacteristics(want)
	if errors.Is(err, bluetooth.ErrCharacteristicNotFound) {
		return nil, ErrGATTCharMissing
	}
	if err != nil {
		return nil, classifyWinBLE(err)
	}
	out := make([]GATTCharacteristic, len(chars))
	for i := range chars {
		out[i] = winChar{chars[i]}
	}
	w.mu.Lock()
	w.mtuChar = &chars[0]
	w.mu.Unlock()
	return out, nil
}

// MTU is the GATT session's negotiated maximum PDU size (ATT MTU).
func (w *winDevice) MTU() (int, error) {
	w.mu.Lock()
	c := w.mtuChar
	w.mu.Unlock()
	if c == nil {
		return 0, errors.New("characteristics not discovered")
	}
	m, err := c.GetMTU()
	return int(m), err
}

type winChar struct {
	c bluetooth.DeviceCharacteristic
}

func (c winChar) Properties() GATTProperty { return convertWinProperties(c.c.Properties()) }

// WinRT GattCharacteristicProperties use the Bluetooth Core property bits.
func convertWinProperties(p uint32) GATTProperty {
	var out GATTProperty
	for bit, prop := range map[uint32]GATTProperty{0x02: PropRead, 0x04: PropWriteNoResponse, 0x08: PropWrite, 0x10: PropNotify, 0x20: PropIndicate} {
		if p&bit != 0 {
			out |= prop
		}
	}
	return out
}

func (c winChar) Read(p []byte) (int, error) {
	n, err := c.c.Read(p)
	return n, classifyWinBLE(err)
}

func (c winChar) Write(p []byte, withResponse bool) error {
	var err error
	if withResponse {
		_, err = c.c.Write(p)
	} else {
		_, err = c.c.WriteWithoutResponse(p)
	}
	return classifyWinBLE(err)
}

func (c winChar) Subscribe(fn func([]byte)) error { return classifyWinBLE(c.c.EnableNotifications(fn)) }

// attHResult matches how tinygo.org/x/bluetooth v0.17.0 adapter_windows.go
// (hresultToError) reports a failed WinRT operation with an ATT error.
var attHResult = regexp.MustCompile(`Bluetooth ATT error \(code 0x([0-9A-Fa-f]{4})\)`)

// classifyWinBLE marks ATT authentication/encryption failures (Core spec
// Vol 3 Part F 3.4.1.1: 0x05, 0x08, 0x0C, 0x0F) as ErrBLEPairingRequired.
func classifyWinBLE(err error) error {
	if err == nil {
		return nil
	}
	code := -1
	var att bluetooth.AttributeProtocolError
	if errors.As(err, &att) {
		code = int(att)
	} else if m := attHResult.FindStringSubmatch(err.Error()); m != nil {
		v, _ := strconv.ParseUint(m[1], 16, 16)
		code = int(v)
	}
	switch code {
	case 0x05, 0x08, 0x0C, 0x0F:
		return fmt.Errorf("%w (%v)", ErrBLEPairingRequired, err)
	}
	return err
}
