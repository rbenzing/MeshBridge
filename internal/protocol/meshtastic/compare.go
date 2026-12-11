package meshtastic

import (
	"fmt"
	"math"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// SameFieldValue reports whether a client-supplied value (as accepted by
// EditSection, for example JSON-decoded) equals the value DecodeSection
// reported for the field. Bounds are not applied: it only compares.
func SameFieldValue(section, path string, reported, given any) (bool, error) {
	s, e := lookupSection(section)
	if e != nil {
		return false, e
	}
	var chain []protoreflect.FieldDescriptor
	walkLeaves(s.message(), "", func(p string, c []protoreflect.FieldDescriptor) {
		if p == path {
			chain = c
		}
	})
	if chain == nil {
		return false, fmt.Errorf("%s: unknown field %q", section, path)
	}
	fd := chain[len(chain)-1]
	if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.FloatKind || fd.Kind() == protoreflect.Uint64Kind {
		return false, fmt.Errorf("%s.%s cannot be compared with a client value", section, path)
	}
	if fd.IsList() {
		l, e := convertList(fd, rule{access: AccessEditable, maxItems: math.MaxInt}, given, dynamicpb.NewMessage(fd.ContainingMessage()).NewField(fd).List())
		if e != nil {
			return false, e
		}
		out := make([]any, 0, l.Len())
		for i := 0; i < l.Len(); i++ {
			out = append(out, scalarValue(fd, l.Get(i)))
		}
		return sameAny(reported, out), nil
	}
	v, e := convertValue(fd, rule{access: AccessEditable}, given)
	if e != nil {
		return false, e
	}
	return sameAny(reported, scalarValue(fd, v)), nil
}

// SameView reports whether two views of one section hold equal values and
// names the first differing path. Secret values are compared as well; callers
// must not reveal them.
func SameView(a, b SectionView) (bool, string) {
	if a.Section != b.Section || len(a.Fields) != len(b.Fields) {
		return false, "section"
	}
	for i := range a.Fields {
		x, y := a.Fields[i], b.Fields[i]
		if x.Path != y.Path || x.Redacted != y.Redacted || x.Set != y.Set || !sameAny(x.Value, y.Value) {
			return false, x.Path
		}
	}
	return true, ""
}

func sameAny(a, b any) bool {
	switch x := a.(type) {
	case []byte:
		y, ok := b.([]byte)
		return ok && string(x) == string(y)
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y) // NaN-safe
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameAny(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			if !sameAny(v, y[k]) {
				return false
			}
		}
		return true
	}
	return a == b
}
