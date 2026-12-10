package meshtastic

// The allowlist is based on meshtastic/protobufs/meshtastic/config.proto and
// admin.proto. Field numbers are wire identifiers, not user-supplied commands.
import (
	"encoding/binary"
	"errors"
	"fmt"
)

type ConfigField struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Value       uint32 `json:"value"`
	Min         uint32 `json:"min"`
	Max         uint32 `json:"max"`
	Boolean     bool   `json:"boolean"`
	ZeroDefault bool   `json:"zeroDefault"`
	Editable    bool   `json:"editable"`
}
type configField struct {
	num uint64
	ConfigField
}
type configSchema struct {
	variant uint64
	fields  []configField
}

func cf(num uint64, name, label string, min, max uint32, boolean, zero, editable bool) configField {
	return configField{num, ConfigField{Name: name, Label: label, Min: min, Max: max, Boolean: boolean, ZeroDefault: zero, Editable: editable}}
}

var localSchemas = map[string]configSchema{
	"device": {1, []configField{
		cf(1, "role", "Device role (firmware enum)", 0, 0, false, false, false),
		cf(6, "rebroadcastMode", "Rebroadcast mode (firmware enum)", 0, 0, false, false, false),
		cf(7, "nodeInfoInterval", "Node info interval (seconds; 0 = default)", 3600, 604800, false, true, true),
		cf(8, "doubleTap", "Double tap as button", 0, 1, true, false, true),
		cf(10, "disableTripleClick", "Disable GPS triple-click shortcut", 0, 1, true, false, true),
		cf(12, "disableLED", "Disable LED heartbeat", 0, 1, true, false, true),
	}},
	"position": {2, []configField{
		cf(1, "broadcastInterval", "Position interval (seconds; 0 = default)", 300, 604800, false, true, true),
		cf(2, "smartBroadcast", "Smart position broadcast", 0, 1, true, false, true),
		cf(3, "fixedPosition", "Fixed position active", 0, 1, true, false, false),
		cf(5, "gpsInterval", "GPS update interval (seconds; 0 = default)", 30, 86400, false, true, true),
		cf(7, "positionFlags", "Position flags (firmware bit mask)", 0, 0, false, false, false),
		cf(13, "gpsMode", "GPS mode (firmware enum)", 0, 0, false, false, false),
	}},
	"power": {3, []configField{
		cf(1, "powerSaving", "Power saving active", 0, 1, true, false, false),
		cf(2, "shutdownAfter", "Shutdown after external power loss (seconds; 0 = disabled)", 30, 86400, false, true, true),
		cf(4, "waitBluetooth", "Wait for Bluetooth (seconds; 0 = default)", 0, 0, false, false, false),
		cf(6, "deepSleep", "Deep sleep duration (seconds)", 0, 0, false, false, false),
		cf(7, "lightSleep", "Light sleep duration (seconds)", 0, 0, false, false, false),
		cf(8, "minimumWake", "Minimum wake (seconds; 0 = default)", 1, 3600, false, true, true),
	}},
}

type LocalConfig struct {
	Local    uint32        `json:"local"`
	Section  string        `json:"section"`
	Revision string        `json:"revision"`
	Fields   []ConfigField `json:"fields"`
}
type LocalConfigEdit struct {
	Local    uint32            `json:"local"`
	Section  string            `json:"section"`
	Revision string            `json:"revision"`
	Confirm  bool              `json:"confirm"`
	Changes  map[string]uint32 `json:"changes"`
}

func LocalConfigVariant(section string) (uint64, error) {
	s, ok := localSchemas[section]
	if !ok {
		return 0, errors.New("unsupported local configuration section")
	}
	return s.variant, nil
}
func variantFields(config []byte, variant uint64) ([]field, error) {
	f, e := parse(config)
	if e != nil {
		return nil, e
	}
	if len(f) != 1 || f[0].num != variant || f[0].wire != 2 {
		return nil, errors.New("unexpected configuration variant")
	}
	return parse(f[0].b)
}
func DecodeLocalConfig(section string, config []byte) ([]ConfigField, error) {
	s, ok := localSchemas[section]
	if !ok {
		return nil, errors.New("unsupported local configuration section")
	}
	f, e := variantFields(config, s.variant)
	if e != nil {
		return nil, e
	}
	out := make([]ConfigField, 0, len(s.fields))
	for _, def := range s.fields {
		d := def.ConfigField
		seen := false
		for _, x := range f {
			if x.num != def.num {
				continue
			}
			if seen || x.wire != 0 || x.v > 0xffffffff || (d.Boolean && x.v > 1) {
				return nil, fmt.Errorf("ambiguous configuration field %s", d.Name)
			}
			seen = true
			d.Value = uint32(x.v)
		}
		out = append(out, d)
	}
	return out, nil
}
func EditLocalConfig(section string, config []byte, edit LocalConfigEdit) ([]byte, []ConfigField, error) {
	_, e := DecodeLocalConfig(section, config)
	if e != nil {
		return nil, nil, e
	}
	if !edit.Confirm || edit.Section != section || len(edit.Changes) == 0 {
		return nil, nil, errors.New("explicit confirmation and changes required")
	}
	s := localSchemas[section]
	changes := map[uint64]uint64{}
	for _, d := range s.fields {
		value, ok := edit.Changes[d.Name]
		if !ok {
			continue
		}
		if !d.Editable || (!(value == 0 && d.ZeroDefault) && (value < d.Min || value > d.Max)) {
			return nil, nil, fmt.Errorf("invalid or read-only field %s", d.Name)
		}
		changes[d.num] = uint64(value)
	}
	if len(changes) != len(edit.Changes) {
		return nil, nil, errors.New("unknown configuration field")
	}
	f, _ := variantFields(config, s.variant)
	var out []byte
	for _, x := range f {
		if _, ok := changes[x.num]; ok {
			continue
		}
		switch x.wire {
		case 0:
			out = varf(out, x.num, x.v)
		case 1:
			out = binary.AppendUvarint(out, x.num<<3|1)
			out = binary.LittleEndian.AppendUint64(out, x.v)
		case 2:
			out = bytesf(out, x.num, x.b)
		case 5:
			out = fix(out, x.num, uint32(x.v))
		}
	}
	for _, d := range s.fields {
		if value, ok := changes[d.num]; ok {
			out = varf(out, d.num, value)
		}
	}
	cfg := bytesf(nil, s.variant, out)
	after, e := DecodeLocalConfig(section, cfg)
	if e != nil {
		return nil, nil, e
	}
	return cfg, after, nil
}
func ReadLocalConfigRequest(local, id uint32, variant uint64) ([]byte, error) {
	if variant != 1 && variant != 2 && variant != 3 && variant != 5 {
		return nil, errors.New("unsupported local config variant")
	}
	return localAdminPacket(local, id, varf(nil, 5, variant-1), true)
}
func WriteLocalConfigRequest(local, id uint32, variant uint64, config, key []byte) ([]byte, error) {
	if variant == 5 {
		return WriteDisplayRequest(local, id, config, key)
	}
	section := ""
	for name, s := range localSchemas {
		if s.variant == variant {
			section = name
		}
	}
	if _, e := DecodeLocalConfig(section, config); e != nil {
		return nil, e
	}
	if len(key) != 0 && len(key) != 8 {
		return nil, errors.New("invalid admin session key")
	}
	a := bytesf(nil, 34, config)
	if len(key) > 0 {
		a = bytesf(a, 101, key)
	}
	return localAdminPacket(local, id, a, false)
}

// Only supported variants may flow into the internal pending admin exchange.
func AdminConfigVariant(config []byte) uint64 {
	f, e := parse(config)
	if e != nil || len(f) != 1 || f[0].wire != 2 {
		return 0
	}
	if f[0].num == 5 {
		if _, e := ValidateDisplayConfig(config); e == nil {
			return 5
		}
		return 0
	}
	for name, s := range localSchemas {
		if s.variant == f[0].num {
			if _, e := DecodeLocalConfig(name, config); e == nil {
				return s.variant
			}
		}
	}
	return 0
}

// Backup values are limited to the editable allowlist. Reject a firmware value
// outside the client-supported write range rather than silently losing it.
func ValidateLocalBackup(section string, values map[string]uint32) error {
	s, ok := localSchemas[section]
	if !ok {
		return errors.New("unsupported local configuration section")
	}
	n := 0
	for _, f := range s.fields {
		if !f.Editable {
			continue
		}
		n++
		v, ok := values[f.Name]
		if !ok || (!(v == 0 && f.ZeroDefault) && (v < f.Min || v > f.Max)) {
			return fmt.Errorf("unsupported backup value %s", f.Name)
		}
	}
	if len(values) != n {
		return errors.New("invalid local backup fields")
	}
	return nil
}
