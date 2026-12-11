package firmware_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

// FuzzParseManifest: hostile manifests never panic, and any accepted
// manifest re-validates and round-trips through its canonical form.
func FuzzParseManifest(f *testing.F) {
	for _, r := range []release{espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic), espRelease(fw.ChipESP32, fw.ProjectMeshCore), uf2Release(fw.ChipRP2040)} {
		b, _ := json.Marshal(r.m)
		f.Add(b)
	}
	f.Add([]byte(`{"format":"meshbridge.firmware-manifest/1","format":"x"}`))
	f.Add([]byte(`[[[[[[[[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]]]]]]]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := fw.ParseManifest(bytes.NewReader(data))
		if err != nil {
			if fw.RefusalCode(err) == "" {
				t.Fatalf("untyped error %v", err)
			}
			return
		}
		if err := m.Validate(); err != nil {
			t.Fatalf("accepted manifest fails Validate: %v", err)
		}
		c, err := m.Canonical()
		if err != nil {
			t.Fatal(err)
		}
		m2, err := fw.ParseManifest(bytes.NewReader(c))
		if err != nil {
			t.Fatalf("canonical form does not parse: %v", err)
		}
		c2, _ := m2.Canonical()
		if !bytes.Equal(c, c2) {
			t.Fatal("canonical form is not stable")
		}
	})
}

// FuzzParseUF2: accepted files satisfy the documented invariants.
func FuzzParseUF2(f *testing.F) {
	f.Add(firmwaresim.UF2(fw.FamilyNRF52840, 0x26000, bytes.Repeat([]byte{1}, 700)))
	f.Add(firmwaresim.UF2(fw.FamilyRP2040, 0x10000000, []byte("x")))
	f.Add(make([]byte, 512))
	f.Fuzz(func(t *testing.T, data []byte) {
		info, err := fw.ParseUF2(data)
		if err != nil {
			return
		}
		if info.Blocks*512 != len(data) || info.EndAddress <= info.FirstAddress || info.PayloadBytes <= 0 ||
			info.PayloadBytes > int64(info.Blocks)*476 || int64(info.EndAddress-info.FirstAddress) < info.PayloadBytes {
			t.Fatalf("invariants broken: %+v (len %d)", info, len(data))
		}
	})
}

// FuzzSLIPDecode: decoding never panics, frames respect the bound, and any
// frame re-encodes and decodes to itself.
func FuzzSLIPDecode(f *testing.F) {
	f.Add(fw.SLIPEncode([]byte{0x01, 0x08, 0xC0, 0xDB}), 2)
	f.Add([]byte{0xC0, 0xDB, 0x00, 0xC0, 0xC0}, 3)
	f.Add([]byte("noise\xc0\x01\xdb\xdc\xc0"), 7)
	f.Fuzz(func(t *testing.T, data []byte, split int) {
		if split < 0 || split > len(data) {
			split = len(data) / 2
		}
		frames, _ := fw.SLIPDecode(64, data[:split], data[split:])
		for _, fr := range frames {
			if len(fr) == 0 || len(fr) > 64 {
				t.Fatalf("frame length %d", len(fr))
			}
			again, _ := fw.SLIPDecode(64, fw.SLIPEncode(fr))
			if len(again) != 1 || !bytes.Equal(again[0], fr) {
				t.Fatalf("round trip %x -> %x", fr, again)
			}
		}
	})
}

// FuzzParseESPImage: accepted images stay within the buffer and the parse is
// deterministic.
func FuzzParseESPImage(f *testing.F) {
	f.Add(firmwaresim.ESPImage(9, 3, []byte("seed payload"), true))
	f.Add(firmwaresim.ESPImage(0, 2, bytes.Repeat([]byte{0xC3}, 100), false))
	f.Add([]byte{0xE9, 16, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, chip := range []string{fw.ChipESP32, fw.ChipESP32S3} {
			img, err := fw.ParseESPImage(data, chip)
			if err != nil {
				continue
			}
			if img.Length <= 0 || img.Length > len(data) || img.Segments < 1 || img.Segments > 16 || img.FlashMode > 3 {
				t.Fatalf("%s: invariants broken %+v (len %d)", chip, img, len(data))
			}
			again, err := fw.ParseESPImage(data[:img.Length], chip)
			if err != nil || again != img {
				t.Fatalf("%s: image does not re-parse from its own length: %v", chip, err)
			}
		}
	})
}

// FuzzParsePartitionTable: accepted tables have bounded, non-empty entries.
func FuzzParsePartitionTable(f *testing.F) {
	f.Add(firmwaresim.PartitionTable(firmwaresim.Heltec8MB()))
	f.Add(bytes.Repeat([]byte{0xFF}, 64))
	f.Fuzz(func(t *testing.T, data []byte) {
		parts, err := fw.ParsePartitionTable(data)
		if err != nil {
			return
		}
		if len(parts) == 0 || len(parts) > 96 {
			t.Fatalf("%d partitions", len(parts))
		}
		for _, p := range parts {
			if p.Size == 0 {
				t.Fatalf("zero-size partition %+v", p)
			}
		}
	})
}

// FuzzImportMeshtastic: hostile upstream .mt.json documents never panic.
func FuzzImportMeshtastic(f *testing.F) {
	if raw, err := os.ReadFile(heltecMTJSON); err == nil {
		f.Add(raw)
	}
	f.Add([]byte(`{"mcu":"esp32s3","hwModel":43,"part":[{"offset":"0x","size":"-1"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := fw.ImportMeshtastic(fw.MeshtasticImport{MTJSON: data, SourceURL: "https://x.example/r", Release: "r"})
		if err == nil {
			if err := m.Validate(); err != nil {
				t.Fatalf("import produced an invalid manifest: %v", err)
			}
		} else if fw.RefusalCode(err) == "" {
			t.Fatalf("untyped error %v", err)
		}
	})
}
