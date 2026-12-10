package meshtastic

import (
	"bytes"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// sameToRadio checks that got encodes the same ToRadio as the golden bytes.
// protobuf-go emits oneof members after regular fields, so byte order may
// differ from a field-number-ordered golden while the message is identical.
// Frames must have identical headers (and therefore lengths).
func sameToRadio(t *testing.T, got, want []byte) {
	t.Helper()
	if len(got) >= 4 && bytes.Equal(got[:2], []byte{0x94, 0xc3}) {
		if len(want) < 4 || !bytes.Equal(got[:4], want[:4]) {
			t.Fatalf("frame header %x, want %x", got, want)
		}
		got, want = got[4:], want[4:]
	}
	var g, w pb.ToRadio
	if e := proto.Unmarshal(got, &g); e != nil {
		t.Fatalf("%x: %v", got, e)
	}
	if e := proto.Unmarshal(want, &w); e != nil {
		t.Fatalf("golden %x: %v", want, e)
	}
	if !proto.Equal(&g, &w) || len(got) != len(want) {
		t.Fatalf("got %x (%v), want %x (%v)", got, &g, want, &w)
	}
}

// Test-only raw encoders built on the official protowire package. They let
// tests construct inputs the generated types cannot express (duplicate fields,
// wrong wire types, unknown fields, out-of-range varints).

func varf(p []byte, n, v uint64) []byte {
	p = protowire.AppendTag(p, protowire.Number(n), protowire.VarintType)
	return protowire.AppendVarint(p, v)
}
func fix(p []byte, n uint64, v uint32) []byte {
	p = protowire.AppendTag(p, protowire.Number(n), protowire.Fixed32Type)
	return protowire.AppendFixed32(p, v)
}
func bytesf(p []byte, n uint64, v []byte) []byte {
	p = protowire.AppendTag(p, protowire.Number(n), protowire.BytesType)
	return protowire.AppendBytes(p, v)
}
