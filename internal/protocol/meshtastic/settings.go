package meshtastic

// Generic, schema-driven access to Meshtastic settings sections: every
// Config and ModuleConfig variant, the eight channel slots and the owner
// (User). Field metadata comes from the generated descriptors of the pinned
// schema; MeshBridge policy (editability, secrecy, bounds, caveats) is kept in
// settings_rules.go and rendered into docs/MESHTASTIC-CONFIG-MATRIX.md.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// Access states what MeshBridge does with a section or field.
type Access string

const (
	// AccessEditable fields are decoded and may be changed with validation.
	AccessEditable Access = "editable"
	// AccessReadOnly fields are decoded and reported; edits are refused
	// (firmware-managed, deprecated or informational).
	AccessReadOnly Access = "read-only"
	// AccessUnsupported fields are decoded but MeshBridge refuses to edit them
	// because the change cannot be validated safely (reason in the matrix).
	AccessUnsupported Access = "unsupported"
)

type sectionKind int

const (
	kindConfig sectionKind = iota
	kindModule
	kindChannel
	kindOwner
)

type sectionDef struct {
	id      string
	kind    sectionKind
	member  protoreflect.FieldDescriptor // Config/ModuleConfig oneof member
	index   int32                        // channel slot
	request int32                        // AdminMessage ConfigType or ModuleConfigType
	access  Access
	note    string // shown to the user; never a firmware source reference
	ref     string // firmware source reference, generated docs only
	rules   map[string]rule
	// check validates an edit (before: the section as read; m: after the
	// changes) and may normalise m to the values firmware will store.
	check func(before, m protoreflect.Message, changed map[string]bool) error
}

var (
	configDesc  = (&pb.Config{}).ProtoReflect().Descriptor()
	configOneof = configDesc.Oneofs().ByName("payload_variant")
	moduleDesc  = (&pb.ModuleConfig{}).ProtoReflect().Descriptor()
	moduleOneof = moduleDesc.Oneofs().ByName("payload_variant")
	channelDesc = (&pb.Channel{}).ProtoReflect().Descriptor()
	userDesc    = (&pb.User{}).ProtoReflect().Descriptor()
	// Package-level initialisation (not init) so that init functions in other
	// files can rely on the section table.
	sectionsOrder = sectionTable()
	sectionByID   = indexSections(sectionsOrder)
)

func indexSections(list []*sectionDef) map[string]*sectionDef {
	out := map[string]*sectionDef{}
	for _, s := range list {
		if out[s.id] != nil {
			panic("meshtastic: duplicate section " + s.id)
		}
		out[s.id] = s
	}
	return out
}

// SectionInfo summarises a settings section for clients.
type SectionInfo struct {
	ID     string `json:"id"`
	Access Access `json:"access"`
	Note   string `json:"note,omitempty"`
	// Firmware is the v2.7.26 reboot/Bluetooth behaviour on set (nil for
	// sections MeshBridge cannot write).
	Firmware *FirmwareEffect `json:"firmware,omitempty"`
	// Fields describes every field (types, access, enum options, bounds).
	Fields []FieldMeta `json:"fields"`
}

// Sections lists every settings section in schema order: config.*, module.*,
// channel.0–channel.7 and owner.
func Sections() []SectionInfo {
	out := make([]SectionInfo, 0, len(sectionsOrder))
	for _, s := range sectionsOrder {
		info := SectionInfo{ID: s.id, Access: s.access, Note: s.note, Fields: s.fieldMetas()}
		if e, err := FirmwareEffectOf(s.id); err == nil {
			info.Firmware = &e
		}
		out = append(out, info)
	}
	return out
}

func lookupSection(id string) (*sectionDef, error) {
	s := sectionByID[id]
	if s == nil {
		return nil, fmt.Errorf("unknown settings section %q", id)
	}
	return s, nil
}

func (s *sectionDef) container() protoreflect.MessageDescriptor {
	switch s.kind {
	case kindConfig:
		return configDesc
	case kindModule:
		return moduleDesc
	case kindChannel:
		return channelDesc
	}
	return userDesc
}

// message returns the descriptor whose fields the section's rules describe.
func (s *sectionDef) message() protoreflect.MessageDescriptor {
	if s.member != nil {
		return s.member.Message()
	}
	return s.container()
}

// parse strictly decodes a section payload (Config, ModuleConfig, Channel or
// User bytes) and returns the container plus the section message within it.
func (s *sectionDef) parse(payload []byte) (proto.Message, protoreflect.Message, error) {
	if len(payload) > MaxFrame {
		return nil, nil, errors.New("settings payload too large")
	}
	md := s.container()
	if e := validateStrict(payload, md); e != nil {
		return nil, nil, fmt.Errorf("%s: %w", s.id, e)
	}
	var m proto.Message
	switch s.kind {
	case kindConfig:
		m = &pb.Config{}
	case kindModule:
		m = &pb.ModuleConfig{}
	case kindChannel:
		m = &pb.Channel{}
	default:
		m = &pb.User{}
	}
	if e := proto.Unmarshal(payload, m); e != nil {
		return nil, nil, e
	}
	r := m.ProtoReflect()
	switch s.kind {
	case kindConfig, kindModule:
		if r.WhichOneof(s.member.ContainingOneof()) != s.member || len(r.GetUnknown()) != 0 {
			return nil, nil, fmt.Errorf("%s: payload is not exactly this section", s.id)
		}
		return m, r.Mutable(s.member).Message(), nil
	case kindChannel:
		if m.(*pb.Channel).GetIndex() != s.index {
			return nil, nil, fmt.Errorf("%s: channel index %d reported", s.id, m.(*pb.Channel).GetIndex())
		}
	}
	return m, r, nil
}

// FieldValue is one decoded leaf field of a section.
type FieldValue struct {
	FieldMeta
	Redacted bool `json:"redacted,omitempty"`
	// Set reports whether a secret field holds a non-empty value; it is the
	// only information exported about a redacted secret.
	Set   bool `json:"set,omitempty"`
	Value any  `json:"value"`
}

// SectionView is a typed, redacted view of a reported section.
type SectionView struct {
	Section string       `json:"section"`
	Fields  []FieldValue `json:"fields"`
	// UnknownFields is true when the radio reported fields newer than the
	// pinned schema. They are preserved byte-for-byte on edit and write.
	UnknownFields bool `json:"unknownFields"`
}

// ViewOptions controls redaction. IncludeSecrets is for explicit backup opt-in only.
type ViewOptions struct{ IncludeSecrets bool }

// EditOptions controls edits. AllowSecrets must be set (after explicit
// operator confirmation) to change fields marked secret.
type EditOptions struct{ AllowSecrets bool }

// DecodeSection strictly decodes a reported section payload into a typed view.
func DecodeSection(section string, payload []byte, opt ViewOptions) (SectionView, error) {
	s, e := lookupSection(section)
	if e != nil {
		return SectionView{}, e
	}
	_, m, e := s.parse(payload)
	if e != nil {
		return SectionView{}, e
	}
	return s.view(m, opt), nil
}

func (s *sectionDef) view(m protoreflect.Message, opt ViewOptions) SectionView {
	v := SectionView{Section: s.id, Fields: []FieldValue{}}
	walkLeaves(s.message(), "", func(path string, chain []protoreflect.FieldDescriptor) {
		r := s.rule(path)
		fv := FieldValue{FieldMeta: meta(path, chain[len(chain)-1], r)}
		value, present := leafValue(m, chain)
		if r.secret {
			fv.Set = present
			if !opt.IncludeSecrets {
				fv.Redacted = true
				v.Fields = append(v.Fields, fv)
				return
			}
		}
		fv.Value = value
		v.Fields = append(v.Fields, fv)
	})
	v.UnknownFields = hasUnknown(m)
	return v
}

// walkLeaves visits every scalar, enum, bytes, string or repeated field,
// descending into singular sub-messages. Paths use proto field names.
func walkLeaves(md protoreflect.MessageDescriptor, prefix string, visit func(string, []protoreflect.FieldDescriptor)) {
	var walk func(md protoreflect.MessageDescriptor, prefix string, chain []protoreflect.FieldDescriptor)
	walk = func(md protoreflect.MessageDescriptor, prefix string, chain []protoreflect.FieldDescriptor) {
		fs := md.Fields()
		for i := 0; i < fs.Len(); i++ {
			fd := fs.Get(i)
			c := append(append([]protoreflect.FieldDescriptor(nil), chain...), fd)
			if fd.Kind() == protoreflect.MessageKind && !fd.IsList() && !fd.IsMap() {
				walk(fd.Message(), prefix+string(fd.Name())+".", c)
				continue
			}
			visit(prefix+string(fd.Name()), c)
		}
	}
	walk(md, prefix, nil)
}

func leafValue(m protoreflect.Message, chain []protoreflect.FieldDescriptor) (any, bool) {
	for _, fd := range chain[:len(chain)-1] {
		m = m.Get(fd).Message() // an absent sub-message reads as its empty default
	}
	fd := chain[len(chain)-1]
	present := m.Has(fd)
	if fd.IsList() {
		l := m.Get(fd).List()
		out := make([]any, 0, l.Len())
		for i := 0; i < l.Len(); i++ {
			out = append(out, scalarValue(fd, l.Get(i)))
		}
		return out, present
	}
	return scalarValue(fd, m.Get(fd)), present
}

func scalarValue(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return v.Bool()
	case protoreflect.EnumKind:
		if ev := fd.Enum().Values().ByNumber(v.Enum()); ev != nil {
			return string(ev.Name())
		}
		return int32(v.Enum())
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return int32(v.Int())
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return v.Int()
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return uint32(v.Uint())
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return v.Uint()
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return v.Float()
	case protoreflect.StringKind:
		return v.String()
	case protoreflect.BytesKind:
		return append([]byte{}, v.Bytes()...) // never nil: JSON encodes it as "", not null
	case protoreflect.MessageKind:
		out := map[string]any{}
		v.Message().Range(func(f protoreflect.FieldDescriptor, x protoreflect.Value) bool {
			if !f.IsList() {
				out[string(f.Name())] = scalarValue(f, x)
			}
			return true
		})
		return out
	}
	return nil
}

func typeName(fd protoreflect.FieldDescriptor) string {
	t := fd.Kind().String()
	switch fd.Kind() {
	case protoreflect.EnumKind:
		t = "enum " + string(fd.Enum().Name())
	case protoreflect.MessageKind:
		t = string(fd.Message().Name())
	}
	if fd.IsList() {
		t = "repeated " + t
	}
	if fd.HasOptionalKeyword() {
		t = "optional " + t
	}
	return t
}

func hasUnknown(m protoreflect.Message) bool {
	if len(m.GetUnknown()) != 0 {
		return true
	}
	found := false
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		if fd.IsList() {
			for i := 0; i < v.List().Len() && !found; i++ {
				found = hasUnknown(v.List().Get(i).Message())
			}
		} else {
			found = hasUnknown(v.Message())
		}
		return !found
	})
	return found
}

func deprecated(opts proto.Message) bool {
	switch o := opts.(type) {
	case *descriptorpb.FieldOptions:
		return o.GetDeprecated()
	case *descriptorpb.EnumValueOptions:
		return o.GetDeprecated()
	}
	return false
}

// EditSection applies validated changes to a freshly read section payload and
// returns the new payload plus its redacted view. Only fields marked editable
// may change, secrets only with AllowSecrets; every other field, including
// unknown fields, is carried through unchanged. Keys are field paths as listed
// by DecodeSection; values are bool, integers (Go integer types, integral
// float64 or json.Number), strings, enum names or numbers, and []byte or
// base64 strings for bytes fields.
func EditSection(section string, payload []byte, changes map[string]any, opt EditOptions) ([]byte, SectionView, error) {
	s, e := lookupSection(section)
	if e != nil {
		return nil, SectionView{}, e
	}
	if s.access != AccessEditable {
		return nil, SectionView{}, fmt.Errorf("%s is %s: %s", s.id, s.access, s.note)
	}
	if len(changes) == 0 {
		return nil, SectionView{}, errors.New("no changes requested")
	}
	container, m, e := s.parse(payload)
	if e != nil {
		return nil, SectionView{}, e
	}
	_, orig, _ := s.parse(payload) // unchanged copy for cross-field checks
	leaves := map[string][]protoreflect.FieldDescriptor{}
	walkLeaves(s.message(), "", func(p string, c []protoreflect.FieldDescriptor) { leaves[p] = c })
	paths := make([]string, 0, len(changes))
	for p := range changes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	changed := map[string]bool{}
	for _, path := range paths {
		chain, ok := leaves[path]
		if !ok {
			return nil, SectionView{}, fmt.Errorf("%s: unknown field %q", s.id, path)
		}
		r := s.rule(path)
		if r.access != AccessEditable {
			return nil, SectionView{}, fmt.Errorf("%s.%s is %s: %s", s.id, path, r.access, r.note)
		}
		if r.secret && !opt.AllowSecrets {
			return nil, SectionView{}, fmt.Errorf("%s.%s is secret; explicit secret edit opt-in required", s.id, path)
		}
		fd := chain[len(chain)-1]
		target := m
		for _, p := range chain[:len(chain)-1] {
			target = target.Mutable(p).Message()
		}
		var val protoreflect.Value
		if fd.IsList() {
			var l protoreflect.List
			l, e = convertList(fd, r, changes[path], target.NewField(fd).List())
			val = protoreflect.ValueOfList(l)
		} else {
			val, e = convertValue(fd, r, changes[path])
		}
		if e != nil {
			return nil, SectionView{}, fmt.Errorf("%s.%s: %w", s.id, path, e)
		}
		target.Set(fd, val)
		changed[path] = true
	}
	if s.check != nil {
		if e = s.check(orig, m, changed); e != nil {
			return nil, SectionView{}, fmt.Errorf("%s: %w", s.id, e)
		}
	}
	out, e := marshal(container)
	if e != nil {
		return nil, SectionView{}, e
	}
	if len(out) > MaxFrame {
		return nil, SectionView{}, errors.New("edited settings exceed the firmware frame limit")
	}
	return out, s.view(m, ViewOptions{}), nil
}

func integer(v any) (int64, error) {
	switch x := v.(type) {
	case int:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int64:
		return x, nil
	case uint:
		if uint64(x) > math.MaxInt64 {
			return 0, errors.New("integer out of range")
		}
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		if x > math.MaxInt64 {
			return 0, errors.New("integer out of range")
		}
		return int64(x), nil
	case float64:
		if x != math.Trunc(x) || math.Abs(x) > 1<<53 {
			return 0, errors.New("expected an integer")
		}
		return int64(x), nil
	case json.Number:
		return x.Int64()
	}
	return 0, fmt.Errorf("expected an integer, got %T", v)
}

func convertValue(fd protoreflect.FieldDescriptor, r rule, v any) (protoreflect.Value, error) {
	if fd.IsList() || fd.Kind() == protoreflect.MessageKind {
		return protoreflect.Value{}, errors.New("repeated and message fields cannot be edited")
	}
	return convertScalar(fd, r, v)
}

// convertList converts a whole-list replacement for an editable repeated
// scalar field into l (an empty list of the field).
func convertList(fd protoreflect.FieldDescriptor, r rule, v any, l protoreflect.List) (protoreflect.List, error) {
	if r.maxItems == 0 || fd.Kind() == protoreflect.MessageKind {
		return nil, errors.New("this repeated field cannot be edited")
	}
	var items []any
	switch x := v.(type) {
	case []any:
		items = x
	case []uint32:
		for _, n := range x {
			items = append(items, n)
		}
	case []int:
		for _, n := range x {
			items = append(items, n)
		}
	case []int64:
		for _, n := range x {
			items = append(items, n)
		}
	default:
		return nil, fmt.Errorf("expected a list, got %T", v)
	}
	if len(items) > r.maxItems {
		return nil, fmt.Errorf("%d items exceed the limit of %d", len(items), r.maxItems)
	}
	seen := map[any]bool{}
	for _, item := range items {
		val, e := convertScalar(fd, r, item)
		if e != nil {
			return nil, e
		}
		if r.unique && seen[val.Interface()] {
			return nil, fmt.Errorf("duplicate item %v", val.Interface())
		}
		seen[val.Interface()] = true
		l.Append(val)
	}
	return l, nil
}

func convertScalar(fd protoreflect.FieldDescriptor, r rule, v any) (protoreflect.Value, error) {
	if fd.Kind() == protoreflect.MessageKind {
		return protoreflect.Value{}, errors.New("message fields cannot be edited")
	}
	switch fd.Kind() {
	case protoreflect.BoolKind:
		b, ok := v.(bool)
		if !ok {
			return protoreflect.Value{}, fmt.Errorf("expected a boolean, got %T", v)
		}
		return protoreflect.ValueOfBool(b), nil
	case protoreflect.EnumKind:
		var ev protoreflect.EnumValueDescriptor
		if name, ok := v.(string); ok {
			ev = fd.Enum().Values().ByName(protoreflect.Name(name))
		} else if n, e := integer(v); e == nil && n >= math.MinInt32 && n <= math.MaxInt32 {
			ev = fd.Enum().Values().ByNumber(protoreflect.EnumNumber(n))
		}
		if ev == nil || !r.enumAllowed(ev) {
			return protoreflect.Value{}, fmt.Errorf("value %v is not an allowed %s", v, fd.Enum().Name())
		}
		return protoreflect.ValueOfEnum(ev.Number()), nil
	case protoreflect.StringKind:
		str, ok := v.(string)
		if !ok {
			return protoreflect.Value{}, fmt.Errorf("expected a string, got %T", v)
		}
		if !utf8.ValidString(str) || strings.ContainsRune(str, 0) {
			return protoreflect.Value{}, errors.New("string must be UTF-8 without NUL")
		}
		if e := r.checkLen(len(str)); e != nil {
			return protoreflect.Value{}, e
		}
		if r.printableASCII {
			for _, c := range str {
				if c < 0x20 || c > 0x7e {
					return protoreflect.Value{}, errors.New("only printable ASCII is allowed")
				}
			}
		}
		if r.nonBlank && strings.TrimSpace(str) == "" {
			return protoreflect.Value{}, errors.New("must contain a non-whitespace character")
		}
		return protoreflect.ValueOfString(str), nil
	case protoreflect.BytesKind:
		var b []byte
		switch x := v.(type) {
		case []byte:
			b = append([]byte(nil), x...)
		case string:
			d, e := base64.StdEncoding.DecodeString(x)
			if e != nil {
				return protoreflect.Value{}, errors.New("expected base64 bytes")
			}
			b = d
		default:
			return protoreflect.Value{}, fmt.Errorf("expected bytes, got %T", v)
		}
		if e := r.checkLen(len(b)); e != nil {
			return protoreflect.Value{}, e
		}
		if r.bytesCheck != nil {
			if e := r.bytesCheck(b); e != nil {
				return protoreflect.Value{}, e
			}
		}
		return protoreflect.ValueOfBytes(b), nil
	}
	n, e := integer(v)
	if e != nil {
		return protoreflect.Value{}, e
	}
	lo, hi, ok := intRange(fd.Kind())
	if !ok {
		return protoreflect.Value{}, fmt.Errorf("%s fields cannot be edited", fd.Kind())
	}
	if n < lo || n > hi || !r.allowsInt(n) {
		return protoreflect.Value{}, fmt.Errorf("value %d outside %s", n, r.bounds())
	}
	if lo == 0 {
		return protoreflect.ValueOfUint32(uint32(n)), nil
	}
	return protoreflect.ValueOfInt32(int32(n)), nil
}
