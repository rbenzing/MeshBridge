//go:build windows

package transport

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeWatcher records how the scan treats the OS object. In the real one, closing it during a call crashes the process.
type fakeWatcher struct {
	startErr, stopErr error
	stopped           chan error
	holdStop          chan struct{} // when set, Stop blocks until it is closed
	inStop            atomic.Bool
	starts, stops     atomic.Int32
	closes            atomic.Int32
	closedInStop      atomic.Bool
}

func newFakeWatcher() *fakeWatcher { return &fakeWatcher{stopped: make(chan error, 1)} }

func (w *fakeWatcher) Start() error { w.starts.Add(1); return w.startErr }
func (w *fakeWatcher) Stop() error {
	w.inStop.Store(true)
	defer w.inStop.Store(false)
	w.stops.Add(1)
	if w.holdStop != nil {
		<-w.holdStop
	}
	if w.stopErr == nil {
		w.stopped <- nil
	}
	return w.stopErr
}
func (w *fakeWatcher) Stopped() <-chan error { return w.stopped }
func (w *fakeWatcher) Close() {
	if w.inStop.Load() {
		w.closedInStop.Store(true)
	}
	w.closes.Add(1)
}
func (w *fakeWatcher) open() (scanWatcher, error) { return w, nil }

func (w *fakeWatcher) check(t *testing.T, starts, stops, closes int32) {
	t.Helper()
	if s, p, c := w.starts.Load(), w.stops.Load(), w.closes.Load(); s != starts || p != stops || c != closes {
		t.Fatalf("starts %d stops %d closes %d, want %d %d %d", s, p, c, starts, stops, closes)
	}
	if w.closedInStop.Load() {
		t.Fatal("closed while Stop was running")
	}
}

func TestWatchStopsOnceAndThenCloses(t *testing.T) {
	w := newFakeWatcher()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := watch(ctx, w.open, time.Second); err != nil {
		t.Fatal(err)
	}
	w.check(t, 1, 1, 1)
}

func TestWatchCancelledBeforeItStarts(t *testing.T) {
	w := newFakeWatcher()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := watch(ctx, w.open, time.Second); err != nil {
		t.Fatal(err)
	}
	w.check(t, 1, 1, 1)
}

// Windows can hang in Stop. The scan must still end, and the watcher must stay open until Windows is done with it.
func TestWatchEndsWhenStopHangs(t *testing.T) {
	w := newFakeWatcher()
	w.holdStop = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	begin := time.Now()
	err := watch(ctx, w.open, 50*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not stop") || time.Since(begin) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(begin))
	}
	w.check(t, 1, 1, 0)
	close(w.holdStop)
	for until := time.Now().Add(2 * time.Second); w.closes.Load() == 0 && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
	}
	w.check(t, 1, 1, 1)
}

func TestWatchReportsWhyWindowsEndedIt(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(*fakeWatcher)
		want    string
	}{
		"adapter off": {func(w *fakeWatcher) { w.stopped <- errors.New("error code 1") }, "adapter off or unavailable): error code 1"},
		"no reason":   {func(w *fakeWatcher) { w.stopped <- nil }, "adapter off or unavailable)"},
		"not started": {func(w *fakeWatcher) { w.startErr = errors.New("no radio") }, "adapter off or unavailable): no radio"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFakeWatcher()
			tc.prepare(w)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := watch(ctx, w.open, time.Second); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v", err)
			}
			w.check(t, 1, 0, 1) // a watcher that ended by itself is not stopped again
		})
	}
	open := func() (scanWatcher, error) { return nil, errors.New("not activated") }
	if err := watch(context.Background(), open, time.Second); err == nil || !strings.Contains(err.Error(), "adapter off or unavailable): not activated") {
		t.Fatalf("got %v", err)
	}
}

func TestWatchReportsAFailedStop(t *testing.T) {
	w := newFakeWatcher()
	w.stopErr = errors.New("refused")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := watch(ctx, w.open, time.Second); err == nil || !strings.Contains(err.Error(), "Bluetooth scan stop: refused") {
		t.Fatalf("got %v", err)
	}
	w.check(t, 1, 1, 1)
}
