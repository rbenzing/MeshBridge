package meshtastic

import (
	"bytes"
	"testing"
)

func TestLocalConfigWireAndAllowlist(t *testing.T) {
	r, e := ReadLocalConfigRequest(0x12345678, 0x11223344, 1)
	want := []byte{0x94, 0xc3, 0, 24, 0x0a, 22, 0x15, 0x78, 0x56, 0x34, 0x12, 0x22, 8, 0x08, 6, 0x12, 2, 0x28, 0, 0x18, 1, 0x35, 0x44, 0x33, 0x22, 0x11, 0x50, 1}
	if e != nil || !bytes.Equal(r, want) {
		t.Fatalf("%x %v", r, e)
	}
	// Device role 2, node-info 10800, unknown length-delimited field.
	unknown := []byte{0xa2, 0x01, 0x03, 0x01, 0x02, 0x03}
	cfg := bytesf(nil, 1, append(varf(varf(nil, 1, 2), 7, 10800), unknown...))
	out, fields, e := EditLocalConfig("device", cfg, LocalConfigEdit{Section: "device", Confirm: true, Changes: map[string]uint32{"nodeInfoInterval": 7200, "disableLED": 1}})
	if e != nil || fields[0].Value != 2 || fields[2].Value != 7200 || fields[5].Value != 1 || !bytes.Contains(out, unknown) {
		t.Fatalf("%x %+v %v", out, fields, e)
	}
	for _, changes := range []map[string]uint32{{"role": 1}, {"unknown": 1}, {"nodeInfoInterval": 3599}, {"disableLED": 2}} {
		if _, _, e = EditLocalConfig("device", cfg, LocalConfigEdit{Section: "device", Confirm: true, Changes: changes}); e == nil {
			t.Fatal("invalid edit accepted", changes)
		}
	}
	for _, bad := range [][]byte{bytesf(nil, 1, varf(varf(nil, 7, 3600), 7, 7200)), bytesf(nil, 1, varf(nil, 8, 2)), bytesf(nil, 2, nil), bytesf(nil, 1, bytesf(nil, 7, nil))} {
		if _, e = DecodeLocalConfig("device", bad); e == nil {
			t.Fatalf("invalid config accepted %x", bad)
		}
	}
	if _, e = WriteLocalConfigRequest(1, 2, 2, cfg, nil); e == nil {
		t.Fatal("wrong variant accepted")
	}
	if _, e = ReadLocalConfigRequest(1, 2, 8); e == nil {
		t.Fatal("security config accepted")
	}
}
