package meshtastic

import (
	"bytes"
	"encoding/hex"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

func TestGoldenConfig(t *testing.T) {
	f, _ := Frame(ConfigRequest(42))
	if hex.EncodeToString(f) != "94c30002182a" {
		t.Fatalf("%x", f)
	}
}
func TestFrameResync(t *testing.T) {
	d := new(Decoder)
	p := []byte{1, 2, 3}
	f, _ := Frame(p)
	var got [][]byte
	add := func(p []byte) { got = append(got, p) }
	d.Feed([]byte{1, 0x94, 0x94, 0xc3, 0xff, 0xff}, add)
	for _, v := range f {
		d.Feed([]byte{v}, add)
	}
	if len(got) != 1 || !bytes.Equal(got[0], p) {
		t.Fatal(got)
	}
}
func TestDecodeGolden(t *testing.T) {
	p, _ := hex.DecodeString("1a0608f8acd19101")
	u, e := Decode(p)
	if e != nil || u.Local != 0x12345678 {
		t.Fatalf("%+v %v", u, e)
	}
}
func TestText(t *testing.T) {
	p, e := TextRequest(0xffffffff, 0x12345678, 0, "Hi")
	if e != nil {
		t.Fatal(e)
	}
	// The original hand-written golden spelled out channel 0 (18 00); proto3
	// omits zero values, so the canonical message is two bytes shorter.
	want, _ := hex.DecodeString("0a1215ffffffff22060801120248693578563412")
	sameToRadio(t, p, want)
	old, _ := hex.DecodeString("0a1415ffffffff180022060801120248693578563412")
	var a, b pb.ToRadio
	if proto.Unmarshal(p, &a) != nil || proto.Unmarshal(old, &b) != nil || !proto.Equal(&a, &b) {
		t.Fatalf("%x does not decode like the original golden %x", p, old)
	}
}
func FuzzDecode(f *testing.F) {
	f.Add([]byte{0x94, 0xc3, 0, 2, 0x38, 1})
	for _, p := range fuzzSeeds(f) {
		fr, _ := Frame(p)
		f.Add(fr)
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p []byte) {
		d := new(Decoder)
		d.Feed(p, func(b []byte) {
			if len(b) > MaxFrame {
				t.Fatal("oversize")
			}
			checkDecode(t, b)
		})
		checkDecode(t, p)
	})
}
func TestTelemetryGolden(t *testing.T) { // PhoneAPI packet from 0x12345678; port 67; battery 75%, voltage 3.75V.
	p := []byte{0x12, 0x14, 0x0d, 0x78, 0x56, 0x34, 0x12, 0x22, 0x0d, 0x08, 0x43, 0x12, 0x09, 0x12, 0x07, 0x08, 0x4b, 0x15, 0x00, 0x00, 0x70, 0x40}
	u, e := Decode(p)
	if e != nil || u.Node == nil || u.Node.Metrics == nil || u.Node.Metrics.Battery == nil || *u.Node.Metrics.Battery != 75 || u.Node.Metrics.Voltage == nil || *u.Node.Metrics.Voltage != 3.75 {
		t.Fatalf("%+v %v", u, e)
	}
}

func TestRoutingRequiresExplicitVariant(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload []byte
		want    string
	}{
		{"empty", nil, "packet"},
		{"route reply", []byte{0x12, 0}, "packet"},
		{"explicit success", []byte{0x18, 0}, "routing"},
		{"explicit error", []byte{0x18, 3}, "routing"},
		{"last variant wins", []byte{0x18, 0, 0x0a, 0}, "packet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := fix(bytesf(varf(nil, 1, 5), 2, tc.payload), 6, 99)
			packet := bytesf(fix(fix(nil, 1, 2), 2, 1), 4, data)
			u, e := Decode(bytesf(nil, 2, packet))
			if e != nil || u.Type != tc.want {
				t.Fatalf("%+v %v", u, e)
			}
			if tc.want == "routing" && (u.RequestID != 99 || u.RoutingFrom != 2 || u.RoutingTo != 1) {
				t.Fatal(u)
			}
		})
	}
}
func TestInvalidIncomingText(t *testing.T) {
	for _, payload := range [][]byte{nil, {0xff}} {
		data := bytesf(varf(nil, 1, 1), 2, payload)
		packet := bytesf(fix(fix(nil, 1, 2), 2, 1), 4, data)
		if _, e := Decode(bytesf(nil, 2, packet)); e == nil {
			t.Fatal("invalid text accepted")
		}
	}
}
