# Meshtastic configuration matrix

Generated from the pinned schema (meshtastic/protobufs v2.7.26, commit
da60cee584c6dc1efbb4a3809b98666505179b85) and the MeshBridge policy in
`internal/protocol/meshtastic/settings_rules.go` by
`MESHBRIDGE_UPDATE_DOCS=1 go test ./internal/protocol/meshtastic -run TestConfigMatrixDoc`.
Do not edit by hand; the test fails when this file and the code disagree, and
when a schema field has no policy.

Scope: protocol layer only. Session, UI and backup integration is a separate
ticket. Firmware behaviour notes refer to firmware v2.7.26
(`src/modules/AdminModule.cpp`); none of this has been validated on a physical
radio yet.

## Legend

- **Readable**: `yes` — decoded and returned by `DecodeSection`; `redacted` — secret,
  returned only as `set: true/false` unless `ViewOptions.IncludeSecrets` (backup opt-in).
- **MeshBridge**: `editable` — `EditSection` accepts validated changes;
  `read-only` — reported but never changed (firmware-managed, deprecated or
  informational); `unsupported` — reported but edits are refused because they
  cannot be validated safely (reason in Notes).
- **Secret**: editing requires `EditOptions.AllowSecrets` (explicit operator opt-in).
- **Bounds**: integers must also fit the field type; enums accept only values
  defined in the pinned schema and not marked deprecated. String limits are
  UTF-8 bytes without NUL ("nanopb" = firmware buffer size from the vendored
  `.options` files, which include the NUL terminator).
- Every edit preserves unedited fields and unknown fields (newer firmware) at
  every nesting level; payloads with ambiguous encodings (duplicate fields,
  several oneof members, wrong wire types, out-of-range varints) are rejected.
  Exception: a `config.lora` edit also writes the values firmware derives on
  set and restart (coding_rate, spread_factor, bandwidth, modem_preset,
  use_preset, tx_power, tx_enabled, ignore_mqtt; see "LoRa regions" below), so
  the radio stores exactly what MeshBridge sent and the readback matches.
- Repeated fields marked editable are replaced as a whole list.

## Write protocol (session layer, internal/session/meshtastic_settings.go)

1. Fresh read of the section (`ReadSectionRequest`); the correlated reply
   (`Update.AdminDisplay`, matched on request id, radio and section) carries the
   payload and an 8-byte session passkey (firmware renews it after 150 s and
   rejects it after 300 s). Revision, local node number and the expected values
   of every changed non-secret field must match this read.
2. The server plans the write from the live payload and the firmware table
   (`mt.PlanWrite`, "Firmware" column below); clients can preview it with
   `POST /api/meshtastic/section/plan` but never supply it.
   - **direct**: the section never reboots, or none of its reboot fields
     changes. `WriteSectionRequest` → routing ACK → immediate readback in the
     same session. No reboot, no reboot confirmation.
   - **transaction**: the set would reboot anyway. `BeginEditRequest` → set →
     `CommitEditRequest`, each acknowledged; commit always reboots in firmware
     v2.7.26 (`mt.CommitCitation`, DEFAULT_REBOOT_SECONDS = 7 s), so the write
     needs `confirmReboot` and automatic reconnect, and it is verified only after
     the reconnect, a higher reboot count and a matching read. Otherwise the
     result is "written, unverified"; nothing is retried.
3. LoRa and channel writes refresh (direct) or invalidate (transaction) the
   network proof at once.
4. mqtt and serial module sets turn Bluetooth off even inside a transaction
   (AdminModule.cpp:934, 947), so they are refused over Bluetooth links.
5. Only commit_edit_settings or a restart closes a firmware edit transaction
   (AdminModule.cpp:330-339; no other writer of hasOpenEditTransaction). If a
   set after begin is rejected, MeshBridge closes the transaction with the
   (already confirmed) commit, which restarts the radio without changes; if
   begin or set goes unanswered, writes to that radio are blocked until it
   reports a restart.

Locally connected clients (from = 0) are not passkey-checked by firmware
v2.7.26; MeshBridge always echoes the passkey, which remote admin requires.

Firmware gating: writes and maintenance operations are refused unless the
radio reported (DeviceMetadata, in the current session) a firmware version in
the validated range `mt.ValidatedFirmware()`; reads always work.

## Summary

28 sections (channel slots counted once), 262 fields: 133 editable, 23 read-only, 106 unsupported; 6 secret.

| Section | Section status | Editable | Read-only | Unsupported | Secret | Firmware v2.7.26 reboot after a set without transaction (AdminModule.cpp) |
|---|---|---|---|---|---|---|
| [config.device](#configdevice) | editable | 8 | 2 | 2 | 0 | when-changed (button_gpio, buzzer_gpio, role, rebroadcast_mode); AdminModule.cpp:638, 653-658 |
| [config.position](#configposition) | editable | 7 | 2 | 4 | 0 | always; AdminModule.cpp:638, 695-709 (requiresReboot never cleared) |
| [config.power](#configpower) | editable | 3 | 1 | 5 | 0 | when-changed (device_battery_ina_address, is_power_saving, ls_secs, min_wake_secs, on_battery_shutdown_after_secs, sds_secs, wait_bluetooth_secs); AdminModule.cpp:714-722 |
| [config.network](#confignetwork) | editable | 9 | 0 | 4 | 1 | always; AdminModule.cpp:638, 730-734 |
| [config.display](#configdisplay) | editable | 10 | 2 | 2 | 0 | when-changed (screen_on_secs, flip_screen, oled, displaymode); AdminModule.cpp:738-742 |
| [config.lora](#configlora) | editable | 14 | 0 | 6 | 0 | when-changed (use_preset, region, modem_preset, bandwidth, spread_factor, coding_rate, tx_power, frequency_offset, override_frequency, channel_num, sx126x_rx_boosted_gain); AdminModule.cpp:778-787 |
| [config.bluetooth](#configbluetooth) | editable | 2 | 0 | 1 | 1 | always; AdminModule.cpp:638, 863-867 |
| [config.security](#configsecurity) | editable | 1 | 1 | 5 | 1 | never; AdminModule.cpp:870, 897-899 |
| [config.sessionkey](#configsessionkey) | read-only | 0 | 0 | 0 | 0 | n/a |
| [config.device_ui](#configdevice_ui) | unsupported | 0 | 0 | 33 | 1 | n/a |
| [module.mqtt](#modulemqtt) | editable | 12 | 1 | 0 | 1 | always; Bluetooth off on set; AdminModule.cpp:915, 934, 1018 |
| [module.serial](#moduleserial) | editable | 4 | 1 | 3 | 0 | always; Bluetooth off on set; AdminModule.cpp:915, 947, 1018 |
| [module.external_notification](#moduleexternal_notification) | editable | 10 | 0 | 5 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.store_forward](#modulestore_forward) | editable | 3 | 3 | 0 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.range_test](#modulerange_test) | editable | 3 | 0 | 1 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.telemetry](#moduletelemetry) | editable | 15 | 0 | 0 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.canned_message](#modulecanned_message) | editable | 1 | 2 | 8 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.audio](#moduleaudio) | editable | 2 | 0 | 5 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.remote_hardware](#moduleremote_hardware) | editable | 0 | 0 | 3 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.neighbor_info](#moduleneighbor_info) | editable | 3 | 0 | 0 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.ambient_lighting](#moduleambient_lighting) | editable | 5 | 0 | 0 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.detection_sensor](#moduledetection_sensor) | editable | 6 | 0 | 2 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.paxcounter](#modulepaxcounter) | editable | 4 | 0 | 0 | 0 | always; AdminModule.cpp:915, 918-921, 1018 |
| [module.statusmessage](#modulestatusmessage) | editable | 1 | 0 | 0 | 0 | never; AdminModule.cpp:1011-1018 |
| [module.traffic_management](#moduletraffic_management) | unsupported | 0 | 0 | 14 | 0 | n/a |
| [module.tak](#moduletak) | unsupported | 0 | 0 | 2 | 0 | n/a |
| [channel.N (N = 0–7)](#channeln-n--07) | editable | 7 | 3 | 0 | 1 | never; AdminModule.cpp:1022-1030 (saveChanges(SEGMENT_CHANNELS, false)) |
| [owner](#owner) | editable | 3 | 5 | 1 | 0 | when-changed (long_name, short_name, is_licensed, is_unmessagable); AdminModule.cpp:597-630 (saveChanges default reboot when changed), AdminModule.h:44 |

## config.device

`meshtastic.Config.DeviceConfig` (Config field 1; admin `get_config_request` 0).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `role` | 1 | enum Role | yes | editable |  | CLIENT, CLIENT_MUTE, ROUTER, TRACKER, SENSOR, TAK, CLIENT_HIDDEN, LOST_AND_FOUND, TAK_TRACKER, ROUTER_LATE, CLIENT_BASE | firmware installs role defaults on change; router roles affect the whole mesh |
| `serial_enabled` | 2 | bool | yes | read-only |  |  | deprecated in the pinned schema; see security.serial_enabled |
| `button_gpio` | 4 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `buzzer_gpio` | 5 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `rebroadcast_mode` | 6 | enum RebroadcastMode | yes | editable |  | ALL, ALL_SKIP_DECODING, LOCAL_ONLY, KNOWN_ONLY, NONE, CORE_PORTNUMS_ONLY | firmware forces ALL when NONE is combined with a router role |
| `node_info_broadcast_secs` | 7 | uint32 | yes | editable |  | 0 (default) or 3600–604800 | firmware raises values below 3600 s (min_node_info_broadcast_secs) |
| `double_tap_as_button_press` | 8 | bool | yes | editable |  |  | requires an accelerometer |
| `is_managed` | 9 | bool | yes | read-only |  |  | deprecated in the pinned schema; see security.is_managed |
| `disable_triple_click` | 10 | bool | yes | editable |  |  |  |
| `tzdef` | 11 | string | yes | editable |  | 0–64 bytes; printable ASCII | POSIX TZ string; nanopb max_size 65; firmware does not validate the syntax |
| `led_heartbeat_disabled` | 12 | bool | yes | editable |  |  |  |
| `buzzer_mode` | 13 | enum BuzzerMode | yes | editable |  | ALL_ENABLED, DISABLED, NOTIFICATIONS_ONLY, SYSTEM_ONLY, DIRECT_MSG_ONLY | requires a buzzer |

## config.position

`meshtastic.Config.PositionConfig` (Config field 2; admin `get_config_request` 1).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `position_broadcast_secs` | 1 | uint32 | yes | editable |  | 0 (default) or 300–604800 | client policy; firmware Default.h default 3600 s (12 h for routers) |
| `position_broadcast_smart_enabled` | 2 | bool | yes | editable |  |  |  |
| `fixed_position` | 3 | bool | yes | unsupported |  |  | set only through set_fixed_position/remove_fixed_position, which carry a precise location; not implemented |
| `gps_enabled` | 4 | bool | yes | read-only |  |  | deprecated in the pinned schema; see gps_mode |
| `gps_update_interval` | 5 | uint32 | yes | editable |  | 0 (default) or 30–86400 | client policy |
| `gps_attempt_time` | 6 | uint32 | yes | read-only |  |  | deprecated in the pinned schema |
| `position_flags` | 7 | uint32 | yes | editable |  | 0–1023 | bitwise OR of PositionFlags (bits 1–512) |
| `rx_gpio` | 8 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `tx_gpio` | 9 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `broadcast_smart_minimum_distance` | 10 | uint32 | yes | editable |  | 0–100000 | metres; 0 selects the firmware default; client policy |
| `broadcast_smart_minimum_interval_secs` | 11 | uint32 | yes | editable |  | 0 (default) or 15–86400 | client policy; firmware default 300 s |
| `gps_en_gpio` | 12 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `gps_mode` | 13 | enum GpsMode | yes | editable |  | DISABLED, ENABLED, NOT_PRESENT | NOT_PRESENT disables GPS probing |

## config.power

`meshtastic.Config.PowerConfig` (Config field 3; admin `get_config_request` 2).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `is_power_saving` | 1 | bool | yes | unsupported |  |  | puts the MCU into sleep cycles; can sever the client link or lock out local administration |
| `on_battery_shutdown_after_secs` | 2 | uint32 | yes | editable |  | 0 (default) or 30–86400 | firmware raises 1–29 s to 30 s |
| `adc_multiplier_override` | 3 | float | yes | unsupported |  |  | battery ADC calibration; a wrong factor misreports voltage and can trigger shutdown |
| `wait_bluetooth_secs` | 4 | uint32 | yes | editable |  | 0 (default) or 1–3600 | only used with power saving; client policy |
| `sds_secs` | 6 | uint32 | yes | unsupported |  |  | super-deep-sleep duration; can sever the client link or lock out local administration |
| `ls_secs` | 7 | uint32 | yes | unsupported |  |  | light-sleep duration; can sever the client link or lock out local administration |
| `min_wake_secs` | 8 | uint32 | yes | editable |  | 0 (default) or 1–3600 | client policy; firmware default 10 s |
| `device_battery_ina_address` | 9 | uint32 | yes | unsupported |  |  | I2C address of an INA power monitor; hardware specific |
| `powermon_enables` | 32 | uint64 | yes | read-only |  |  | power-monitor debug bitmask (uint64) |

## config.network

`meshtastic.Config.NetworkConfig` (Config field 4; admin `get_config_request` 3).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `wifi_enabled` | 1 | bool | yes | editable |  |  | ESP32 only; Bluetooth and Wi-Fi are mutually exclusive on ESP32, so enabling Wi-Fi over BLE drops the link |
| `wifi_ssid` | 3 | string | yes | editable |  | 0–32 bytes | nanopb max_size 33 |
| `wifi_psk` | 4 | string | redacted | editable | yes | 0–64 bytes | WPA passphrase (8–64 bytes) or empty for an open network; nanopb max_size 65 |
| `ntp_server` | 5 | string | yes | editable |  | 0–32 bytes | nanopb max_size 33 |
| `eth_enabled` | 6 | bool | yes | editable |  |  | requires Ethernet hardware |
| `address_mode` | 7 | enum AddressMode | yes | editable |  | DHCP, STATIC | STATIC uses ipv4_config, which MeshBridge cannot edit |
| `ipv4_config.ip` | 1 | fixed32 | yes | unsupported |  |  | fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware |
| `ipv4_config.gateway` | 2 | fixed32 | yes | unsupported |  |  | fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware |
| `ipv4_config.subnet` | 3 | fixed32 | yes | unsupported |  |  | fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware |
| `ipv4_config.dns` | 4 | fixed32 | yes | unsupported |  |  | fixed32 IPv4 byte order is not documented in the schema and cannot be validated without hardware |
| `rsyslog_server` | 9 | string | yes | editable |  | 0–32 bytes | host:port; nanopb max_size 33 |
| `enabled_protocols` | 10 | uint32 | yes | editable |  | 0–1 | bit field of NetworkConfig.ProtocolFlags (UDP_BROADCAST = 1) |
| `ipv6_enabled` | 11 | bool | yes | editable |  |  |  |

## config.display

`meshtastic.Config.DisplayConfig` (Config field 5; admin `get_config_request` 4).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `screen_on_secs` | 1 | uint32 | yes | editable |  | 0–86400 or 4294967295 | 0 = firmware default; 4294967295 = always on |
| `gps_format` | 2 | enum DeprecatedGpsCoordinateFormat | yes | read-only |  |  | deprecated in the pinned schema; see device_ui.gps_format |
| `auto_screen_carousel_secs` | 3 | uint32 | yes | editable |  | 0 (default) or 15–900 | 0 disables the carousel; client policy |
| `compass_north_top` | 4 | bool | yes | read-only |  |  | deprecated in the pinned schema |
| `flip_screen` | 5 | bool | yes | editable |  |  |  |
| `units` | 6 | enum DisplayUnits | yes | editable |  | METRIC, IMPERIAL |  |
| `oled` | 7 | enum OledType | yes | unsupported |  |  | display controller type; a wrong value blanks the screen |
| `displaymode` | 8 | enum DisplayMode | yes | unsupported |  |  | hardware display mode; firmware disables Bluetooth when switching to COLOR (can sever the client link or lock out local administration) |
| `heading_bold` | 9 | bool | yes | editable |  |  |  |
| `wake_on_tap_or_motion` | 10 | bool | yes | editable |  |  | requires an accelerometer |
| `compass_orientation` | 11 | enum CompassOrientation | yes | editable |  | DEGREES_0, DEGREES_90, DEGREES_180, DEGREES_270, DEGREES_0_INVERTED, DEGREES_90_INVERTED, DEGREES_180_INVERTED, DEGREES_270_INVERTED | requires a compass |
| `use_12h_clock` | 12 | bool | yes | editable |  |  |  |
| `use_long_node_name` | 13 | bool | yes | editable |  |  |  |
| `enable_message_bubbles` | 14 | bool | yes | editable |  |  |  |

## config.lora

`meshtastic.Config.LoRaConfig` (Config field 6; admin `get_config_request` 5).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `use_preset` | 1 | bool | yes | editable |  |  | false selects the custom bandwidth/spread_factor/coding_rate; changes the radio network: nodes that do not match can no longer hear this radio |
| `modem_preset` | 2 | enum ModemPreset | yes | editable |  | LONG_FAST, MEDIUM_SLOW, MEDIUM_FAST, SHORT_SLOW, SHORT_FAST, LONG_MODERATE, SHORT_TURBO, LONG_TURBO | only with use_preset = true; a preset wider than the region is refused (the radio would fall back to LONG_FAST); changes the radio network: nodes that do not match can no longer hear this radio; LITE_*/NARROW_* are excluded because firmware v2.7.26 has no parameters for them (firmware: fallback RadioInterface.cpp:526-530; LITE_*/NARROW_* MeshRadio.h:176 (default LONG_FAST)) |
| `bandwidth` | 3 | uint32 | yes | editable |  | 31–500; one of [31 62 125 250 500] | custom modem only (use_preset = false); kHz code (31 = 31.25, 62 = 62.5); must fit the region span; changes the radio network: nodes that do not match can no longer hear this radio |
| `spread_factor` | 4 | uint32 | yes | editable |  | 7–12 | custom modem only; firmware accepts 5–12 but RF95 radios reject 5–6, so MeshBridge requires 7–12; changes the radio network: nodes that do not match can no longer hear this radio (firmware: MeshRadio.h:56-79) |
| `coding_rate` | 5 | uint32 | yes | editable |  | 5–8 | custom modem only; 4/5–4/8; firmware stores 5 for an out-of-range value; changes the radio network: nodes that do not match can no longer hear this radio (firmware: MeshRadio.h:61-88; AdminModule.cpp:767-770) |
| `frequency_offset` | 6 | float | yes | unsupported |  |  | crystal calibration (float); a wrong offset moves the radio off its channel and cannot be validated without measuring the hardware |
| `region` | 7 | enum RegionCode | yes | editable |  | US, EU_433, EU_868, CN, JP, ANZ, KR, TW, RU, IN, NZ_865, TH, UA_433, UA_868, MY_433, MY_919, SG_923, PH_433, PH_868, PH_915, ANZ_433, KZ_433, KZ_863, NP_865, BR_902 | checked against the firmware region table; tx_power and channel_num are checked against the new region; the first set from UNSET enables transmit, sets ignore_mqtt in duty-cycle-limited regions and generates PKI keys; regulatory parameter; MeshBridge checks only the firmware's own limits, which are not regulatory certification; legality depends on region, licence, antenna and hardware (firmware: region table RadioInterface.cpp:43-219, docs/MESHTASTIC-ADMIN.md; first set from UNSET AdminModule.cpp:817-842) |
| `hop_limit` | 8 | uint32 | yes | editable |  | 1–7 | schema: cannot be greater than 7 |
| `tx_enabled` | 9 | bool | yes | editable |  |  | false makes the radio receive-only |
| `tx_power` | 10 | int32 | yes | editable |  | 0–36 | dBm; 0 = region maximum; must not exceed the firmware limit of the region (10–36 dBm); MeshBridge writes the value firmware applies (0 or above the limit → the limit); the firmware limit is not a certified EIRP: antenna gain and local law still apply (firmware: limits RadioInterface.cpp:43-219; applied value 832-843) |
| `channel_num` | 11 | uint32 | yes | editable |  | 0–1000 | frequency slot; 0 derives it from the primary channel name; 1–N where N = floor(region span / bandwidth); changes the radio network: nodes that do not match can no longer hear this radio (firmware: RadioInterface.cpp:846-851) |
| `override_duty_cycle` | 12 | bool | yes | unsupported |  |  | disables the firmware duty-cycle limit of EU_433, EU_868, TH and UA_*; only licensed operation could justify it and MeshBridge cannot validate a licence; regulatory parameter; MeshBridge checks only the firmware's own limits, which are not regulatory certification; legality depends on region, licence, antenna and hardware |
| `sx126x_rx_boosted_gain` | 13 | bool | yes | editable |  |  | SX126x radios only |
| `override_frequency` | 14 | float | yes | unsupported |  |  | arbitrary centre frequency (float MHz) that bypasses the region table; regulatory parameter; MeshBridge checks only the firmware's own limits, which are not regulatory certification; legality depends on region, licence, antenna and hardware (firmware: RadioInterface.cpp:864-868) |
| `pa_fan_disabled` | 15 | bool | yes | unsupported |  |  | power-amplifier fan control; thermal risk |
| `ignore_incoming` | 103 | repeated uint32 | yes | editable |  | 1–4294967294; at most 3 items, no duplicates | node numbers whose packets the radio ignores; whole-list replacement; nanopb max_count 3; 0 and broadcast are invalid |
| `ignore_mqtt` | 104 | bool | yes | editable |  |  |  |
| `config_ok_to_mqtt` | 105 | bool | yes | editable |  |  | sets the ok_to_mqtt bit on outgoing packets |
| `fem_lna_mode` | 106 | enum FEM_LNA_Mode | yes | unsupported |  |  | front-end-module hardware setting; firmware normalises unsupported values |
| `serial_hal_only` | 107 | bool | yes | unsupported |  |  | schema: do not initialise the radio with RadioLib; wait for an external serial HAL connection |

## config.bluetooth

`meshtastic.Config.BluetoothConfig` (Config field 7; admin `get_config_request` 6).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | unsupported |  |  | disabling Bluetooth can sever the client link or lock out local administration |
| `mode` | 2 | enum PairingMode | yes | editable |  | RANDOM_PIN, FIXED_PIN, NO_PIN | FIXED_PIN requires fixed_pin; changes pairing for all clients |
| `fixed_pin` | 3 | uint32 | redacted | editable | yes | 100000–999999 | six-digit pairing PIN |

## config.security

`meshtastic.Config.SecurityConfig` (Config field 8; admin `get_config_request` 7).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `public_key` | 1 | bytes | yes | read-only |  |  | node public key (derived from private_key) |
| `private_key` | 2 | bytes | redacted | unsupported | yes |  | PKI private key; key replacement is not supported |
| `admin_key` | 3 | repeated bytes | yes | unsupported |  |  | authorises remote administrators; requires out-of-band key verification |
| `is_managed` | 4 | bool | yes | unsupported |  |  | managed mode ignores local admin and can sever the client link or lock out local administration |
| `serial_enabled` | 5 | bool | yes | unsupported |  |  | disabling the serial API can sever the client link or lock out local administration |
| `debug_log_api_enabled` | 6 | bool | yes | editable |  |  | streams firmware logs over the client API |
| `admin_channel_enabled` | 8 | bool | yes | unsupported |  |  | legacy, insecure channel-based admin |

## config.sessionkey

`meshtastic.Config.SessionkeyConfig` (Config field 9; admin `get_config_request` 8).

**Section read-only:** carries no settings; the session passkey is handled by MeshBridge (firmware: empty message; the passkey travels in AdminMessage.session_passkey)


No fields.

## config.device_ui

`meshtastic.DeviceUIConfig` (Config field 10; admin `get_config_request` 9).

**Section unsupported:** permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart)


| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `version` | 1 | uint32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `screen_brightness` | 2 | uint32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `screen_timeout` | 3 | uint32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `screen_lock` | 4 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `settings_lock` | 5 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `pin_code` | 6 | uint32 | redacted | unsupported | yes |  | screen lock PIN |
| `theme` | 7 | enum Theme | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `alert_enabled` | 8 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `banner_enabled` | 9 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `ring_tone_id` | 10 | uint32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `language` | 11 | enum Language | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.unknown_switch` | 1 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.offline_switch` | 2 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.public_key_switch` | 3 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.hops_away` | 4 | int32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.position_switch` | 5 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.node_name` | 6 | string | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_filter.channel` | 7 | int32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_highlight.chat_switch` | 1 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_highlight.position_switch` | 2 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_highlight.telemetry_switch` | 3 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_highlight.iaq_switch` | 4 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `node_highlight.node_name` | 5 | string | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `calibration_data` | 14 | bytes | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `map_data.home.zoom` | 1 | int32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `map_data.home.latitude` | 2 | int32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `map_data.home.longitude` | 3 | int32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `map_data.style` | 2 | string | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `map_data.follow_gps` | 3 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `compass_mode` | 16 | enum CompassMode | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `screen_rgb_color` | 17 | uint32 | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `is_clockface_analog` | 18 | bool | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |
| `gps_format` | 19 | enum GpsCoordinateFormat | yes | unsupported |  |  | permanent exclusion: this firmware cannot verify a change to the colour-screen interface settings before the radio restarts; they apply only to boards with a colour TFT UI (firmware: get/set_config for device_ui is a firmware no-op (AdminModule.cpp:902-904, 1104-1106); the TFT device-ui uses store_ui_config, which only writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so get_ui_config cannot verify a write before a restart) |

## module.mqtt

`meshtastic.ModuleConfig.MQTTConfig` (ModuleConfig field 1; admin `get_module_config_request` 0).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  | publishes mesh traffic to an MQTT broker (internet exposure); firmware validates the configuration and returns BAD_REQUEST when invalid |
| `address` | 2 | string | yes | editable |  | 0–63 bytes | host[:port]; nanopb max_size 64 |
| `username` | 3 | string | yes | editable |  | 0–63 bytes | nanopb max_size 64 |
| `password` | 4 | string | redacted | editable | yes | 0–31 bytes | nanopb max_size 32 |
| `encryption_enabled` | 5 | bool | yes | editable |  |  |  |
| `json_enabled` | 6 | bool | yes | read-only |  |  | deprecated in the pinned schema |
| `tls_enabled` | 7 | bool | yes | editable |  |  |  |
| `root` | 8 | string | yes | editable |  | 0–31 bytes | topic root; nanopb max_size 32 |
| `proxy_to_client_enabled` | 9 | bool | yes | editable |  |  | broker traffic is proxied through the connected client |
| `map_reporting_enabled` | 10 | bool | yes | editable |  |  | publishes node position to the public map |
| `map_report_settings.publish_interval_secs` | 1 | uint32 | yes | editable |  | 0 (default) or 3600–604800 | client policy; firmware default 3600 s |
| `map_report_settings.position_precision` | 2 | uint32 | yes | editable |  | 0–32 | bits of location precision (32 = full) |
| `map_report_settings.should_report_location` | 3 | bool | yes | editable |  |  | explicit consent to share location on the map |

## module.serial

`meshtastic.ModuleConfig.SerialConfig` (ModuleConfig field 2; admin `get_module_config_request` 1).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  | firmware validates the configuration and returns BAD_REQUEST when invalid; a serial module on the API UART can sever the client link or lock out local administration |
| `echo` | 2 | bool | yes | editable |  |  |  |
| `rxd` | 3 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `txd` | 4 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `baud` | 5 | enum Serial_Baud | yes | editable |  | BAUD_DEFAULT, BAUD_110, BAUD_300, BAUD_600, BAUD_1200, BAUD_2400, BAUD_4800, BAUD_9600, BAUD_19200, BAUD_38400, BAUD_57600, BAUD_115200, BAUD_230400, BAUD_460800, BAUD_576000, BAUD_921600 |  |
| `timeout` | 6 | uint32 | yes | read-only |  |  | semantics are undocumented in the pinned schema ("TODO: REPLACE") |
| `mode` | 7 | enum Serial_Mode | yes | editable |  | DEFAULT, SIMPLE, PROTO, TEXTMSG, NMEA, CALTOPO, WS85, VE_DIRECT, MS_CONFIG, LOG, LOGTEXT |  |
| `override_console_serial_port` | 8 | bool | yes | unsupported |  |  | takes over the console UART and can sever the client link or lock out local administration |

## module.external_notification

`meshtastic.ModuleConfig.ExternalNotificationConfig` (ModuleConfig field 3; admin `get_module_config_request` 2).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  | requires an output device |
| `output_ms` | 2 | uint32 | yes | editable |  | 0 (default) or 1–60000 | milliseconds; client policy; firmware default 1000 |
| `output` | 3 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `output_vibra` | 8 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `output_buzzer` | 9 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `active` | 4 | bool | yes | unsupported |  |  | output polarity of a board-specific GPIO |
| `alert_message` | 5 | bool | yes | editable |  |  |  |
| `alert_message_vibra` | 10 | bool | yes | editable |  |  |  |
| `alert_message_buzzer` | 11 | bool | yes | editable |  |  |  |
| `alert_bell` | 6 | bool | yes | editable |  |  |  |
| `alert_bell_vibra` | 12 | bool | yes | editable |  |  |  |
| `alert_bell_buzzer` | 13 | bool | yes | editable |  |  |  |
| `use_pwm` | 7 | bool | yes | editable |  |  | buzzer must support PWM |
| `nag_timeout` | 14 | uint32 | yes | editable |  | 0–3600 | seconds; nanopb int_size 16; client policy |
| `use_i2s_as_buzzer` | 15 | bool | yes | unsupported |  |  | I2S audio hardware routing |

## module.store_forward

`meshtastic.ModuleConfig.StoreForwardConfig` (ModuleConfig field 4; admin `get_module_config_request` 3).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  | server role needs PSRAM |
| `heartbeat` | 2 | bool | yes | editable |  |  |  |
| `records` | 3 | uint32 | yes | read-only |  |  | semantics are undocumented in the pinned schema ("TODO: REPLACE") |
| `history_return_max` | 4 | uint32 | yes | read-only |  |  | semantics are undocumented in the pinned schema ("TODO: REPLACE") |
| `history_return_window` | 5 | uint32 | yes | read-only |  |  | semantics are undocumented in the pinned schema ("TODO: REPLACE") |
| `is_server` | 6 | bool | yes | editable |  |  | requires PSRAM hardware |

## module.range_test

`meshtastic.ModuleConfig.RangeTestConfig` (ModuleConfig field 5; admin `get_module_config_request` 4).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  |  |
| `sender` | 2 | uint32 | yes | unsupported |  |  | transmit interval; units are undocumented in the pinned schema and range-test transmissions use high duty cycle |
| `save` | 3 | bool | yes | editable |  |  | ESP32 only; writes a CSV file to flash |
| `clear_on_reboot` | 4 | bool | yes | editable |  |  |  |

## module.telemetry

`meshtastic.ModuleConfig.TelemetryConfig` (ModuleConfig field 6; admin `get_module_config_request` 5).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `device_update_interval` | 1 | uint32 | yes | editable |  | 0 (default) or 60–604800 | seconds; firmware Default.h min_default_telemetry_interval_secs = 1800 s (12 h for routers) |
| `environment_update_interval` | 2 | uint32 | yes | editable |  | 0 (default) or 60–604800 | seconds; see device_update_interval |
| `environment_measurement_enabled` | 3 | bool | yes | editable |  |  | requires a supported sensor |
| `environment_screen_enabled` | 4 | bool | yes | editable |  |  |  |
| `environment_display_fahrenheit` | 5 | bool | yes | editable |  |  |  |
| `air_quality_enabled` | 6 | bool | yes | editable |  |  | requires a supported sensor |
| `air_quality_interval` | 7 | uint32 | yes | editable |  | 0 (default) or 60–604800 | seconds |
| `power_measurement_enabled` | 8 | bool | yes | editable |  |  | requires a supported sensor |
| `power_update_interval` | 9 | uint32 | yes | editable |  | 0 (default) or 60–604800 | seconds |
| `power_screen_enabled` | 10 | bool | yes | editable |  |  |  |
| `health_measurement_enabled` | 11 | bool | yes | editable |  |  | requires a supported sensor |
| `health_update_interval` | 12 | uint32 | yes | editable |  | 0 (default) or 60–604800 | seconds |
| `health_screen_enabled` | 13 | bool | yes | editable |  |  |  |
| `device_telemetry_enabled` | 14 | bool | yes | editable |  |  |  |
| `air_quality_screen_enabled` | 15 | bool | yes | editable |  |  |  |

## module.canned_message

`meshtastic.ModuleConfig.CannedMessageConfig` (ModuleConfig field 7; admin `get_module_config_request` 6).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `rotary1_enabled` | 1 | bool | yes | unsupported |  |  | input hardware selection |
| `inputbroker_pin_a` | 2 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `inputbroker_pin_b` | 3 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `inputbroker_pin_press` | 4 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `inputbroker_event_cw` | 5 | enum InputEventChar | yes | unsupported |  |  | input hardware event mapping |
| `inputbroker_event_ccw` | 6 | enum InputEventChar | yes | unsupported |  |  | input hardware event mapping |
| `inputbroker_event_press` | 7 | enum InputEventChar | yes | unsupported |  |  | input hardware event mapping |
| `updown1_enabled` | 8 | bool | yes | unsupported |  |  | input hardware selection |
| `enabled` | 9 | bool | yes | read-only |  |  | deprecated in the pinned schema |
| `allow_input_source` | 10 | string | yes | read-only |  |  | deprecated in the pinned schema |
| `send_bell` | 11 | bool | yes | editable |  |  |  |

## module.audio

`meshtastic.ModuleConfig.AudioConfig` (ModuleConfig field 8; admin `get_module_config_request` 7).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `codec2_enabled` | 1 | bool | yes | editable |  |  | ESP32 with audio hardware only |
| `ptt_pin` | 2 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `bitrate` | 3 | enum Audio_Baud | yes | editable |  | CODEC2_DEFAULT, CODEC2_3200, CODEC2_2400, CODEC2_1600, CODEC2_1400, CODEC2_1300, CODEC2_1200, CODEC2_700, CODEC2_700B |  |
| `i2s_ws` | 4 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `i2s_sd` | 5 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `i2s_din` | 6 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `i2s_sck` | 7 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |

## module.remote_hardware

`meshtastic.ModuleConfig.RemoteHardwareConfig` (ModuleConfig field 9; admin `get_module_config_request` 8).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | unsupported |  |  | allows remote nodes to drive GPIO; security sensitive |
| `allow_undefined_pin_access` | 2 | bool | yes | unsupported |  |  | allows remote access to arbitrary GPIO; security sensitive |
| `available_pins` | 3 | repeated RemoteHardwarePin | yes | unsupported |  |  | permanent exclusion: GPIO pins exposed to remote nodes; pin numbers cannot be validated without board data and the remote hardware module itself is unsupported (security sensitive) |

## module.neighbor_info

`meshtastic.ModuleConfig.NeighborInfoConfig` (ModuleConfig field 10; admin `get_module_config_request` 9).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  |  |
| `update_interval` | 2 | uint32 | yes | editable |  | 0 (default) or 14400–604800 | firmware replaces values below 14400 s with 21600 s |
| `transmit_over_lora` | 3 | bool | yes | editable |  |  |  |

## module.ambient_lighting

`meshtastic.ModuleConfig.AmbientLightingConfig` (ModuleConfig field 11; admin `get_module_config_request` 10).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `led_state` | 1 | bool | yes | editable |  |  | requires an ambient LED |
| `current` | 2 | uint32 | yes | editable |  | 0–255 | LED current; nanopb int_size 8; firmware default 10 |
| `red` | 3 | uint32 | yes | editable |  | 0–255 | nanopb int_size 8 |
| `green` | 4 | uint32 | yes | editable |  | 0–255 | nanopb int_size 8 |
| `blue` | 5 | uint32 | yes | editable |  | 0–255 | nanopb int_size 8 |

## module.detection_sensor

`meshtastic.ModuleConfig.DetectionSensorConfig` (ModuleConfig field 12; admin `get_module_config_request` 11).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  | requires a sensor on monitor_pin |
| `minimum_broadcast_secs` | 2 | uint32 | yes | editable |  | 0 (default) or 15–86400 | client policy |
| `state_broadcast_secs` | 3 | uint32 | yes | editable |  | 0 (default) or 15–86400 | 0 = trigger events only; client policy |
| `send_bell` | 4 | bool | yes | editable |  |  |  |
| `name` | 5 | string | yes | editable |  | 0–19 bytes | nanopb max_size 20 |
| `monitor_pin` | 6 | uint32 | yes | unsupported |  |  | hardware GPIO assignment; a wrong pin can disable peripherals or prevent boot and cannot be validated without board data |
| `detection_trigger_type` | 7 | enum TriggerType | yes | editable |  | LOGIC_LOW, LOGIC_HIGH, FALLING_EDGE, RISING_EDGE, EITHER_EDGE_ACTIVE_LOW, EITHER_EDGE_ACTIVE_HIGH |  |
| `use_pullup` | 8 | bool | yes | unsupported |  |  | board-specific GPIO pull-up |

## module.paxcounter

`meshtastic.ModuleConfig.PaxcounterConfig` (ModuleConfig field 13; admin `get_module_config_request` 12).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | editable |  |  | ESP32 only; scans Wi-Fi/BLE |
| `paxcounter_update_interval` | 2 | uint32 | yes | editable |  | 0 (default) or 60–86400 | seconds; client policy |
| `wifi_threshold` | 3 | int32 | yes | editable |  | -127–0 | RSSI dBm; schema default -80 |
| `ble_threshold` | 4 | int32 | yes | editable |  | -127–0 | RSSI dBm; schema default -80 |

## module.statusmessage

`meshtastic.ModuleConfig.StatusMessageConfig` (ModuleConfig field 14; admin `get_module_config_request` 13).

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `node_status` | 1 | string | yes | editable |  | 0–79 bytes | nanopb max_size 80 |

## module.traffic_management

`meshtastic.ModuleConfig.TrafficManagementConfig` (ModuleConfig field 15; admin `get_module_config_request` 14).

**Section unsupported:** permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op)


| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `enabled` | 1 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `position_dedup_enabled` | 2 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `position_precision_bits` | 3 | uint32 | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `position_min_interval_secs` | 4 | uint32 | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `nodeinfo_direct_response` | 5 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `nodeinfo_direct_response_max_hops` | 6 | uint32 | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `rate_limit_enabled` | 7 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `rate_limit_window_secs` | 8 | uint32 | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `rate_limit_max_packets` | 9 | uint32 | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `drop_unknown_enabled` | 10 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `unknown_packet_threshold` | 11 | uint32 | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `exhaust_hop_telemetry` | 12 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `exhaust_hop_position` | 13 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `router_preserve_hops` | 14 | bool | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |

## module.tak

`meshtastic.ModuleConfig.TAKConfig` (ModuleConfig field 16; admin `get_module_config_request` 15).

**Section unsupported:** permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op)


| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `team` | 1 | enum Team | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |
| `role` | 2 | enum MemberRole | yes | unsupported |  |  | permanent exclusion: firmware v2.7.26 neither reports nor applies this section, so no change could be verified (firmware: no case in handleGetModuleConfig, AdminModule.cpp:1131-1202, or handleSetModuleConfig, 923-1017: get answers no variant and set is a no-op) |

## channel.N (N = 0–7)

`meshtastic.Channel`; read with `get_channel_request = N + 1`, written with `set_channel`. Firmware demotes the previous primary when a channel is set to PRIMARY.

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `index` | 1 | int32 | yes | read-only |  |  | slot number; fixed by the section |
| `settings.channel_num` | 1 | uint32 | yes | read-only |  |  | deprecated in the pinned schema; see lora.channel_num |
| `settings.psk` | 2 | bytes | redacted | editable | yes | length [0 1 16 32] bytes | length 0 (no crypto), 1 (well-known key index 0–10, minimally secure), 16 (AES-128) or 32 (AES-256) |
| `settings.name` | 3 | string | yes | editable |  | 0–11 bytes | schema: less than 12 bytes; empty selects the preset name |
| `settings.id` | 4 | fixed32 | yes | read-only |  |  | globally unique channel id, regenerated by clients on incompatible changes |
| `settings.uplink_enabled` | 5 | bool | yes | editable |  |  | forwards channel traffic to MQTT (internet exposure) |
| `settings.downlink_enabled` | 6 | bool | yes | editable |  |  | injects MQTT traffic into the mesh |
| `settings.module_settings.position_precision` | 1 | uint32 | yes | editable |  | 0–32 | bits of location precision (0 = no position, 32 = full) |
| `settings.module_settings.is_muted` | 2 | bool | yes | editable |  |  |  |
| `role` | 3 | enum Role | yes | editable |  | DISABLED, PRIMARY, SECONDARY | slot 0 must stay PRIMARY; slots 1–7 may be DISABLED or SECONDARY; enabling a slot whose stored key is one byte (none or a public default) needs an explicit settings.psk; an empty key uses the primary key (firmware: one-byte keys Channels.cpp:228-241; empty key 221-224) |

## owner

`meshtastic.User`; read with `get_owner_request`, written with `set_owner`. Firmware applies non-empty names only.

| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |
|---|---|---|---|---|---|---|---|
| `id` | 1 | string | yes | read-only |  |  | firmware sets !<node number> |
| `long_name` | 2 | string | yes | editable |  | 1–39 bytes; not blank | nanopb max_size 40; firmware rejects whitespace-only names and ignores empty ones |
| `short_name` | 3 | string | yes | editable |  | 1–4 bytes; not blank | nanopb max_size 5; firmware rejects whitespace-only names and ignores empty ones |
| `macaddr` | 4 | bytes | yes | read-only |  |  | deprecated in the pinned schema |
| `hw_model` | 5 | enum HardwareModel | yes | read-only |  |  | reported hardware model |
| `is_licensed` | 6 | bool | yes | unsupported |  |  | licensed (ham) mode: firmware removes channel encryption and lifts the region power limit; MeshBridge cannot validate a licence, so licensed mode is not supported (firmware: Channels::ensureLicensedOperation, AdminModule.cpp:613-619; power limit RadioInterface.cpp:834, 917; set_ham_mode excluded too) |
| `role` | 7 | enum Role | yes | read-only |  |  | mirror of device.role |
| `public_key` | 8 | bytes | yes | read-only |  |  | node public key |
| `is_unmessagable` | 9 | optional bool | yes | editable |  |  | advertises that the node does not accept messages |

## AdminMessage coverage

Every `AdminMessage.payload_variant` of the pinned schema (58 variants: 28 implemented, 30 excluded). "Since" 0.6 = implemented before the 0.8 radio-administration ticket, 0.8 = added by it. Rendered from `admin_coverage.go`.

| Variant | # | Status | Since | API | Rationale / firmware v2.7.26 |
|---|---|---|---|---|---|
| `get_channel_request` | 1 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | channel.0–7 read; slot index + 1 (AdminModule.cpp:160-168) |
| `get_channel_response` | 2 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | decoded strictly; index checked against the request |
| `get_owner_request` | 3 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | owner read |
| `get_owner_response` | 4 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | decoded strictly |
| `get_config_request` | 5 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | every Config section (see the section table) |
| `get_config_response` | 6 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | decoded strictly; session passkey kept internal |
| `get_module_config_request` | 7 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | every handled ModuleConfig section |
| `get_module_config_response` | 8 | implemented | 0.6 | ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection | decoded strictly |
| `get_canned_message_module_messages_request` | 10 | excluded |  |  | canned-message texts are UI content of devices with input hardware (CannedMessageModule.cpp:2330-2345), not radio administration; no MeshBridge feature uses them |
| `get_canned_message_module_messages_response` | 11 | excluded |  |  | canned-message texts are UI content of devices with input hardware (CannedMessageModule.cpp:2330-2345), not radio administration; no MeshBridge feature uses them |
| `get_device_metadata_request` | 12 | implemented | 0.8 | RemoteMetadataRequest; session MeshtasticRemoteState | remote firmware check before remote writes (AdminModule.cpp:292-296); the local radio reports DeviceMetadata during every sync |
| `get_device_metadata_response` | 13 | implemented | 0.8 | decodeAdmin (Section "metadata"), DecodeMetadata | decoded strictly; firmware_version gates remote writes |
| `get_ringtone_request` | 14 | excluded |  |  | buzzer RTTTL tune (ExternalNotificationModule.cpp:483-495), not radio administration; no MeshBridge feature uses it |
| `get_ringtone_response` | 15 | excluded |  |  | buzzer RTTTL tune (ExternalNotificationModule.cpp:483-495), not radio administration; no MeshBridge feature uses it |
| `get_device_connection_status_request` | 16 | excluded |  |  | the response carries the Bluetooth fixed PIN in clear (AdminModule.cpp:1299-1301); no MeshBridge feature needs it |
| `get_device_connection_status_response` | 17 | excluded |  |  | see get_device_connection_status_request |
| `set_ham_mode` | 18 | excluded |  |  | licensed (ham) mode removes channel encryption, sets override_duty_cycle and an unchecked tx_power/override_frequency (AdminModule.cpp:1382-1430) and lifts the region power limit (RadioInterface.cpp:834, 917); MeshBridge cannot validate an amateur licence |
| `get_node_remote_hardware_pins_request` | 19 | excluded |  |  | remote hardware (GPIO) is unsupported: pins cannot be validated without board data and remote GPIO is security sensitive |
| `get_node_remote_hardware_pins_response` | 20 | excluded |  |  | remote hardware (GPIO) is unsupported: pins cannot be validated without board data and remote GPIO is security sensitive |
| `enter_dfu_mode_request` | 21 | excluded |  |  | reboots nRF52/RP2040 boards into the bootloader for flashing (AdminModule.cpp:451-460); belongs to the firmware manager, which needs verified artifacts and board identification |
| `delete_file_request` | 22 | excluded |  |  | deletes an arbitrary file on the radio's filesystem without a result (AdminModule.cpp:461-474); can destroy configuration and cannot be verified |
| `set_scale` | 23 | excluded |  |  | load-cell calibration of the NAU7802 sensor driver (Telemetry/Sensor/NAU7802Sensor.cpp:72); sensor specific |
| `backup_preferences` | 24 | excluded |  |  | firmware-internal preference backup; MeshBridge has its own portable, encrypted backup. restore_preferences reboots after reboot(1000) = 1000 s (AdminModule.cpp:484-496), which cannot be verified in bounded time |
| `restore_preferences` | 25 | excluded |  |  | firmware-internal preference backup; MeshBridge has its own portable, encrypted backup. restore_preferences reboots after reboot(1000) = 1000 s (AdminModule.cpp:484-496), which cannot be verified in bounded time |
| `remove_backup_preferences` | 26 | excluded |  |  | firmware-internal preference backup; MeshBridge has its own portable, encrypted backup. restore_preferences reboots after reboot(1000) = 1000 s (AdminModule.cpp:484-496), which cannot be verified in bounded time |
| `send_input_event` | 27 | excluded |  |  | injects button/keyboard/touch events into the device UI (AdminModule.cpp:511-515); remote UI control, not administration |
| `set_owner` | 32 | implemented | 0.6 | WriteSectionRequest, RemoteWriteSectionRequest; session WriteMeshtastic, WriteMeshtasticRemote | owner names and is_unmessagable |
| `set_channel` | 33 | implemented | 0.6 | WriteSectionRequest, RemoteWriteSectionRequest; session WriteMeshtastic, WriteMeshtasticRemote | channel slots with key policy |
| `set_config` | 34 | implemented | 0.6 | WriteSectionRequest, RemoteWriteSectionRequest; session WriteMeshtastic, WriteMeshtasticRemote | Config sections; 0.8 adds regional LoRa settings and ignore_incoming |
| `set_module_config` | 35 | implemented | 0.6 | WriteSectionRequest, RemoteWriteSectionRequest; session WriteMeshtastic, WriteMeshtasticRemote | ModuleConfig sections |
| `set_canned_message_module_messages` | 36 | excluded |  |  | canned-message texts are UI content of devices with input hardware (CannedMessageModule.cpp:2330-2345), not radio administration; no MeshBridge feature uses them |
| `set_ringtone_message` | 37 | excluded |  |  | buzzer RTTTL tune (ExternalNotificationModule.cpp:483-495), not radio administration; no MeshBridge feature uses it |
| `remove_by_nodenum` | 38 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (remove-node) | verified by a fresh configuration sync |
| `set_favorite_node` | 39 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (set-favorite-node) | verified by a fresh configuration sync |
| `remove_favorite_node` | 40 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (remove-favorite-node) | verified by a fresh configuration sync |
| `set_fixed_position` | 41 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (set-fixed-position) | verified by config.position and a fresh sync of the local node position |
| `remove_fixed_position` | 42 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (remove-fixed-position) | verified by config.position and a fresh sync |
| `set_time_only` | 43 | excluded |  |  | sets the radio clock from the host with NTP quality (AdminModule.cpp:442-450) without a way to read the result back; the host clock itself is not verified |
| `get_ui_config_request` | 44 | excluded |  |  | TFT device-ui configuration: store_ui_config writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so a write cannot be verified before a restart; see config.device_ui |
| `get_ui_config_response` | 45 | excluded |  |  | TFT device-ui configuration: store_ui_config writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so a write cannot be verified before a restart; see config.device_ui |
| `store_ui_config` | 46 | excluded |  |  | TFT device-ui configuration: store_ui_config writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so a write cannot be verified before a restart; see config.device_ui |
| `set_ignored_node` | 47 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (set-ignored-node) | verified by a fresh configuration sync |
| `remove_ignored_node` | 48 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (remove-ignored-node) | verified by a fresh configuration sync |
| `toggle_muted_node` | 49 | excluded |  |  | toggles (AdminModule.cpp:409-417): with no retransmission an unacknowledged toggle leaves the intended state unknown, and NodeInfo in the pinned schema reports no muted flag to verify it |
| `begin_edit_settings` | 64 | implemented | 0.6 | BeginEditRequest; session WriteMeshtastic (transaction) | edit transaction (AdminModule.cpp:330-333) |
| `commit_edit_settings` | 65 | implemented | 0.6 | CommitEditRequest; session WriteMeshtastic (transaction) | commit always reboots (AdminModule.cpp:335-339) |
| `add_contact` | 66 | excluded |  |  | imports a node and its public key from a shared contact (NodeDB::addFromContact); trusting a key requires out-of-band verification, which MeshBridge does not provide |
| `key_verification` | 67 | excluded |  |  | interactive key verification with codes entered on both devices (KeyVerificationModule.cpp:24, local only) |
| `factory_reset_device` | 94 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (factory-reset-device) | destructive; treated as a new device |
| `reboot_ota_seconds` | 95 | excluded |  |  | deprecated in the pinned schema; replaced by ota_request |
| `exit_simulator` | 96 | excluded |  |  | Linux native (portduino) simulator only (AdminModule.cpp:516-521) |
| `reboot_seconds` | 97 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (reboot); RemoteOperationRequest, session RebootMeshtasticRemote | waits for the reboot count and re-verifies |
| `shutdown_seconds` | 98 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (shutdown) | ends the session; no automatic reconnect |
| `factory_reset_config` | 99 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (factory-reset-config) | destructive; treated as a new device |
| `nodedb_reset` | 100 | implemented | 0.8 | OperationRequest; session MeshtasticOperation (nodedb-reset) | destructive; verified by the node list after the restart |
| `ota_request` | 102 | excluded |  |  | ESP32 OTA update through the OTA loader partition (AdminModule.cpp:237-285); firmware installation belongs to the firmware manager with verified artifacts |
| `sensor_config` | 103 | excluded |  |  | sensor-specific calibration handled by sensor drivers, not by AdminModule.cpp; cannot be validated without the sensor |
| `lockdown_auth` | 104 | excluded |  |  | no case in AdminModule.cpp:140-537; semantics not audited at firmware v2.7.26 |

## Maintenance operations

Rendered from `maintenance.go`; session behaviour in docs/MESHTASTIC-ADMIN.md.

| Operation | Variant | Risk | Restart | Bluetooth off | Effect | Verification | Firmware v2.7.26 |
|---|---|---|---|---|---|---|---|
| `reboot` | `reboot_seconds` | disruptive | yes |  | restarts the radio after the given delay (MeshBridge sends DEFAULT_REBOOT_SECONDS = 7); a negative value would cancel a pending restart and is never sent | the radio reconnects with a higher reboot count and the same node number, and synchronises | AdminModule.cpp:233-236, 1356-1362; Power.cpp:748-753 |
| `shutdown` | `shutdown_seconds` | disruptive |  |  | powers the radio down after the given delay (MeshBridge sends 7 s so the acknowledgement can be delivered): nodeDB saved, deep sleep without wake-up; it stays off until it is power-cycled or its button is pressed | routing acknowledgement only; a powered-off radio cannot be read back. The session disconnects and must not be reconnected automatically | AdminModule.cpp:286-291; Power.cpp:755-758, 795-833 |
| `factory-reset-config` | `factory_reset_config` | destructive | yes | yes | erases /prefs (configuration, module configuration, channels, owner, node database) and restores defaults; keeps the PKI private key and Bluetooth bonds; region becomes UNSET so the radio stops transmitting until a region is set; restarts after 7 s | the radio comes back (reboot count changed) and reports region UNSET; the node number may differ and is reported | AdminModule.cpp:297-304; NodeDB.cpp:509-555 (factoryReset(false)), 565-680 (installDefaultConfig(preserveKey = true), from 565), 617-621 (region UNSET) |
| `factory-reset-device` | `factory_reset_device` | destructive | yes | yes | everything factory-reset-config erases, plus the PKI private key (a new key pair is generated when a region is set) and, on ESP32, the whole NVS partition (Bluetooth bonds, reboot counter) or, on nRF52, the Bluetooth bonds; restarts after 7 s | the radio comes back (reboot count changed; on ESP32 the counter restarts at 1, so an unchanged count leaves the outcome unverified) and reports region UNSET | AdminModule.cpp:305-311; NodeDB.cpp:509-555 (factoryReset(true): nvs_flash_erase, clearBonds), 661-668; main-esp32.cpp:137-142 |
| `nodedb-reset` | `nodedb_reset` | destructive | yes | yes | clears the node database except the local node, keeping favourites when requested and always for CLIENT_BASE/ROUTER/ROUTER_LATE roles; clears the local position unless it is fixed; restarts after 7 s | after the restart the synchronised node list holds only the local node (and favourites when kept) | AdminModule.cpp:312-323; NodeDB.cpp:1033-1058 (resetNodes) |
| `remove-node` | `remove_by_nodenum` | write |  |  | removes one node from the node database (saved at once, no restart); the node reappears if it is heard again | a fresh configuration synchronisation no longer lists the node | AdminModule.cpp:355-359; NodeDB.cpp:1060-1074 |
| `set-favorite-node` | `set_favorite_node` | write |  |  | marks a known node as favourite (no restart); unknown nodes are ignored by firmware | a fresh synchronisation reports is_favorite for the node | AdminModule.cpp:365-375 |
| `remove-favorite-node` | `remove_favorite_node` | write |  |  | clears the favourite mark of a known node (no restart) | a fresh synchronisation reports is_favorite = false for the node | AdminModule.cpp:376-386 |
| `set-ignored-node` | `set_ignored_node` | write |  |  | ignores a known node and drops its stored position, metrics and public key (no restart) | a fresh synchronisation reports is_ignored for the node | AdminModule.cpp:387-399 |
| `remove-ignored-node` | `remove_ignored_node` | write |  |  | stops ignoring a known node (its dropped key and position are not restored) (no restart) | a fresh synchronisation reports is_ignored = false for the node | AdminModule.cpp:400-408 |
| `set-fixed-position` | `set_fixed_position` | write |  |  | stores the position as the local node's position, sets position.fixed_position, saves without restart and broadcasts the position to the mesh | config.position.fixed_position reads back true and a fresh synchronisation reports the local node at the requested coordinates | AdminModule.cpp:419-434 |
| `remove-fixed-position` | `remove_fixed_position` | write |  |  | clears the local position and position.fixed_position (no restart) | config.position.fixed_position reads back false and a fresh synchronisation reports no local coordinates | AdminModule.cpp:435-441; NodeDB.cpp:1076-1085 |

## LoRa regions

Firmware region table (firmware v2.7.26 src/mesh/RadioInterface.cpp:37-219 (regions[]), :493-506 (initRegion), :782-885 (applyModemConfig)), pinned by `TestRegionTableMatchesFirmwareSource`. These checks mirror firmware limits; they are not regulatory certification. Slots: frequency slots at the LONG_FAST bandwidth (250 kHz), the range of `channel_num` (1–N).

| Region | # | MHz | Duty cycle % | Power limit dBm | Slots (250 kHz) | Audio | Settable | Note |
|---|---|---|---|---|---|---|---|---|
| US | 1 | 902–928 | 100 | 30 | 104 | true | yes |  |
| EU_433 | 2 | 433–434 | 10 | 10 | 4 | true | yes |  |
| EU_868 | 3 | 869.4–869.65 | 10 | 27 | 1 | false | yes |  |
| CN | 4 | 470–510 | 100 | 19 | 160 | true | yes |  |
| JP | 5 | 920.5–923.5 | 100 | 13 | 12 | true | yes |  |
| ANZ | 6 | 915–928 | 100 | 30 | 52 | true | yes |  |
| ANZ_433 | 22 | 433.05–434.79 | 100 | 14 | 6 | true | yes |  |
| RU | 9 | 868.7–869.2 | 100 | 20 | 2 | true | yes |  |
| KR | 7 | 920–923 | 100 | 23 | 12 | true | yes |  |
| TW | 8 | 920–925 | 100 | 27 | 20 | true | yes |  |
| IN | 10 | 865–867 | 100 | 30 | 8 | true | yes |  |
| NZ_865 | 11 | 864–868 | 100 | 36 | 16 | true | yes |  |
| TH | 12 | 920–925 | 10 | 27 | 20 | true | yes |  |
| UA_433 | 14 | 433–434.7 | 10 | 10 | 6 | true | yes |  |
| UA_868 | 15 | 868–868.6 | 1 | 14 | 2 | true | yes |  |
| MY_433 | 16 | 433–435 | 100 | 20 | 8 | true | yes |  |
| MY_919 | 17 | 919–924 | 100 | 27 | 20 | true | yes |  |
| SG_923 | 18 | 917–925 | 100 | 20 | 32 | true | yes |  |
| PH_433 | 19 | 433–434.7 | 100 | 10 | 6 | true | yes |  |
| PH_868 | 20 | 868–869.4 | 100 | 14 | 5 | true | yes |  |
| PH_915 | 21 | 915–918 | 100 | 24 | 12 | true | yes |  |
| KZ_433 | 23 | 433.075–434.775 | 100 | 10 | 6 | true | yes |  |
| KZ_863 | 24 | 863–868 | 100 | 30 | 20 | true | yes |  |
| NP_865 | 25 | 865–868 | 100 | 30 | 12 | true | yes |  |
| BR_902 | 26 | 902–907.5 | 100 | 30 | 22 | true | yes |  |
| LORA_24 | 13 | 2400–2483.5 | 100 | 10 | 334 | true | no | 2.4 GHz needs an SX128x radio; firmware reverts the region to UNSET on other chips and MeshBridge cannot verify the chip (firmware: RadioInterface.cpp:477-489) |
| UNSET | 0 | 902–928 | 100 | 30 | 104 | true | no | factory state: the radio neither transmits nor receives until a region is set (firmware: RadioLibInterface.cpp:154-166, 548-552) |

Schema region codes without a row (ITU1_2M, ITU2_2M, EU_866, EU_874, EU_917, EU_N_868, ITU3_2M) are refused: firmware v2.7.26 would use the UNSET row (902–928 MHz).
