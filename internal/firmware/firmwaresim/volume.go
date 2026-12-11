package firmwaresim

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"sync"

	"github.com/rbenzing/meshbridge/internal/firmware"
)

var _ firmware.Volume = (*UF2Volume)(nil)

// UF2Volume is a fake UF2 bootloader volume implementing firmware.Volume. It
// accepts blocks of its family as the Adafruit and RP2040 bootloaders do and
// optionally detaches once every block of the file has arrived.
type UF2Volume struct {
	mu        sync.Mutex
	info      []byte
	family    uint32
	present   bool
	detach    bool
	failAfter int64 // fail writes once this many bytes were accepted (0 = never)
	createErr error
	syncErr   error
	files     map[string]*bytes.Buffer
	seen      map[uint32]bool
	total     uint32
	accepted  int
	closed    int
}

// NewUF2Volume returns a present volume whose INFO_UF2.TXT is info.
func NewUF2Volume(info string, family uint32, detachWhenComplete bool) *UF2Volume {
	return &UF2Volume{info: []byte(info), family: family, present: true, detach: detachWhenComplete,
		files: map[string]*bytes.Buffer{}, seen: map[uint32]bool{}}
}

// FailWritesAfter makes writes fail once n bytes have been accepted.
func (v *UF2Volume) FailWritesAfter(n int64) { v.mu.Lock(); v.failAfter = n; v.mu.Unlock() }

// FailCreate makes Create return err.
func (v *UF2Volume) FailCreate(err error) { v.mu.Lock(); v.createErr = err; v.mu.Unlock() }

// FailSync makes Sync return err (as some systems do when the device resets).
func (v *UF2Volume) FailSync(err error) { v.mu.Lock(); v.syncErr = err; v.mu.Unlock() }

// Data returns what was written to name.
func (v *UF2Volume) Data(name string) []byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	if b := v.files[name]; b != nil {
		return append([]byte(nil), b.Bytes()...)
	}
	return nil
}

// Accepted returns how many blocks of the volume's family were accepted.
func (v *UF2Volume) Accepted() int { v.mu.Lock(); defer v.mu.Unlock(); return v.accepted }

// Detach removes the volume, as unplugging or a bootloader reset does.
func (v *UF2Volume) Detach() { v.mu.Lock(); v.present = false; v.mu.Unlock() }

// Present reports whether the volume is still attached.
func (v *UF2Volume) Present() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.present }

// ReadInfo implements firmware.Volume.
func (v *UF2Volume) ReadInfo() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.present {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), v.info...), nil
}

// InfoPresent implements firmware.Volume.
func (v *UF2Volume) InfoPresent() (bool, error) { return v.Present(), nil }

// Create implements firmware.Volume.
func (v *UF2Volume) Create(name string) (firmware.VolumeFile, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.createErr != nil {
		return nil, v.createErr
	}
	if !v.present {
		return nil, fs.ErrNotExist
	}
	b := &bytes.Buffer{}
	v.files[name] = b
	return &volFile{v: v, buf: b}, nil
}

type volFile struct {
	v       *UF2Volume
	buf     *bytes.Buffer
	pending []byte
}

func (f *volFile) Write(p []byte) (int, error) {
	v := f.v
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.present {
		return 0, errors.New("device not ready")
	}
	n := len(p)
	if v.failAfter > 0 && int64(f.buf.Len()+n) > v.failAfter {
		n = int(v.failAfter) - f.buf.Len()
		if n < 0 {
			n = 0
		}
		f.buf.Write(p[:n])
		f.consume(p[:n])
		return n, errors.New("I/O error")
	}
	f.buf.Write(p)
	f.consume(p)
	return n, nil
}

// consume processes complete 512-byte blocks. Called with v.mu held.
func (f *volFile) consume(p []byte) {
	v := f.v
	f.pending = append(f.pending, p...)
	for len(f.pending) >= 512 {
		blk := f.pending[:512]
		f.pending = f.pending[512:]
		u := func(o int) uint32 { return binary.LittleEndian.Uint32(blk[o:]) }
		if u(0) != 0x0A324655 || u(4) != 0x9E5D5157 || u(508) != 0x0AB16F30 {
			continue
		}
		if u(8)&0x2000 == 0 || u(28) != v.family {
			continue
		}
		if !v.seen[u(20)] {
			v.seen[u(20)] = true
			v.accepted++
		}
		v.total = u(24)
		if v.detach && uint32(len(v.seen)) == v.total {
			v.present = false
		}
	}
}

func (f *volFile) Sync() error {
	f.v.mu.Lock()
	defer f.v.mu.Unlock()
	return f.v.syncErr
}

func (f *volFile) Close() error {
	f.v.mu.Lock()
	defer f.v.mu.Unlock()
	f.v.closed++
	return nil
}
