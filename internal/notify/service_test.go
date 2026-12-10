package notify

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSink struct {
	sent   chan uint64
	fail   bool
	closed atomic.Bool
}

func (f *fakeSink) Show(n uint64) error {
	if f.fail {
		return errors.New("OS unavailable")
	}
	f.sent <- n
	return nil
}
func (f *fakeSink) Pump()  {}
func (f *fakeSink) Close() { f.closed.Store(true) }
func TestOptInCoalesceAndDisable(t *testing.T) {
	var count atomic.Uint64
	count.Store(5)
	f := &fakeSink{sent: make(chan uint64, 10)}
	s := New(count.Load, func() (Sink, error) { return f, nil }, 10*time.Millisecond)
	defer s.Close()
	if e := s.Enable(true); e != nil {
		t.Fatal(e)
	}
	count.Add(3)
	select {
	case n := <-f.sent:
		if n != 3 {
			t.Fatal(n)
		}
	case <-time.After(time.Second):
		t.Fatal("missing notification")
	}
	if e := s.Enable(false); e != nil {
		t.Fatal(e)
	}
	count.Add(10)
	select {
	case <-f.sent:
		t.Fatal("notified after disable")
	case <-time.After(30 * time.Millisecond):
	}
	if s.Status().Enabled || s.Status().Submitted != 3 || !f.closed.Load() {
		t.Fatal(s.Status())
	}
}
func TestNotificationFailureDisables(t *testing.T) {
	var count atomic.Uint64
	f := &fakeSink{fail: true}
	s := New(count.Load, func() (Sink, error) { return f, nil }, 5*time.Millisecond)
	defer s.Close()
	if e := s.Enable(true); e != nil {
		t.Fatal(e)
	}
	count.Add(1)
	end := time.Now().Add(time.Second)
	for s.Status().Enabled && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	if s.Status().Enabled || s.Status().LastError == "" || !f.closed.Load() {
		t.Fatal(s.Status())
	}
}
