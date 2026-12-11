package firmware

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// ESP application/bootloader image header.
//
// Source: esptool v5.7.0 (commit 9873d4ea12a887fdbe9e769b43c5a121401ba3c4):
//   - docs/en/advanced-topics/firmware-image-format.rst lines 45-55 (8-byte
//     header: magic 0xE9, segment count, SPI mode, size<<4|freq, entry) and
//     lines 101-119 (16-byte extended header: WP pin, drive settings, chip ID
//     u16 at bytes 4-5, min revision, min/max full revision, 4 reserved, hash
//     appended flag at byte 15), lines 124-131 (segment: load address, length,
//     data) and lines 137-141 (zero padding to one byte before a 16-byte
//     boundary, then the XOR checksum seeded with 0xEF; a SHA-256 of the whole
//     image follows when the hash-appended flag is 1);
//   - esptool/bin_image.py lines 245-263 (magic check, at most 16 segments),
//     lines 367-383 (checksum position and computation), lines 750-769
//     (extended header and appended digest), line 723 (extended header struct
//     "<BBBBHBHH" + 4 reserved + hash byte).
//   - esptool/loader.py line 361 (ESP_IMAGE_MAGIC 0xE9) and line 364
//     (ESP_CHECKSUM_MAGIC 0xEF).

const (
	espImageMagic    = 0xE9
	espChecksumSeed  = 0xEF
	espMaxSegments   = 16
	espHeaderLen     = 8 + 16
	espSegHeaderLen  = 8
	espDigestLen     = 32
	espFlashSizeMask = 0xF0
)

// ESPImage is a parsed ESP firmware image (bootloader or application).
type ESPImage struct {
	Segments     int
	FlashMode    byte
	FlashSize    int64 // decoded from the header's high nibble of byte 3; 0 if unknown
	FlashSizeRaw byte  // the raw high nibble
	ChipID       uint16
	MinRevFull   uint16
	MaxRevFull   uint16
	HashAppended bool
	Length       int // bytes from the header to the end of the checksum (and digest)
}

// espFlashSizes maps the header's flash size nibble to bytes. ESP32 accepts
// codes 0-4 (1-16 MB); ESP32-S3 additionally 5-7 (32-128 MB).
// Source: esptool v5.7.0 firmware-image-format.rst line 52 (and the S3 extra
// codes in line 1 of that file); esptool/targets/esp32.py lines 88-97.
func espFlashSize(chip string, code byte) int64 {
	max := byte(4)
	if chip == ChipESP32S3 {
		max = 7
	}
	if code > max {
		return 0
	}
	return int64(1<<20) << code
}

// parseESPImage validates an ESP image that starts at b[0]. b may extend past
// the image; Length reports how much belongs to it. chip selects the flash
// size code table.
func parseESPImage(b []byte, chip string) (ESPImage, error) {
	var img ESPImage
	if len(b) < espHeaderLen {
		return img, fmt.Errorf("image shorter than its %d-byte header", espHeaderLen)
	}
	if b[0] != espImageMagic {
		return img, fmt.Errorf("bad image magic %#02x (want 0xe9)", b[0])
	}
	img.Segments = int(b[1])
	if img.Segments == 0 || img.Segments > espMaxSegments {
		return img, fmt.Errorf("invalid segment count %d (1-%d)", img.Segments, espMaxSegments)
	}
	img.FlashMode = b[2]
	if img.FlashMode > 3 {
		return img, fmt.Errorf("invalid SPI flash mode %d", img.FlashMode)
	}
	img.FlashSizeRaw = (b[3] & espFlashSizeMask) >> 4
	img.FlashSize = espFlashSize(chip, img.FlashSizeRaw)
	ext := b[8:24]
	img.ChipID = binary.LittleEndian.Uint16(ext[4:6])
	img.MinRevFull = binary.LittleEndian.Uint16(ext[7:9])
	img.MaxRevFull = binary.LittleEndian.Uint16(ext[9:11])
	switch ext[15] {
	case 0:
	case 1:
		img.HashAppended = true
	default:
		return img, fmt.Errorf("invalid hash-appended flag %d", ext[15])
	}
	pos := espHeaderLen
	sum := byte(espChecksumSeed)
	for i := 0; i < img.Segments; i++ {
		if len(b)-pos < espSegHeaderLen {
			return img, fmt.Errorf("segment %d header truncated", i)
		}
		size := binary.LittleEndian.Uint32(b[pos+4:])
		pos += espSegHeaderLen
		if uint64(size) > uint64(len(b)-pos) {
			return img, fmt.Errorf("segment %d length %d exceeds the file", i, size)
		}
		for _, c := range b[pos : pos+int(size)] {
			sum ^= c
		}
		pos += int(size)
	}
	pos += 15 - pos%16
	if pos >= len(b) {
		return img, fmt.Errorf("checksum byte missing")
	}
	if b[pos] != sum {
		return img, fmt.Errorf("checksum mismatch (stored %#02x, computed %#02x)", b[pos], sum)
	}
	pos++
	if img.HashAppended {
		if len(b)-pos < espDigestLen {
			return img, fmt.Errorf("appended SHA-256 missing")
		}
		d := sha256.Sum256(b[:pos])
		if !bytes.Equal(d[:], b[pos:pos+espDigestLen]) {
			return img, fmt.Errorf("appended SHA-256 does not match the image")
		}
		pos += espDigestLen
	}
	img.Length = pos
	return img, nil
}
