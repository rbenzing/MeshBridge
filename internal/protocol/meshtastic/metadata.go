package meshtastic

import (
	"math"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// FieldMeta describes a section field for editors. It is derived from the
// same rule data and type ranges that EditSection enforces (settings_rules.go
// and convertValue), so an editor that respects it builds only values the
// edit validation accepts, apart from cross-field checks (for example
// modem_preset needs use_preset, FIXED_PIN needs fixed_pin).
type FieldMeta struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Access Access `json:"access"`
	Secret bool   `json:"secret,omitempty"`
	// Options lists enum values in schema order; Allowed is false for values
	// the schema deprecates or MeshBridge policy excludes.
	Options []EnumOption `json:"options,omitempty"`
	// Integer bounds (inclusive). ZeroDefault: 0 is accepted as "firmware
	// default" even when below Min; Extra lists further accepted values.
	Min         *int64  `json:"min,omitempty"`
	Max         *int64  `json:"max,omitempty"`
	ZeroDefault bool    `json:"zeroDefault,omitempty"`
	Extra       []int64 `json:"extra,omitempty"`
	// Values, when set, are the only accepted integers.
	Values []int64 `json:"values,omitempty"`
	// MaxItems > 0: an editable repeated field, replaced as a whole list of at
	// most MaxItems elements that each meet the bounds above (Unique: no
	// duplicates).
	MaxItems int  `json:"maxItems,omitempty"`
	Unique   bool `json:"unique,omitempty"`
	// String (UTF-8 bytes, no NUL) and bytes length bounds; Lengths lists the
	// only accepted lengths when set.
	MinBytes       int    `json:"minBytes,omitempty"`
	MaxBytes       int    `json:"maxBytes,omitempty"`
	Lengths        []int  `json:"lengths,omitempty"`
	PrintableASCII bool   `json:"printableAscii,omitempty"`
	NotBlank       bool   `json:"notBlank,omitempty"`
	Note           string `json:"note,omitempty"`
}

// EnumOption is one value of an enum field.
type EnumOption struct {
	Name       string `json:"name"`
	Number     int32  `json:"number"`
	Deprecated bool   `json:"deprecated,omitempty"`
	Allowed    bool   `json:"allowed"`
}

// intRange is the representable range of an editable integer kind; ok is
// false for kinds EditSection does not edit.
func intRange(k protoreflect.Kind) (lo, hi int64, ok bool) {
	switch k {
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return 0, math.MaxUint32, true
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return math.MinInt32, math.MaxInt32, true
	}
	return 0, 0, false
}

// enumAllowed reports whether EditSection accepts the enum value.
func (r rule) enumAllowed(ev protoreflect.EnumValueDescriptor) bool {
	return !deprecated(ev.Options()) && r.allowsEnum(ev.Number())
}

// meta builds the metadata of one leaf from its rule.
func meta(path string, fd protoreflect.FieldDescriptor, r rule) FieldMeta {
	m := FieldMeta{Path: path, Type: typeName(fd), Access: r.access, Secret: r.secret, Note: r.note}
	if fd.Kind() == protoreflect.EnumKind {
		vs := fd.Enum().Values()
		for i := 0; i < vs.Len(); i++ {
			ev := vs.Get(i)
			m.Options = append(m.Options, EnumOption{Name: string(ev.Name()), Number: int32(ev.Number()), Deprecated: deprecated(ev.Options()),
				Allowed: r.access == AccessEditable && r.enumAllowed(ev)})
		}
	}
	if r.access != AccessEditable || (fd.IsList() && r.maxItems == 0) {
		return m
	}
	m.MaxItems, m.Unique, m.Values = r.maxItems, r.unique, r.values
	if lo, hi, ok := intRange(fd.Kind()); ok {
		if r.ranged {
			lo, hi = max(lo, r.min), min(hi, r.max)
			m.ZeroDefault, m.Extra = r.zeroOK, r.extra
		}
		m.Min, m.Max = &lo, &hi
	}
	if fd.Kind() == protoreflect.StringKind || fd.Kind() == protoreflect.BytesKind {
		m.MinBytes, m.MaxBytes, m.Lengths = r.minLen, r.maxLen, r.lens
		m.PrintableASCII, m.NotBlank = r.printableASCII, r.nonBlank
	}
	return m
}

// fieldMetas lists the metadata of every leaf of a section in schema order.
func (s *sectionDef) fieldMetas() []FieldMeta {
	var out []FieldMeta
	walkLeaves(s.message(), "", func(path string, chain []protoreflect.FieldDescriptor) {
		out = append(out, meta(path, chain[len(chain)-1], s.rule(path)))
	})
	return out
}
