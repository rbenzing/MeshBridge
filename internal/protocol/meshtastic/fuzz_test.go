package meshtastic

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// fuzzSeeds returns the reference-client fixtures (FromRadio and ToRadio
// payloads) as fuzz seeds; regression seeds live in testdata/fuzz/.
func fuzzSeeds(f *testing.F) [][]byte {
	raw, e := os.ReadFile(filepath.Join("testdata", "reference_fixtures.json"))
	if e != nil {
		f.Fatal(e)
	}
	var doc struct{ Fixtures []refFixture }
	if e = json.Unmarshal(raw, &doc); e != nil {
		f.Fatal(e)
	}
	var out [][]byte
	for _, fx := range doc.Fixtures {
		b, e := hex.DecodeString(fx.Hex)
		if e != nil {
			f.Fatal(e)
		}
		out = append(out, b)
	}
	return out
}

// checkDecode asserts Decode's output invariants for arbitrary input.
func checkDecode(t *testing.T, p []byte) {
	u, e := Decode(p)
	if len(p) > MaxFrame && e == nil {
		t.Fatal("oversized payload decoded")
	}
	if e != nil {
		return
	}
	if c := u.ChannelInfo; c != nil && (c.Index >= maxChannels || c.Role > 2 || len(c.Name) > 12) {
		t.Fatalf("invalid channel info %+v", c)
	}
	if a := u.AdminDisplay; a != nil {
		if a.RequestID == 0 || a.From == 0 || a.To == 0 || (len(a.Passkey) != 0 && len(a.Passkey) != 8) {
			t.Fatalf("uncorrelated admin reply %+v", a)
		}
		if _, e := DecodeSection(a.Section, a.Config, ViewOptions{}); e != nil {
			t.Fatalf("admin reply section does not decode: %v", e)
		}
	}
	if u.Type == "routing" && (u.RequestID == 0 || u.RoutingFrom == 0 || u.RoutingTo == 0 || u.RoutingChannel > 7) {
		t.Fatalf("invalid routing %+v", u)
	}
	if m := u.Message; m != nil && (m.Text == "" || m.Channel > 7 || m.From == 0) {
		t.Fatalf("invalid text %+v", m)
	}
	if n := u.Node; n != nil && n.Metrics != nil && n.Metrics.Battery != nil && *n.Metrics.Battery > 101 {
		t.Fatalf("implausible battery %+v", n.Metrics)
	}
}

// FuzzDecoderFeed checks that framing is independent of how the stream is
// chunked, never emits more than MaxFrame bytes, and round-trips Frame.
func FuzzDecoderFeed(f *testing.F) {
	for _, p := range fuzzSeeds(f) {
		fr, _ := Frame(p)
		f.Add(append([]byte("debug text\r\n\x94"), fr...), uint8(3))
	}
	f.Add([]byte{0x94, 0xc3, 0x02, 0x01, 0x94, 0xc3, 0, 1, 7}, uint8(1)) // oversize header then a frame
	f.Add([]byte{0x94, 0xc3, 0, 5, 1, 2}, uint8(2))                      // truncated frame
	f.Fuzz(func(t *testing.T, stream []byte, chunk uint8) {
		var whole, parts [][]byte
		new(Decoder).Feed(stream, func(b []byte) { whole = append(whole, append([]byte(nil), b...)) })
		d := new(Decoder)
		step := int(chunk%17) + 1
		for i := 0; i < len(stream); i += step {
			d.Feed(stream[i:min(i+step, len(stream))], func(b []byte) { parts = append(parts, append([]byte(nil), b...)) })
		}
		if len(whole) != len(parts) {
			t.Fatalf("chunking changed frame count: %d vs %d", len(whole), len(parts))
		}
		for i := range whole {
			if len(whole[i]) > MaxFrame || !bytes.Equal(whole[i], parts[i]) {
				t.Fatalf("frame %d differs or oversized", i)
			}
		}
		if len(stream) <= MaxFrame {
			fr, e := Frame(stream)
			if e != nil {
				t.Fatal(e)
			}
			var got [][]byte
			new(Decoder).Feed(fr, func(b []byte) { got = append(got, b) })
			if len(got) != 1 || !bytes.Equal(got[0], stream) {
				t.Fatalf("Frame round trip failed")
			}
		} else if _, e := Frame(stream); e == nil {
			t.Fatal("oversized frame built")
		}
	})
}

// FuzzEditSection feeds arbitrary payloads and edits into the settings layer.
// A successful edit must produce a strictly valid payload of the same section
// whose unknown fields and unedited fields are unchanged.
func FuzzEditSection(f *testing.F) {
	for _, fx := range fuzzSeeds(f) {
		var fr pb.FromRadio
		if proto.Unmarshal(fx, &fr) != nil {
			continue
		}
		for _, num := range []int32{5, 9, 10} {
			if p := rawField(fx, protowire.Number(num)); p != nil {
				f.Add(uint8(0), p, uint8(0), int64(1), "x")
				f.Add(uint8(num), appendUnknown(p), uint8(num), int64(-1), "Test")
			}
		}
	}
	f.Fuzz(func(t *testing.T, sectionPick uint8, payload []byte, fieldPick uint8, num int64, str string) {
		s := sectionsOrder[int(sectionPick)%len(sectionsOrder)]
		before, e := DecodeSection(s.id, payload, ViewOptions{IncludeSecrets: true})
		if e != nil {
			if _, _, e2 := EditSection(s.id, payload, map[string]any{"x": 1}, EditOptions{AllowSecrets: true}); e2 == nil {
				t.Fatal("edit accepted an invalid payload")
			}
			return
		}
		if len(before.Fields) == 0 {
			return
		}
		field := before.Fields[int(fieldPick)%len(before.Fields)]
		var value any = num
		switch field.Value.(type) {
		case bool:
			value = num%2 == 0
		case string:
			value = str
		case []byte:
			value = []byte(str)
		}
		out, _, e := EditSection(s.id, payload, map[string]any{field.Path: value}, EditOptions{AllowSecrets: true})
		if e != nil {
			return
		}
		if field.Access != AccessEditable {
			t.Fatalf("%s.%s is %s but was edited", s.id, field.Path, field.Access)
		}
		after, e := DecodeSection(s.id, out, ViewOptions{IncludeSecrets: true})
		if e != nil {
			t.Fatalf("edited payload invalid: %v", e)
		}
		_, m0, _ := s.parse(payload)
		_, m1, _ := s.parse(out)
		if !bytes.Equal(m0.GetUnknown(), m1.GetUnknown()) || before.UnknownFields != after.UnknownFields {
			t.Fatal("unknown fields changed")
		}
		for i := range before.Fields {
			if before.Fields[i].Path != field.Path && !equalValue(normalise(before.Fields[i].Value), normalise(after.Fields[i].Value)) {
				t.Fatalf("unedited field %s changed", before.Fields[i].Path)
			}
		}
	})
}

// normalise makes nested message values comparable.
func normalise(v any) any {
	if l, ok := v.([]any); ok {
		out := make([]any, len(l))
		for i, x := range l {
			if m, ok := x.(map[string]any); ok {
				b, _ := json.Marshal(m)
				out[i] = string(b)
			} else {
				out[i] = x
			}
		}
		return out
	}
	return v
}
