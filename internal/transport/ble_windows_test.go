//go:build windows

package transport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"tinygo.org/x/bluetooth"
)

func TestClassifyWinBLEPairingStates(t *testing.T) {
	for _, code := range []bluetooth.AttributeProtocolError{0x05, 0x08, 0x0C, 0x0F} {
		if err := classifyWinBLE(fmt.Errorf("read failed: %w", code)); !errors.Is(err, ErrBLEPairingRequired) {
			t.Fatalf("ATT 0x%02X not classified: %v", uint8(code), err)
		}
		// adapter_windows.go hresultToError text for FACILITY_BLUETOOTH_ATT.
		if err := classifyWinBLE(fmt.Errorf("async operation failed with status 3: Bluetooth ATT error (code 0x%04X)", uint8(code))); !errors.Is(err, ErrBLEPairingRequired) {
			t.Fatalf("HRESULT ATT 0x%02X not classified: %v", uint8(code), err)
		}
	}
	for _, err := range []error{bluetooth.AttributeProtocolError(0x03), errors.New("Bluetooth ATT error (code 0x000E)"), errors.New("bluetooth: write failed")} {
		if errors.Is(classifyWinBLE(err), ErrBLEPairingRequired) {
			t.Fatalf("misclassified %v", err)
		}
	}
	if classifyWinBLE(nil) != nil {
		t.Fatal("nil")
	}
}

func TestWinCharPropertyBits(t *testing.T) {
	// Bit values of WinRT GattCharacteristicProperties (Bluetooth Core spec).
	want := map[uint32]GATTProperty{0x02: PropRead, 0x04: PropWriteNoResponse, 0x08: PropWrite, 0x10: PropNotify, 0x20: PropIndicate}
	for bit, prop := range want {
		if got := convertWinProperties(bit); got != prop {
			t.Fatalf("bit 0x%02X -> %v", bit, got)
		}
	}
	if convertWinProperties(0x01|0x40|0x80) != 0 {
		t.Fatal("unrelated bits mapped")
	}
}

// TestLiveAdapterScanAndCancel exercises the real Windows Bluetooth adapter.
// Evidence reports counts only: no names or addresses are printed.
func TestLiveAdapterScanAndCancel(t *testing.T) {
	if os.Getenv("MESHBRIDGE_BLE_LIVE") != "1" {
		t.Skip("set MESHBRIDGE_BLE_LIVE=1 to scan with the real Bluetooth adapter")
	}
	backend := DefaultBLEBackend()

	// 1. A bounded raw OS scan ends cleanly when its context expires.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	seen, mesh, reports := map[string]bool{}, map[string]bool{}, 0
	start := time.Now()
	err := backend.Scan(ctx, func(a BLEAdvertisement) {
		reports++
		seen[a.Address] = true
		for _, u := range a.Services {
			if _, ok := profileForService(u); ok {
				mesh[a.Address] = true
			}
		}
	})
	stopped := time.Since(start)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if stopped > 10*time.Second {
		t.Fatalf("scan stopped after %v", stopped)
	}
	t.Logf("raw scan: duration=%v reports=%d distinct_devices=%d mesh_service_devices=%d", stopped.Round(time.Millisecond), reports, len(seen), len(mesh))

	// 2. The scanner is cancelled mid-scan and stops promptly.
	s := NewBLEScanner(backend)
	if err := s.Start(8 * time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	cancelAt := time.Now()
	st := s.Cancel()
	latency := time.Since(cancelAt)
	if st.Running || !st.Cancelled || st.Error != "" {
		t.Fatalf("cancel status running=%v cancelled=%v error=%q", st.Running, st.Cancelled, st.Error)
	}
	if latency > 2*time.Second {
		t.Fatalf("cancel took %v", latency)
	}
	t.Logf("scanner cancel: latency=%v mesh_results=%d truncated=%v", latency.Round(time.Millisecond), len(st.Results), st.Truncated)

	// 3. Cancellation immediately after start (before the OS watcher runs)
	//    still stops, and the adapter is reusable afterwards.
	for i := 0; i < 3; i++ {
		if err := s.Start(5 * time.Second); err != nil {
			t.Fatal(err)
		}
		if st = s.Cancel(); st.Running || !st.Cancelled || st.Error != "" {
			t.Fatalf("immediate cancel %d: running=%v cancelled=%v error=%q", i, st.Running, st.Cancelled, st.Error)
		}
	}
	if err := s.Start(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	wctx, wcancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer wcancel()
	if err := s.Wait(wctx); err != nil {
		t.Fatal(err)
	}
	if st = s.Status(); st.Running || st.Cancelled || st.Error != "" {
		t.Fatalf("completed scan running=%v cancelled=%v error=%q", st.Running, st.Cancelled, st.Error)
	}
	t.Logf("post-cancel scan completed: mesh_results=%d", len(st.Results))
}

// TestLiveScanStopsAtAnyMoment stops real scans while Windows starts, ends or frees them. Until 0.6.40 this crashed the
// process. It needs no adapter: without one, or with Bluetooth switched off, scans end by themselves within
// milliseconds, which is when a stop is most likely to meet a watcher that is being freed.
func TestLiveScanStopsAtAnyMoment(t *testing.T) {
	if os.Getenv("MESHBRIDGE_BLE_LIVE") != "1" {
		t.Skip("set MESHBRIDGE_BLE_LIVE=1 to scan with the real Bluetooth adapter")
	}
	s := NewBLEScanner(DefaultBLEBackend())
	cancelled, ended := 0, 0
	for i := 0; i < 400; i++ {
		if err := s.Start(5 * time.Second); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i%40) * 2 * time.Millisecond)
		st := s.Cancel()
		if st.Running {
			t.Fatalf("round %d: still running after Cancel", i)
		}
		if st.Cancelled {
			cancelled++
		} else {
			ended++
		}
	}
	t.Logf("cancelled=%d ended by Windows=%d", cancelled, ended)
}
