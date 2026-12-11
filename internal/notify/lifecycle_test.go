package notify

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// countingOpen returns an opener that records how often the OS sink is opened.
func countingOpen(f *fakeSink, opens *atomic.Int32, fail error) func() (Sink, error) {
	return func() (Sink, error) {
		opens.Add(1)
		if fail != nil {
			return nil, fail
		}
		f.closed.Store(false)
		return f, nil
	}
}

// Opt-out is the default: without Enable the OS sink is never opened, so no
// notification-area icon exists and nothing is submitted.
func TestDisabledByDefaultNeverOpensSink(t *testing.T) {
	var count atomic.Uint64
	var opens atomic.Int32
	f := &fakeSink{sent: make(chan uint64, 4)}
	s := New(count.Load, countingOpen(f, &opens, nil), 5*time.Millisecond)
	count.Add(4)
	time.Sleep(30 * time.Millisecond)
	s.Close()
	if opens.Load() != 0 || len(f.sent) != 0 || s.Status().Enabled || s.Status().Submitted != 0 {
		t.Fatalf("disabled service touched the OS: opens=%d sent=%d %+v", opens.Load(), len(f.sent), s.Status())
	}
}

// Arrivals before enabling are not replayed; enabling twice opens once.
func TestEnableBaselineAndIdempotence(t *testing.T) {
	var count atomic.Uint64
	var opens atomic.Int32
	count.Store(9)
	f := &fakeSink{sent: make(chan uint64, 4)}
	s := New(count.Load, countingOpen(f, &opens, nil), 5*time.Millisecond)
	defer s.Close()
	for i := 0; i < 2; i++ {
		if e := s.Enable(true); e != nil {
			t.Fatal(e)
		}
	}
	if opens.Load() != 1 {
		t.Fatalf("opened %d times", opens.Load())
	}
	time.Sleep(30 * time.Millisecond)
	if len(f.sent) != 0 {
		t.Fatal("pre-enable arrivals replayed")
	}
	count.Add(2)
	select {
	case n := <-f.sent:
		if n != 2 {
			t.Fatal(n)
		}
	case <-time.After(time.Second):
		t.Fatal("missing notification")
	}
}

// A counter that moves backwards (a reopened store) resets the baseline
// without notifying.
func TestCounterResetDoesNotNotify(t *testing.T) {
	var count atomic.Uint64
	count.Store(10)
	f := &fakeSink{sent: make(chan uint64, 4)}
	s := New(count.Load, func() (Sink, error) { return f, nil }, 5*time.Millisecond)
	defer s.Close()
	if e := s.Enable(true); e != nil {
		t.Fatal(e)
	}
	count.Store(3)
	time.Sleep(30 * time.Millisecond)
	if len(f.sent) != 0 {
		t.Fatal("notified on counter reset")
	}
	count.Store(4)
	select {
	case n := <-f.sent:
		if n != 1 {
			t.Fatal(n)
		}
	case <-time.After(time.Second):
		t.Fatal("missing notification after reset")
	}
}

// An OS sink that cannot be opened is reported and leaves notifications off.
func TestOpenFailureReported(t *testing.T) {
	var count atomic.Uint64
	var opens atomic.Int32
	s := New(count.Load, countingOpen(&fakeSink{}, &opens, errors.New("notification area unavailable")), 5*time.Millisecond)
	defer s.Close()
	if e := s.Enable(true); e == nil {
		t.Fatal("open failure not returned")
	}
	if v := s.Status(); v.Enabled || v.LastError != "notification area unavailable" {
		t.Fatal(v)
	}
	if e := s.Enable(false); e != nil {
		t.Fatal(e)
	}
	if v := s.Status(); v.Enabled || v.LastError != "" {
		t.Fatal(v)
	}
}

// Shutdown closes the OS sink (removing the notification-area icon) and
// rejects later preference changes without reopening it.
func TestCloseReleasesSinkAndRejectsEnable(t *testing.T) {
	var count atomic.Uint64
	var opens atomic.Int32
	f := &fakeSink{sent: make(chan uint64, 4)}
	s := New(count.Load, countingOpen(f, &opens, nil), 5*time.Millisecond)
	if e := s.Enable(true); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s.Close() // idempotent
	if !f.closed.Load() || s.Status().Enabled {
		t.Fatalf("sink not released on shutdown: closed=%v %+v", f.closed.Load(), s.Status())
	}
	for _, v := range []bool{true, false} {
		if e := s.Enable(v); e == nil {
			t.Fatal("preference accepted after shutdown")
		}
	}
	count.Add(1)
	time.Sleep(20 * time.Millisecond)
	if opens.Load() != 1 || len(f.sent) != 0 {
		t.Fatal("sink reopened or used after shutdown")
	}
}

// Close cancels a pending Enable that has not been accepted yet: the caller
// gets an error instead of blocking.
func TestCloseUnblocksConcurrentEnable(t *testing.T) {
	var count atomic.Uint64
	release := make(chan struct{})
	f := &fakeSink{sent: make(chan uint64, 1)}
	s := New(count.Load, func() (Sink, error) { <-release; return f, nil }, 5*time.Millisecond)
	first := make(chan error, 1)
	go func() { first <- s.Enable(true) }() // blocks inside open
	time.Sleep(10 * time.Millisecond)
	second := make(chan error, 1)
	go func() { second <- s.Enable(true) }() // waits for the service loop
	time.Sleep(10 * time.Millisecond)
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	close(release)
	<-closed
	if e := <-first; e != nil {
		t.Fatal("accepted enable failed", e)
	}
	select {
	case e := <-second:
		if e == nil && s.Status().Enabled {
			t.Fatal("service enabled after shutdown")
		}
	case <-time.After(time.Second):
		t.Fatal("Enable blocked after shutdown")
	}
	if !f.closed.Load() {
		t.Fatal("sink opened by the accepted enable not released")
	}
}
