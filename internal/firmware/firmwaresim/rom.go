// Package firmwaresim provides test fixtures for internal/firmware: an ESP
// ROM-loader simulator behind a fake serial port, a fake UF2 bootloader
// volume and builders for ESP images, partition tables, OTA data and UF2
// files.
//
// It is test infrastructure only. Nothing here talks to hardware, and a job
// that succeeds against these fixtures proves protocol conformance with the
// simulator, not with a real device.
package firmwaresim

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/firmware"
)

// Chip selects what the simulated ROM reports.
type Chip int

const (
	ESP32 Chip = iota
	ESP32S3
	// ESP32C3 answers GET_SECURITY_INFO with chip ID 5 (an unsupported family).
	ESP32C3
)

// Faults injects failures. Block counters count FLASH_DATA commands across
// the whole session, starting at 1.
type Faults struct {
	NoSync          bool          // never answer SYNC
	StubAnswers     bool          // answer SYNC with value 0, as a flasher stub does
	FlashID         uint32        // JEDEC ID returned by RDID; 0 means 0x1740EF (8 MiB)
	SecureBoot      bool          // report secure boot enabled
	FlashEncryption bool          // report flash encryption enabled
	SecureDownload  bool          // secure download mode: READ_REG and friends are refused
	ChecksumErrorAt int           // answer FLASH_DATA number N with ROM error 0x07
	CorruptAt       int           // silently store FLASH_DATA number N with one bit flipped
	DropAfter       int           // after acknowledging N FLASH_DATA, the link fails
	SilentAfter     int           // after acknowledging N FLASH_DATA, the chip stops answering
	SilentOnMD5     bool          // the chip stops answering when MD5 is requested (power loss before verify)
	MD5Mismatch     bool          // MD5 answers describe different data
	Delay           time.Duration // delay every response to Op (0 = all ops) by Delay
	DelayOp         byte
	IgnoreReset     bool // the chip never enters download mode through DTR/RTS
}

// Region is an erased or written flash range.
type Region struct{ Offset, Size uint32 }

type chunk struct {
	data  []byte
	ready time.Time
}

// ROM simulates an ESP32 or ESP32-S3 on the far side of a USB-UART bridge
// with the two-transistor auto-program circuit, or on the S3's
// USB-Serial-JTAG interface. It implements firmware.Port.
//
// The circuit model is a test fixture: EN is pulled low while RTS is asserted
// and DTR is not; GPIO0 is pulled low while DTR is asserted and RTS is not; the
// chip samples GPIO0 enDelay after EN rises (the RC delay on EN).
type ROM struct {
	mu        sync.Mutex
	chip      Chip
	faults    Faults
	usbJTAG   bool
	flashSize int
	flash     []byte
	regs      map[uint32]uint32

	dtr, rts     bool
	enLow        bool
	enRose       time.Time
	pendingBoot  bool
	io0History   []io0Event
	jtagDownload bool

	download   bool
	hostBaud   int
	chipBaud   int
	closed     bool
	dropped    bool
	silent     bool
	out        []chunk
	dec        decoder
	beginOff   uint32
	beginSize  uint32
	beginBlks  uint32
	beginBlkSz uint32
	nextSeq    uint32
	inBegin    bool
	acks       int

	lineLog  []string
	ops      []byte
	erases   []Region
	writes   []Region
	boots    []string
	attach   []uint32
	params   []uint32
	bauds    []int
	md5s     []Region
	writeReg []uint32
}

type io0Event struct {
	at  time.Time
	low bool
}

// enDelay is the simulated RC delay on EN. It is shorter than the 50 ms
// esptool waits before releasing GPIO0 but long enough that scheduling jitter
// between two consecutive line writes (for example under the race detector)
// does not change the sampled boot mode.
const enDelay = 25 * time.Millisecond

var _ firmware.Port = (*ROM)(nil)

// NewROM returns a simulator for chip with flashSize bytes of erased flash.
// The chip starts running its application (not in download mode).
func NewROM(chip Chip, flashSize int, f Faults) *ROM {
	r := &ROM{chip: chip, faults: f, flashSize: flashSize, flash: bytes.Repeat([]byte{0xFF}, flashSize),
		regs: map[uint32]uint32{}, hostBaud: 115200, chipBaud: 115200}
	if r.faults.FlashID == 0 {
		r.faults.FlashID = 0x1740EF
	}
	return r
}

// NewUSBJTAG returns an ESP32-S3 simulator reached through its
// USB-Serial-JTAG interface.
func NewUSBJTAG(flashSize int, f Faults) *ROM {
	r := NewROM(ESP32S3, flashSize, f)
	r.usbJTAG = true
	return r
}

// SetFlash preloads flash content (partition table, OTA data, old firmware).
func (r *ROM) SetFlash(offset int, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	copy(r.flash[offset:], data)
}

// Flash returns a copy of n bytes of flash at offset.
func (r *ROM) Flash(offset, n int) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.flash[offset:offset+n]...)
}

// Erases returns every region FLASH_BEGIN erased.
func (r *ROM) Erases() []Region {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Region(nil), r.erases...)
}

// Writes returns every block range FLASH_DATA wrote (including 0xFF padding).
func (r *ROM) Writes() []Region {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Region(nil), r.writes...)
}

// Ops returns the opcodes received in download mode, in order.
func (r *ROM) Ops() []byte { r.mu.Lock(); defer r.mu.Unlock(); return append([]byte(nil), r.ops...) }

// Lines returns the modem-line operations, e.g. "DTR=1", "RTS=0".
func (r *ROM) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lineLog...)
}

// Boots returns each boot: "download" or "app".
func (r *ROM) Boots() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.boots...)
}

// Attach returns SPI_ATTACH arguments received.
func (r *ROM) Attach() []uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint32(nil), r.attach...)
}

// Params returns flash sizes received by SPI_SET_PARAMS.
func (r *ROM) Params() []uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint32(nil), r.params...)
}

// Bauds returns CHANGE_BAUDRATE requests.
func (r *ROM) Bauds() []int { r.mu.Lock(); defer r.mu.Unlock(); return append([]int(nil), r.bauds...) }

// RegWrites returns the addresses written with WRITE_REG.
func (r *ROM) RegWrites() []uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint32(nil), r.writeReg...)
}

// InDownloadMode reports whether the chip is in the ROM loader.
func (r *ROM) InDownloadMode() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tick(time.Now())
	return r.download
}

// Closed reports whether Close was called.
func (r *ROM) Closed() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.closed }

// ---- firmware.Port ----

func (r *ROM) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.dropped {
		return 0, io.ErrClosedPipe
	}
	now := time.Now()
	r.tick(now)
	n := 0
	for len(r.out) > 0 && n < len(p) && !r.out[0].ready.After(now) {
		c := copy(p[n:], r.out[0].data)
		n += c
		if c < len(r.out[0].data) {
			r.out[0].data = r.out[0].data[c:]
		} else {
			r.out = r.out[1:]
		}
	}
	return n, nil
}

func (r *ROM) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.dropped {
		return 0, io.ErrClosedPipe
	}
	r.tick(time.Now())
	if !r.download || r.hostBaud != r.chipBaud {
		return len(p), nil // the application or a mismatched baud ignores loader traffic
	}
	for _, f := range r.dec.feed(p) {
		if r.silent { // powered off: the host's command is lost
			if len(f) >= 2 {
				r.ops = append(r.ops, f[1])
			}
			continue
		}
		r.handle(f)
		if r.dropped {
			break
		}
	}
	return len(p), nil
}

func (r *ROM) SetDTR(v bool) error { return r.setLine(true, v) }
func (r *ROM) SetRTS(v bool) error { return r.setLine(false, v) }

func (r *ROM) SetBaud(b int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.dropped {
		return io.ErrClosedPipe
	}
	r.hostBaud = b
	return nil
}

func (r *ROM) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.dropped {
		return io.ErrClosedPipe
	}
	r.out = nil
	r.dec = decoder{}
	return nil
}

// Close implements firmware.Port. The lines freeze, so a boot that was
// waiting for its strapping sample completes now.
func (r *ROM) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pendingBoot {
		r.tick(r.enRose.Add(enDelay))
	}
	r.closed = true
	return nil
}

// ---- reset circuit ----

func (r *ROM) setLine(dtr bool, v bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.dropped {
		return io.ErrClosedPipe
	}
	now := time.Now()
	r.tick(now)
	name := "RTS"
	if dtr {
		name = "DTR"
	}
	r.lineLog = append(r.lineLog, fmt.Sprintf("%s=%d", name, b2i(v)))
	if r.faults.IgnoreReset {
		if dtr {
			r.dtr = v
		} else {
			r.rts = v
		}
		return nil
	}
	if r.usbJTAG {
		if !dtr && v && !r.rts { // RTS rising: reset begins, latch the boot request
			r.jtagDownload = r.dtr
			r.enLow = true
			r.download = false
		}
		if !dtr && !v && r.rts { // RTS falling: chip leaves reset
			r.enLow = false
			r.boot(r.jtagDownload)
		}
		if dtr {
			r.dtr = v
		} else {
			r.rts = v
		}
		return nil
	}
	if dtr {
		r.dtr = v
	} else {
		r.rts = v
	}
	enLow := r.rts && !r.dtr
	io0Low := r.dtr && !r.rts
	if enLow && !r.enLow {
		r.download = false
		r.pendingBoot = false
	}
	if !enLow && r.enLow {
		r.enRose = now
		r.pendingBoot = true
		r.io0History = []io0Event{{now, io0Low}}
	} else if r.pendingBoot {
		r.io0History = append(r.io0History, io0Event{now, io0Low})
	}
	r.enLow = enLow
	return nil
}

// tick completes a pending boot once the strapping sample time has passed.
func (r *ROM) tick(now time.Time) {
	if !r.pendingBoot || now.Sub(r.enRose) < enDelay {
		return
	}
	sample := r.enRose.Add(enDelay)
	low := false
	for _, e := range r.io0History {
		if !e.at.After(sample) {
			low = e.low
		}
	}
	r.pendingBoot = false
	r.boot(low)
}

func (r *ROM) boot(download bool) {
	r.download = download
	r.chipBaud = 115200
	r.inBegin = false
	r.dec = decoder{}
	r.silent = false
	if download {
		r.boots = append(r.boots, "download")
		r.emit([]byte("ESP-ROM:sim\r\nboot:0x0 (DOWNLOAD(USB/UART0))\r\nwaiting for download\r\n"), 0)
	} else {
		r.boots = append(r.boots, "app")
		r.emit([]byte("ESP-ROM:sim\r\nboot:0x8 (SPI_FAST_FLASH_BOOT)\r\napplication running\r\n"), 0)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---- protocol ----

func (r *ROM) emit(b []byte, op byte) {
	ready := time.Now()
	if r.faults.Delay > 0 && (r.faults.DelayOp == 0 || r.faults.DelayOp == op) {
		ready = ready.Add(r.faults.Delay)
	}
	r.out = append(r.out, chunk{data: b, ready: ready})
}

func (r *ROM) reply(op byte, value uint32, data []byte, status, code byte) {
	body := append(append([]byte(nil), data...), status, code, 0, 0)
	pkt := make([]byte, 8, 8+len(body))
	pkt[0] = 0x01
	pkt[1] = op
	binary.LittleEndian.PutUint16(pkt[2:], uint16(len(body)))
	binary.LittleEndian.PutUint32(pkt[4:], value)
	r.emit(encode(append(pkt, body...)), op)
}

func (r *ROM) ok(op byte, value uint32, data []byte) { r.reply(op, value, data, 0, 0) }
func (r *ROM) fail(op byte, code byte)               { r.reply(op, 0, nil, 1, code) }

func (r *ROM) spiBase() (base, usr2, w0, miso uint32) {
	if r.chip == ESP32 {
		return 0x3FF42000, 0x3FF42000 + 0x24, 0x3FF42000 + 0x80, 0x3FF42000 + 0x2C
	}
	return 0x60002000, 0x60002000 + 0x20, 0x60002000 + 0x58, 0x60002000 + 0x28
}

func (r *ROM) handle(f []byte) {
	if len(f) < 8 || f[0] != 0x00 {
		return
	}
	op := f[1]
	size := int(binary.LittleEndian.Uint16(f[2:]))
	chk := binary.LittleEndian.Uint32(f[4:])
	data := f[8:]
	if size != len(data) {
		r.fail(op, 0x05)
		return
	}
	r.ops = append(r.ops, op)
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(data[4*i:]) }
	switch op {
	case 0x08: // SYNC
		if r.faults.NoSync || len(data) != 36 {
			return
		}
		val := uint32(0x20120707)
		if r.faults.StubAnswers {
			val = 0
		}
		for i := 0; i < 8; i++ {
			r.ok(op, val, nil)
		}
	case 0x14: // GET_SECURITY_INFO
		if r.chip == ESP32 {
			r.fail(op, 0x05)
			return
		}
		var flags uint32
		if r.faults.SecureBoot {
			flags |= 1
		}
		if r.faults.SecureDownload {
			flags |= 4
		}
		crypt := byte(0)
		if r.faults.FlashEncryption {
			crypt = 1
		}
		chipID := uint32(9)
		if r.chip == ESP32C3 {
			chipID = 5
		}
		d := make([]byte, 20)
		binary.LittleEndian.PutUint32(d[0:], flags)
		d[4] = crypt
		binary.LittleEndian.PutUint32(d[12:], chipID)
		binary.LittleEndian.PutUint32(d[16:], 1)
		r.ok(op, 0, d)
	case 0x0A: // READ_REG
		if len(data) != 4 {
			r.fail(op, 0x05)
			return
		}
		if r.faults.SecureDownload {
			r.fail(op, 0x05)
			return
		}
		r.ok(op, r.readReg(u(0)), nil)
	case 0x09: // WRITE_REG
		if len(data)%16 != 0 || len(data) == 0 || r.faults.SecureDownload {
			r.fail(op, 0x05)
			return
		}
		addr, val, mask := u(0), u(1), u(2)
		r.writeReg = append(r.writeReg, addr)
		r.regs[addr] = r.regs[addr]&^mask | val&mask
		base, usr2, w0, miso := r.spiBase()
		if addr == base && val&(1<<18) != 0 {
			if r.regs[usr2]&0xFF == 0x9F && r.regs[usr2]>>28 == 7 && r.regs[miso] == 23 {
				r.regs[w0] = r.faults.FlashID
			} else {
				r.regs[w0] = 0
			}
			r.regs[base] &^= 1 << 18
		}
		r.ok(op, 0, nil)
	case 0x0D: // SPI_ATTACH
		if len(data) != 8 {
			r.fail(op, 0x05)
			return
		}
		r.attach = append(r.attach, u(0))
		r.ok(op, 0, nil)
	case 0x0B: // SPI_SET_PARAMS
		if len(data) != 24 {
			r.fail(op, 0x05)
			return
		}
		r.params = append(r.params, u(1))
		r.ok(op, 0, nil)
	case 0x0F: // CHANGE_BAUDRATE
		if len(data) != 8 || u(1) != 0 {
			r.fail(op, 0x01)
			return
		}
		r.bauds = append(r.bauds, int(u(0)))
		r.ok(op, 0, nil)
		r.chipBaud = int(u(0))
	case 0x0E: // READ_FLASH_SLOW
		if len(data) != 8 || u(1) > 64 || int(u(0))+int(u(1)) > r.flashSize {
			r.fail(op, 0x01)
			return
		}
		block := make([]byte, 64)
		copy(block, r.flash[u(0):u(0)+u(1)])
		r.ok(op, 0, block)
	case 0x02: // FLASH_BEGIN
		want := 20
		if r.chip == ESP32 {
			want = 16
		}
		if len(data) != want {
			r.fail(op, 0x05)
			return
		}
		eraseSize, blocks, blkSize, off := u(0), u(1), u(2), u(3)
		end := uint64(off) + uint64(eraseSize)
		if off%0x1000 != 0 || end > uint64(r.flashSize) || blkSize != 0x400 {
			r.fail(op, 0x01)
			return
		}
		sectorEnd := (end + 0xFFF) &^ 0xFFF
		for i := uint64(off); i < sectorEnd; i++ {
			r.flash[i] = 0xFF
		}
		r.erases = append(r.erases, Region{off, uint32(sectorEnd - uint64(off))})
		r.beginOff, r.beginSize, r.beginBlks, r.beginBlkSz, r.nextSeq, r.inBegin = off, eraseSize, blocks, blkSize, 0, true
		r.ok(op, 0, nil)
	case 0x03: // FLASH_DATA
		if !r.inBegin || len(data) < 16 {
			r.fail(op, 0x05)
			return
		}
		n, seq := u(0), u(1)
		block := data[16:]
		if int(n) != len(block) || n != r.beginBlkSz || seq != r.nextSeq || seq >= r.beginBlks {
			r.fail(op, 0x01)
			return
		}
		number := r.acks + 1
		if r.faults.ChecksumErrorAt == number || checksum(block) != chk {
			r.fail(op, 0x07)
			return
		}
		stored := append([]byte(nil), block...)
		if r.faults.CorruptAt == number {
			stored[0] ^= 0x01
		}
		at := r.beginOff + seq*r.beginBlkSz
		end := at + uint32(len(stored))
		if int(end) > r.flashSize {
			r.fail(op, 0x08)
			return
		}
		for i, b := range stored {
			r.flash[int(at)+i] &= b // NOR flash programming only clears bits
		}
		r.writes = append(r.writes, Region{at, uint32(len(stored))})
		r.nextSeq++
		r.acks++
		r.ok(op, 0, nil)
		if r.faults.DropAfter > 0 && r.acks >= r.faults.DropAfter {
			r.dropped = true
		}
		if r.faults.SilentAfter > 0 && r.acks >= r.faults.SilentAfter {
			r.silent = true
		}
	case 0x13: // SPI_FLASH_MD5
		if len(data) != 16 {
			r.fail(op, 0x05)
			return
		}
		if r.faults.SilentOnMD5 {
			r.silent = true
			return
		}
		addr, n := u(0), u(1)
		if uint64(addr)+uint64(n) > uint64(r.flashSize) {
			r.fail(op, 0x01)
			return
		}
		sum := md5.Sum(r.flash[addr : addr+n])
		if r.faults.MD5Mismatch {
			sum[0] ^= 0xFF
		}
		r.ok(op, 0, []byte(hex.EncodeToString(sum[:])))
	default:
		r.fail(op, 0x05)
	}
}

func (r *ROM) readReg(addr uint32) uint32 {
	switch {
	case addr == 0x40001000:
		switch r.chip {
		case ESP32:
			return 0x00F01D83
		default:
			return 0x0BADC0DE
		}
	case r.chip == ESP32 && addr == 0x3FF5A000: // EFUSE_BLK0_RDATA0: FLASH_CRYPT_CNT bits 20-26
		if r.faults.FlashEncryption {
			return 1 << 20
		}
		return 0
	case r.chip == ESP32 && addr == 0x3FF5A018: // ABS_DONE_0
		if r.faults.SecureBoot {
			return 1 << 4
		}
		return 0
	}
	return r.regs[addr]
}

func checksum(b []byte) uint32 {
	s := byte(0xEF)
	for _, c := range b {
		s ^= c
	}
	return uint32(s)
}

// ---- SLIP (independent fixture implementation) ----

func encode(p []byte) []byte {
	out := []byte{0xC0}
	for _, b := range p {
		switch b {
		case 0xC0:
			out = append(out, 0xDB, 0xDC)
		case 0xDB:
			out = append(out, 0xDB, 0xDD)
		default:
			out = append(out, b)
		}
	}
	return append(out, 0xC0)
}

type decoder struct {
	in, esc bool
	buf     []byte
}

func (d *decoder) feed(p []byte) [][]byte {
	var out [][]byte
	for _, b := range p {
		switch {
		case b == 0xC0:
			if d.in && len(d.buf) > 0 {
				out = append(out, d.buf)
			}
			d.in, d.esc, d.buf = true, false, nil
		case !d.in:
		case d.esc:
			d.esc = false
			switch b {
			case 0xDC:
				d.buf = append(d.buf, 0xC0)
			case 0xDD:
				d.buf = append(d.buf, 0xDB)
			default:
				d.in = false
			}
		case b == 0xDB:
			d.esc = true
		default:
			d.buf = append(d.buf, b)
		}
	}
	return out
}
