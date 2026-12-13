package meshtastic

// MeshBridge policy for every field of every settings section. This file is
// the single source for editability, secrecy, validation bounds and caveats;
// docs/MESHTASTIC-CONFIG-MATRIX.md is rendered from it (see matrix_test.go)
// and a test fails when a schema field has no rule or a rule names no field.
//
// Bound provenance: "nanopb" bounds come from the vendored .options files
// (firmware buffer sizes; string max_size includes the NUL terminator);
// "firmware" bounds from firmware v2.7.26 AdminModule.cpp / Default.h; all
// other bounds are conservative MeshBridge client policy.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type rule struct {
	access Access
	secret bool
	// Integer bounds (inclusive) apply when ranged; zeroOK additionally allows
	// 0 (firmware default) and extra lists further allowed values.
	ranged   bool
	min, max int64
	zeroOK   bool
	extra    []int64
	// values, when set, are the only accepted integers (bounds still apply).
	values []int64
	// enums restricts enum values (nil: every non-deprecated value in the schema).
	enums []protoreflect.EnumNumber
	// String/bytes length bounds in bytes; lens lists exact allowed lengths.
	minLen, maxLen int
	lens           []int
	printableASCII bool
	nonBlank       bool
	bytesCheck     func([]byte) error
	// Repeated scalar fields: maxItems > 0 makes the list editable (whole-list
	// replacement); every element must satisfy the scalar bounds above, and
	// unique forbids repeated elements.
	maxItems int
	unique   bool
	// note is shown to the user (field metadata, errors): plain language, never
	// a firmware source reference. ref holds that reference for the generated
	// docs (docs/MESHTASTIC-CONFIG-MATRIX.md) and is never sent to the UI.
	note string
	ref  string
}

func edit(note string) rule { return rule{access: AccessEditable, note: note} }
func rangeRule(min, max int64, note string) rule {
	return rule{access: AccessEditable, ranged: true, min: min, max: max, note: note}
}
func defaultOr(min, max int64, note string) rule {
	r := rangeRule(min, max, note)
	r.zeroOK = true
	return r
}
func text(maxLen int, note string) rule {
	return rule{access: AccessEditable, maxLen: maxLen, note: note}
}
func readOnly(note string) rule     { return rule{access: AccessReadOnly, note: note} }
func unsupported(note string) rule  { return rule{access: AccessUnsupported, note: note} }
func (r rule) secretField() rule    { r.secret = true; return r }
func (r rule) cite(ref string) rule { r.ref = ref; return r }
func (r rule) only(values ...protoreflect.EnumNumber) rule {
	r.enums = values
	return r
}

func (r rule) allowsEnum(n protoreflect.EnumNumber) bool {
	return r.enums == nil || slices.Contains(r.enums, n)
}
func (r rule) allowsInt(n int64) bool {
	if r.values != nil && !slices.Contains(r.values, n) {
		return false
	}
	if !r.ranged {
		return true
	}
	return (n >= r.min && n <= r.max) || (r.zeroOK && n == 0) || slices.Contains(r.extra, n)
}
func (r rule) checkLen(n int) error {
	if len(r.lens) > 0 && !slices.Contains(r.lens, n) {
		return fmt.Errorf("length %d not one of %v bytes", n, r.lens)
	}
	if n < r.minLen || (r.maxLen > 0 && n > r.maxLen) {
		return fmt.Errorf("length %d outside %d–%d bytes", n, r.minLen, r.maxLen)
	}
	return nil
}

// bounds renders the validation bounds for errors and the matrix.
func (r rule) bounds() string {
	var parts []string
	if r.ranged {
		s := fmt.Sprintf("%d–%d", r.min, r.max)
		if r.zeroOK {
			s = "0 (default) or " + s
		}
		for _, x := range r.extra {
			s += fmt.Sprintf(" or %d", x)
		}
		parts = append(parts, s)
	}
	if r.values != nil {
		parts = append(parts, fmt.Sprintf("one of %v", r.values))
	}
	if r.maxItems > 0 {
		s := fmt.Sprintf("at most %d items", r.maxItems)
		if r.unique {
			s += ", no duplicates"
		}
		parts = append(parts, s)
	}
	if len(r.lens) > 0 {
		parts = append(parts, fmt.Sprintf("length %v bytes", r.lens))
	} else if r.maxLen > 0 {
		parts = append(parts, fmt.Sprintf("%d–%d bytes", r.minLen, r.maxLen))
	}
	if r.printableASCII {
		parts = append(parts, "printable ASCII")
	}
	if r.nonBlank {
		parts = append(parts, "not blank")
	}
	return strings.Join(parts, "; ")
}

// rule returns the field rule; a section-level unsupported status applies to
// fields without their own entry (sections the firmware does not handle).
func (s *sectionDef) rule(path string) rule {
	if r, ok := s.rules[path]; ok {
		if s.access == AccessUnsupported && r.access == AccessEditable {
			r.access = AccessUnsupported
		}
		return r
	}
	if s.access == AccessEditable {
		// Unreachable for a complete table (enforced by tests); fail closed.
		return unsupported("no MeshBridge policy for this field")
	}
	return rule{access: s.access, note: s.note, ref: s.ref}
}

const (
	pinNote      = "hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data"
	regionNote   = "regulatory parameter; MeshBridge checks only the firmware's own limits, which are not regulatory certification; legality depends on region, licence, antenna and hardware"
	rfNote       = "changes the radio network: nodes that do not match can no longer hear this radio"
	lockoutNote  = "can sever the client link or lock out local administration"
	deprecNote   = "deprecated in the pinned schema"
	undocNote    = "semantics are undocumented in the pinned schema (\"TODO: REPLACE\")"
	firmwareNote = "firmware v2.7.26 neither reports nor applies this section, so no change could be verified"
	firmwareRef  = "no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op"
)

func configRules() map[string]map[string]rule {
	return map[string]map[string]rule{
		"device": {
			"role":                       edit("firmware installs role defaults on change; router roles affect the whole mesh"),
			"serial_enabled":             readOnly(deprecNote + "; see security.serial_enabled"),
			"button_gpio":                unsupported(pinNote),
			"buzzer_gpio":                unsupported(pinNote),
			"rebroadcast_mode":           edit("firmware forces ALL when NONE is combined with a router role"),
			"node_info_broadcast_secs":   defaultOr(3600, 604800, "firmware raises values below 3600 s (min_node_info_broadcast_secs)"),
			"double_tap_as_button_press": edit("requires an accelerometer"),
			"is_managed":                 readOnly(deprecNote + "; see security.is_managed"),
			"disable_triple_click":       edit(""),
			"tzdef": func() rule {
				r := text(64, "POSIX TZ string; nanopb max_size 65; firmware does not validate the syntax")
				r.printableASCII = true
				return r
			}(),
			"led_heartbeat_disabled": edit(""),
			"buzzer_mode":            edit("requires a buzzer"),
		},
		"position": {
			"position_broadcast_secs":               defaultOr(300, 604800, "client policy; firmware Default.h default 3600 s (12 h for routers)"),
			"position_broadcast_smart_enabled":      edit(""),
			"fixed_position":                        unsupported("set only through set_fixed_position/remove_fixed_position, which carry a precise location; not implemented"),
			"gps_enabled":                           readOnly(deprecNote + "; see gps_mode"),
			"gps_update_interval":                   defaultOr(30, 86400, "client policy"),
			"gps_attempt_time":                      readOnly(deprecNote),
			"position_flags":                        rangeRule(0, 1023, "bitwise OR of PositionFlags (bits 1–512)"),
			"rx_gpio":                               unsupported(pinNote),
			"tx_gpio":                               unsupported(pinNote),
			"broadcast_smart_minimum_distance":      rangeRule(0, 100000, "metres; 0 selects the firmware default; client policy"),
			"broadcast_smart_minimum_interval_secs": defaultOr(15, 86400, "client policy; firmware default 300 s"),
			"gps_en_gpio":                           unsupported(pinNote),
			"gps_mode":                              edit("NOT_PRESENT disables GPS probing"),
		},
		"power": {
			"is_power_saving":                unsupported("puts the MCU into sleep cycles; " + lockoutNote),
			"on_battery_shutdown_after_secs": defaultOr(30, 86400, "firmware raises 1–29 s to 30 s"),
			"adc_multiplier_override":        unsupported("battery ADC calibration; a wrong factor misreports voltage and can trigger shutdown"),
			"wait_bluetooth_secs":            defaultOr(1, 3600, "only used with power saving; client policy"),
			"sds_secs":                       unsupported("super-deep-sleep duration; " + lockoutNote),
			"ls_secs":                        unsupported("light-sleep duration; " + lockoutNote),
			"min_wake_secs":                  defaultOr(1, 3600, "client policy; firmware default 10 s"),
			"device_battery_ina_address":     unsupported("I2C address of an INA power monitor; hardware specific"),
			"powermon_enables":               readOnly("power-monitor debug bitmask (uint64)"),
		},
		"network": {
			"wifi_enabled":        edit("ESP32 only; Bluetooth and Wi-Fi are mutually exclusive on ESP32, so enabling Wi-Fi over BLE drops the link"),
			"wifi_ssid":           text(32, "nanopb max_size 33"),
			"wifi_psk":            text(64, "WPA passphrase (8–64 bytes) or empty for an open network; nanopb max_size 65").secretField(),
			"ntp_server":          text(32, "nanopb max_size 33"),
			"eth_enabled":         edit("requires Ethernet hardware"),
			"address_mode":        edit("STATIC uses ipv4_config, which MeshBridge cannot edit"),
			"ipv4_config.ip":      unsupported("fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware"),
			"ipv4_config.gateway": unsupported("fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware"),
			"ipv4_config.subnet":  unsupported("fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware"),
			"ipv4_config.dns":     unsupported("fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware"),
			"rsyslog_server":      text(32, "host:port; nanopb max_size 33"),
			"enabled_protocols":   rangeRule(0, 1, "bit field of NetworkConfig.ProtocolFlags (UDP_BROADCAST = 1)"),
			"ipv6_enabled":        edit(""),
		},
		"display": {
			"screen_on_secs": func() rule {
				r := rangeRule(0, 86400, "0 = firmware default; 4294967295 = always on")
				r.extra = []int64{4294967295}
				return r
			}(),
			"gps_format":                readOnly(deprecNote + "; see device_ui.gps_format"),
			"auto_screen_carousel_secs": defaultOr(15, 900, "0 disables the carousel; client policy"),
			"compass_north_top":         readOnly(deprecNote),
			"flip_screen":               edit(""),
			"units":                     edit(""),
			"oled":                      unsupported("display controller type; a wrong value blanks the screen"),
			"displaymode":               unsupported("hardware display mode; firmware disables Bluetooth when switching to COLOR (" + lockoutNote + ")"),
			"heading_bold":              edit(""),
			"wake_on_tap_or_motion":     edit("requires an accelerometer"),
			"compass_orientation":       edit("requires a compass"),
			"use_12h_clock":             edit(""),
			"use_long_node_name":        edit(""),
			"enable_message_bubbles":    edit(""),
		},
		"lora": {
			"use_preset": edit("false selects the custom bandwidth/spread_factor/coding_rate; " + rfNote),
			"modem_preset": edit("only with use_preset = true; a preset wider than the region is refused (the radio would fall back to LONG_FAST); "+rfNote+"; LITE_*/NARROW_* are excluded because firmware v2.7.26 has no parameters for them").
				cite("fallback RadioInterface.cpp:526-530; LITE_*/NARROW_* MeshRadio.h:176 (default LONG_FAST)").
				only(0, 3, 4, 5, 6, 7, 8, 9),
			"bandwidth": func() rule {
				r := rangeRule(31, 500, "custom modem only (use_preset = false); kHz code (31 = 31.25, 62 = 62.5); must fit the region span; "+rfNote)
				r.values = customBandwidths
				return r
			}(),
			"spread_factor":    rangeRule(7, 12, "custom modem only; firmware accepts 5–12 but RF95 radios reject 5–6, so MeshBridge requires 7–12; "+rfNote).cite("MeshRadio.h:56-79"),
			"coding_rate":      rangeRule(5, 8, "custom modem only; 4/5–4/8; firmware stores 5 for an out-of-range value; "+rfNote).cite("MeshRadio.h:61-88; AdminModule.cpp:767-770"),
			"frequency_offset": unsupported("crystal calibration (float); a wrong offset moves the radio off its channel and cannot be validated without measuring the hardware"),
			"region": edit("checked against the firmware region table; tx_power and channel_num are checked against the new region; the first set from UNSET enables transmit, sets ignore_mqtt in duty-cycle-limited regions and generates PKI keys; " + regionNote).
				cite("region table RadioInterface.cpp:43-219, docs/MESHTASTIC-ADMIN.md; first set from UNSET AdminModule.cpp:817-842").
				only(regionNumbers()...),
			"hop_limit":              rangeRule(1, 7, "schema: cannot be greater than 7"),
			"tx_enabled":             edit("false makes the radio receive-only"),
			"tx_power":               rangeRule(0, 36, "dBm; 0 = region maximum; must not exceed the firmware limit of the region (10–36 dBm); MeshBridge writes the value firmware applies (0 or above the limit → the limit); the firmware limit is not a certified EIRP: antenna gain and local law still apply").cite("limits RadioInterface.cpp:43-219; applied value 832-843"),
			"channel_num":            rangeRule(0, 1000, "frequency slot; 0 derives it from the primary channel name; 1–N where N = floor(region span / bandwidth); "+rfNote).cite("RadioInterface.cpp:846-851"),
			"override_duty_cycle":    unsupported("disables the firmware duty-cycle limit of EU_433, EU_868, TH and UA_*; only licensed operation could justify it and MeshBridge cannot validate a licence; " + regionNote),
			"sx126x_rx_boosted_gain": edit("SX126x radios only"),
			"override_frequency":     unsupported("arbitrary centre frequency (float MHz) that bypasses the region table; " + regionNote).cite("RadioInterface.cpp:864-868"),
			"pa_fan_disabled":        unsupported("power-amplifier fan control; thermal risk"),
			"ignore_incoming": func() rule {
				r := rangeRule(1, 4294967294, "node numbers whose packets the radio ignores; whole-list replacement; nanopb max_count 3; 0 and broadcast are invalid")
				r.maxItems, r.unique = 3, true
				return r
			}(),
			"ignore_mqtt":       edit(""),
			"config_ok_to_mqtt": edit("sets the ok_to_mqtt bit on outgoing packets"),
			"fem_lna_mode":      unsupported("front-end-module hardware setting; firmware normalises unsupported values"),
			"serial_hal_only":   unsupported("schema: do not initialise the radio with RadioLib; wait for an external serial HAL connection"),
		},
		"bluetooth": {
			"enabled": unsupported("disabling Bluetooth " + lockoutNote),
			"mode":    edit("FIXED_PIN requires fixed_pin; changes pairing for all clients"),
			"fixed_pin": func() rule {
				r := rangeRule(100000, 999999, "six-digit pairing PIN")
				r.secret = true
				return r
			}(),
		},
		"security": {
			"public_key":            readOnly("node public key (derived from private_key)"),
			"private_key":           unsupported("PKI private key; key replacement is not supported").secretField(),
			"admin_key":             unsupported("authorises remote administrators; requires out-of-band key verification"),
			"is_managed":            unsupported("managed mode ignores local admin and " + lockoutNote),
			"serial_enabled":        unsupported("disabling the serial API " + lockoutNote),
			"debug_log_api_enabled": edit("streams firmware logs over the client API"),
			"admin_channel_enabled": unsupported("legacy, insecure channel-based admin"),
		},
		"sessionkey": {},
		"device_ui": {
			"pin_code": unsupported("screen lock PIN").secretField(),
		},
	}
}

func moduleRules() map[string]map[string]rule {
	return map[string]map[string]rule{
		"mqtt": {
			"enabled":                 edit("publishes mesh traffic to an MQTT broker (internet exposure); firmware validates the configuration and returns BAD_REQUEST when invalid"),
			"address":                 text(63, "host[:port]; nanopb max_size 64"),
			"username":                text(63, "nanopb max_size 64"),
			"password":                text(31, "nanopb max_size 32").secretField(),
			"encryption_enabled":      edit(""),
			"json_enabled":            readOnly(deprecNote),
			"tls_enabled":             edit(""),
			"root":                    text(31, "topic root; nanopb max_size 32"),
			"proxy_to_client_enabled": edit("broker traffic is proxied through the connected client"),
			"map_reporting_enabled":   edit("publishes node position to the public map"),
			"map_report_settings.publish_interval_secs":  defaultOr(3600, 604800, "client policy; firmware default 3600 s"),
			"map_report_settings.position_precision":     rangeRule(0, 32, "bits of location precision (32 = full)"),
			"map_report_settings.should_report_location": edit("explicit consent to share location on the map"),
		},
		"serial": {
			"enabled":                      edit("firmware validates the configuration and returns BAD_REQUEST when invalid; a serial module on the API UART " + lockoutNote),
			"echo":                         edit(""),
			"rxd":                          unsupported(pinNote),
			"txd":                          unsupported(pinNote),
			"baud":                         edit(""),
			"timeout":                      readOnly(undocNote),
			"mode":                         edit(""),
			"override_console_serial_port": unsupported("takes over the console UART and " + lockoutNote),
		},
		"external_notification": {
			"enabled":              edit("requires an output device"),
			"output_ms":            defaultOr(1, 60000, "milliseconds; client policy; firmware default 1000"),
			"output":               unsupported(pinNote),
			"output_vibra":         unsupported(pinNote),
			"output_buzzer":        unsupported(pinNote),
			"active":               unsupported("output polarity of a board-specific GPIO"),
			"alert_message":        edit(""),
			"alert_message_vibra":  edit(""),
			"alert_message_buzzer": edit(""),
			"alert_bell":           edit(""),
			"alert_bell_vibra":     edit(""),
			"alert_bell_buzzer":    edit(""),
			"use_pwm":              edit("buzzer must support PWM"),
			"nag_timeout":          rangeRule(0, 3600, "seconds; nanopb int_size 16; client policy"),
			"use_i2s_as_buzzer":    unsupported("I2S audio hardware routing"),
		},
		"store_forward": {
			"enabled":               edit("server role needs PSRAM"),
			"heartbeat":             edit(""),
			"records":               readOnly(undocNote),
			"history_return_max":    readOnly(undocNote),
			"history_return_window": readOnly(undocNote),
			"is_server":             edit("requires PSRAM hardware"),
		},
		"range_test": {
			"enabled":         edit(""),
			"sender":          unsupported("transmit interval; units are undocumented in the pinned schema and range-test transmissions use high duty cycle"),
			"save":            edit("ESP32 only; writes a CSV file to flash"),
			"clear_on_reboot": edit(""),
		},
		"telemetry": {
			"device_update_interval":          defaultOr(60, 604800, "seconds; firmware Default.h min_default_telemetry_interval_secs = 1800 s (12 h for routers)"),
			"environment_update_interval":     defaultOr(60, 604800, "seconds; see device_update_interval"),
			"environment_measurement_enabled": edit("requires a supported sensor"),
			"environment_screen_enabled":      edit(""),
			"environment_display_fahrenheit":  edit(""),
			"air_quality_enabled":             edit("requires a supported sensor"),
			"air_quality_interval":            defaultOr(60, 604800, "seconds"),
			"power_measurement_enabled":       edit("requires a supported sensor"),
			"power_update_interval":           defaultOr(60, 604800, "seconds"),
			"power_screen_enabled":            edit(""),
			"health_measurement_enabled":      edit("requires a supported sensor"),
			"health_update_interval":          defaultOr(60, 604800, "seconds"),
			"health_screen_enabled":           edit(""),
			"device_telemetry_enabled":        edit(""),
			"air_quality_screen_enabled":      edit(""),
		},
		"canned_message": {
			"rotary1_enabled":         unsupported("input hardware selection"),
			"inputbroker_pin_a":       unsupported(pinNote),
			"inputbroker_pin_b":       unsupported(pinNote),
			"inputbroker_pin_press":   unsupported(pinNote),
			"inputbroker_event_cw":    unsupported("input hardware event mapping"),
			"inputbroker_event_ccw":   unsupported("input hardware event mapping"),
			"inputbroker_event_press": unsupported("input hardware event mapping"),
			"updown1_enabled":         unsupported("input hardware selection"),
			"enabled":                 readOnly(deprecNote),
			"allow_input_source":      readOnly(deprecNote),
			"send_bell":               edit(""),
		},
		"audio": {
			"codec2_enabled": edit("ESP32 with audio hardware only"),
			"ptt_pin":        unsupported(pinNote),
			"bitrate":        edit(""),
			"i2s_ws":         unsupported(pinNote),
			"i2s_sd":         unsupported(pinNote),
			"i2s_din":        unsupported(pinNote),
			"i2s_sck":        unsupported(pinNote),
		},
		"remote_hardware": {
			"enabled":                    unsupported("allows remote nodes to drive GPIO; security sensitive"),
			"allow_undefined_pin_access": unsupported("allows remote access to arbitrary GPIO; security sensitive"),
			"available_pins":             unsupported("permanent exclusion: GPIO pins exposed to remote nodes; pin numbers cannot be validated without board data and the remote hardware module itself is unsupported (security sensitive)"),
		},
		"neighbor_info": {
			"enabled":            edit(""),
			"update_interval":    defaultOr(14400, 604800, "firmware replaces values below 14400 s with 21600 s"),
			"transmit_over_lora": edit(""),
		},
		"ambient_lighting": {
			"led_state": edit("requires an ambient LED"),
			"current":   rangeRule(0, 255, "LED current; nanopb int_size 8; firmware default 10"),
			"red":       rangeRule(0, 255, "nanopb int_size 8"),
			"green":     rangeRule(0, 255, "nanopb int_size 8"),
			"blue":      rangeRule(0, 255, "nanopb int_size 8"),
		},
		"detection_sensor": {
			"enabled":                edit("requires a sensor on monitor_pin"),
			"minimum_broadcast_secs": defaultOr(15, 86400, "client policy"),
			"state_broadcast_secs":   defaultOr(15, 86400, "0 = trigger events only; client policy"),
			"send_bell":              edit(""),
			"name":                   text(19, "nanopb max_size 20"),
			"monitor_pin":            unsupported(pinNote),
			"detection_trigger_type": edit(""),
			"use_pullup":             unsupported("board-specific GPIO pull-up"),
		},
		"paxcounter": {
			"enabled":                    edit("ESP32 only; scans Wi-Fi/BLE"),
			"paxcounter_update_interval": defaultOr(60, 86400, "seconds; client policy"),
			"wifi_threshold":             rangeRule(-127, 0, "RSSI dBm; schema default -80"),
			"ble_threshold":              rangeRule(-127, 0, "RSSI dBm; schema default -80"),
		},
		"statusmessage": {
			"node_status": text(79, "nanopb max_size 80"),
		},
		"traffic_management": {},
		"tak":                {},
	}
}

func channelRules() map[string]rule {
	return map[string]rule{
		"index":                readOnly("slot number; fixed by the section"),
		"settings.channel_num": readOnly(deprecNote + "; see lora.channel_num"),
		"settings.psk": func() rule {
			r := edit("length 0 (no crypto), 1 (well-known key index 0–10, minimally secure), 16 (AES-128) or 32 (AES-256)").secretField()
			r.lens = []int{0, 1, 16, 32}
			r.bytesCheck = func(b []byte) error {
				if len(b) == 1 && b[0] > 10 {
					return errors.New("one-byte PSK index must be 0–10")
				}
				return nil
			}
			return r
		}(),
		"settings.name":                               text(11, "schema: less than 12 bytes; empty selects the preset name"),
		"settings.id":                                 readOnly("globally unique channel id, regenerated by clients on incompatible changes"),
		"settings.uplink_enabled":                     edit("forwards channel traffic to MQTT (internet exposure)"),
		"settings.downlink_enabled":                   edit("injects MQTT traffic into the mesh"),
		"settings.module_settings.position_precision": rangeRule(0, 32, "bits of location precision (0 = no position, 32 = full)"),
		"settings.module_settings.is_muted":           edit(""),
		"role":                                        edit("slot 0 must stay PRIMARY; slots 1–7 may be DISABLED or SECONDARY; enabling a slot whose stored key is one byte (none or a public default) needs an explicit settings.psk; an empty key uses the primary key").cite("one-byte keys Channels.cpp:228-241; empty key 221-224"),
	}
}

func ownerRules() map[string]rule {
	long := text(39, "nanopb max_size 40; firmware rejects whitespace-only names and ignores empty ones")
	long.minLen, long.nonBlank = 1, true
	short := text(4, "nanopb max_size 5; firmware rejects whitespace-only names and ignores empty ones")
	short.minLen, short.nonBlank = 1, true
	return map[string]rule{
		"id":              readOnly("firmware sets !<node number>"),
		"long_name":       long,
		"short_name":      short,
		"macaddr":         readOnly(deprecNote),
		"hw_model":        readOnly("reported hardware model"),
		"is_licensed":     unsupported("licensed (ham) mode: firmware removes channel encryption and lifts the region power limit; MeshBridge cannot validate a licence, so licensed mode is not supported").cite("Channels::ensureLicensedOperation, AdminModule.cpp:613-619; power limit RadioInterface.cpp:834, 917; set_ham_mode excluded too"),
		"role":            readOnly("mirror of device.role"),
		"public_key":      readOnly("node public key"),
		"is_unmessagable": edit("advertises that the node does not accept messages"),
	}
}

func checkLoRaSection(before, m protoreflect.Message, changed map[string]bool) error {
	return checkLoRa(before.Interface().(*pb.Config_LoRaConfig), m.Interface().(*pb.Config_LoRaConfig), changed)
}

func checkBluetooth(_, m protoreflect.Message, changed map[string]bool) error {
	b := m.Interface().(*pb.Config_BluetoothConfig)
	if (changed["mode"] || changed["fixed_pin"]) && b.GetMode() == pb.Config_BluetoothConfig_FIXED_PIN && (b.GetFixedPin() < 100000 || b.GetFixedPin() > 999999) {
		return errors.New("FIXED_PIN pairing requires a six-digit fixed_pin")
	}
	return nil
}

func checkNetwork(_, m protoreflect.Message, changed map[string]bool) error {
	n := m.Interface().(*pb.Config_NetworkConfig)
	if changed["wifi_psk"] && n.GetWifiPsk() != "" && len(n.GetWifiPsk()) < 8 {
		return errors.New("wifi_psk must be empty (open network) or 8–64 bytes")
	}
	if (changed["wifi_enabled"] || changed["wifi_ssid"]) && n.GetWifiEnabled() && n.GetWifiSsid() == "" {
		return errors.New("wifi_enabled requires wifi_ssid")
	}
	return nil
}

func checkChannel(_, m protoreflect.Message, changed map[string]bool) error {
	c := m.Interface().(*pb.Channel)
	if !changed["role"] {
		return nil
	}
	if c.GetIndex() == 0 && c.GetRole() != pb.Channel_PRIMARY {
		return errors.New("channel 0 must remain PRIMARY")
	}
	if c.GetIndex() != 0 && c.GetRole() == pb.Channel_PRIMARY {
		return errors.New("only channel 0 may be PRIMARY")
	}
	// Firmware key selection (Channels::getKey, Channels.cpp:208-256): an
	// empty PSK on a SECONDARY channel uses the primary channel's key
	// (L221-224); a one-byte PSK 0 disables encryption (L233-234) and 1–10
	// select the publicly known default key (L235-241). Enabling a slot whose
	// stored key is one byte would therefore create an unencrypted or
	// public-key channel the operator never chose; require an explicit key.
	if psk := c.GetSettings().GetPsk(); c.GetRole() == pb.Channel_SECONDARY && !changed["settings.psk"] && len(psk) == 1 {
		if psk[0] == 0 {
			return errors.New("enabling this channel with its stored key would make it unencrypted (one-byte key 0); set an explicit settings.psk (allowSecrets)")
		}
		return fmt.Errorf("enabling this channel with its stored key would use the publicly known default key #%d; set an explicit settings.psk (allowSecrets)", psk[0])
	}
	return nil
}

// sectionTable lists the sections in schema order. ConfigType and
// ModuleConfigType come from the generated enums, matched explicitly.
// regionNumbers are the region codes MeshBridge accepts as new values.
func regionNumbers() []protoreflect.EnumNumber {
	var out []protoreflect.EnumNumber
	for _, r := range regionTable {
		if r.Settable {
			out = append(out, protoreflect.EnumNumber(r.Number))
		}
	}
	return out
}

func sectionTable() []*sectionDef {
	configTypes := map[string]pb.AdminMessage_ConfigType{
		"device": pb.AdminMessage_DEVICE_CONFIG, "position": pb.AdminMessage_POSITION_CONFIG,
		"power": pb.AdminMessage_POWER_CONFIG, "network": pb.AdminMessage_NETWORK_CONFIG,
		"display": pb.AdminMessage_DISPLAY_CONFIG, "lora": pb.AdminMessage_LORA_CONFIG,
		"bluetooth": pb.AdminMessage_BLUETOOTH_CONFIG, "security": pb.AdminMessage_SECURITY_CONFIG,
		"sessionkey": pb.AdminMessage_SESSIONKEY_CONFIG, "device_ui": pb.AdminMessage_DEVICEUI_CONFIG,
	}
	moduleTypes := map[string]pb.AdminMessage_ModuleConfigType{
		"mqtt": pb.AdminMessage_MQTT_CONFIG, "serial": pb.AdminMessage_SERIAL_CONFIG,
		"external_notification": pb.AdminMessage_EXTNOTIF_CONFIG, "store_forward": pb.AdminMessage_STOREFORWARD_CONFIG,
		"range_test": pb.AdminMessage_RANGETEST_CONFIG, "telemetry": pb.AdminMessage_TELEMETRY_CONFIG,
		"canned_message": pb.AdminMessage_CANNEDMSG_CONFIG, "audio": pb.AdminMessage_AUDIO_CONFIG,
		"remote_hardware": pb.AdminMessage_REMOTEHARDWARE_CONFIG, "neighbor_info": pb.AdminMessage_NEIGHBORINFO_CONFIG,
		"ambient_lighting": pb.AdminMessage_AMBIENTLIGHTING_CONFIG, "detection_sensor": pb.AdminMessage_DETECTIONSENSOR_CONFIG,
		"paxcounter": pb.AdminMessage_PAXCOUNTER_CONFIG, "statusmessage": pb.AdminMessage_STATUSMESSAGE_CONFIG,
		"traffic_management": pb.AdminMessage_TRAFFICMANAGEMENT_CONFIG, "tak": pb.AdminMessage_TAK_CONFIG,
	}
	sectionAccess := map[string]struct {
		access    Access
		note, ref string
	}{
		"config.sessionkey":         {AccessReadOnly, "carries no settings; the session passkey is handled by MeshBridge", "empty message; the passkey travels in AdminMessage.session_passkey"},
		"config.device_ui":          {AccessUnsupported, "permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI", "get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart"},
		"module.traffic_management": {AccessUnsupported, "permanent exclusion: " + firmwareNote, firmwareRef},
		"module.tak":                {AccessUnsupported, "permanent exclusion: " + firmwareNote, firmwareRef},
	}
	checks := map[string]func(before, after protoreflect.Message, changed map[string]bool) error{
		"config.lora": checkLoRaSection, "config.bluetooth": checkBluetooth, "config.network": checkNetwork,
	}
	var out []*sectionDef
	add := func(prefix string, oneof protoreflect.OneofDescriptor, rules map[string]map[string]rule, request func(string) (int32, bool), kind sectionKind) {
		fs := oneof.Fields()
		for i := 0; i < fs.Len(); i++ {
			fd := fs.Get(i)
			name := string(fd.Name())
			req, ok := request(name)
			r, ok2 := rules[name]
			if !ok || !ok2 {
				panic("meshtastic: no request type or rules for " + prefix + name)
			}
			s := &sectionDef{id: prefix + name, kind: kind, member: fd, request: req, access: AccessEditable, rules: r, check: checks[prefix+name]}
			if a, ok := sectionAccess[s.id]; ok {
				s.access, s.note, s.ref = a.access, a.note, a.ref
			}
			out = append(out, s)
		}
	}
	add("config.", configOneof, configRules(), func(n string) (int32, bool) { t, ok := configTypes[n]; return int32(t), ok }, kindConfig)
	add("module.", moduleOneof, moduleRules(), func(n string) (int32, bool) { t, ok := moduleTypes[n]; return int32(t), ok }, kindModule)
	for i := int32(0); i < maxChannels; i++ {
		out = append(out, &sectionDef{id: fmt.Sprintf("channel.%d", i), kind: kindChannel, index: i, access: AccessEditable, rules: channelRules(), check: checkChannel})
	}
	out = append(out, &sectionDef{id: "owner", kind: kindOwner, access: AccessEditable, rules: ownerRules()})
	return out
}
