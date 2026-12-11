package transport

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Buffer ownership of native BLE GATT calls. A frame handed to Write may hold
// a secret (a MeshCore remote-login password); the OS call that transmits it
// may outlive Write after a timeout or link failure. The link must give the OS
// only a buffer it owns, zero that buffer once the OS call has returned
// (however late) and never transmit it twice.

var secretPayload = []byte("\x20login-canary-7f3e9a2c-secret")

func zeroed(b []byte) bool { return len(b) > 0 && bytes.Count(b, []byte{0}) == len(b) }

func openIn(t *testing.T, d *fakeDevice, protocol string) *NativeBLELink {
	t.Helper()
	l, err := openNativeBLE(context.Background(), &fakeBackend{devices: map[string]*fakeDevice{addrA: d}}, Spec{Kind: KindNativeBLE, Protocol: protocol, Address: strings.ToLower(addrA)}, fastTimings)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestNativeBLEWriteUsesLinkOwnedBufferAndZeroesIt(t *testing.T) {
	d := newFakeDevice("meshcore")
	tx := d.chars[gattProfiles["meshcore"].write]
	var held []byte
	tx.write = func(p []byte) error {
		held = p // the slice the OS call received, not a copy
		if !bytes.Equal(p, secretPayload) {
			t.Errorf("OS call received %q", p)
		}
		return nil
	}
	l := openIn(t, d, "meshcore")
	defer l.Close()
	f := mcFrame(secretPayload)
	if n, err := l.Write(f); err != nil || n != len(f) {
		t.Fatal(n, err)
	}
	if len(held) != len(secretPayload) || &held[0] == &f[3] {
		t.Fatal("the OS call was handed the caller's backing array")
	}
	if !zeroed(held) {
		t.Fatalf("link-owned buffer not cleared after the write returned: %q", held)
	}
	for i := range f {
		f[i] = 0xee // the caller reuses its slice
	}
	if w := tx.written(); len(w) != 1 || !bytes.Equal(w[0], secretPayload) {
		t.Fatalf("transmitted %d writes %q", len(w), w)
	}
}

// The OS write outlives the timeout: Write reports the timeout at the
// deadline, the buffer stays intact while the OS still uses it, and is zeroed
// when the call finally returns. Nothing is retransmitted.
func TestNativeBLEWriteTimeoutZeroesBufferOnLateReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newFakeDevice("meshcore")
		tx := d.chars[gattProfiles["meshcore"].write]
		entered, release := make(chan []byte, 1), make(chan struct{})
		tx.write = func(p []byte) error {
			entered <- p
			<-release // stuck OS call; returns long after the deadline
			return nil
		}
		l := openIn(t, d, "meshcore")
		f := mcFrame(secretPayload)
		start := time.Now()
		_, err := l.Write(f)
		if !errors.Is(err, ErrBLETimeout) {
			t.Fatalf("got %v", err)
		}
		if took := time.Since(start); took != fastTimings.write {
			t.Fatalf("write returned after %v, want the %v deadline", took, fastTimings.write)
		}
		if strings.Contains(err.Error(), "canary") {
			t.Fatal("error echoes the payload")
		}
		held := <-entered
		for i := range f {
			f[i] = 0 // the caller may clear its own copy at once
		}
		if !bytes.Equal(held, secretPayload) {
			t.Fatalf("buffer changed while the OS call still uses it: %q", held)
		}
		close(release)
		synctest.Wait() // the late call has returned and its goroutine finished
		if !zeroed(held) {
			t.Fatalf("buffer not cleared after the late return: %q", held)
		}
		if _, err := l.Write(mcFrame([]byte{1})); !errors.Is(err, ErrBLETimeout) {
			t.Fatalf("later write got %v", err)
		}
		if w := tx.written(); len(w) != 1 {
			t.Fatalf("write attempted %d times", len(w))
		}
		l.Close()
	})
}

// A link failure (here an OS disconnect) cancels the pending write at once;
// the buffer is still zeroed when the abandoned OS call returns.
func TestNativeBLEWriteCancelledByLinkFailureZeroesBuffer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newFakeDevice("meshcore")
		tx := d.chars[gattProfiles["meshcore"].write]
		entered, release := make(chan []byte, 1), make(chan struct{})
		tx.write = func(p []byte) error {
			entered <- p
			<-release
			return errors.New("late OS error")
		}
		l := openIn(t, d, "meshcore")
		result := make(chan error, 1)
		start := time.Now()
		go func() { _, err := l.Write(mcFrame(secretPayload)); result <- err }()
		held := <-entered
		d.drop() // the OS reports link loss while the write is in flight
		if err := <-result; !errors.Is(err, ErrBLEDisconnected) {
			t.Fatalf("got %v", err)
		}
		if time.Since(start) != 0 {
			t.Fatal("write waited for the stuck OS call instead of the link failure")
		}
		if !bytes.Equal(held, secretPayload) {
			t.Fatalf("buffer changed while the OS call still uses it: %q", held)
		}
		close(release)
		synctest.Wait()
		if !zeroed(held) {
			t.Fatalf("buffer not cleared after the abandoned call returned: %q", held)
		}
		if w := tx.written(); len(w) != 1 {
			t.Fatalf("write attempted %d times", len(w))
		}
		l.Close()
	})
}

// A FromRadio read that returns after its timeout delivers nothing; the data
// it wrote into the link's buffer is zeroed.
func TestNativeBLEReadTimeoutZeroesLateData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newFakeDevice("meshtastic")
		rx := d.chars[gattProfiles["meshtastic"].read]
		entered, release := make(chan []byte, 1), make(chan struct{})
		rx.read = func(p []byte) (int, error) {
			select {
			case entered <- p:
			default:
				return 0, nil // only the first read blocks
			}
			<-release
			return copy(p, secretPayload), nil
		}
		l := openIn(t, d, "meshtastic")
		buf := make([]byte, 4096)
		if _, err := l.Read(buf); !errors.Is(err, ErrBLETimeout) {
			t.Fatalf("read got %v", err)
		}
		held := <-entered
		close(release)
		synctest.Wait()
		if !zeroed(held) {
			t.Fatalf("late read data not cleared: %q", held[:len(secretPayload)])
		}
		if _, err := l.Read(buf); !errors.Is(err, ErrBLETimeout) {
			t.Fatalf("late data delivered: %v", err)
		}
		l.Close()
	})
}

// A delivered FromRadio value is copied into the session frame; the link's
// read buffer does not keep it.
func TestNativeBLEReadBufferZeroedAfterDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newFakeDevice("meshtastic")
		rx := d.chars[gattProfiles["meshtastic"].read]
		held := make(chan []byte, 1)
		rx.read = func(p []byte) (int, error) {
			select {
			case held <- p:
				return copy(p, secretPayload), nil
			default:
				return 0, nil // drained
			}
		}
		l := openIn(t, d, "meshtastic")
		buf := make([]byte, 4096)
		n, err := l.Read(buf)
		if err != nil || !bytes.Equal(buf[4:n], secretPayload) {
			t.Fatalf("got %q %v", buf[:n], err)
		}
		synctest.Wait() // the drain has finished and is idle
		if p := <-held; !zeroed(p) {
			t.Fatalf("read buffer retains the delivered value: %q", p[:len(secretPayload)])
		}
		l.Close()
	})
}

// awaitOwned hands the buffer back only when the call returned in time; an
// abandoned buffer is cleared by whichever side sees the call end last.
func TestAwaitOwnedClearsOnlyAbandonedBuffers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		buf := append([]byte(nil), secretPayload...)
		if returned, err := awaitOwned(context.Background(), buf, func() error { return errors.New("x") }); !returned || err == nil || !bytes.Equal(buf, secretPayload) {
			t.Fatalf("completed call: %v %v %q", returned, err, buf)
		}

		release := make(chan struct{})
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		returned, err := awaitOwned(ctx, buf, func() error { <-release; return nil })
		if returned || !errors.Is(err, context.DeadlineExceeded) || !bytes.Equal(buf, secretPayload) {
			t.Fatalf("pending call: %v %v %q", returned, err, buf)
		}
		close(release)
		synctest.Wait()
		if !zeroed(buf) {
			t.Fatalf("late call: %q", buf)
		}

		// The call ends the wait as it returns, so completion and abandonment
		// race (including "returned, but the wait already ended"). Whatever
		// the order, the invariant holds.
		for i := 0; i < 200; i++ {
			buf := append([]byte(nil), secretPayload...)
			ctx, cancel := context.WithCancel(context.Background())
			returned, err := awaitOwned(ctx, buf, func() error { cancel(); return nil })
			synctest.Wait()
			switch {
			case returned && (err != nil || !bytes.Equal(buf, secretPayload)):
				t.Fatalf("completed call: %v %q", err, buf)
			case !returned && (!errors.Is(err, context.Canceled) || !zeroed(buf)):
				t.Fatalf("abandoned call: %v %q", err, buf)
			}
		}
	})
}
