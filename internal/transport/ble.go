package transport

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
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
func (b *BLELink) ID() string   { return b.id }
func (b *BLELink) Close() error { b.once.Do(func() { close(b.done) }); return nil }
func (b *BLELink) Closed() bool {
	select {
	case <-b.done:
		return true
	default:
		return false
	}
}
func (b *BLELink) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(b.pending) == 0 {
		select {
		case <-b.done:
			return 0, io.EOF
		case b.pending = <-b.in:
		}
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}
func (b *BLELink) Write(p []byte) (int, error) {
	if b.Closed() {
		return 0, io.ErrClosedPipe
	}
	var payload []byte
	if b.protocol == "meshtastic" {
		if len(p) < 4 || p[0] != 0x94 || p[1] != 0xc3 || int(binary.BigEndian.Uint16(p[2:4])) != len(p)-4 || len(p)-4 > mt.MaxFrame {
			return 0, errors.New("invalid Meshtastic BLE envelope")
		}
		payload = p[4:]
	} else {
		if len(p) < 4 || p[0] != '<' || int(binary.LittleEndian.Uint16(p[1:3])) != len(p)-3 || len(p)-3 > mc.MaxFrame {
			return 0, errors.New("invalid MeshCore BLE envelope")
		}
		payload = p[3:]
	}
	if len(payload) == 0 {
		return 0, errors.New("empty BLE envelope")
	}
	select {
	case <-b.done:
		return 0, io.ErrClosedPipe
	case b.out <- append([]byte(nil), payload...):
		return len(p), nil
	default:
		b.Close()
		return 0, errors.New("BLE outgoing queue full; session closed")
	}
}

// Next returns one GATT write (no retransmission on ambiguous HTTP failure).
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
	var f []byte
	var e error
	if b.protocol == "meshtastic" {
		if len(p) == 0 {
			return errors.New("empty BLE envelope")
		}
		f, e = mt.Frame(p)
	} else {
		if len(p) == 0 || len(p) > mc.MaxFrame {
			return errors.New("invalid MeshCore BLE envelope")
		}
		f = append([]byte{'>', byte(len(p)), byte(len(p) >> 8)}, p...)
	}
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
