package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// bleTimings bounds every blocking GATT operation of a native link.
type bleTimings struct {
	write time.Duration // one ToRadio/RX write
	read  time.Duration // one FromRadio read; firmware may hold a read ~20 s during config
	op    time.Duration // MTU query and other short calls
	drain time.Duration // periodic FromRadio drain when no FromNum notification arrives
	close time.Duration // wait for the OS to release the device on Close
}

var defaultBLETimings = bleTimings{write: 10 * time.Second, read: 30 * time.Second, op: 5 * time.Second, drain: time.Second, close: 5 * time.Second}

const (
	bleReceiveQueue = 64 // complete frames waiting for the session reader
	bleDrainBurst   = 32 // FromRadio reads per wake before yielding
	attHeader       = 3  // ATT write/notification opcode + handle
	attMinMTU       = 23 // Bluetooth Core minimum ATT MTU
)

// NativeBLELink is an OS-native GATT connection presented to the session as
// the same stream framing the browser BLELink produces: each complete GATT
// value is one firmware payload, wrapped and unwrapped here. Writes are
// submitted at most once; a failed or timed-out write closes the link and is
// never retransmitted. Overflowing the bounded receive queue closes the link.
type NativeBLELink struct {
	prof    gattProfile
	address string
	dev     GATTDevice
	tx, rx  GATTCharacteristic // rx is nil unless the profile pulls (Meshtastic)
	notify  GATTCharacteristic
	timing  bleTimings

	ctx     context.Context // cancelled when the link fails; bounds GATT calls
	stop    context.CancelFunc
	in      chan []byte
	pending []byte // single reader only
	wake    chan struct{}
	done    chan struct{}
	closed  chan struct{} // device released
	once    sync.Once
	wmu     sync.Mutex
	mu      sync.Mutex
	cause   error
}

// OpenNativeBLE connects to the radio at s.Address, verifies the firmware GATT
// profile for s.Protocol and subscribes to its notifications. It fails closed
// when the service, a characteristic or a required property is missing.
func OpenNativeBLE(ctx context.Context, b BLEBackend, s Spec) (*NativeBLELink, error) {
	return openNativeBLE(ctx, b, s, defaultBLETimings)
}

func openNativeBLE(ctx context.Context, b BLEBackend, s Spec, t bleTimings) (*NativeBLELink, error) {
	prof, ok := gattProfiles[s.Protocol]
	if !ok {
		return nil, errBLEUnsupportedProto
	}
	addr, err := NormalizeBLEAddress(s.Address)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	dev, err := b.Connect(ctx, addr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, gattErr("connect", err)
	}
	l := &NativeBLELink{prof: prof, address: addr, dev: dev, timing: t, in: make(chan []byte, bleReceiveQueue), wake: make(chan struct{}, 1), done: make(chan struct{}), closed: make(chan struct{})}
	l.ctx, l.stop = context.WithCancel(context.Background())
	if err = l.setup(ctx); err != nil {
		l.fail(err)
		l.waitClosed()
		return nil, err
	}
	go l.monitor()
	if prof.pull() {
		l.signal() // initial drain, as the browser path does
		go l.pull()
	}
	return l, nil
}

func (l *NativeBLELink) setup(ctx context.Context) error {
	var chars []GATTCharacteristic
	err := await(ctx, func() (e error) { chars, e = l.dev.Characteristics(l.prof.service, l.prof.characteristics()); return })
	if err != nil {
		if errors.Is(err, ErrGATTServiceMissing) || errors.Is(err, ErrGATTCharMissing) {
			return fmt.Errorf("%w: %w", ErrBLEProfileMismatch, err)
		}
		return gattErr("discovery", err)
	}
	if len(chars) != len(l.prof.characteristics()) {
		return fmt.Errorf("%w: incomplete characteristic set", ErrBLEProfileMismatch)
	}
	l.tx, l.notify = chars[0], chars[1]
	if l.prof.pull() {
		l.rx = chars[2]
	}
	if p := l.tx.Properties(); p&PropWrite == 0 && (l.prof.pull() || p&PropWriteNoResponse == 0) {
		return fmt.Errorf("%w: write characteristic is not writable", ErrBLEProfileMismatch)
	}
	if l.notify.Properties()&(PropNotify|PropIndicate) == 0 {
		return fmt.Errorf("%w: notify characteristic cannot notify", ErrBLEProfileMismatch)
	}
	if l.rx != nil && l.rx.Properties()&PropRead == 0 {
		return fmt.Errorf("%w: read characteristic is not readable", ErrBLEProfileMismatch)
	}
	if _, err = l.writeLimit(ctx); err != nil {
		return err
	}
	handler := l.onFrame
	if l.prof.pull() {
		handler = func([]byte) { l.signal() } // FromNum carries a counter; it only means "read FromRadio"
	}
	if err = await(ctx, func() error { return l.notify.Subscribe(handler) }); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return gattErr("notification subscribe", err)
	}
	return nil
}

// writeLimit is the largest payload one GATT write may carry: the firmware
// frame bound, further limited by the negotiated ATT MTU. No fragmentation.
func (l *NativeBLELink) writeLimit(ctx context.Context) (int, error) {
	var mtu int
	err := await(ctx, func() (e error) { mtu, e = l.dev.MTU(); return })
	if err != nil {
		return 0, gattErr("MTU", err)
	}
	if mtu < attMinMTU {
		//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
		return 0, fmt.Errorf("Bluetooth MTU %d below the ATT minimum", mtu)
	}
	return min(l.prof.maxFrame, mtu-attHeader), nil
}

// Address is the canonical device address this link was opened for.
func (l *NativeBLELink) Address() string { return l.address }

// Protocol is the firmware profile this link was opened for.
func (l *NativeBLELink) Protocol() string { return l.prof.protocol }

func (l *NativeBLELink) Read(p []byte) (int, error) {
	return readFrames(p, &l.pending, l.in, l.done, l.err)
}

// Write submits one complete session frame as one GATT write.
func (l *NativeBLELink) Write(p []byte) (int, error) {
	payload, err := unwrapEnvelope(l.prof.protocol, p)
	if err != nil {
		return 0, err
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	if e := l.closedErr(); e != nil {
		return 0, e
	}
	ctx, cancel := l.bounded(l.timing.op)
	limit, err := l.writeLimit(ctx)
	cancel()
	if err != nil {
		return 0, l.fail(err)
	}
	if len(payload) > limit {
		return 0, fmt.Errorf("%w (%d > %d bytes)", ErrBLEPayloadTooLarge, len(payload), limit)
	}
	withResponse := l.tx.Properties()&PropWrite != 0
	// The OS call may outlive this Write (timeout or link failure). Hand it a
	// buffer the link owns, never the caller's slice, which may hold a secret
	// such as a MeshCore remote-login password; the buffer is zeroed once the
	// OS call has actually returned, however late. It is written at most once.
	owned := append(make([]byte, 0, len(payload)), payload...)
	ctx, cancel = l.bounded(l.timing.write)
	defer cancel()
	returned, err := awaitOwned(ctx, owned, func() error { return l.tx.Write(owned, withResponse) })
	if returned {
		clear(owned)
	}
	if err != nil {
		if e := l.closedErr(); e != nil {
			return 0, e
		}
		if errors.Is(err, context.DeadlineExceeded) {
			err = ErrBLETimeout
		}
		return 0, l.fail(gattErr("write", err))
	}
	if l.prof.pull() {
		l.signal()
	}
	return len(p), nil
}

// awaitOwned runs fn, which uses the link-owned buffer buf, on its own
// goroutine and waits for it or for ctx. returned reports whether fn finished
// within the wait; only then do buf and anything fn assigned belong to the
// caller again. When the wait is abandoned, buf is zeroed as soon as fn
// actually returns, even long after the caller has given up, so a stuck OS
// call cannot leave frame contents behind.
func awaitOwned(ctx context.Context, buf []byte, fn func() error) (returned bool, err error) {
	var mu sync.Mutex
	finished, abandoned := false, false
	ch := make(chan error, 1)
	go func() {
		e := fn()
		mu.Lock()
		finished = true
		if abandoned {
			clear(buf)
		}
		mu.Unlock()
		ch <- e
	}()
	select {
	case e := <-ch:
		return true, e
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	if finished {
		// fn returned as ctx ended; its result is discarded and buf cleared.
		clear(buf)
	}
	abandoned = true
	return false, ctx.Err()
}

// Close releases the OS connection. Frames already queued stay readable.
func (l *NativeBLELink) Close() error {
	l.fail(io.EOF)
	l.waitClosed()
	return nil
}

// bounded returns a context that ends at the timeout or when the link fails.
func (l *NativeBLELink) bounded(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(l.ctx, d)
}

// fail records the first terminal cause, closes the link and releases the
// device asynchronously (fail may run on an OS notification thread).
func (l *NativeBLELink) fail(cause error) error {
	l.once.Do(func() {
		l.mu.Lock()
		l.cause = cause
		l.mu.Unlock()
		close(l.done)
		l.stop()
		go func() {
			_ = l.dev.Close()
			close(l.closed)
		}()
	})
	return l.err()
}

func (l *NativeBLELink) waitClosed() {
	t := time.NewTimer(l.timing.close)
	defer t.Stop()
	select {
	case <-l.closed:
	case <-t.C:
	}
}

func (l *NativeBLELink) err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cause
}

func (l *NativeBLELink) closedErr() error {
	select {
	case <-l.done:
		if e := l.err(); e != io.EOF {
			return e
		}
		return io.ErrClosedPipe
	default:
		return nil
	}
}

func (l *NativeBLELink) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// onFrame receives one MeshCore notification: exactly one companion frame.
func (l *NativeBLELink) onFrame(b []byte) {
	if len(b) == 0 {
		return
	}
	if len(b) > l.prof.maxFrame {
		l.fail(ErrBLEFrameTooLarge)
		return
	}
	l.deliver(append([]byte(nil), b...))
}

func (l *NativeBLELink) deliver(payload []byte) bool {
	f, err := wrapPayload(l.prof.protocol, payload)
	if err != nil {
		l.fail(err)
		return false
	}
	select {
	case <-l.done:
		return false
	default:
	}
	select {
	case l.in <- f:
		return true
	default:
		l.fail(ErrBLEReceiveOverflow)
		return false
	}
}

func (l *NativeBLELink) monitor() {
	select {
	case <-l.done:
	case <-l.dev.Disconnected():
		l.fail(ErrBLEDisconnected)
	}
}

// pull implements the Meshtastic FromNum contract: after a FromNum
// notification, a write, or the periodic fallback, read FromRadio until it
// returns an empty value. Each non-empty read is one FromRadio payload.
func (l *NativeBLELink) pull() {
	t := time.NewTicker(l.timing.drain)
	defer t.Stop()
	for {
		select {
		case <-l.done:
			return
		case <-l.wake:
		case <-t.C:
		}
		for i := 0; i < bleDrainBurst; i++ {
			buf := make([]byte, l.prof.maxFrame+1)
			var n int
			ctx, cancel := l.bounded(l.timing.read)
			returned, err := awaitOwned(ctx, buf, func() (e error) { n, e = l.rx.Read(buf); return })
			cancel()
			if !returned {
				// Abandoned: n and buf still belong to the OS call, which
				// zeroes buf when it returns. Never read them here.
				if l.closedErr() == nil {
					l.fail(gattErr("read", ErrBLETimeout))
				}
				return
			}
			if l.closedErr() != nil {
				clear(buf)
				return
			}
			switch {
			case errors.Is(err, io.ErrShortBuffer) || n > l.prof.maxFrame:
				clear(buf)
				l.fail(ErrBLEFrameTooLarge)
				return
			case err != nil:
				clear(buf)
				l.fail(gattErr("read", err))
				return
			case n == 0:
				i = bleDrainBurst
				continue
			}
			ok := l.deliver(buf[:n]) // deliver copies the payload into a new frame
			clear(buf)
			if !ok {
				return
			}
			if i == bleDrainBurst-1 {
				l.signal() // more may be queued; continue after yielding
			}
		}
	}
}
