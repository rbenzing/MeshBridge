package firmwaresim

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/rbenzing/meshbridge/internal/firmware"
)

// ESPImage builds a valid ESP image (header, extended header, one segment
// holding payload, padding, XOR checksum and optionally the appended SHA-256)
// as described in esptool's firmware-image-format.rst.
func ESPImage(chipID uint16, flashSizeCode byte, payload []byte, hashAppended bool) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xE9, 1, 2, flashSizeCode<<4 | 0x0F})
	binary.Write(&b, binary.LittleEndian, uint32(0x40080000))
	ext := make([]byte, 16)
	ext[0] = 0xEE
	binary.LittleEndian.PutUint16(ext[4:], chipID)
	if hashAppended {
		ext[15] = 1
	}
	b.Write(ext)
	seg := append([]byte(nil), payload...)
	for len(seg)%4 != 0 {
		seg = append(seg, 0)
	}
	binary.Write(&b, binary.LittleEndian, uint32(0x3FC80000))
	binary.Write(&b, binary.LittleEndian, uint32(len(seg)))
	b.Write(seg)
	sum := byte(0xEF)
	for _, c := range seg {
		sum ^= c
	}
	for b.Len()%16 != 15 {
		b.WriteByte(0)
	}
	b.WriteByte(sum)
	if hashAppended {
		d := sha256.Sum256(b.Bytes())
		b.Write(d[:])
	}
	return b.Bytes()
}

var subtypeCodes = map[string]byte{
	"factory": 0x00, "test": 0x20, "ota": 0x00, "phy": 0x01, "nvs": 0x02, "coredump": 0x03,
	"nvs_keys": 0x04, "efuse": 0x05, "undefined": 0x06, "esphttpd": 0x80, "fat": 0x81, "spiffs": 0x82,
}

// PartitionTable encodes parts in the ESP-IDF binary format, followed by the
// MD5 entry and 0xFF padding to 0xC00 bytes.
func PartitionTable(parts []firmware.Partition) []byte {
	var b bytes.Buffer
	for _, p := range parts {
		e := make([]byte, 32)
		e[0], e[1] = 0xAA, 0x50
		if p.Type == "data" {
			e[2] = 1
		}
		var slot int
		if _, err := fmt.Sscanf(p.SubType, "ota_%d", &slot); err == nil {
			e[3] = byte(0x10 + slot)
		} else {
			e[3] = subtypeCodes[p.SubType]
		}
		binary.LittleEndian.PutUint32(e[4:], p.Offset)
		binary.LittleEndian.PutUint32(e[8:], p.Size)
		copy(e[12:28], p.Name)
		b.Write(e)
	}
	sum := md5.Sum(b.Bytes())
	b.Write([]byte{0xEB, 0xEB})
	b.Write(bytes.Repeat([]byte{0xFF}, 14))
	b.Write(sum[:])
	for b.Len() < 0xC00 {
		b.WriteByte(0xFF)
	}
	return b.Bytes()
}

// OTAEntry encodes an esp_ota_select_entry_t with a valid CRC.
func OTAEntry(seq uint32) []byte {
	e := bytes.Repeat([]byte{0xFF}, 32)
	binary.LittleEndian.PutUint32(e[0:], seq)
	var s [4]byte
	binary.LittleEndian.PutUint32(s[:], seq)
	binary.LittleEndian.PutUint32(e[28:], crc32.Update(0xFFFFFFFF, crc32.IEEETable, s[:]))
	return e
}

// UF2 encodes payload as UF2 blocks of 256 bytes starting at addr.
func UF2(family, addr uint32, payload []byte) []byte {
	n := (len(payload) + 255) / 256
	var b bytes.Buffer
	for i := 0; i < n; i++ {
		blk := make([]byte, 512)
		u := func(o int, v uint32) { binary.LittleEndian.PutUint32(blk[o:], v) }
		u(0, 0x0A324655)
		u(4, 0x9E5D5157)
		u(8, 0x2000)
		u(12, addr+uint32(i*256))
		u(16, 256)
		u(20, uint32(i))
		u(24, uint32(n))
		u(28, family)
		end := (i + 1) * 256
		if end > len(payload) {
			end = len(payload)
		}
		copy(blk[32:], payload[i*256:end])
		u(508, 0x0AB16F30)
		b.Write(blk)
	}
	return b.Bytes()
}

// FactoryImage merges a bootloader, partition table and application the way
// esptool merge_bin does (gaps filled with 0xFF, output starting at 0).
func FactoryImage(bootloaderOffset uint32, bootloader []byte, parts []firmware.Partition, appOffset uint32, app []byte) []byte {
	out := bytes.Repeat([]byte{0xFF}, int(appOffset)+len(app))
	copy(out[bootloaderOffset:], bootloader)
	copy(out[firmware.PartitionTableOffset:], PartitionTable(parts))
	copy(out[appOffset:], app)
	return out
}

// SHA256 returns the lowercase hex SHA-256 of b.
func SHA256(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Heltec8MB is the partition table of Meshtastic heltec-v3 2.7.26 and of
// arduino-esp32 2.0.17 default_8MB.csv.
func Heltec8MB() []firmware.Partition {
	return []firmware.Partition{
		{Name: "nvs", Type: "data", SubType: "nvs", Offset: 0x9000, Size: 0x5000},
		{Name: "otadata", Type: "data", SubType: "ota", Offset: 0xE000, Size: 0x2000},
		{Name: "app0", Type: "app", SubType: "ota_0", Offset: 0x10000, Size: 0x330000},
		{Name: "app1", Type: "app", SubType: "ota_1", Offset: 0x340000, Size: 0x330000},
		{Name: "spiffs", Type: "data", SubType: "spiffs", Offset: 0x670000, Size: 0x180000},
		{Name: "coredump", Type: "data", SubType: "coredump", Offset: 0x7F0000, Size: 0x10000},
	}
}

// InfoUF2 returns an INFO_UF2.TXT body in the Adafruit format.
func InfoUF2(model, boardID string) string {
	return strings.Join([]string{"UF2 Bootloader 0.9.2 lib/nrfx (v2.0.0) lib/tinyusb (0.16.0)", "Model: " + model, "Board-ID: " + boardID, "Date: Jan  1 2026", ""}, "\r\n")
}
