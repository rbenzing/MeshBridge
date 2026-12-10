package transport

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"sync"
	"time"
)

// BLELink converts complete GATT envelopes to the existing stream framing.
// A browser-owned GATT connection must renew the lease, and report write failures.
// Queued writes are transport submissions, not radio delivery acknowledgments.
type BLELink struct {
	protocol string
	id       string
	done     chan struct{}
	in, out  chan []byte
	once     sync.Once
	mu       sync.Mutex
	last     time.Time
	pending  []byte // single reader only
}

func NewBLELink(protocol string) (*BLELink, error) {
	if protocol != "meshtastic" && protocol != "meshcore" {
		return nil, errors.New("BLE requires supported mesh firmware")
	}
	var id [16]byte
	if _, e := rand.Read(id[:]); e != nil {
		return nil, e
	}
	b := &BLELink{id: hex.EncodeToString(id[:]), protocol: protocol, done: make(chan struct{}), in: make(chan []byte, 64), out: make(chan []byte, 32), last: time.Now()}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-b.done:
				return
			case <-t.C:
				b.mu.Lock()
				expired := time.Since(b.last) > 15*time.Second
				b.mu.Unlock()
				if expired {
					b.Close()
					return
				}
			}
		}
	}()
	return b, nil
}
func (b *BLELink) ID() string { return b.id }
func (b *BLELink) Close() error {
	b.once.Do(func() { close(b.done) })
	b.discardOutgoing()
	return nil
}

// discardOutgoing clears undelivered payloads. They may hold a MeshCore remote
// login password and must not outlive the link.
func (b *BLELink) discardOutgoing() {
	for {
		select {
		case p := <-b.out:
			clear(p)
		default:
			return
		}
	}
}
func (b *BLELink) Closed() bool {
	select {
	case <-b.done:
		return true
	default:
		return false
	}
}
func (b *BLELink) Read(p []byte) (int, error) {
	return readFrames(p, &b.pending, b.in, b.done, func() error { return io.EOF })
}
func (b *BLELink) Write(p []byte) (int, error) {
	if b.Closed() {
		return 0, io.ErrClosedPipe
	}
	payload, err := unwrapEnvelope(b.protocol, p)
	if err != nil {
		return 0, err
	}
	q := append([]byte(nil), payload...)
	select {
	case <-b.done:
		clear(q)
		return 0, io.ErrClosedPipe
	case b.out <- q:
		if b.Closed() { // raced with Close: do not leave the copy queued
			b.discardOutgoing()
			return 0, io.ErrClosedPipe
		}
		return len(p), nil
	default:
		clear(q)
		b.Close()
		return 0, errors.New("BLE outgoing queue full; session closed")
	}
}

// Next returns one GATT write (no retransmission on ambiguous HTTP failure).
// The caller owns the returned payload and must clear it once delivered.
func (b *BLELink) Next() ([]byte, error) {
	if b.Closed() {
		return nil, io.ErrClosedPipe
	}
	b.mu.Lock()
	b.last = time.Now()
	b.mu.Unlock()
	select {
	case <-b.done:
		return nil, io.ErrClosedPipe
	case p := <-b.out:
		return p, nil
	default:
		return []byte{}, nil
	}
}
func (b *BLELink) Push(p []byte) error {
	if b.Closed() {
		return io.ErrClosedPipe
	}
	f, e := wrapPayload(b.protocol, p)
	if e != nil {
		return e
	}
	select {
	case <-b.done:
		return io.ErrClosedPipe
	case b.in <- f:
		return nil
	default:
		b.Close()
		return errors.New("BLE incoming queue full; session closed")
	}
}
