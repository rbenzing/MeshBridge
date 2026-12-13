package meshtastic

// Firmware reboot and Bluetooth behaviour after admin writes, derived from
// meshtastic/firmware v2.7.26.54e0d8d src/modules/AdminModule.cpp
// (sha256 e7f629667d022f282dcc9f948c64c56ad2254f0df3c8991da54f6013011ceed3)
// and src/modules/AdminModule.h. Citations are "file:line" in that revision.
//
// Key facts:
//   - saveChanges(what, shouldReboot = true) reboots after DEFAULT_REBOOT_SECONDS
//     (7 s, src/configuration.h:372) unless an edit transaction is open
//     (AdminModule.cpp:1364-1374, AdminModule.h:44).
//   - begin_edit_settings only opens the transaction (AdminModule.cpp:330-333).
//   - commit_edit_settings always disables Bluetooth, closes the transaction
//     and calls saveChanges with the default shouldReboot = true, so every
//     commit reboots the radio (AdminModule.cpp:335-339).
//   - Outside a transaction a config set that requires a reboot disables
//     Bluetooth immediately (AdminModule.cpp:906-908); a module set other than
//     mqtt/serial/statusmessage disables Bluetooth immediately (918-921).
//   - mqtt and serial module sets disable Bluetooth even inside a transaction
//     (AdminModule.cpp:934, 947): over a Bluetooth link the client cannot send
//     commit_edit_settings afterwards and the radio stays unreachable until
//     restarted by other means.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// FirmwareEffect describes what firmware v2.7.26 does when a section is set.
type FirmwareEffect struct {
	Section string `json:"section"`
	// RebootWithoutTransaction is "always", "never" or "when-changed": the
	// radio reboots when any RebootFields value differs from the current one.
	RebootWithoutTransaction string   `json:"rebootWithoutTransaction"`
	RebootFields             []string `json:"rebootFields,omitempty"`
	// BluetoothDropOnSet: Bluetooth is disabled by the set itself, even
	// inside an edit transaction.
	BluetoothDropOnSet bool `json:"bluetoothDropOnSet,omitempty"`
	// RebootOnCommit is always true in v2.7.26 (commit_edit_settings).
	RebootOnCommit bool `json:"rebootOnCommit"`
	// Citation is the firmware source reference (docs and code review); it is
	// never sent to the UI.
	Citation string `json:"-"`
}

// FirmwareRebootDelaySeconds is DEFAULT_REBOOT_SECONDS (src/configuration.h:372).
const FirmwareRebootDelaySeconds = 7

// CommitCitation documents why every committed transaction reboots.
const CommitCitation = "AdminModule.cpp:335-339 (commit disables Bluetooth, saveChanges default reboot), AdminModule.cpp:1364-1374, AdminModule.h:44"

func effect(section, when string, fields []string, btDrop bool, cite string) FirmwareEffect {
	return FirmwareEffect{Section: section, RebootWithoutTransaction: when, RebootFields: fields, BluetoothDropOnSet: btDrop, RebootOnCommit: true, Citation: cite}
}

var firmwareEffects = func() map[string]FirmwareEffect {
	m := map[string]FirmwareEffect{
		"config.device":   effect("config.device", "when-changed", []string{"button_gpio", "buzzer_gpio", "role", "rebroadcast_mode"}, false, "AdminModule.cpp:638, 653-658"),
		"config.position": effect("config.position", "always", nil, false, "AdminModule.cpp:638, 695-709 (requiresReboot never cleared)"),
		"config.power": effect("config.power", "when-changed", []string{"device_battery_ina_address", "is_power_saving", "ls_secs", "min_wake_secs",
			"on_battery_shutdown_after_secs", "sds_secs", "wait_bluetooth_secs"}, false, "AdminModule.cpp:714-722"),
		"config.network": effect("config.network", "always", nil, false, "AdminModule.cpp:638, 730-734"),
		"config.display": effect("config.display", "when-changed", []string{"screen_on_secs", "flip_screen", "oled", "displaymode"}, false, "AdminModule.cpp:738-742"),
		"config.lora": effect("config.lora", "when-changed", []string{"use_preset", "region", "modem_preset", "bandwidth", "spread_factor", "coding_rate",
			"tx_power", "frequency_offset", "override_frequency", "channel_num", "sx126x_rx_boosted_gain"}, false, "AdminModule.cpp:778-787"),
		"config.bluetooth": effect("config.bluetooth", "always", nil, false, "AdminModule.cpp:638, 863-867"),
		// The comparison runs after config.security was overwritten, so it is always equal.
		"config.security":      effect("config.security", "never", nil, false, "AdminModule.cpp:870, 897-899"),
		"module.mqtt":          effect("module.mqtt", "always", nil, true, "AdminModule.cpp:915, 934, 1018"),
		"module.serial":        effect("module.serial", "always", nil, true, "AdminModule.cpp:915, 947, 1018"),
		"module.statusmessage": effect("module.statusmessage", "never", nil, false, "AdminModule.cpp:1011-1018"),
		"owner": effect("owner", "when-changed", []string{"long_name", "short_name", "is_licensed", "is_unmessagable"}, false,
			"AdminModule.cpp:597-630 (saveChanges default reboot when changed), AdminModule.h:44"),
	}
	for _, s := range sectionsOrder {
		if _, ok := m[s.id]; ok || s.access != AccessEditable {
			continue
		}
		switch s.kind {
		case kindModule:
			m[s.id] = effect(s.id, "always", nil, false, "AdminModule.cpp:915, 918-921, 1018")
		case kindChannel:
			m[s.id] = effect(s.id, "never", nil, false, "AdminModule.cpp:1022-1030 (saveChanges(SEGMENT_CHANNELS, false))")
		}
	}
	return m
}()

// FirmwareEffectOf returns the firmware behaviour for a writable section.
func FirmwareEffectOf(section string) (FirmwareEffect, error) {
	e, ok := firmwareEffects[section]
	if !ok {
		return FirmwareEffect{}, fmt.Errorf("%s is not writable", section)
	}
	return e, nil
}

// WritePlan is how MeshBridge writes one section edit, derived from the
// firmware table: "direct" (set, ACK, readback in the same session, no reboot)
// when firmware would not reboot for the change, otherwise "transaction"
// (begin, set, commit, reboot, reconnect, readback).
type WritePlan struct {
	Section  string `json:"section"`
	Strategy string `json:"strategy"`
	Reboot   bool   `json:"reboot"`
	// RebootFields lists the changed fields that make the set reboot.
	RebootFields       []string `json:"rebootFields,omitempty"`
	BluetoothDropOnSet bool     `json:"bluetoothDropOnSet,omitempty"`
	Reason             string   `json:"reason"`
	Citation           string   `json:"-"` // firmware source reference; never sent to the UI
}

func planFor(e FirmwareEffect, changedRebootFields []string) WritePlan {
	p := WritePlan{Section: e.Section, Strategy: "direct", BluetoothDropOnSet: e.BluetoothDropOnSet, Citation: e.Citation}
	switch {
	case e.RebootWithoutTransaction == "always":
		p.Reboot, p.Reason = true, "firmware reboots after every set of this section"
	case len(changedRebootFields) > 0:
		p.Reboot, p.RebootFields = true, changedRebootFields
		p.Reason = "firmware reboots when " + strings.Join(changedRebootFields, ", ") + " change"
	case e.RebootWithoutTransaction == "never":
		p.Reason = "firmware saves this section without rebooting"
	default:
		p.Reason = "none of the changed fields makes firmware reboot"
	}
	if p.Reboot {
		p.Strategy = "transaction"
		p.Citation += "; " + CommitCitation
	}
	return p
}

// PlanChanges plans an edit from the paths whose values change.
func PlanChanges(section string, changed []string) (WritePlan, error) {
	e, err := FirmwareEffectOf(section)
	if err != nil {
		return WritePlan{}, err
	}
	var hit []string
	for _, f := range e.RebootFields {
		if slices.Contains(changed, f) {
			hit = append(hit, f)
		}
	}
	return planFor(e, hit), nil
}

// PlanWrite plans the set of after on a radio that currently holds before,
// comparing the firmware's reboot fields exactly (including presence).
func PlanWrite(section string, before, after []byte) (WritePlan, error) {
	e, err := FirmwareEffectOf(section)
	if err != nil {
		return WritePlan{}, err
	}
	s := sectionByID[section]
	_, b, err := s.parse(before)
	if err != nil {
		return WritePlan{}, err
	}
	_, a, err := s.parse(after)
	if err != nil {
		return WritePlan{}, err
	}
	var hit []string
	for _, name := range e.RebootFields {
		fd := s.message().Fields().ByName(protoreflect.Name(name))
		if fd == nil {
			return WritePlan{}, errors.New("reboot table names unknown field " + name)
		}
		if (fd.HasPresence() && b.Has(fd) != a.Has(fd)) || !b.Get(fd).Equal(a.Get(fd)) {
			hit = append(hit, name)
		}
	}
	return planFor(e, hit), nil
}
