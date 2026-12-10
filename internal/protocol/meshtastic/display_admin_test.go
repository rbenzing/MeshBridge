package meshtastic

import (
	"bytes"
	"testing"
)

func TestDisplayAdminWire(t *testing.T) {
	r, e := ReadDisplayRequest(0x12345678, 0x11223344)
	want := []byte{0x94, 0xc3, 0, 24, 0x0a, 22, 0x15, 0x78, 0x56, 0x34, 0x12, 0x22, 8, 0x08, 6, 0x12, 2, 0x28, 4, 0x18, 1, 0x35, 0x44, 0x33, 0x22, 0x11, 0x50, 1}
	if e != nil || !bytes.Equal(r, want) {
		t.Fatalf("got %x err %v want %x", r, e, want)
	}
}
func TestEditDisplayPreservesUnknown(t *testing.T) {
	cfg := []byte{0x2a, 7, 0x08, 60, 0x38, 1, 0x80, 1, 1}
	n := uint32(90)
	v, d, e := EditDisplayConfig(cfg, DisplayEdit{Confirm: true, ScreenOnSeconds: &n})
	if e != nil || d.ScreenOnSeconds != 90 || d.OLED != 1 || !bytes.Contains(v, []byte{0x80, 1, 1}) {
		t.Fatalf("%x %+v %v", v, d, e)
	}
	if _, _, e = EditDisplayConfig([]byte{0x2a, 4, 8, 1, 8, 2}, DisplayEdit{Confirm: true, ScreenOnSeconds: &n}); e == nil {
		t.Fatal("duplicate accepted")
	}
	if _, e = WriteDisplayRequest(1, 2, cfg, []byte{1}); e == nil {
		t.Fatal("bad key accepted")
	}
}

func TestExtendedDisplayEdits(t *testing.T) {
	cfg := bytesf(nil, 5, varf(varf(varf(varf(nil, 1, 60), 7, 1), 16, 1), 3, 30))
	c := uint32(45)
	b := true
	out, d, e := EditDisplayConfig(cfg, DisplayEdit{Confirm: true, CarouselSeconds: &c, Bold: &b, WakeOnMotion: &b})
	if e != nil || d.CarouselSeconds != 45 || !d.Bold || !d.WakeOnMotion || d.OLED != 1 || d.ScreenOnSeconds != 60 || !bytes.Contains(out, []byte{0x80, 1, 1}) {
		t.Fatalf("%x %+v %v", out, d, e)
	}
	b = false
	c = 0
	_, d, e = EditDisplayConfig(out, DisplayEdit{Confirm: true, CarouselSeconds: &c, Bold: &b, WakeOnMotion: &b})
	if e != nil || d.Bold || d.WakeOnMotion || d.CarouselSeconds != 0 {
		t.Fatalf("%+v %v", d, e)
	}
	for _, n := range []uint32{1, 14, 901} {
		if _, _, e = EditDisplayConfig(cfg, DisplayEdit{Confirm: true, CarouselSeconds: &n}); e == nil {
			t.Fatal("invalid carousel accepted")
		}
	}
	for _, v := range [][]byte{varf(varf(nil, 3, 15), 3, 30), varf(nil, 9, 2), varf(nil, 10, 3), varf(nil, 1, 1<<32)} {
		if _, e = ValidateDisplayConfig(bytesf(nil, 5, v)); e == nil {
			t.Fatal("invalid wire accepted")
		}
	}
}
