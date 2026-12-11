package meshtastic

// Coverage of every AdminMessage payload_variant of the pinned schema
// (admin.proto at da60cee). TestAdminCoverageMatchesSchema fails when a
// schema variant has no entry or an entry names no variant, and the table is
// rendered into docs/MESHTASTIC-CONFIG-MATRIX.md, so the inventory cannot
// drift from the code. Citations are firmware v2.7.26.54e0d8d file:line.

import "sort"

// Coverage status of an AdminMessage variant.
const (
	// CoverageImplemented: MeshBridge builds or decodes the variant (API names the entry point).
	CoverageImplemented = "implemented"
	// CoverageExcluded: deliberately not implemented; Rationale says why.
	CoverageExcluded = "excluded"
)

// AdminVariantCoverage is one AdminMessage variant and what MeshBridge does with it.
type AdminVariantCoverage struct {
	Variant string `json:"variant"`
	Number  int32  `json:"number"`
	Status  string `json:"status"`
	// Since is "0.6" for variants implemented before the 0.8
	// radio-administration ticket and "0.8" for those it added.
	Since     string `json:"since,omitempty"`
	API       string `json:"api,omitempty"`
	Rationale string `json:"rationale"`
}

type coverage struct{ status, since, api, rationale string }

func done(since, api, why string) coverage { return coverage{CoverageImplemented, since, api, why} }
func excluded(why string) coverage         { return coverage{status: CoverageExcluded, rationale: why} }

const (
	sectionsAPI = "ReadSectionRequest, RemoteReadSectionRequest / decodeAdmin; session MeshtasticSection, MeshtasticRemoteSection"
	writeAPI    = "WriteSectionRequest, RemoteWriteSectionRequest; session WriteMeshtastic, WriteMeshtasticRemote"
	opAPI       = "OperationRequest; session MeshtasticOperation"
	cannedWhy   = "canned-message texts are UI content of devices with input hardware (CannedMessageModule.cpp:2330-2345), not radio administration; no MeshBridge feature uses them"
	ringtoneWhy = "buzzer RTTTL tune (ExternalNotificationModule.cpp:483-495), not radio administration; no MeshBridge feature uses it"
	uiWhy       = "TFT device-ui configuration: store_ui_config writes /prefs/uiconfig.proto without validation or updating the running copy (AdminModule.cpp:1377-1380), so a write cannot be verified before a restart; see config.device_ui"
	backupWhy   = "firmware-internal preference backup; MeshBridge has its own portable, encrypted backup. restore_preferences reboots after reboot(1000) = 1000 s (AdminModule.cpp:484-496), which cannot be verified in bounded time"
	hwPinsWhy   = "remote hardware (GPIO) is unsupported: pins cannot be validated without board data and remote GPIO is security sensitive"
)

var adminCoverage = map[string]coverage{
	"get_channel_request":                         done("0.6", sectionsAPI, "channel.0–7 read; slot index + 1 (AdminModule.cpp:160-168)"),
	"get_channel_response":                        done("0.6", sectionsAPI, "decoded strictly; index checked against the request"),
	"get_owner_request":                           done("0.6", sectionsAPI, "owner read"),
	"get_owner_response":                          done("0.6", sectionsAPI, "decoded strictly"),
	"get_config_request":                          done("0.6", sectionsAPI, "every Config section (see the section table)"),
	"get_config_response":                         done("0.6", sectionsAPI, "decoded strictly; session passkey kept internal"),
	"get_module_config_request":                   done("0.6", sectionsAPI, "every handled ModuleConfig section"),
	"get_module_config_response":                  done("0.6", sectionsAPI, "decoded strictly"),
	"get_canned_message_module_messages_request":  excluded(cannedWhy),
	"get_canned_message_module_messages_response": excluded(cannedWhy),
	"get_device_metadata_request":                 done("0.8", "RemoteMetadataRequest; session MeshtasticRemoteState", "remote firmware check before remote writes (AdminModule.cpp:292-296); the local radio reports DeviceMetadata during every sync"),
	"get_device_metadata_response":                done("0.8", "decodeAdmin (Section \"metadata\"), DecodeMetadata", "decoded strictly; firmware_version gates remote writes"),
	"get_ringtone_request":                        excluded(ringtoneWhy),
	"get_ringtone_response":                       excluded(ringtoneWhy),
	"get_device_connection_status_request":        excluded("the response carries the Bluetooth fixed PIN in clear (AdminModule.cpp:1299-1301); no MeshBridge feature needs it"),
	"get_device_connection_status_response":       excluded("see get_device_connection_status_request"),
	"set_ham_mode":                                excluded("licensed (ham) mode removes channel encryption, sets override_duty_cycle and an unchecked tx_power/override_frequency (AdminModule.cpp:1382-1430) and lifts the region power limit (RadioInterface.cpp:834, 917); MeshBridge cannot validate an amateur licence"),
	"get_node_remote_hardware_pins_request":       excluded(hwPinsWhy),
	"get_node_remote_hardware_pins_response":      excluded(hwPinsWhy),
	"enter_dfu_mode_request":                      excluded("reboots nRF52/RP2040 boards into the bootloader for flashing (AdminModule.cpp:451-460); belongs to the firmware manager, which needs verified artifacts and board identification"),
	"delete_file_request":                         excluded("deletes an arbitrary file on the radio's filesystem without a result (AdminModule.cpp:461-474); can destroy configuration and cannot be verified"),
	"set_scale":                                   excluded("load-cell calibration of the NAU7802 sensor driver (Telemetry/Sensor/NAU7802Sensor.cpp:72); sensor specific"),
	"backup_preferences":                          excluded(backupWhy),
	"restore_preferences":                         excluded(backupWhy),
	"remove_backup_preferences":                   excluded(backupWhy),
	"send_input_event":                            excluded("injects button/keyboard/touch events into the device UI (AdminModule.cpp:511-515); remote UI control, not administration"),
	"set_owner":                                   done("0.6", writeAPI, "owner names and is_unmessagable"),
	"set_channel":                                 done("0.6", writeAPI, "channel slots with key policy"),
	"set_config":                                  done("0.6", writeAPI, "Config sections; 0.8 adds regional LoRa settings and ignore_incoming"),
	"set_module_config":                           done("0.6", writeAPI, "ModuleConfig sections"),
	"set_canned_message_module_messages":          excluded(cannedWhy),
	"set_ringtone_message":                        excluded(ringtoneWhy),
	"remove_by_nodenum":                           done("0.8", opAPI+" (remove-node)", "verified by a fresh configuration sync"),
	"set_favorite_node":                           done("0.8", opAPI+" (set-favorite-node)", "verified by a fresh configuration sync"),
	"remove_favorite_node":                        done("0.8", opAPI+" (remove-favorite-node)", "verified by a fresh configuration sync"),
	"set_fixed_position":                          done("0.8", opAPI+" (set-fixed-position)", "verified by config.position and a fresh sync of the local node position"),
	"remove_fixed_position":                       done("0.8", opAPI+" (remove-fixed-position)", "verified by config.position and a fresh sync"),
	"set_time_only":                               excluded("sets the radio clock from the host with NTP quality (AdminModule.cpp:442-450) without a way to read the result back; the host clock itself is not verified"),
	"get_ui_config_request":                       excluded(uiWhy),
	"get_ui_config_response":                      excluded(uiWhy),
	"store_ui_config":                             excluded(uiWhy),
	"set_ignored_node":                            done("0.8", opAPI+" (set-ignored-node)", "verified by a fresh configuration sync"),
	"remove_ignored_node":                         done("0.8", opAPI+" (remove-ignored-node)", "verified by a fresh configuration sync"),
	"toggle_muted_node":                           excluded("toggles (AdminModule.cpp:409-417): with no retransmission an unacknowledged toggle leaves the intended state unknown, and NodeInfo in the pinned schema reports no muted flag to verify it"),
	"begin_edit_settings":                         done("0.6", "BeginEditRequest; session WriteMeshtastic (transaction)", "edit transaction (AdminModule.cpp:330-333)"),
	"commit_edit_settings":                        done("0.6", "CommitEditRequest; session WriteMeshtastic (transaction)", "commit always reboots (AdminModule.cpp:335-339)"),
	"add_contact":                                 excluded("imports a node and its public key from a shared contact (NodeDB::addFromContact); trusting a key requires out-of-band verification, which MeshBridge does not provide"),
	"key_verification":                            excluded("interactive key verification with codes entered on both devices (KeyVerificationModule.cpp:24, local only)"),
	"factory_reset_device":                        done("0.8", opAPI+" (factory-reset-device)", "destructive; treated as a new device"),
	"reboot_ota_seconds":                          excluded("deprecated in the pinned schema; replaced by ota_request"),
	"exit_simulator":                              excluded("Linux native (portduino) simulator only (AdminModule.cpp:516-521)"),
	"reboot_seconds":                              done("0.8", opAPI+" (reboot); RemoteOperationRequest, session RebootMeshtasticRemote", "waits for the reboot count and re-verifies"),
	"shutdown_seconds":                            done("0.8", opAPI+" (shutdown)", "ends the session; no automatic reconnect"),
	"factory_reset_config":                        done("0.8", opAPI+" (factory-reset-config)", "destructive; treated as a new device"),
	"nodedb_reset":                                done("0.8", opAPI+" (nodedb-reset)", "destructive; verified by the node list after the restart"),
	"ota_request":                                 excluded("ESP32 OTA update through the OTA loader partition (AdminModule.cpp:237-285); firmware installation belongs to the firmware manager with verified artifacts"),
	"sensor_config":                               excluded("sensor-specific calibration handled by sensor drivers, not by AdminModule.cpp; cannot be validated without the sensor"),
	"lockdown_auth":                               excluded("no case in AdminModule.cpp:140-537; semantics not audited at firmware v2.7.26"),
}

// AdminCoverage lists every AdminMessage payload variant of the pinned schema
// in field-number order with MeshBridge's coverage.
func AdminCoverage() []AdminVariantCoverage {
	o := adminDesc.Oneofs().ByName("payload_variant")
	out := make([]AdminVariantCoverage, 0, o.Fields().Len())
	for i := 0; i < o.Fields().Len(); i++ {
		fd := o.Fields().Get(i)
		c := adminCoverage[string(fd.Name())]
		out = append(out, AdminVariantCoverage{Variant: string(fd.Name()), Number: int32(fd.Number()), Status: c.status, Since: c.since, API: c.api, Rationale: c.rationale})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}
