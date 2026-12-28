package transport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func waitScan(t *testing.T, s *BLEScanner) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestBLEScannerFiltersAndBoundsResults(t *testing.T) {
	mtSvc, mcSvc := gattProfiles["meshtastic"].service, gattProfiles["meshcore"].service
	ads := []BLEAdvertisement{
		{Address: "01:23:45:67:89:aa", Name: "Mesh\x00A", RSSI: -70, Services: []string{"0000180f-0000-1000-8000-00805f9b34fb", mtSvc}},
		{Address: "01:23:45:67:89:AA", Name: "", RSSI: -60, Services: []string{mtSvc}}, // scan response without name
		{Address: "01:23:45:67:89:BB", Name: strings.Repeat("n", 100), RSSI: -80, Services: []string{strings.ToUpper(mcSvc)}},
		{Address: "01:23:45:67:89:CC", Name: "headphones", RSSI: -40, Services: []string{"0000110b-0000-1000-8000-00805f9b34fb"}},
		{Address: "not-an-address", Name: "bad", RSSI: -40, Services: []string{mtSvc}},
	}
	s := NewBLEScanner(&fakeBackend{ads: ads})
	if err := s.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	waitScan(t, s)
	st := s.Status()
	if st.Running || st.Cancelled || st.Error != "" || st.Truncated || len(st.Results) != 2 {
		t.Fatalf("%+v", st)
	}
	a, b := st.Results[0], st.Results[1]
	if a.Address != "01:23:45:67:89:AA" || a.Name != "MeshA" || a.RSSI != -60 || a.Protocol != "meshtastic" {
		t.Fatalf("merged result %+v", a)
	}
	if b.Protocol != "meshcore" || len([]rune(b.Name)) != maxBLENameRunes {
		t.Fatalf("meshcore result %+v", b)
	}

	many := []BLEAdvertisement{}
	for i := 0; i < maxBLEScanResults+5; i++ {
		many = append(many, BLEAdvertisement{Address: fmt.Sprintf("01:23:45:67:%02X:%02X", i/256, i%256), RSSI: -50, Services: []string{mcSvc}})
	}
	s = NewBLEScanner(&fakeBackend{ads: many})
	if err := s.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	waitScan(t, s)
	if st = s.Status(); len(st.Results) != maxBLEScanResults || !st.Truncated {
		t.Fatalf("results %d truncated %v", len(st.Results), st.Truncated)
	}
}

// Windows reports a scan response as a packet of its own, with the name but usually without the service.
func TestBLEScannerTakesTheNameFromTheScanResponse(t *testing.T) {
	mcSvc := gattProfiles["meshcore"].service
	s := NewBLEScanner(&fakeBackend{ads: []BLEAdvertisement{
		{Address: "01:23:45:67:89:BB", Name: "somebody's watch", RSSI: -40},
		{Address: "01:23:45:67:89:AA", RSSI: -70, Services: []string{mcSvc}},
		{Address: "01:23:45:67:89:AA", Name: "MeshCore-1", RSSI: -65},
		{Address: "01:23:45:67:89:AA", RSSI: -60, Services: []string{mcSvc}},
	}})
	if err := s.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	waitScan(t, s)
	want := BLEScanResult{Address: "01:23:45:67:89:AA", Name: "MeshCore-1", RSSI: -60, Protocol: "meshcore"}
	if st := s.Status(); len(st.Results) != 1 || st.Results[0] != want {
		t.Fatalf("%+v", st.Results)
	}
}

func TestBLEScannerCancelBusyAndErrors(t *testing.T) {
	b := &fakeBackend{}
	s := NewBLEScanner(b)
	for _, d := range []time.Duration{0, 500 * time.Millisecond, 31 * time.Second} {
		if err := s.Start(d); err == nil {
			t.Fatalf("accepted duration %v", d)
		}
	}
	if err := s.Start(20 * time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(time.Second); !errors.Is(err, ErrBLEScanBusy) {
		t.Fatalf("second scan got %v", err)
	}
	start := time.Now()
	st := s.Cancel()
	if st.Running || !st.Cancelled || st.Error != "" || time.Since(start) > time.Second {
		t.Fatalf("cancel %+v after %v", st, time.Since(start))
	}
	// A cancelled scan releases the scanner for the next one.
	if err := s.Start(time.Second); err != nil {
		t.Fatal(err)
	}
	waitScan(t, s)
	if st = s.Status(); st.Cancelled || st.Error != "" || b.scans.Load() != 2 {
		t.Fatalf("%+v scans %d", st, b.scans.Load())
	}
	s.Cancel() // idle cancel is harmless

	s = NewBLEScanner(&fakeBackend{scanErr: errors.New("radio off")})
	if err := s.Start(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	waitScan(t, s)
	if st = s.Status(); st.Running || !strings.Contains(st.Error, "radio off") {
		t.Fatalf("%+v", st)
	}
	s = NewBLEScanner(&fakeBackend{scanErr: ErrBLEUnsupported})
	_ = s.Start(time.Second)
	waitScan(t, s)
	if st = s.Status(); st.Error != ErrBLEUnsupported.Error() {
		t.Fatalf("%+v", st)
	}
}
