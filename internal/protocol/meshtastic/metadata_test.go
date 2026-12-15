package meshtastic

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The metadata exposed to editors must accept and reject exactly what the
// edit validation (convertValue with the same rule) accepts and rejects at
// every edge, for every editable field of every section.
func TestFieldMetadataMatchesValidation(t *testing.T) {
	checked := 0
	for _, s := range sectionsOrder {
		chains := map[string][]protoreflect.FieldDescriptor{}
		walkLeaves(s.message(), "", func(p string, c []protoreflect.FieldDescriptor) { chains[p] = c })
		for _, m := range s.fieldMetas() {
			fd := chains[m.Path][len(chains[m.Path])-1]
			r := s.rule(m.Path)
			accepts := func(v any) bool {
				if fd.IsList() { // bounds apply to every element
					_, e := convertScalar(fd, r, v)
					return e == nil
				}
				_, e := convertValue(fd, r, v)
				return e == nil
			}
			if m.Access != AccessEditable {
				if m.Min != nil || m.MaxBytes != 0 {
					t.Errorf("%s.%s: bounds on a non-editable field", s.id, m.Path)
				}
				continue
			}
			if s.kind != kindChannel || s.index == 0 {
				checked++ // the matrix counts the eight identical channel slots once
			}
			if m.MaxItems > 0 {
				list := func(n int) bool {
					items := make([]any, n)
					for i := range items {
						items[i] = *m.Min + int64(i)
					}
					_, e := convertList(fd, r, items, (&pb.Config_LoRaConfig{}).ProtoReflect().NewField(fd).List())
					return e == nil
				}
				if !list(m.MaxItems) || list(m.MaxItems+1) {
					t.Errorf("%s.%s: list limit %d not enforced as advertised", s.id, m.Path, m.MaxItems)
				}
			}
			switch {
			case m.Min != nil:
				lo, hi := *m.Min, *m.Max
				for _, v := range []int64{lo, hi} {
					if !accepts(v) {
						t.Errorf("%s.%s: bound %d rejected", s.id, m.Path, v)
					}
				}
				for _, v := range []int64{lo - 1, hi + 1} {
					want := ((m.ZeroDefault && v == 0) || contains(m.Extra, v)) && (m.Values == nil || contains(m.Values, v))
					if accepts(v) != want {
						t.Errorf("%s.%s: %d accepted=%v, metadata says %v", s.id, m.Path, v, !want, want)
					}
				}
				if m.ZeroDefault && !accepts(int64(0)) {
					t.Errorf("%s.%s: zero default rejected", s.id, m.Path)
				}
				for _, v := range m.Extra {
					if !accepts(v) {
						t.Errorf("%s.%s: extra value %d rejected", s.id, m.Path, v)
					}
				}
			case fd.Kind() == protoreflect.StringKind:
				ok := strings.Repeat("a", max(m.MaxBytes, 1))
				if m.MaxBytes == 0 || !accepts(ok) || accepts(ok+"a") {
					t.Errorf("%s.%s: string bound %d not enforced as advertised", s.id, m.Path, m.MaxBytes)
				}
				if m.MinBytes > 0 && accepts("") {
					t.Errorf("%s.%s: empty string accepted below minBytes", s.id, m.Path)
				}
			case fd.Kind() == protoreflect.BytesKind:
				for n := 0; n <= 33; n++ {
					want := contains(m.Lengths, n) || (len(m.Lengths) == 0 && n >= m.MinBytes && n <= m.MaxBytes)
					if accepts(bytes.Repeat([]byte{0}, n)) != want {
						t.Errorf("%s.%s: %d bytes accepted=%v, metadata says %v", s.id, m.Path, n, !want, want)
					}
				}
			case fd.Kind() == protoreflect.EnumKind:
				for _, o := range m.Options {
					if accepts(o.Name) != o.Allowed || accepts(int64(o.Number)) != o.Allowed {
						t.Errorf("%s.%s: option %s allowed=%v not matched by validation", s.id, m.Path, o.Name, o.Allowed)
					}
					if o.Deprecated && o.Allowed {
						t.Errorf("%s.%s: deprecated option %s allowed", s.id, m.Path, o.Name)
					}
				}
			}
		}
	}
	if checked != 133 {
		t.Fatalf("checked %d editable fields, the matrix lists 133", checked)
	}
}

func contains[T comparable](s []T, v T) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Reads and the section list carry the same metadata.
func TestFieldMetadataExposed(t *testing.T) {
	lora := mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Lora{Lora: &pb.Config_LoRaConfig{UsePreset: true}}})
	v, err := DecodeSection("config.lora", lora, ViewOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var info SectionInfo
	for _, s := range Sections() {
		if s.ID == "config.lora" {
			info = s
		}
	}
	if len(info.Fields) != len(v.Fields) {
		t.Fatal("section list and read disagree")
	}
	for i, f := range v.Fields {
		a, _ := json.Marshal(f.FieldMeta)
		b, _ := json.Marshal(info.Fields[i])
		if !bytes.Equal(a, b) {
			t.Fatalf("%s: %s vs %s", f.Path, a, b)
		}
		switch f.Path {
		case "hop_limit":
			if *f.Min != 1 || *f.Max != 7 {
				t.Fatal(f.FieldMeta)
			}
		case "modem_preset":
			allowed := map[string]bool{}
			for _, o := range f.Options {
				allowed[o.Name] = o.Allowed
			}
			if len(f.Options) != 14 || !allowed["LONG_FAST"] || allowed["LONG_SLOW"] || allowed["NARROW_FAST"] || f.Options[0].Name != "LONG_FAST" {
				t.Fatalf("%+v", f.Options)
			}
		case "region":
			if f.Options[0].Allowed || f.Min != nil {
				t.Fatal("unsupported field advertises edits")
			}
		}
	}
	ch := Sections()[len(configRules())+len(moduleRules())]
	for _, f := range ch.Fields {
		if f.Path == "settings.psk" && (!f.Secret || !contains(f.Lengths, 32) || len(f.Lengths) != 4) {
			t.Fatalf("%+v", f)
		}
		if f.Path == "settings.name" && f.MaxBytes != 11 {
			t.Fatalf("%+v", f)
		}
	}
}

// Enabling a disabled slot without touching its key: allowed when the key is
// empty (firmware uses the primary key), refused when the stored one-byte
// key would make the channel unencrypted or use the public default key.
func TestEnableChannelSlot(t *testing.T) {
	slot := func(psk []byte) []byte {
		return mustMarshal(&pb.Channel{Index: 3, Role: pb.Channel_DISABLED, Settings: &pb.ChannelSettings{Psk: psk, Name: "Three"}})
	}
	out, _, err := EditSection("channel.3", slot(nil), map[string]any{"role": "SECONDARY"}, EditOptions{})
	if err != nil {
		t.Fatal("role-only enable of an empty-key slot needs no secret opt-in:", err)
	}
	var c pb.Channel
	if err = proto.Unmarshal(out, &c); err != nil || c.Role != pb.Channel_SECONDARY || len(c.GetSettings().GetPsk()) != 0 {
		t.Fatal(&c, err)
	}
	secret := bytes.Repeat([]byte{7}, 32)
	out, v, err := EditSection("channel.3", slot(secret), map[string]any{"role": "SECONDARY"}, EditOptions{})
	if b, _ := json.Marshal(v); err != nil || bytes.Contains(b, []byte("BwcHBwcH")) || !bytes.Contains(out, secret) {
		t.Fatalf("unchanged key must be kept and never shown: %v %s", err, b)
	}
	for _, psk := range [][]byte{{0}, {1}, {10}} {
		if _, _, err = EditSection("channel.3", slot(psk), map[string]any{"role": "SECONDARY"}, EditOptions{}); err == nil || !strings.Contains(err.Error(), "settings.psk") {
			t.Fatalf("key %v: %v", psk, err)
		}
		if _, _, err = EditSection("channel.3", slot(psk), map[string]any{"role": "SECONDARY", "settings.psk": []byte{2}}, EditOptions{AllowSecrets: true}); err != nil {
			t.Fatalf("explicit default key %v refused: %v", psk, err)
		}
	}
	// Renaming an enabled slot is not an enable and stays allowed.
	enabled := mustMarshal(&pb.Channel{Index: 3, Role: pb.Channel_SECONDARY, Settings: &pb.ChannelSettings{Psk: []byte{1}}})
	if _, _, err = EditSection("channel.3", enabled, map[string]any{"settings.name": "Ops"}, EditOptions{}); err != nil {
		t.Fatal(err)
	}
}
