package meshcore

import (
	"fmt"
	"strings"
)

// The command matrix is the authoritative list of every companion command,
// response and push code defined at the pin (106 codes: 59 commands, 30
// responses, 17 pushes, extracted from examples/companion_radio/*.{cpp,h} at
// each companion-v* tag). docs/MESHCORE-COMMANDS.md embeds RenderCodeMatrix
// output and TestCommandMatrixDoc fails when the two drift. Client.write
// refuses any command that is not implemented here or is below its enabled
// version, and CapabilitiesFor derives its command gates from Enabled.
//
// Since is the FIRMWARE_VER_CODE of the first release defining the code.
// Enabled is the first version from which MeshBridge sends (or handles) it: at
// least minVersion, and the first version code that every release carrying it
// shares (codes 5, 7 and 8 span releases with different features).

type CodeKind string

const (
	KindCommand  CodeKind = "command"
	KindResponse CodeKind = "response"
	KindPush     CodeKind = "push"
)

type CodeStatus string

const (
	CodeImplemented CodeStatus = "implemented"
	CodeExcluded    CodeStatus = "excluded" // never sent (commands) or treated as unexpected (responses)
	CodeIgnored     CodeStatus = "ignored"  // pushes observed and discarded
)

// CodeEntry is one row of the matrix. Risk applies to commands only.
type CodeEntry struct {
	Kind    CodeKind   `json:"kind"`
	Code    byte       `json:"code"`
	Name    string     `json:"name"`
	Source  string     `json:"source"`
	Since   byte       `json:"since"`
	Enabled byte       `json:"enabled,omitempty"`
	Status  CodeStatus `json:"status"`
	Risk    RiskClass  `json:"risk,omitempty"`
	Notes   string     `json:"notes,omitempty"`
}

func cmdRow(code byte, name, source string, since, enabled byte, status CodeStatus, risk RiskClass, notes string) CodeEntry {
	return CodeEntry{KindCommand, code, name, source, since, enabled, status, risk, notes}
}
func respRow(code byte, name, source string, since byte, status CodeStatus, notes string) CodeEntry {
	return CodeEntry{Kind: KindResponse, Code: code, Name: name, Source: source, Since: since, Status: status, Notes: notes}
}
func pushRow(code byte, name, source string, since byte, status CodeStatus, notes string) CodeEntry {
	return CodeEntry{Kind: KindPush, Code: code, Name: name, Source: source, Since: since, Status: status, Notes: notes}
}

const (
	impl = CodeImplemented
	excl = CodeExcluded
	ign  = CodeIgnored
)

var codeMatrix = []CodeEntry{
	cmdRow(1, "CMD_APP_START", "1065-1106", 2, 3, impl, RiskRead, "`[1, reserved x7, app name]` returns SELF_INFO: session sync and the identity re-read before every write (`freshSelf`)."),
	cmdRow(2, "CMD_SEND_TXT_MSG", "1121-1166", 2, 3, impl, RiskTransmit, "Plain text. `TXT_TYPE_CLI_DATA` (1) carries allowlisted remote CLI lines, correlated by a reflected `xx|` prefix; the companion substitutes its RTC timestamp (1139) and returns ack 0 (1141). 0.8: also `RemoteReboot` and `RemoteClearStats`."),
	cmdRow(3, "CMD_SEND_CHANNEL_TXT_MSG", "1167-1188", 2, 3, impl, RiskTransmit, ""),
	cmdRow(4, "CMD_GET_CONTACTS", "1229-1249, 2571-2588", 2, 3, impl, RiskRead, ""),
	cmdRow(5, "CMD_GET_DEVICE_TIME", "1272-1277", 2, 3, impl, RiskRead, ""),
	cmdRow(6, "CMD_SET_DEVICE_TIME", "1278-1287", 2, 3, impl, RiskWrite, "The clock cannot go backwards (1282)."),
	cmdRow(7, "CMD_SEND_SELF_ADVERT", "1288-1307", 2, 3, impl, RiskTransmit, "`SendAdvert`: `[7, 0 zero-hop / 1 flood]`. Includes coordinates unless the location policy is none (1290-1294)."),
	cmdRow(8, "CMD_SET_ADVERT_NAME", "1250-1256", 2, 3, impl, RiskWrite, ""),
	cmdRow(9, "CMD_ADD_UPDATE_CONTACT", "1319-1339, 194-218", 2, 3, impl, RiskWrite, "Pending-advert approval only; path cleared, flags zeroed. The 148-byte contact layout (171-192) is unchanged v3-v14."),
	cmdRow(10, "CMD_SYNC_NEXT_MESSAGE", "1406-1414", 2, 3, impl, RiskRead, "Dequeues. CLI_DATA replies go only to the outstanding remote CLI request, never to chat history; RESP_CODE_CHANNEL_DATA_RECV is dequeued and discarded."),
	cmdRow(11, "CMD_SET_RADIO_PARAMS", "1415-1450", 2, 3, impl, RiskWrite, "Modem edits resend the reported repeat byte (from v9 an omitted 12th byte disables client repeat, 1425-1428). With client repeat on, the frequency must be an allowed repeat frequency (1430): checked before sending from 0.8. Firmware bounds (1432-1433) are wider than MeshBridge's (see Regional RF)."),
	cmdRow(12, "CMD_SET_RADIO_TX_POWER", "1451-1460", 2, 3, impl, RiskWrite, "Firmware accepts -9 to MAX_LORA_TX_POWER (1453); MeshBridge allows 0 to the SELF_INFO maximum (byte 3) and at most 22 dBm."),
	cmdRow(13, "CMD_RESET_PATH", "1308-1318", 2, 3, impl, RiskWrite, "`ContactOperation{Action:\"reset-path\"}`; readback requires out_path_len 0xFF (`src/helpers/ContactInfo.h:6`)."),
	cmdRow(14, "CMD_SET_ADVERT_LATLON", "1257-1271", 2, 3, impl, RiskWrite, ""),
	cmdRow(15, "CMD_REMOVE_CONTACT", "1340-1349", 2, 3, impl, RiskWrite, ""),
	cmdRow(16, "CMD_SHARE_CONTACT", "1350-1361; `src/helpers/BaseChatMesh.cpp:587-599`", 2, 3, impl, RiskTransmit, "`ContactOperation{Action:\"share\"}`: zero-hop retransmission of a saved contact's signed advert."),
	cmdRow(17, "CMD_EXPORT_CONTACT", "1370-1399; `BaseChatMesh.cpp:601-603`", 2, 3, impl, RiskRead, "`ExportContact`: the signed advert as hex (public, may carry coordinates); an empty key exports this radio."),
	cmdRow(18, "CMD_IMPORT_CONTACT", "1400-1405; `BaseChatMesh.cpp:605-618`", 2, 0, excl, RiskWrite, "Permanent exclusion (scope): the blob loops back asynchronously \"as if received over radio\" and its outcome depends on the auto-add policy, so there is no deterministic readback. Contacts are added through the verified pending-advert review."),
	cmdRow(19, "CMD_REBOOT", "1503-1507", 2, 3, impl, RiskDisruptive, "0.8 `Reboot`: `[19, \"reboot\"]`; pending contacts are saved, then the board restarts with no reply. The session ends; `CheckReconnect` requires the same identity."),
	cmdRow(20, "CMD_GET_BATT_AND_STORAGE", "1508-1518", 2, 3, impl, RiskRead, "Battery poll; `Diagnostics` decodes used/total KB from v6 (named CMD_GET_BATTERY_VOLTAGE before companion-v1.7.1)."),
	cmdRow(21, "CMD_SET_TUNING_PARAMS", "1461-1471", 2, 7, impl, RiskWrite, "`Tuning`: `[21, rx x1000 u32, af x1000 u32]`; boot sanitiser bounds (972, 975) and the float32 round trip (1468-1469, 1473) are enforced. Enabled where GET (43) can verify it."),
	cmdRow(22, "CMD_DEVICE_QUERY", "1045-1064", 2, 3, impl, RiskRead, "`[22, 3]` returns DEVICE_INFO; byte 80 client repeat (v9+), byte 81 path hash mode (v10+). Bytes 4-7 (stored BLE PIN, 1053) are never decoded; `SetDevicePIN` compares them in memory."),
	cmdRow(23, "CMD_EXPORT_PRIVATE_KEY", "1519-1527", 2, 3, impl, RiskSecret, "0.8 `ExportIdentityKey`: `[23]` returns `[14, prv 64]` or RESP_CODE_DISABLED. Returned only as the opaque `IdentityKey`, after checking it derives the SELF_INFO public key."),
	cmdRow(24, "CMD_IMPORT_PRIVATE_KEY", "1528-1547; `src/Identity.cpp:78-120, 151-159`", 2, 8, impl, RiskDestructive, "0.8 `ImportIdentityKey`: `[24, prv 64]`; the key pair is checked locally, the write is verified by re-reading SELF_INFO, and the session ends. Enabled from v8: contacts' shared secrets are reloaded only from companion-v1.8.0, and code 7 is shared with releases without the reload."),
	cmdRow(25, "CMD_SEND_RAW_DATA", "1548-1567", 2, 0, excl, RiskTransmit, "Permanent exclusion (safety): direct injection of an arbitrary payload along a caller-chosen path, with no MeshBridge use and no verifiable outcome."),
	cmdRow(26, "CMD_SEND_LOGIN", "1568-1589; `BaseChatMesh.cpp:620-653`", 2, 3, impl, RiskTransmit, "`RemoteLogin`: `[26, pubkey32, password <= 15 bytes]` (longer passwords are truncated by firmware, 629, 633). The RESP_CODE_SENT tag must equal pubkey[0:4] (1580-1585)."),
	cmdRow(27, "CMD_SEND_STATUS_REQ", "1621-1641", 2, 3, impl, RiskRead, "`RemoteStatus`: `[27, pubkey32]`, reply matched by key prefix (1631-1632, 711-725)."),
	cmdRow(28, "CMD_HAS_CONNECTION", "1732-1738", 2, 3, impl, RiskRead, "Verifies `RemoteLogout` (expects ERR_CODE_NOT_FOUND)."),
	cmdRow(29, "CMD_LOGOUT", "1739-1742", 2, 3, impl, RiskTransmit, "`RemoteLogout`: `[29, pubkey32]`; the remote ACL entry persists (firmware behaviour)."),
	cmdRow(30, "CMD_GET_CONTACT_BY_KEY", "1362-1369", 2, 3, impl, RiskRead, "`ContactDetail`, readbacks and the fresh role check before every remote operation."),
	cmdRow(31, "CMD_GET_CHANNEL", "1743-1757", 2, 3, impl, RiskSecret, "The key is redacted except in the encrypted backup path."),
	cmdRow(32, "CMD_SET_CHANNEL", "1758-1771", 2, 3, impl, RiskWrite, "16-byte secrets only (1758-1759 rejects 32-byte keys)."),
	cmdRow(33, "CMD_SIGN_START", "1772-1783", 3, 0, excl, RiskSecret, "Permanent exclusion (safety): with 34-35, arbitrary-data signing with the node identity key, i.e. a signing oracle."),
	cmdRow(34, "CMD_SIGN_DATA", "1784-1791", 3, 0, excl, RiskSecret, "Permanent exclusion with 33."),
	cmdRow(35, "CMD_SIGN_FINISH", "1792-1803", 3, 0, excl, RiskSecret, "Permanent exclusion with 33."),
	cmdRow(36, "CMD_SEND_TRACE_PATH", "1804-1829; `src/Mesh.cpp:42-65`", 3, 3, impl, RiskTransmit, "0.7 traceroute of a saved repeater with a stored path; one per radio per 30 s (docs/MAPS-TOPOLOGY.md)."),
	cmdRow(37, "CMD_SET_DEVICE_PIN", "1830-1843", 3, 3, impl, RiskWrite, "0.8 `SetDevicePIN`: `[37, pin u32]`, 0 or 100000-999999 (validated by firmware from companion-v1.6.0, always by MeshBridge). Applies from the next boot; verified against DEVICE_INFO bytes 4-7 in memory."),
	cmdRow(38, "CMD_SET_OTHER_PARAMS", "1479-1494", 4, 4, impl, RiskWrite, "Manual contacts, telemetry modes, location policy, extra ACKs. Enabled from v4, its first release (companion-v1.5.0); before 0.8 MeshBridge also sent it at v3."),
	cmdRow(39, "CMD_SEND_TELEMETRY_REQ", "1671-1690, 1691-1710", 5, 6, impl, RiskRead, "`RemoteTelemetry` `[39, 0, 0, 0, pubkey32]` and `SelfTelemetry` `[39, 0, 0, 0]` (may include GPS). Both layouts first ship in companion-v1.7.0, which shares code 5."),
	cmdRow(40, "CMD_GET_CUSTOM_VARS", "1844-1857", 5, 5, impl, RiskRead, "`CustomVars(nil)`; duplicate names or entries without `:` are rejected."),
	cmdRow(41, "CMD_SET_CUSTOM_VAR", "1858-1883", 5, 5, impl, RiskWrite, "Only names currently reported; printable ASCII without `,` or `:`."),
	cmdRow(42, "CMD_GET_ADVERT_PATH", "1884-1904; `src/Packet.cpp:13-30`", 6, 6, impl, RiskRead, "Part of `ContactDetail`; path lengths validated."),
	cmdRow(43, "CMD_GET_TUNING_PARAMS", "1472-1478", 7, 7, impl, RiskRead, ""),
	cmdRow(50, "CMD_SEND_BINARY_REQ", "1711-1731", 7, 0, excl, RiskTransmit, "Permanent exclusion (scope): arbitrary remote request payloads (ACL, neighbours, owner info) whose per-role formats are not audited; the audited remote CLI covers the reads MeshBridge needs."),
	cmdRow(51, "CMD_FACTORY_RESET", "1956-1968; `DataStore.cpp:166-182`", 7, 7, impl, RiskDestructive, "0.8 `FactoryReset`: `[51, \"reset\"]` formats the filesystem and reboots. No reply from companion-v1.12.0 (interfaces disabled first); OK or ERR 5 before. The session ends and the reconnect treats the radio as new."),
	cmdRow(52, "CMD_SEND_PATH_DISCOVERY_REQ", "1642-1670, 766-795", 7, 0, excl, RiskTransmit, "Permanent exclusion (safety): forces a flood request whose airtime MeshBridge cannot bound, and code 7 is shared with releases lacking it. Traceroute (36) covers path diagnostics."),
	cmdRow(54, "CMD_SET_FLOOD_SCOPE_KEY", "1969-1979", 8, 0, excl, RiskSecret, "Permanent exclusion (safety): a session transport scope key (secret); a wrong scope silently partitions flood traffic."),
	cmdRow(55, "CMD_SEND_CONTROL_DATA", "2006-2013", 8, 0, excl, RiskTransmit, "Permanent exclusion (safety): raw zero-hop control datagrams."),
	cmdRow(56, "CMD_GET_STATS", "1905-1955", 8, 9, impl, RiskRead, "`Diagnostics`: core (11 bytes), radio (14) and packets (30). Code 8 is shared with companion-v1.10.0, which lacks it."),
	cmdRow(57, "CMD_SEND_ANON_REQ", "1590-1620", 8, 0, excl, RiskTransmit, "Permanent exclusion (safety): creates transient contacts (1594-1602) and carries arbitrary payloads."),
	cmdRow(58, "CMD_SET_AUTOADD_CONFIG", "2014-2020", 8, 9, impl, RiskWrite, "`AutoAdd`: flag bits 0-4 (144-151); max hops (v10+) limited to the firmware clamp of 64 (2017)."),
	cmdRow(59, "CMD_GET_AUTOADD_CONFIG", "2021-2026", 8, 9, impl, RiskRead, "v10+ replies must include max hops."),
	cmdRow(60, "CMD_GET_ALLOWED_REPEAT_FREQ", "2027-2035", 9, 9, impl, RiskRead, "Part of `RadioOptions` and the modem write check; partial or inverted ranges are rejected."),
	cmdRow(61, "CMD_SET_PATH_HASH_MODE", "1495-1502", 10, 10, impl, RiskWrite, "`RadioOptions`: `[61, 0, mode 0-2]`, verified via DEVICE_INFO byte 81."),
	cmdRow(62, "CMD_SEND_CHANNEL_DATA", "1189-1228", 11, 0, excl, RiskTransmit, "Permanent exclusion (scope): group datagrams are not a MeshBridge feature; received ones are dequeued and discarded."),
	cmdRow(63, "CMD_SET_DEFAULT_FLOOD_SCOPE", "1980-1996", 11, 0, excl, RiskSecret, "Permanent exclusion (safety): needs the transport-key derivation (`TransportKeyStore::getAutoKeyFor`), which is not verified here; the key is a secret and a mismatch partitions traffic."),
	cmdRow(64, "CMD_GET_DEFAULT_FLOOD_SCOPE", "1997-2005", 11, 0, excl, RiskSecret, "Permanent exclusion with 63: returns the scope key."),
	cmdRow(65, "CMD_SEND_RAW_PACKET", "2036-2049", 13, 0, excl, RiskTransmit, "Permanent exclusion (safety): raw packet injection with a caller-chosen priority."),
	cmdRow(66, "CMD_RUN_CLI_COMMAND", "1107-1120, 2070-2390", 14, 0, excl, RiskDestructive, "Permanent exclusion (safety): a raw passthrough to the local companion CLI, which exposes `get wifi.pwd`, `set pin`, `reboot`, `erase` and `poweroff` and duplicates binary commands MeshBridge verifies. Remote CLI uses code 2."),

	respRow(0, "RESP_CODE_OK", "153-157", 2, impl, ""),
	respRow(1, "RESP_CODE_ERR", "158-163; errors 135-140", 2, impl, "Error detail names are reported (`rejected`)."),
	respRow(2, "RESP_CODE_CONTACTS_START", "1239-1243", 2, impl, ""),
	respRow(3, "RESP_CODE_CONTACT", "171-192", 2, impl, "Also the reply to code 30."),
	respRow(4, "RESP_CODE_END_OF_CONTACTS", "2583-2586", 2, impl, ""),
	respRow(5, "RESP_CODE_SELF_INFO", "1073-1106", 2, impl, ""),
	respRow(6, "RESP_CODE_SENT", "1156-1160, 1581-1585, 1633-1637, 1682-1686", 2, impl, "The ACK tag and estimated timeout drive ACK correlation; remote-request tags are verified."),
	respRow(7, "RESP_CODE_CONTACT_MSG_RECV", "436", 2, impl, "Decoder kept; emitted only when app_target_ver < 3 and MeshBridge sends 3."),
	respRow(8, "RESP_CODE_CHANNEL_MSG_RECV", "554", 2, impl, "As code 7."),
	respRow(9, "RESP_CODE_CURR_TIME", "1273-1277", 2, impl, ""),
	respRow(10, "RESP_CODE_NO_MORE_MESSAGES", "1412-1413", 2, impl, ""),
	respRow(11, "RESP_CODE_EXPORT_CONTACT", "1382-1385, 1394-1395", 2, impl, ""),
	respRow(12, "RESP_CODE_BATT_AND_STORAGE", "1509-1518", 2, impl, "Storage fields from v6."),
	respRow(13, "RESP_CODE_DEVICE_INFO", "1048-1064", 2, impl, "Bytes 80/81 from v9/v10; bytes 4-7 (BLE PIN) never decoded."),
	respRow(14, "RESP_CODE_PRIVATE_KEY", "1521-1524", 2, impl, "0.8: exactly 65 bytes, decoded only into the opaque `IdentityKey`."),
	respRow(15, "RESP_CODE_DISABLED", "165-169", 2, impl, "0.8: key export/import on builds without ENABLE_PRIVATE_KEY_EXPORT/IMPORT is a non-fatal refusal; elsewhere it is unexpected and the session reconnects."),
	respRow(16, "RESP_CODE_CONTACT_MSG_RECV_V3", "430-453", 3, impl, "CLI_DATA (text type 1) is routed to the remote CLI."),
	respRow(17, "RESP_CODE_CHANNEL_MSG_RECV_V3", "548-570", 3, impl, ""),
	respRow(18, "RESP_CODE_CHANNEL_INFO", "1747-1754", 2, impl, ""),
	respRow(19, "RESP_CODE_SIGN_START", "1773-1777", 3, excl, "With commands 33-35."),
	respRow(20, "RESP_CODE_SIGNATURE", "1799-1800", 3, excl, "With commands 33-35."),
	respRow(21, "RESP_CODE_CUSTOM_VARS", "1845-1857", 5, impl, ""),
	respRow(22, "RESP_CODE_ADVERT_PATH", "1897-1901", 6, impl, ""),
	respRow(23, "RESP_CODE_TUNING_PARAMS", "1475-1478", 7, impl, ""),
	respRow(24, "RESP_CODE_STATS", "1909-1952", 8, impl, ""),
	respRow(25, "RESP_CODE_AUTOADD_CONFIG", "2023-2026", 8, impl, ""),
	respRow(26, "RESP_ALLOWED_REPEAT_FREQ", "2029-2035", 9, impl, ""),
	respRow(27, "RESP_CODE_CHANNEL_DATA_RECV", "596-614", 11, impl, "Dequeued and discarded."),
	respRow(28, "RESP_CODE_DEFAULT_FLOOD_SCOPE", "1998-2005", 11, excl, "With commands 63-64."),
	respRow(29, "RESP_CODE_CLI_REPLY", "1117-1120", 14, excl, "With command 66."),

	pushRow(0x80, "PUSH_CODE_ADVERT", "364-366", 2, impl, "Contact resynchronization."),
	pushRow(0x81, "PUSH_CODE_PATH_UPDATED", "396-402", 2, impl, "Contact resynchronization."),
	pushRow(0x82, "PUSH_CODE_SEND_CONFIRMED", "404-425", 2, impl, "Tag-correlated ACK tracker; round trip recorded as `Message.AckTripMS`."),
	pushRow(0x83, "PUSH_CODE_MSG_WAITING", "456-460, 572-576", 2, impl, "Drives message and CLI reply retrieval."),
	pushRow(0x84, "PUSH_CODE_RAW_DATA", "819-840", 2, ign, "Raw data is excluded."),
	pushRow(0x85, "PUSH_CODE_LOGIN_SUCCESS", "681-704", 2, impl, "8-byte legacy or 14-byte `[0x85, is_admin, prefix6, server ts u32, ACL perms, FIRMWARE_VER_LEVEL]`; other lengths are rejected."),
	pushRow(0x86, "PUSH_CODE_LOGIN_FAIL", "705-709", 2, impl, ""),
	pushRow(0x87, "PUSH_CODE_STATUS_RESPONSE", "711-725", 2, impl, ""),
	pushRow(0x88, "PUSH_CODE_LOG_RX_DATA", "292-303", 2, impl, "Observation only (0.7): SNR/RSSI recorded for zero-hop adverts."),
	pushRow(0x89, "PUSH_CODE_TRACE_DATA", "842-873", 3, impl, "0.7: matched to the outstanding trace by path length, flags and tag."),
	pushRow(0x8A, "PUSH_CODE_NEW_ADVERT", "359-363", 4, impl, "Bounded pending review."),
	pushRow(0x8B, "PUSH_CODE_TELEMETRY_RESPONSE", "726-736", 5, impl, "`[0x8B, 0, prefix6, Cayenne LPP]`."),
	pushRow(0x8C, "PUSH_CODE_BINARY_RESPONSE", "737-763", 7, ign, "Binary requests are excluded."),
	pushRow(0x8D, "PUSH_CODE_PATH_DISCOVERY_RESPONSE", "778-788", 7, ign, "Path discovery is excluded."),
	pushRow(0x8E, "PUSH_CODE_CONTROL_DATA", "797-817", 8, ign, "Control data is excluded."),
	pushRow(0x8F, "PUSH_CODE_CONTACT_DELETED", "343-350", 8, impl, "The contact inventory is resynchronized."),
	pushRow(0x90, "PUSH_CODE_CONTACTS_FULL", "352-357", 8, ign, "Informational."),
}

var commandIndex = func() map[byte]CodeEntry {
	m := make(map[byte]CodeEntry)
	for _, e := range codeMatrix {
		if e.Kind == KindCommand {
			m[e.Code] = e
		}
	}
	return m
}()

// CodeMatrix returns a copy of the matrix.
func CodeMatrix() []CodeEntry { return append([]CodeEntry(nil), codeMatrix...) }

// commandEnabled reports whether MeshBridge may send the command to a
// companion reporting version v. Versions above the pin pass this check; the
// administration gates in CapabilitiesFor also require a known version.
func commandEnabled(code, v byte) bool {
	e, ok := commandIndex[code]
	return ok && e.Status == CodeImplemented && v >= e.Enabled
}

// commandAllowed is the write-path guard: excluded commands never leave
// MeshBridge, and nothing is sent below its enabled version once known.
func commandAllowed(code, version byte) error {
	e, ok := commandIndex[code]
	if !ok || e.Status != CodeImplemented {
		return fmt.Errorf("MeshCore command %d is not implemented by MeshBridge", code)
	}
	if version != 0 && version < e.Enabled {
		return fmt.Errorf("MeshCore command %d requires companion protocol v%d+", code, e.Enabled)
	}
	return nil
}

func mdCell(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

// RenderCodeMatrix renders the generated section of docs/MESHCORE-COMMANDS.md.
func RenderCodeMatrix() string {
	var b strings.Builder
	count := map[CodeKind]map[CodeStatus]int{}
	for _, e := range codeMatrix {
		if count[e.Kind] == nil {
			count[e.Kind] = map[CodeStatus]int{}
		}
		count[e.Kind][e.Status]++
	}
	total := func(k CodeKind) string {
		c := count[k]
		return fmt.Sprintf("%d implemented, %d excluded, %d ignored = %d", c[impl], c[excl], c[ign], c[impl]+c[excl]+c[ign])
	}
	fmt.Fprintf(&b, "### Commands (%d)\n\n", len(commandIndex))
	b.WriteString("| Code | Name | Source | Since | Enabled | Status | Risk | Notes / MeshBridge API |\n|---:|---|---|---:|---:|---|---|---|\n")
	for _, e := range codeMatrix {
		if e.Kind != KindCommand {
			continue
		}
		enabled := "—"
		if e.Status == CodeImplemented {
			enabled = fmt.Sprint(e.Enabled)
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %d | %s | %s | %s | %s |\n", e.Code, e.Name, mdCell(e.Source), e.Since, enabled, e.Status, e.Risk, mdCell(e.Notes))
	}
	fmt.Fprintf(&b, "\nCommand totals: %s.\n", total(KindCommand))
	for _, k := range []CodeKind{KindResponse, KindPush} {
		title := map[CodeKind]string{KindResponse: "Responses", KindPush: "Push codes"}[k]
		n := count[k][impl] + count[k][excl] + count[k][ign]
		fmt.Fprintf(&b, "\n### %s (%d)\n\n| Code | Name | Source | Since | Status | Notes |\n|---:|---|---|---:|---|---|\n", title, n)
		for _, e := range codeMatrix {
			if e.Kind != k {
				continue
			}
			code := fmt.Sprint(e.Code)
			if k == KindPush {
				code = fmt.Sprintf("0x%02X", e.Code)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %d | %s | %s |\n", code, e.Name, mdCell(e.Source), e.Since, e.Status, mdCell(e.Notes))
		}
		fmt.Fprintf(&b, "\n%s totals: %s.\n", title, total(k))
	}
	return b.String()
}
