package meshtastic

// Legacy flat view of the device, position and power Config variants used by
// the existing session/UI/backup integration. Field metadata and edit
// validation come from the generic section policy (settings_rules.go); this
// file only keeps the legacy names, labels and the legacy editable subset.
import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/reflect/protoreflect"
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
	proto string // proto field name within the Config variant
	ConfigField
}
type configSchema struct {
	variant uint64
	section string // generic section id
	fields  []configField
}

// lf declares a legacy field; bounds of editable fields come from the
// section policy so they cannot drift from the generic API.
func lf(proto, name, label string, editable bool) configField {
	return configField{proto, ConfigField{Name: name, Label: label, Editable: editable}}
}

var localSchemas = map[string]configSchema{
	"device": {1, "config.device", []configField{
		lf("role", "role", "Device role (firmware enum)", false),
		lf("rebroadcast_mode", "rebroadcastMode", "Rebroadcast mode (firmware enum)", false),
		lf("node_info_broadcast_secs", "nodeInfoInterval", "Node info interval (seconds; 0 = default)", true),
		lf("double_tap_as_button_press", "doubleTap", "Double tap as button", true),
		lf("disable_triple_click", "disableTripleClick", "Disable GPS triple-click shortcut", true),
		lf("led_heartbeat_disabled", "disableLED", "Disable LED heartbeat", true),
	}},
	"position": {2, "config.position", []configField{
		lf("position_broadcast_secs", "broadcastInterval", "Position interval (seconds; 0 = default)", true),
		lf("position_broadcast_smart_enabled", "smartBroadcast", "Smart position broadcast", true),
		lf("fixed_position", "fixedPosition", "Fixed position active", false),
		lf("gps_update_interval", "gpsInterval", "GPS update interval (seconds; 0 = default)", true),
		lf("position_flags", "positionFlags", "Position flags (firmware bit mask)", false),
		lf("gps_mode", "gpsMode", "GPS mode (firmware enum)", false),
	}},
	"power": {3, "config.power", []configField{
		lf("is_power_saving", "powerSaving", "Power saving active", false),
		lf("on_battery_shutdown_after_secs", "shutdownAfter", "Shutdown after external power loss (seconds; 0 = disabled)", true),
		lf("wait_bluetooth_secs", "waitBluetooth", "Wait for Bluetooth (seconds; 0 = default)", false),
		lf("sds_secs", "deepSleep", "Deep sleep duration (seconds)", false),
		lf("ls_secs", "lightSleep", "Light sleep duration (seconds)", false),
		lf("min_wake_secs", "minimumWake", "Minimum wake (seconds; 0 = default)", true),
	}},
}

func init() {
	for name, s := range localSchemas {
		sec := sectionByID[s.section]
		if sec == nil || uint64(sec.member.Number()) != s.variant {
			panic("meshtastic: legacy section mismatch " + name)
		}
		for i := range s.fields {
			f := &s.fields[i]
			fd := sec.member.Message().Fields().ByName(protoreflect.Name(f.proto))
			if fd == nil {
				panic("meshtastic: legacy field missing " + f.proto)
			}
			if f.Boolean = fd.Kind() == protoreflect.BoolKind; f.Boolean {
				f.Max = 1
			}
			if !f.Editable {
				continue
			}
			r := sec.rule(f.proto)
			if r.access != AccessEditable {
				panic("meshtastic: legacy editable field not editable in policy " + f.proto)
			}
			if !f.Boolean {
				f.Min, f.Max, f.ZeroDefault = uint32(r.min), uint32(r.max), r.zeroOK
			}
		}
	}
}

type LocalConfig struct {
	Local    uint32        `json:"local"`
	Section  string        `json:"section"`
	Revision string        `json:"revision"`
	Fields   []ConfigField `json:"fields"`
}
type LocalConfigEdit struct {
	Local    uint32 `json:"local"`
	Section  string `json:"section"`
	Revision string `json:"revision"`
	Confirm  bool   `json:"confirm"`
	// ConfirmReboot acknowledges that the committed write restarts the radio.
	ConfirmReboot bool              `json:"confirmReboot"`
	Changes       map[string]uint32 `json:"changes"`
}

func LocalConfigVariant(section string) (uint64, error) {
	s, ok := localSchemas[section]
	if !ok {
		return 0, errors.New("unsupported local configuration section")
	}
	return s.variant, nil
}

// DecodeLocalConfig strictly decodes Config bytes holding exactly the
// section's variant and returns the legacy field list.
func DecodeLocalConfig(section string, config []byte) ([]ConfigField, error) {
	s, ok := localSchemas[section]
	if !ok {
		return nil, errors.New("unsupported local configuration section")
	}
	c, e := decodeVariantConfig(config, s.variant)
	if e != nil {
		return nil, e
	}
	m := c.ProtoReflect().Get(sectionByID[s.section].member).Message()
	out := make([]ConfigField, 0, len(s.fields))
	for _, def := range s.fields {
		d := def.ConfigField
		fd := m.Descriptor().Fields().ByName(protoreflect.Name(def.proto))
		v := m.Get(fd)
		switch fd.Kind() {
		case protoreflect.BoolKind:
			if v.Bool() {
				d.Value = 1
			}
		case protoreflect.EnumKind:
			d.Value = uint32(v.Enum()) // validateStrict rejects negative enums
		default:
			d.Value = uint32(v.Uint())
		}
		out = append(out, d)
	}
	return out, nil
}
func EditLocalConfig(section string, config []byte, edit LocalConfigEdit) ([]byte, []ConfigField, error) {
	if _, e := DecodeLocalConfig(section, config); e != nil {
		return nil, nil, e
	}
	sectionID, changes, e := LocalConfigChanges(section, edit)
	if e != nil {
		return nil, nil, e
	}
	cfg, _, e := EditSection(sectionID, config, changes, EditOptions{})
	if e != nil {
		return nil, nil, e
	}
	after, e := DecodeLocalConfig(section, cfg)
	if e != nil {
		return nil, nil, e
	}
	return cfg, after, nil
}

// LocalConfigChanges maps a legacy local-config edit onto the generic section
// id and field paths, enforcing the legacy editable subset.
func LocalConfigChanges(section string, edit LocalConfigEdit) (string, map[string]any, error) {
	s, ok := localSchemas[section]
	if !ok {
		return "", nil, errors.New("unsupported local configuration section")
	}
	if !edit.Confirm || edit.Section != section || len(edit.Changes) == 0 {
		return "", nil, errors.New("explicit confirmation and changes required")
	}
	changes := map[string]any{}
	for _, d := range s.fields {
		value, ok := edit.Changes[d.Name]
		if !ok {
			continue
		}
		if !d.Editable || (d.Boolean && value > 1) {
			return "", nil, fmt.Errorf("invalid or read-only field %s", d.Name)
		}
		if d.Boolean {
			changes[d.proto] = value == 1
		} else {
			changes[d.proto] = value
		}
	}
	if len(changes) != len(edit.Changes) {
		return "", nil, errors.New("unknown configuration field")
	}
	return s.section, changes, nil
}

var legacyReadVariants = map[uint64]string{1: "config.device", 2: "config.position", 3: "config.power", 5: "config.display"}

func ReadLocalConfigRequest(local, id uint32, variant uint64) ([]byte, error) {
	section, ok := legacyReadVariants[variant]
	if !ok {
		return nil, errors.New("unsupported local config variant")
	}
	return ReadSectionRequest(local, id, section)
}
func WriteLocalConfigRequest(local, id uint32, variant uint64, config, key []byte) ([]byte, error) {
	if variant == 5 {
		return WriteDisplayRequest(local, id, config, key)
	}
	for name, s := range localSchemas {
		if s.variant == variant {
			if _, e := DecodeLocalConfig(name, config); e != nil {
				return nil, e
			}
			return WriteSectionRequest(local, id, s.section, config, key)
		}
	}
	return nil, errors.New("unsupported local configuration section")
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
