package firmware

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strings"
)

// ESP-IDF partition table and OTA data, read from the device for "update"
// plans and parsed from factory images for "full install" plans.
//
// Sources, ESP-IDF v4.4.7 (commit 0ae6ac430a6b9bce7f2e3ac7e2de3a8654d6b442,
// the IDF used by arduino-esp32 2.0.17, which both Meshtastic and MeshCore ESP32
// targets build against):
//   - components/partition_table/gen_esp32part.py line 24
//     (MAX_PARTITION_LENGTH 0xC00), line 25 (MD5 entry: 0xEB 0xEB + 14 x 0xFF +
//     16-byte MD5 of the preceding entries), lines 37-38 (type app 0x00, data
//     0x01), lines 57-74 (subtypes: app factory 0x00, test 0x20; data ota 0x00,
//     phy 0x01, nvs 0x02, coredump 0x03, nvs_keys 0x04, efuse 0x05, undefined
//     0x06, esphttpd 0x80, fat 0x81, spiffs 0x82), lines 28 and 327-329
//     (ota_N = 0x10 + N, 16 slots), lines 283-300 (binary parsing: 32-byte
//     entries, 32 x 0xFF terminates), lines 319 and 442-455 (entry magic
//     0xAA 0x50 and struct "<2sBBLL16sL").
//   - components/bootloader_support/include/esp_flash_partitions.h lines 48-65
//     (esp_ota_select_entry_t {ota_seq, seq_label[20], ota_state, crc}; state
//     values NEW 0, PENDING_VERIFY 1, VALID 2, INVALID 3, ABORTED 4).
//   - components/bootloader_support/src/bootloader_common_loader.c lines 40-63
//     (crc = esp_rom_crc32_le(UINT32_MAX, &ota_seq, 4); an entry is invalid when
//     ota_seq is 0xFFFFFFFF or state is INVALID or ABORTED) and lines 102-124
//     (the valid entry with the larger ota_seq is active).
//   - components/bootloader_support/src/bootloader_utility.c lines 327-415
//     (no valid entry: boot factory if present, else ota_0; otherwise slot =
//     (ota_seq - 1) % number of OTA app partitions).
// The CRC equivalence with Go's crc32.Update(0xFFFFFFFF, IEEE, ...) is checked
// in tests against arduino-esp32 2.0.17 tools/partitions/boot_app0.bin.

const (
	PartitionTableOffset = 0x8000
	partitionTableMaxLen = 0xC00
	partitionEntryLen    = 32

	partTypeApp     = 0x00
	partTypeData    = 0x01
	partSubFactory  = 0x00
	partSubOTABase  = 0x10
	partSubOTACount = 16
	partSubTest     = 0x20
	partSubOTAData  = 0x00
)

var (
	partEntryMagic = []byte{0xAA, 0x50}
	partMD5Magic   = []byte{0xEB, 0xEB}
)

// Partition is one ESP-IDF partition table entry.
type Partition struct {
	Name    string `json:"name"`
	Type    string `json:"type"`    // "app", "data" or "0xNN"
	SubType string `json:"subtype"` // e.g. "ota_0", "factory", "nvs", "spiffs" or "0xNN"
	Offset  uint32 `json:"offset"`
	Size    uint32 `json:"size"`
}

func (p Partition) end() uint64 { return uint64(p.Offset) + uint64(p.Size) }

// isApp reports a bootable application partition (factory or ota_N).
func (p Partition) isApp() bool {
	if p.Type != "app" {
		return false
	}
	return p.SubType == "factory" || strings.HasPrefix(p.SubType, "ota_")
}

var subtypeNames = map[byte]map[byte]string{
	partTypeApp: {partSubFactory: "factory", partSubTest: "test"},
	partTypeData: {0x00: "ota", 0x01: "phy", 0x02: "nvs", 0x03: "coredump", 0x04: "nvs_keys",
		0x05: "efuse", 0x06: "undefined", 0x80: "esphttpd", 0x81: "fat", 0x82: "spiffs"},
}

func typeName(t byte) string {
	switch t {
	case partTypeApp:
		return "app"
	case partTypeData:
		return "data"
	}
	return fmt.Sprintf("0x%02x", t)
}

func subtypeName(t, s byte) string {
	if t == partTypeApp && s >= partSubOTABase && s < partSubOTABase+partSubOTACount {
		return fmt.Sprintf("ota_%d", s-partSubOTABase)
	}
	if n, ok := subtypeNames[t][s]; ok {
		return n
	}
	return fmt.Sprintf("0x%02x", s)
}

// parsePartitionTable parses the binary table (at most 0xC00 bytes are
// considered). An MD5 entry, when present, must match.
func parsePartitionTable(b []byte) ([]Partition, error) {
	if len(b) > partitionTableMaxLen {
		b = b[:partitionTableMaxLen]
	}
	var out []Partition
	h := md5.New()
	for o := 0; o+partitionEntryLen <= len(b); o += partitionEntryLen {
		e := b[o : o+partitionEntryLen]
		if bytes.Equal(e, bytes.Repeat([]byte{0xFF}, partitionEntryLen)) {
			if len(out) == 0 {
				return nil, fmt.Errorf("partition table is empty")
			}
			return out, nil
		}
		if bytes.Equal(e[:2], partMD5Magic) {
			if !bytes.Equal(e[16:], h.Sum(nil)) {
				return nil, fmt.Errorf("partition table MD5 entry does not match")
			}
			continue
		}
		if !bytes.Equal(e[:2], partEntryMagic) {
			return nil, fmt.Errorf("partition entry %d has bad magic", o/partitionEntryLen)
		}
		h.Write(e)
		name := e[12:28]
		if i := bytes.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		p := Partition{
			Name:    strings.ToValidUTF8(string(name), "?"),
			Type:    typeName(e[2]),
			SubType: subtypeName(e[2], e[3]),
			Offset:  binary.LittleEndian.Uint32(e[4:]),
			Size:    binary.LittleEndian.Uint32(e[8:]),
		}
		if p.Size == 0 {
			return nil, fmt.Errorf("partition %q has zero size", p.Name)
		}
		out = append(out, p)
	}
	return nil, fmt.Errorf("partition table has no end marker")
}

// otaEntry is one esp_ota_select_entry_t.
type otaEntry struct {
	Seq   uint32
	State uint32
	CRC   uint32
}

const (
	otaStateInvalid = 3
	otaStateAborted = 4
)

func parseOTAEntry(b []byte) otaEntry {
	return otaEntry{
		Seq:   binary.LittleEndian.Uint32(b[0:]),
		State: binary.LittleEndian.Uint32(b[24:]),
		CRC:   binary.LittleEndian.Uint32(b[28:]),
	}
}

func otaSeqCRC(seq uint32) uint32 {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], seq)
	return crc32.Update(0xFFFFFFFF, crc32.IEEETable, b[:])
}

func (e otaEntry) valid() bool {
	if e.Seq == 0xFFFFFFFF || e.State == otaStateInvalid || e.State == otaStateAborted {
		return false
	}
	return e.CRC == otaSeqCRC(e.Seq)
}

// bootPartition returns the application partition the second-stage bootloader
// will select, given the partition table and the two 32-byte OTA data entries
// (the first 32 bytes of each of the two otadata sectors). It returns an error
// when the selection cannot be determined without guessing.
func bootPartition(table []Partition, ota0, ota1 []byte) (Partition, error) {
	var factory *Partition
	slots := map[int]Partition{}
	hasOTAData := false
	for i := range table {
		p := table[i]
		switch {
		case p.Type == "app" && p.SubType == "factory":
			factory = &table[i]
		case p.Type == "app" && strings.HasPrefix(p.SubType, "ota_"):
			var n int
			fmt.Sscanf(p.SubType, "ota_%d", &n)
			slots[n] = p
		case p.Type == "data" && p.SubType == "ota":
			hasOTAData = true
		}
	}
	appCount := len(slots)
	for n := 0; n < appCount; n++ {
		if _, ok := slots[n]; !ok {
			return Partition{}, fmt.Errorf("OTA slots are not contiguous from ota_0")
		}
	}
	if !hasOTAData {
		if factory != nil {
			return *factory, nil
		}
		return Partition{}, fmt.Errorf("no otadata and no factory partition")
	}
	if len(ota0) < 32 || len(ota1) < 32 {
		return Partition{}, fmt.Errorf("otadata entries missing")
	}
	e0, e1 := parseOTAEntry(ota0), parseOTAEntry(ota1)
	v0, v1 := e0.valid(), e1.valid()
	if appCount == 0 || (!v0 && !v1) {
		if factory != nil {
			return *factory, nil
		}
		if p, ok := slots[0]; ok {
			return p, nil
		}
		return Partition{}, fmt.Errorf("no bootable application partition")
	}
	active := e0
	switch {
	case v0 && v1:
		if e1.Seq > e0.Seq {
			active = e1
		}
	case v1:
		active = e1
	}
	return slots[int((active.Seq-1)%uint32(appCount))], nil
}
