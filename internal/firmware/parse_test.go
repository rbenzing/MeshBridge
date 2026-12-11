package firmware_test

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

func TestSLIPRoundTripAndNoise(t *testing.T) {
	pkt := []byte{0x01, 0xC0, 0xDB, 0x02, 0xDB, 0xDC, 0xC0}
	enc := fw.SLIPEncode(pkt)
	if bytes.Count(enc, []byte{0xC0}) != 2 || enc[0] != 0xC0 || enc[len(enc)-1] != 0xC0 {
		t.Fatalf("escaping left raw 0xC0 inside the frame: % x", enc)
	}
	// Boot-log noise before the frame, the frame split across reads, then a
	// second frame sharing nothing with the first.
	stream := append([]byte("boot:0x0 waiting for download\r\n"), enc...)
	frames, dropped := fw.SLIPDecode(64, stream[:10], stream[10:20], stream[20:], fw.SLIPEncode([]byte{9}))
	if len(frames) != 2 || !bytes.Equal(frames[0], pkt) || !bytes.Equal(frames[1], []byte{9}) {
		t.Fatalf("frames %x", frames)
	}
	if dropped == 0 {
		t.Fatal("noise outside frames was not counted")
	}
}

func TestSLIPInvalidEscapeAndOversizeResync(t *testing.T) {
	bad := []byte{0xC0, 0x01, 0xDB, 0x00, 0x02, 0xC0}
	big := append([]byte{0xC0}, bytes.Repeat([]byte{7}, 100)...)
	big = append(big, 0xC0)
	good := fw.SLIPEncode([]byte{1, 2, 3})
	frames, dropped := fw.SLIPDecode(16, bad, big, good)
	if len(frames) != 1 || !bytes.Equal(frames[0], []byte{1, 2, 3}) {
		t.Fatalf("expected only the good frame, got %x", frames)
	}
	if dropped < 2 {
		t.Fatalf("dropped %d, want the invalid escape and the oversize frame counted", dropped)
	}
	frames, _ = fw.SLIPDecode(16, []byte{0xC0, 0xC0, 0xC0})
	if len(frames) != 0 {
		t.Fatal("empty frames must be ignored")
	}
}

func TestESPImage(t *testing.T) {
	img := firmwaresim.ESPImage(9, 3, []byte("payload-data-1234"), true)
	got, err := fw.ParseESPImage(append(img, 0xFF, 0xFF), fw.ChipESP32S3)
	if err != nil {
		t.Fatal(err)
	}
	if got.ChipID != 9 || got.FlashSize != 8<<20 || !got.HashAppended || got.Length != len(img) || got.Segments != 1 {
		t.Fatalf("%+v", got)
	}
	if g, _ := fw.ParseESPImage(firmwaresim.ESPImage(0, 7, []byte("x"), false), fw.ChipESP32); g.FlashSize != 0 {
		t.Fatal("ESP32 has no 128 MB flash size code")
	}
	if g, err := fw.ParseESPImage(firmwaresim.ESPImage(9, 7, []byte("x"), false), fw.ChipESP32S3); err != nil || g.FlashSize != 128<<20 {
		t.Fatalf("S3 code 7: %+v %v", g, err)
	}
	mut := func(f func([]byte)) []byte {
		b := append([]byte(nil), img...)
		f(b)
		return b
	}
	cases := map[string][]byte{
		"short":           img[:10],
		"magic":           mut(func(b []byte) { b[0] = 0xE8 }),
		"no segments":     mut(func(b []byte) { b[1] = 0 }),
		"17 segments":     mut(func(b []byte) { b[1] = 17 }),
		"flash mode":      mut(func(b []byte) { b[2] = 4 }),
		"hash flag":       mut(func(b []byte) { b[8+15] = 2 }),
		"segment length":  mut(func(b []byte) { binary.LittleEndian.PutUint32(b[28:], 0xFFFFFF) }),
		"checksum":        mut(func(b []byte) { b[32] ^= 1 }),
		"sha256":          mut(func(b []byte) { b[len(b)-1] ^= 1 }),
		"truncated sha":   img[:len(img)-5],
		"truncated chksm": firmwaresim.ESPImage(9, 3, []byte("abcd"), false)[:40],
	}
	for name, b := range cases {
		if _, err := fw.ParseESPImage(b, fw.ChipESP32S3); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPartitionTableRoundTripAndErrors(t *testing.T) {
	parts := firmwaresim.Heltec8MB()
	raw := firmwaresim.PartitionTable(parts)
	got, err := fw.ParsePartitionTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(parts) {
		t.Fatalf("got %d partitions", len(got))
	}
	for i := range parts {
		if got[i] != parts[i] {
			t.Fatalf("partition %d: %+v want %+v", i, got[i], parts[i])
		}
	}
	md5Bad := append([]byte(nil), raw...)
	md5Bad[len(parts)*32+20] ^= 1
	magicBad := append([]byte(nil), raw...)
	magicBad[32] = 0
	noEnd := bytes.Repeat(raw[:32], 0xC00/32)
	for name, b := range map[string][]byte{"md5": md5Bad, "magic": magicBad, "no end": noEnd, "empty": bytes.Repeat([]byte{0xFF}, 64)} {
		if _, err := fw.ParsePartitionTable(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// bootApp0 is the first OTA entry of arduino-esp32 2.0.17
// tools/partitions/boot_app0.bin (commit 5e19e086c43d0fa5e5a596497ff8f11a0a43f6c2),
// which both Meshtastic and MeshCore factory images write at 0xE000:
// ota_seq 1, label and state 0xFF, crc 0x4743989a.
var bootApp0 = append(append(append([]byte{0x01, 0, 0, 0}, bytes.Repeat([]byte{0xFF}, 24)...)), 0x9a, 0x98, 0x43, 0x47)

func TestOTADataMatchesUpstreamVectorAndSelection(t *testing.T) {
	if !bytes.Equal(firmwaresim.OTAEntry(1), bootApp0) {
		t.Fatalf("CRC differs from boot_app0.bin: % x", firmwaresim.OTAEntry(1))
	}
	parts := firmwaresim.Heltec8MB()
	erased := bytes.Repeat([]byte{0xFF}, 32)
	for name, tc := range map[string]struct {
		e0, e1 []byte
		want   string
	}{
		"erased boots ota_0":       {erased, erased, "app0"},
		"boot_app0 selects app0":   {bootApp0, erased, "app0"},
		"seq 2 selects app1":       {firmwaresim.OTAEntry(2), erased, "app1"},
		"higher valid seq wins":    {firmwaresim.OTAEntry(3), firmwaresim.OTAEntry(4), "app1"},
		"bad crc entry is ignored": {append(firmwaresim.OTAEntry(2)[:28], 1, 2, 3, 4), bootApp0, "app0"},
	} {
		got, err := fw.BootPartition(parts, tc.e0, tc.e1)
		if err != nil || got.Name != tc.want {
			t.Errorf("%s: got %q %v, want %q", name, got.Name, err, tc.want)
		}
	}
	invalid := firmwaresim.OTAEntry(2)
	binary.LittleEndian.PutUint32(invalid[24:], 3) // ESP_OTA_IMG_INVALID
	if got, _ := fw.BootPartition(parts, invalid, bootApp0); got.Name != "app0" {
		t.Errorf("invalid-state entry selected %q", got.Name)
	}
	factory := []fw.Partition{{Name: "factory", Type: "app", SubType: "factory", Offset: 0x10000, Size: 0x100000}}
	if got, err := fw.BootPartition(factory, nil, nil); err != nil || got.Name != "factory" {
		t.Errorf("factory-only table: %v %v", got, err)
	}
}

func TestUF2Parse(t *testing.T) {
	payload := bytes.Repeat([]byte{0xAB}, 1000)
	good := firmwaresim.UF2(fw.FamilyNRF52840, 0x26000, payload)
	info, err := fw.ParseUF2(good)
	if err != nil {
		t.Fatal(err)
	}
	if info.Blocks != 4 || info.Family != fw.FamilyNRF52840 || info.FirstAddress != 0x26000 || info.EndAddress != 0x26400 {
		t.Fatalf("%+v", info)
	}
	mut := func(block int, off int, v uint32) []byte {
		b := append([]byte(nil), good...)
		binary.LittleEndian.PutUint32(b[block*512+off:], v)
		return b
	}
	cases := map[string][]byte{
		"empty":         nil,
		"not 512":       good[:700],
		"magic0":        mut(1, 0, 1),
		"magic1":        mut(1, 4, 1),
		"magic end":     mut(2, 508, 1),
		"flags":         mut(0, 8, 0x2001),
		"no family":     mut(0, 8, 0),
		"block number":  mut(2, 20, 7),
		"block count":   mut(3, 24, 9),
		"payload 0":     mut(0, 16, 0),
		"payload 477":   mut(0, 16, 477),
		"unaligned":     mut(0, 12, 0x26001),
		"family change": mut(3, 28, fw.FamilyRP2040),
		"overlap":       mut(1, 12, 0x26080),
		"address wrap":  mut(3, 12, 0xFFFFFF80),
	}
	for name, b := range cases {
		if _, err := fw.ParseUF2(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestInfoUF2(t *testing.T) {
	// RP2040 boot ROM text, byte for byte (pico-bootrom-rp2040 b2 bootrom/info_uf2.txt).
	rp := "UF2 Bootloader v3.0\r\nModel: Raspberry Pi RP2\r\nBoard-ID: RPI-RP2\r\n"
	info, err := fw.ParseInfoUF2([]byte(rp))
	if err != nil || info.BoardID != "RPI-RP2" || info.Model != "Raspberry Pi RP2" {
		t.Fatalf("%+v %v", info, err)
	}
	info, err = fw.ParseInfoUF2([]byte(firmwaresim.InfoUF2("Adafruit Feather nRF52840 Express", "nRF52840-Feather-revE")))
	if err != nil || info.BoardID != "nRF52840-Feather-revE" {
		t.Fatalf("%+v %v", info, err)
	}
	for name, s := range map[string]string{
		"empty":     "",
		"not uf2":   "Hello\nBoard-ID: x\n",
		"no board":  "UF2 Bootloader 1\nModel: x\n",
		"too large": "UF2 Bootloader 1\nBoard-ID: x\n" + strings.Repeat("a", 5000),
	} {
		if _, err := fw.ParseInfoUF2([]byte(s)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFlashSizeFromJEDEC(t *testing.T) {
	for id, want := range map[uint32]int64{
		0x1740EF: 8 << 20, 0x1640C8: 4 << 20, 0x184020: 16 << 20, 0x1940EF: 32 << 20,
		0x2040EF: 64 << 20, 0x3640C2: 4 << 20, 0x00071F: 4 << 20, 0x00041F: 512 << 10,
		0xFFFFFF: 0, 0x000000: 0, 0xFFFF3F: 0, 0x1140EF: 0, 0x00021F: 0,
	} {
		if got := fw.FlashSizeFromID(id); got != want {
			t.Errorf("%06x: got %d want %d", id, got, want)
		}
	}
}
