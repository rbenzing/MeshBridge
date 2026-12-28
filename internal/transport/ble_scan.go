package transport

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxBLEScanResults = 32
	maxBLEScanTime    = 30 * time.Second
	maxBLENameRunes   = 64
)

// BLEScanResult is one radio advertising a supported firmware service.
// Address is an identifier for connecting; do not log it in evidence.
type BLEScanResult struct {
	Address  string `json:"address"`
	Name     string `json:"name"`
	RSSI     int    `json:"rssi"`
	Protocol string `json:"protocol"`
}

// BLEScanStatus is a snapshot of the current or last scan.
type BLEScanStatus struct {
	Running   bool            `json:"running"`
	Cancelled bool            `json:"cancelled"`
	Truncated bool            `json:"truncated"`
	Error     string          `json:"error,omitempty"`
	Results   []BLEScanResult `json:"results"`
}

// BLEScanner runs at most one bounded OS discovery at a time and keeps only
// radios that advertise a Meshtastic or MeshCore service.
type BLEScanner struct {
	backend BLEBackend
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	status  BLEScanStatus
	found   map[string]BLEScanResult
}

func NewBLEScanner(b BLEBackend) *BLEScanner { return &BLEScanner{backend: b} }

var (
	defaultScannerOnce sync.Once
	defaultScanner     *BLEScanner
)

// DefaultBLEScanner is the process-wide scanner for the OS adapter.
func DefaultBLEScanner() *BLEScanner {
	defaultScannerOnce.Do(func() { defaultScanner = NewBLEScanner(DefaultBLEBackend()) })
	return defaultScanner
}

// Start begins a scan lasting d (1–30 s). Previous results are discarded.
func (s *BLEScanner) Start(d time.Duration) error {
	if d < time.Second || d > maxBLEScanTime {
		//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
		return errors.New("Bluetooth scan duration must be 1–30 seconds")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running {
		return ErrBLEScanBusy
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	s.cancel, s.done = cancel, make(chan struct{})
	s.status = BLEScanStatus{Running: true}
	s.found = map[string]BLEScanResult{}
	go s.run(ctx, cancel, s.done)
	return nil
}

func (s *BLEScanner) run(ctx context.Context, cancel context.CancelFunc, done chan struct{}) {
	defer close(done)
	defer cancel()
	err := s.backend.Scan(ctx, s.observe)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Running = false
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		s.status.Cancelled = true
	case err != nil:
		s.status.Error = err.Error()
	case ctx.Err() == nil:
		s.status.Error = "Bluetooth scan ended unexpectedly"
	}
}

// observe takes one packet of any device. Only one that names a supported service adds a radio; later packets of that
// radio, such as the scan response with its name, may come without the service.
func (s *BLEScanner) observe(a BLEAdvertisement) {
	protocol := ""
	for _, u := range a.Services {
		if prof, ok := profileForService(u); ok {
			protocol = prof.protocol
			break
		}
	}
	addr, err := NormalizeBLEAddress(a.Address)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.status.Running {
		return
	}
	prev, seen := s.found[addr]
	if protocol == "" {
		if !seen {
			return
		}
		protocol = prev.Protocol
	}
	if !seen && len(s.found) >= maxBLEScanResults {
		s.status.Truncated = true
		return
	}
	name := cleanName(a.Name)
	if name == "" {
		name = prev.Name
	}
	s.found[addr] = BLEScanResult{Address: addr, Name: name, RSSI: a.RSSI, Protocol: protocol}
}

// Cancel stops a running scan and waits (bounded) for the OS scan to stop.
func (s *BLEScanner) Cancel() BLEScanStatus {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		t := time.NewTimer(10 * time.Second)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
		}
	}
	return s.Status()
}

// Wait blocks until the current scan ends or ctx ends.
func (s *BLEScanner) Wait(ctx context.Context) error {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *BLEScanner) Status() BLEScanStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.status
	out.Results = make([]BLEScanResult, 0, len(s.found))
	for _, r := range s.found {
		out.Results = append(out.Results, r)
	}
	sort.Slice(out.Results, func(i, j int) bool {
		if out.Results[i].RSSI != out.Results[j].RSSI {
			return out.Results[i].RSSI > out.Results[j].RSSI
		}
		return out.Results[i].Address < out.Results[j].Address
	})
	return out
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)
	if r := []rune(strings.TrimSpace(s)); len(r) > maxBLENameRunes {
		return string(r[:maxBLENameRunes])
	}
	return strings.TrimSpace(s)
}
