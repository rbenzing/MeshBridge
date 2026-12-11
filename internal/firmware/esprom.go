package firmware

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// ESP ROM serial loader client (no flasher stub is ever uploaded).
//
// Sources, esptool v5.7.0 (commit 9873d4ea12a887fdbe9e769b43c5a121401ba3c4):
//   - docs/en/advanced-topics/serial-protocol.rst lines 42-54 (request: 0x00,
//     command, u16 size, u32 checksum, data), lines 65-77 (response: 0x01,
//     command, u16 size, u32 value, data), lines 100-114 (ROM status: the
//     final four data bytes; byte Size-4 is 0 on success, Size-3 the error),
//     lines 119-167 (ROM error codes), lines 177 (read until the response
//     command matches), lines 211-245 (command opcodes and argument layouts),
//     lines 325-346 (checksum: 0xEF XOR each data byte, only for *_DATA),
//     lines 421-428 (FLASH_BEGIN erases; last block padded with 0xFF),
//     lines 451-457 (SPI_FLASH_MD5; ROM answers with 32 ASCII hex digits),
//     lines 473-497 (SPI_ATTACH: 8-byte request to the ROM).
//   - esptool/loader.py lines 290-337 (opcodes), 340 (ROM_INVALID_RECV_MSG
//     0x05), 345 (ROM FLASH_WRITE_SIZE 0x400), 571-651 (command and response
//     matching, unsupported-command detection), 653-702 (status bytes follow
//     resp_data_len), 708-722 (SYNC payload 07 07 12 20 + 32 x 0x55; a value of
//     0 means a flasher stub answered), 93-107 (timeouts: default 3 s, sync
//     0.1 s, MD5 8 s/MB, erase 40 s/MB), 134-139 (timeout_per_mb never below
//     the default), 1166-1199 (FLASH_BEGIN; the fifth "encrypted" word is not
//     sent to the ESP32 ROM), 1201-1222 (FLASH_DATA), 1609-1626 (MD5),
//     1629-1639 (CHANGE_BAUDRATE: second word 0 for the ROM), 1812-1826
//     (SPI_ATTACH), 1910-1939 (SPI_SET_PARAMS values), 1941-2074
//     (run_spiflash_command register sequence), 996-1014 (READ_REG and
//     WRITE_REG layouts), 1252-1325 (GET_SECURITY_INFO 20-byte layout and flag
//     bits).
//   - esptool/targets/esp32.py lines 398-416 (READ_FLASH_SLOW 0x0E: offset and
//     length of at most 64 bytes; 64 data bytes returned).

const (
	romFlashBegin     = 0x02
	romFlashData      = 0x03
	romSync           = 0x08
	romWriteReg       = 0x09
	romReadReg        = 0x0A
	romSPISetParams   = 0x0B
	romSPIAttach      = 0x0D
	romReadFlashSlow  = 0x0E
	romChangeBaud     = 0x0F
	romSPIFlashMD5    = 0x13
	romGetSecInfo     = 0x14
	romInvalidRecvMsg = 0x05
	romBlockSize      = 0x400
	romReadSlowBlock  = 64
	romMaxFrame       = 4096
)

var romErrors = map[byte]string{
	0x00: "undefined error", 0x01: "invalid input parameter", 0x02: "out of memory",
	0x03: "failed to send message", 0x04: "failed to receive message",
	0x05: "invalid message format", 0x06: "wrong result", 0x07: "checksum error",
	0x08: "flash write error (read-back CRC mismatch)", 0x09: "flash read error",
	0x0a: "flash read length error", 0x0b: "deflate failed", 0x0c: "deflate Adler32 error",
	0x0d: "deflate parameter error", 0x0e: "invalid RAM binary size",
	0x0f: "invalid RAM binary address", 0x64: "invalid parameter", 0x65: "invalid format",
	0x66: "description too long", 0x67: "bad encoding description", 0x69: "insufficient storage",
}

var (
	errLinkLost    = errors.New("serial link lost")
	errTimeout     = errors.New("no response from the device before the timeout")
	errUnsupported = errors.New("command not supported by this ROM")
)

type romError struct {
	op   byte
	code byte
}

func (e *romError) Error() string {
	msg := romErrors[e.code]
	if msg == "" {
		msg = "unknown error"
	}
	return fmt.Sprintf("ROM loader rejected command %#02x: %s (%#02x)", e.op, msg, e.code)
}

// Port is an exclusively owned serial port. transport.ControlPort satisfies it.
// Read may return (0, nil) when no data is available; it must return within a
// few hundred milliseconds.
type Port interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	SetDTR(asserted bool) error
	SetRTS(asserted bool) error
	SetBaud(baud int) error
	Flush() error
	Close() error
}

type romClient struct {
	port    Port
	dec     *slipDecoder
	queue   [][]byte
	buf     []byte
	timeout time.Duration
}

func newROMClient(p Port, timeout time.Duration) *romClient {
	return &romClient{port: p, dec: newSLIPDecoder(romMaxFrame), buf: make([]byte, 4096), timeout: timeout}
}

func checksum(data []byte) uint32 {
	s := byte(0xEF)
	for _, b := range data {
		s ^= b
	}
	return uint32(s)
}

func (c *romClient) send(op byte, data []byte, chk uint32) error {
	pkt := make([]byte, 8+len(data))
	pkt[1] = op
	binary.LittleEndian.PutUint16(pkt[2:], uint16(len(data)))
	binary.LittleEndian.PutUint32(pkt[4:], chk)
	copy(pkt[8:], data)
	frame := slipEncode(pkt)
	for len(frame) > 0 {
		n, err := c.port.Write(frame)
		if err != nil {
			return fmt.Errorf("%w: %v", errLinkLost, err)
		}
		if n == 0 {
			return fmt.Errorf("%w: write made no progress", errLinkLost)
		}
		frame = frame[n:]
	}
	return nil
}

// nextFrame returns the next decoded frame before deadline.
func (c *romClient) nextFrame(deadline time.Time) ([]byte, error) {
	for {
		if len(c.queue) > 0 {
			f := c.queue[0]
			c.queue = c.queue[1:]
			return f, nil
		}
		if !time.Now().Before(deadline) {
			return nil, errTimeout
		}
		n, err := c.port.Read(c.buf)
		if n > 0 {
			c.queue = append(c.queue, c.dec.Feed(c.buf[:n])...)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errLinkLost, err)
		}
		if n == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
}

// command sends op and waits for the matching response.
func (c *romClient) command(op byte, data []byte, chk uint32, timeout time.Duration) (uint32, []byte, error) {
	if err := c.send(op, data, chk); err != nil {
		return 0, nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		f, err := c.nextFrame(deadline)
		if err != nil {
			return 0, nil, err
		}
		if len(f) < 8 || f[0] != 0x01 {
			continue
		}
		size := int(binary.LittleEndian.Uint16(f[2:]))
		body := f[8:]
		if size > len(body) {
			continue // truncated or corrupted frame
		}
		body = body[:size]
		if f[1] == op {
			return binary.LittleEndian.Uint32(f[4:]), body, nil
		}
		if len(body) >= 2 && body[0] != 0 && body[1] == romInvalidRecvMsg {
			c.drain(200 * time.Millisecond)
			return 0, nil, errUnsupported
		}
	}
}

// check runs a command and validates the status bytes that follow respLen
// bytes of response data.
func (c *romClient) check(op byte, data []byte, chk uint32, respLen int, timeout time.Duration) (uint32, []byte, error) {
	val, body, err := c.command(op, data, chk, timeout)
	if err != nil {
		return 0, nil, err
	}
	if len(body) < respLen+2 {
		if len(body) >= 2 && body[0] != 0 {
			return 0, nil, &romError{op: op, code: body[1]}
		}
		return 0, nil, fmt.Errorf("ROM response to %#02x too short (%d bytes)", op, len(body))
	}
	if body[respLen] != 0 {
		return 0, nil, &romError{op: op, code: body[respLen+1]}
	}
	return val, body[:respLen], nil
}

// drain discards input for d, used after an unsupported-command reply (the
// ROM repeats it) and after SYNC (the ROM answers each SYNC several times).
func (c *romClient) drain(d time.Duration) {
	deadline := time.Now().Add(d)
	for {
		if _, err := c.nextFrame(deadline); err != nil {
			return
		}
	}
}

func (c *romClient) resetDecoder() {
	c.queue = nil
	c.dec = newSLIPDecoder(romMaxFrame)
}

var syncPayload = func() []byte {
	b := []byte{0x07, 0x07, 0x12, 0x20}
	for i := 0; i < 32; i++ {
		b = append(b, 0x55)
	}
	return b
}()

// sync performs one SYNC exchange. It reports whether a flasher stub (value 0)
// rather than the ROM answered.
func (c *romClient) sync(timeout time.Duration) (stub bool, err error) {
	val, _, err := c.command(romSync, syncPayload, 0, timeout)
	if err != nil {
		return false, err
	}
	c.drain(100 * time.Millisecond)
	return val == 0, nil
}

func (c *romClient) readReg(addr uint32) (uint32, error) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], addr)
	v, _, err := c.check(romReadReg, b[:], 0, 0, c.timeout)
	return v, err
}

func (c *romClient) writeReg(addr, value, mask uint32) error {
	var b [16]byte
	binary.LittleEndian.PutUint32(b[0:], addr)
	binary.LittleEndian.PutUint32(b[4:], value)
	binary.LittleEndian.PutUint32(b[8:], mask)
	_, _, err := c.check(romWriteReg, b[:], 0, 0, c.timeout)
	return err
}

func le32s(vals ...uint32) []byte {
	b := make([]byte, 4*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint32(b[4*i:], v)
	}
	return b
}

func (c *romClient) spiAttach(value uint32) error {
	_, _, err := c.check(romSPIAttach, le32s(value, 0), 0, 0, c.timeout)
	return err
}

func (c *romClient) spiSetParams(size uint32) error {
	_, _, err := c.check(romSPISetParams, le32s(0, size, 64*1024, 4*1024, 256, 0xFFFF), 0, 0, c.timeout)
	return err
}

func (c *romClient) readFlashSlow(offset uint32, n int) ([]byte, error) {
	out := make([]byte, 0, n)
	for len(out) < n {
		blk := n - len(out)
		if blk > romReadSlowBlock {
			blk = romReadSlowBlock
		}
		_, data, err := c.check(romReadFlashSlow, le32s(offset+uint32(len(out)), uint32(blk)), 0, romReadSlowBlock, c.timeout)
		if err != nil {
			return nil, err
		}
		out = append(out, data[:blk]...)
	}
	return out, nil
}

func perMB(base, perMB time.Duration, size int64) time.Duration {
	t := time.Duration(float64(perMB) * float64(size) / float64(1<<20))
	if t < base {
		return base
	}
	return t
}

func (c *romClient) flashBegin(chip string, offset uint32, size int64, timeout time.Duration) (int, error) {
	blocks := int((size + romBlockSize - 1) / romBlockSize)
	params := le32s(uint32(size), uint32(blocks), romBlockSize, offset)
	if chip != ChipESP32 {
		params = append(params, le32s(0)...) // not an encrypted write
	}
	_, _, err := c.check(romFlashBegin, params, 0, 0, timeout)
	return blocks, err
}

func (c *romClient) flashData(block []byte, seq int) error {
	data := append(le32s(uint32(len(block)), uint32(seq), 0, 0), block...)
	_, _, err := c.check(romFlashData, data, checksum(block), 0, c.timeout)
	return err
}

func (c *romClient) flashMD5(offset uint32, size int64, timeout time.Duration) (string, error) {
	_, data, err := c.check(romSPIFlashMD5, le32s(offset, uint32(size), 0, 0), 0, 32, timeout)
	if err != nil {
		return "", err
	}
	for _, b := range data {
		if !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F') {
			return "", fmt.Errorf("ROM MD5 response is not hexadecimal")
		}
	}
	return string(toLowerASCII(data)), nil
}

func toLowerASCII(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

func (c *romClient) changeBaud(baud int) error {
	_, _, err := c.command(romChangeBaud, le32s(uint32(baud), 0), 0, c.timeout)
	return err
}

// securityInfo is the 20-byte GET_SECURITY_INFO response.
type securityInfo struct {
	Flags         uint32
	FlashCryptCnt byte
	ChipID        uint32
}

func (c *romClient) getSecurityInfo() (securityInfo, error) {
	_, data, err := c.check(romGetSecInfo, nil, 0, 20, c.timeout)
	if err != nil {
		return securityInfo{}, err
	}
	return securityInfo{
		Flags:         binary.LittleEndian.Uint32(data[0:]),
		FlashCryptCnt: data[4],
		ChipID:        binary.LittleEndian.Uint32(data[12:]),
	}, nil
}
