package meshtastic

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// validateStrict rejects encodings that proto.Unmarshal accepts but silently
// resolves: a known field with the wrong wire type (kept as an unknown field),
// a repeated non-repeated field or two members of one oneof (last one wins),
// and out-of-range bool/32-bit varints (truncated). Settings are only edited
// and written back when their reported encoding is unambiguous, so an edit can
// never emit both a new value and a stale, differently encoded copy.
// Unknown fields are allowed and preserved by the caller.
func validateStrict(b []byte, md protoreflect.MessageDescriptor) error {
	seen := map[protowire.Number]bool{}
	oneofs := map[protoreflect.FullName]protowire.Number{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		if typ == protowire.StartGroupType || typ == protowire.EndGroupType {
			return errors.New("protobuf group encoding is not used by Meshtastic")
		}
		n = protowire.ConsumeFieldValue(num, typ, b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		val := b[:n]
		b = b[n:]
		fd := md.Fields().ByNumber(num)
		if fd == nil {
			continue
		}
		if err := checkFieldValue(fd, typ, val); err != nil {
			return fmt.Errorf("%s: %w", fd.Name(), err)
		}
		if fd.IsList() {
			continue
		}
		if seen[num] {
			return fmt.Errorf("%s: duplicate field", fd.Name())
		}
		seen[num] = true
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
			if prev, ok := oneofs[o.FullName()]; ok && prev != num {
				return fmt.Errorf("%s: more than one oneof member", o.Name())
			}
			oneofs[o.FullName()] = num
		}
	}
	return nil
}

func wireTypeOf(k protoreflect.Kind) protowire.Type {
	switch k {
	case protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind, protoreflect.FloatKind:
		return protowire.Fixed32Type
	case protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind, protoreflect.DoubleKind:
		return protowire.Fixed64Type
	case protoreflect.StringKind, protoreflect.BytesKind, protoreflect.MessageKind:
		return protowire.BytesType
	default:
		return protowire.VarintType
	}
}

func checkFieldValue(fd protoreflect.FieldDescriptor, typ protowire.Type, val []byte) error {
	want := wireTypeOf(fd.Kind())
	if fd.IsList() && typ == protowire.BytesType && want != protowire.BytesType {
		packed, n := protowire.ConsumeBytes(val)
		if n < 0 {
			return protowire.ParseError(n)
		}
		for len(packed) > 0 {
			n = protowire.ConsumeFieldValue(fd.Number(), want, packed)
			if n < 0 {
				return protowire.ParseError(n)
			}
			if err := checkScalar(fd, want, packed[:n]); err != nil {
				return err
			}
			packed = packed[n:]
		}
		return nil
	}
	if typ != want {
		return fmt.Errorf("wire type %d, schema requires %d", typ, want)
	}
	return checkScalar(fd, typ, val)
}

func checkScalar(fd protoreflect.FieldDescriptor, typ protowire.Type, val []byte) error {
	switch fd.Kind() {
	case protoreflect.MessageKind:
		v, n := protowire.ConsumeBytes(val)
		if n < 0 {
			return protowire.ParseError(n)
		}
		return validateStrict(v, fd.Message())
	case protoreflect.StringKind:
		v, n := protowire.ConsumeBytes(val)
		if n < 0 {
			return protowire.ParseError(n)
		}
		if !utf8.Valid(v) {
			return errors.New("invalid UTF-8")
		}
		return nil
	}
	if typ != protowire.VarintType {
		return nil
	}
	v, n := protowire.ConsumeVarint(val)
	if n < 0 {
		return protowire.ParseError(n)
	}
	switch fd.Kind() {
	case protoreflect.BoolKind:
		if v > 1 {
			return errors.New("bool value out of range")
		}
	case protoreflect.Uint32Kind:
		if v > math.MaxUint32 {
			return errors.New("uint32 value out of range")
		}
	case protoreflect.Int32Kind:
		if s := int64(v); s < math.MinInt32 || s > math.MaxInt32 {
			return errors.New("int32 value out of range")
		}
	case protoreflect.EnumKind:
		// No Meshtastic enum defines negative values.
		if v > math.MaxInt32 {
			return errors.New("enum value out of range")
		}
	case protoreflect.Sint32Kind:
		if s := protowire.DecodeZigZag(v); s < math.MinInt32 || s > math.MaxInt32 {
			return errors.New("sint32 value out of range")
		}
	}
	return nil
}

// rawField returns the encoded value of the last length-delimited occurrence of
// field num. It is used only after validateStrict, where at most one exists, to
// keep exact reported bytes for revision and network-proof digests.
func rawField(b []byte, num protowire.Number) []byte {
	var out []byte
	for len(b) > 0 {
		n, typ, l := protowire.ConsumeTag(b)
		if l < 0 {
			return nil
		}
		b = b[l:]
		l = protowire.ConsumeFieldValue(n, typ, b)
		if l < 0 {
			return nil
		}
		if n == num && typ == protowire.BytesType {
			out, _ = protowire.ConsumeBytes(b[:l])
		}
		b = b[l:]
	}
	return out
}
