# MeshCore companion command matrix (0.8 protocol layer)

This is the audit of every companion command, response and push code at the pinned upstream source, with MeshBridge's status, version gates and risk class. It covers the protocol layer (`internal/protocol/meshcore`) and the session wrappers (`internal/session/meshcore_*.go`). HTTP routes, the hub and the UI are integrated separately (see `docs/MESHCORE-ADMIN.md` for the integrator contract). The simulator does not substitute for physical firmware validation (`meshcore-hardware` stays blocked).

## Pinned sources

| Source | Reference |
|---|---|
| MeshCore firmware | `github.com/meshcore-dev/MeshCore` commit `a2921870ce519bc05db29e1a8aa6d717ba19624c` (2026-12-03), tags `companion-v1.19.0`, `repeater-v1.19.0`, `room-server-v1.19.0`. These are the latest releases at audit time. `main` was `0ec908371c9e3e6c9244edff323990cfcf794a88` on 2026-12-10, with no diff in `examples/companion_radio`, `examples/simple_repeater`, `examples/simple_room_server`, `src/helpers` or `docs/companion_protocol.md`. |
| Companion protocol version | `FIRMWARE_VER_CODE 14` (`examples/companion_radio/MyMesh.h:7`), reported in `RESP_CODE_DEVICE_INFO` byte 1 (`MyMesh.cpp:1050`) and exposed as `Device.Version`. |
| Telemetry encoder | `electroniccats/CayenneLPP @ 1.6.1` (`platformio.ini:26`), library commit `8ac5a60863c396fd412e68a64f7f935b7422ddd7`. |

Unless stated otherwise, line numbers below refer to `examples/companion_radio/MyMesh.cpp` at the pinned commit. Other files are named in full. All multi-byte integers are little-endian unless stated otherwise. The structs are copied by `memcpy` on little-endian MCUs (ESP32, nRF52, RP2040, STM32).

### Version gating method

Versions were derived empirically, not from documentation alone. For each `companion-v*` release tag, `FIRMWARE_VER_CODE` and the set of `CMD_*`/`RESP_*`/`PUSH_CODE_*` defines were extracted from `examples/companion_radio/*.{cpp,h}`; a code's **Since** is the version code of the first release defining it. The raw method and per-code table are in `docs/evidence/0.8-meshcore-admin/version-archaeology.txt` (it also records, per tag, the handler details the 0.8 operations depend on). Several version codes are shared by releases with different features: 5 (1.6.0 to 1.7.0), 7 (1.7.3 to 1.9.0) and 8 (1.10.0 to 1.12.0). In those cases MeshBridge enables a feature only from the first version code that **every** release carries (**Enabled**). Firmware reporting a version above 14 is unknown: administration capabilities are disabled, not guessed (`knownVersion`, `CapabilitiesFor`). There is no release with code 12.

| FIRMWARE_VER_CODE | First release(s) |
|---|---|
| 2 | companion-v1.0.0a to v1.3.0 |
| 3 | v1.4.0 to v1.4.3 |
| 4 | v1.5.0 to v1.5.1 |
| 5 | v1.6.0 to v1.7.0 |
| 6 | v1.7.1 to v1.7.2 |
| 7 | v1.7.3 to v1.9.0 |
| 8 | v1.10.0 to v1.12.0 |
| 9 | v1.13.0 |
| 10 | v1.14.0 to v1.14.1 |
| 11 | v1.15.0 |
| 13 | v1.16.0 to v1.17.1 |
| 14 | v1.18.0 to v1.19.0 (pin) |

Risk classes (`RiskClass` in `maintenance.go`; one per command in the matrix and one per operation in `AdminOperations()`):

| Class | Meaning | Required inputs |
|---|---|---|
| `read` | No persistent change (message retrieval dequeues) | none |
| `write` | Persistent setting, verified by readback where the firmware allows it | `identity`, `confirm`, expected current value |
| `transmit` | RF transmission or session action with no readable state | `identity`, `confirm` |
| `secret` | Returns or carries secret material | `identity`, `confirm` |
| `disruptive` | Interrupts service and ends the session (reboot) | `identity`, `confirm` (remote: also `acceptStrandRisk`) |
| `destructive` | Irreversible loss of data or identity | `identity`, `confirm` and an explicit acknowledgement (`acceptDataLoss`, `acceptIdentityReplace`) |

Every non-read operation rereads `SELF_INFO` and compares the public key (`identity`) first. Writes also compare a caller-supplied expected value with a fresh read (stale rejection). All operations run on the single session worker, serialized with messaging, with one outstanding request. A transport timeout closes the session so a late reply cannot be attributed to a later request. `Client.write` refuses any command the matrix does not mark `implemented`, or any command below its `Enabled` version, so an excluded code can never leave MeshBridge.

## Command matrix (106 codes)

Generated from `internal/protocol/meshcore/matrix.go`, the single source for status, versions and risk class. `TestCommandMatrixDoc` fails when this section and the code disagree, `Client.write` refuses any command that is not `implemented` here or is below its `Enabled` version, and `CapabilitiesFor` derives its command gates from `Enabled`. **Since** is the `FIRMWARE_VER_CODE` of the first release defining the code; **Enabled** is the first version from which MeshBridge sends it. Every code defined in `examples/companion_radio` at the pin is listed: 59 commands, 30 responses and 17 pushes (106). Line numbers are `examples/companion_radio/MyMesh.cpp` unless a file is named.

<!-- BEGIN GENERATED: internal/protocol/meshcore/matrix.go; regenerate with MESHBRIDGE_UPDATE_DOCS=1 go test ./internal/protocol/meshcore -run TestCommandMatrixDoc -->
### Commands (59)

| Code | Name | Source | Since | Enabled | Status | Risk | Notes / MeshBridge API |
|---:|---|---|---:|---:|---|---|---|
| 1 | CMD_APP_START | 1065-1106 | 2 | 3 | implemented | read | `[1, reserved x7, app name]` returns SELF_INFO: session sync and the identity re-read before every write (`freshSelf`). |
| 2 | CMD_SEND_TXT_MSG | 1121-1166 | 2 | 3 | implemented | transmit | Plain text. `TXT_TYPE_CLI_DATA` (1) carries allowlisted remote CLI lines, correlated by a reflected `xx\|` prefix; the companion substitutes its RTC timestamp (1139) and returns ack 0 (1141). 0.8: also `RemoteReboot` and `RemoteClearStats`. |
| 3 | CMD_SEND_CHANNEL_TXT_MSG | 1167-1188 | 2 | 3 | implemented | transmit |  |
| 4 | CMD_GET_CONTACTS | 1229-1249, 2571-2588 | 2 | 3 | implemented | read |  |
| 5 | CMD_GET_DEVICE_TIME | 1272-1277 | 2 | 3 | implemented | read |  |
| 6 | CMD_SET_DEVICE_TIME | 1278-1287 | 2 | 3 | implemented | write | The clock cannot go backwards (1282). |
| 7 | CMD_SEND_SELF_ADVERT | 1288-1307 | 2 | 3 | implemented | transmit | `SendAdvert`: `[7, 0 zero-hop / 1 flood]`. Includes coordinates unless the location policy is none (1290-1294). |
| 8 | CMD_SET_ADVERT_NAME | 1250-1256 | 2 | 3 | implemented | write |  |
| 9 | CMD_ADD_UPDATE_CONTACT | 1319-1339, 194-218 | 2 | 3 | implemented | write | Pending-advert approval only; path cleared, flags zeroed. The 148-byte contact layout (171-192) is unchanged v3-v14. |
| 10 | CMD_SYNC_NEXT_MESSAGE | 1406-1414 | 2 | 3 | implemented | read | Dequeues. CLI_DATA replies go only to the outstanding remote CLI request, never to chat history; RESP_CODE_CHANNEL_DATA_RECV is dequeued and discarded. |
| 11 | CMD_SET_RADIO_PARAMS | 1415-1450 | 2 | 3 | implemented | write | Modem edits resend the reported repeat byte (from v9 an omitted 12th byte disables client repeat, 1425-1428). With client repeat on, the frequency must be an allowed repeat frequency (1430): checked before sending from 0.8. Firmware bounds (1432-1433) are wider than MeshBridge's (see Regional RF). |
| 12 | CMD_SET_RADIO_TX_POWER | 1451-1460 | 2 | 3 | implemented | write | Firmware accepts -9 to MAX_LORA_TX_POWER (1453); MeshBridge allows 0 to the SELF_INFO maximum (byte 3) and at most 22 dBm. |
| 13 | CMD_RESET_PATH | 1308-1318 | 2 | 3 | implemented | write | `ContactOperation{Action:"reset-path"}`; readback requires out_path_len 0xFF (`src/helpers/ContactInfo.h:6`). |
| 14 | CMD_SET_ADVERT_LATLON | 1257-1271 | 2 | 3 | implemented | write |  |
| 15 | CMD_REMOVE_CONTACT | 1340-1349 | 2 | 3 | implemented | write |  |
| 16 | CMD_SHARE_CONTACT | 1350-1361; `src/helpers/BaseChatMesh.cpp:587-599` | 2 | 3 | implemented | transmit | `ContactOperation{Action:"share"}`: zero-hop retransmission of a saved contact's signed advert. |
| 17 | CMD_EXPORT_CONTACT | 1370-1399; `BaseChatMesh.cpp:601-603` | 2 | 3 | implemented | read | `ExportContact`: the signed advert as hex (public, may carry coordinates); an empty key exports this radio. |
| 18 | CMD_IMPORT_CONTACT | 1400-1405; `BaseChatMesh.cpp:605-618` | 2 | — | excluded | write | Permanent exclusion (scope): the blob loops back asynchronously "as if received over radio" and its outcome depends on the auto-add policy, so there is no deterministic readback. Contacts are added through the verified pending-advert review. |
| 19 | CMD_REBOOT | 1503-1507 | 2 | 3 | implemented | disruptive | 0.8 `Reboot`: `[19, "reboot"]`; pending contacts are saved, then the board restarts with no reply. The session ends; `CheckReconnect` requires the same identity. |
| 20 | CMD_GET_BATT_AND_STORAGE | 1508-1518 | 2 | 3 | implemented | read | Battery poll; `Diagnostics` decodes used/total KB from v6 (named CMD_GET_BATTERY_VOLTAGE before companion-v1.7.1). |
| 21 | CMD_SET_TUNING_PARAMS | 1461-1471 | 2 | 7 | implemented | write | `Tuning`: `[21, rx x1000 u32, af x1000 u32]`; boot sanitiser bounds (972, 975) and the float32 round trip (1468-1469, 1473) are enforced. Enabled where GET (43) can verify it. |
| 22 | CMD_DEVICE_QUERY | 1045-1064 | 2 | 3 | implemented | read | `[22, 3]` returns DEVICE_INFO; byte 80 client repeat (v9+), byte 81 path hash mode (v10+). Bytes 4-7 (stored BLE PIN, 1053) are never decoded; `SetDevicePIN` compares them in memory. |
| 23 | CMD_EXPORT_PRIVATE_KEY | 1519-1527 | 2 | 3 | implemented | secret | 0.8 `ExportIdentityKey`: `[23]` returns `[14, prv 64]` or RESP_CODE_DISABLED. Returned only as the opaque `IdentityKey`, after checking it derives the SELF_INFO public key. |
| 24 | CMD_IMPORT_PRIVATE_KEY | 1528-1547; `src/Identity.cpp:78-120, 151-159` | 2 | 8 | implemented | destructive | 0.8 `ImportIdentityKey`: `[24, prv 64]`; the key pair is checked locally, the write is verified by re-reading SELF_INFO, and the session ends. Enabled from v8: contacts' shared secrets are reloaded only from companion-v1.8.0, and code 7 is shared with releases without the reload. |
| 25 | CMD_SEND_RAW_DATA | 1548-1567 | 2 | — | excluded | transmit | Permanent exclusion (safety): direct injection of an arbitrary payload along a caller-chosen path, with no MeshBridge use and no verifiable outcome. |
| 26 | CMD_SEND_LOGIN | 1568-1589; `BaseChatMesh.cpp:620-653` | 2 | 3 | implemented | transmit | `RemoteLogin`: `[26, pubkey32, password <= 15 bytes]` (longer passwords are truncated by firmware, 629, 633). The RESP_CODE_SENT tag must equal pubkey[0:4] (1580-1585). |
| 27 | CMD_SEND_STATUS_REQ | 1621-1641 | 2 | 3 | implemented | read | `RemoteStatus`: `[27, pubkey32]`, reply matched by key prefix (1631-1632, 711-725). |
| 28 | CMD_HAS_CONNECTION | 1732-1738 | 2 | 3 | implemented | read | Verifies `RemoteLogout` (expects ERR_CODE_NOT_FOUND). |
| 29 | CMD_LOGOUT | 1739-1742 | 2 | 3 | implemented | transmit | `RemoteLogout`: `[29, pubkey32]`; the remote ACL entry persists (firmware behaviour). |
| 30 | CMD_GET_CONTACT_BY_KEY | 1362-1369 | 2 | 3 | implemented | read | `ContactDetail`, readbacks and the fresh role check before every remote operation. |
| 31 | CMD_GET_CHANNEL | 1743-1757 | 2 | 3 | implemented | secret | The key is redacted except in the encrypted backup path. |
| 32 | CMD_SET_CHANNEL | 1758-1771 | 2 | 3 | implemented | write | 16-byte secrets only (1758-1759 rejects 32-byte keys). |
| 33 | CMD_SIGN_START | 1772-1783 | 3 | — | excluded | secret | Permanent exclusion (safety): with 34-35, arbitrary-data signing with the node identity key, i.e. a signing oracle. |
| 34 | CMD_SIGN_DATA | 1784-1791 | 3 | — | excluded | secret | Permanent exclusion with 33. |
| 35 | CMD_SIGN_FINISH | 1792-1803 | 3 | — | excluded | secret | Permanent exclusion with 33. |
| 36 | CMD_SEND_TRACE_PATH | 1804-1829; `src/Mesh.cpp:42-65` | 3 | 3 | implemented | transmit | 0.7 traceroute of a saved repeater with a stored path; one per radio per 30 s (docs/MAPS-TOPOLOGY.md). |
| 37 | CMD_SET_DEVICE_PIN | 1830-1843 | 3 | 3 | implemented | write | 0.8 `SetDevicePIN`: `[37, pin u32]`, 0 or 100000-999999 (validated by firmware from companion-v1.6.0, always by MeshBridge). Applies from the next boot; verified against DEVICE_INFO bytes 4-7 in memory. |
| 38 | CMD_SET_OTHER_PARAMS | 1479-1494 | 4 | 4 | implemented | write | Manual contacts, telemetry modes, location policy, extra ACKs. Enabled from v4, its first release (companion-v1.5.0); before 0.8 MeshBridge also sent it at v3. |
| 39 | CMD_SEND_TELEMETRY_REQ | 1671-1690, 1691-1710 | 5 | 6 | implemented | read | `RemoteTelemetry` `[39, 0, 0, 0, pubkey32]` and `SelfTelemetry` `[39, 0, 0, 0]` (may include GPS). Both layouts first ship in companion-v1.7.0, which shares code 5. |
| 40 | CMD_GET_CUSTOM_VARS | 1844-1857 | 5 | 5 | implemented | read | `CustomVars(nil)`; duplicate names or entries without `:` are rejected. |
| 41 | CMD_SET_CUSTOM_VAR | 1858-1883 | 5 | 5 | implemented | write | Only names currently reported; printable ASCII without `,` or `:`. |
| 42 | CMD_GET_ADVERT_PATH | 1884-1904; `src/Packet.cpp:13-30` | 6 | 6 | implemented | read | Part of `ContactDetail`; path lengths validated. |
| 43 | CMD_GET_TUNING_PARAMS | 1472-1478 | 7 | 7 | implemented | read |  |
| 50 | CMD_SEND_BINARY_REQ | 1711-1731 | 7 | — | excluded | transmit | Permanent exclusion (scope): arbitrary remote request payloads (ACL, neighbours, owner info) whose per-role formats are not audited; the audited remote CLI covers the reads MeshBridge needs. |
| 51 | CMD_FACTORY_RESET | 1956-1968; `DataStore.cpp:166-182` | 7 | 7 | implemented | destructive | 0.8 `FactoryReset`: `[51, "reset"]` formats the filesystem and reboots. No reply from companion-v1.12.0 (interfaces disabled first); OK or ERR 5 before. The session ends and the reconnect treats the radio as new. |
| 52 | CMD_SEND_PATH_DISCOVERY_REQ | 1642-1670, 766-795 | 7 | — | excluded | transmit | Permanent exclusion (safety): forces a flood request whose airtime MeshBridge cannot bound, and code 7 is shared with releases lacking it. Traceroute (36) covers path diagnostics. |
| 54 | CMD_SET_FLOOD_SCOPE_KEY | 1969-1979 | 8 | — | excluded | secret | Permanent exclusion (safety): a session transport scope key (secret); a wrong scope silently partitions flood traffic. |
| 55 | CMD_SEND_CONTROL_DATA | 2006-2013 | 8 | — | excluded | transmit | Permanent exclusion (safety): raw zero-hop control datagrams. |
| 56 | CMD_GET_STATS | 1905-1955 | 8 | 9 | implemented | read | `Diagnostics`: core (11 bytes), radio (14) and packets (30). Code 8 is shared with companion-v1.10.0, which lacks it. |
| 57 | CMD_SEND_ANON_REQ | 1590-1620 | 8 | — | excluded | transmit | Permanent exclusion (safety): creates transient contacts (1594-1602) and carries arbitrary payloads. |
| 58 | CMD_SET_AUTOADD_CONFIG | 2014-2020 | 8 | 9 | implemented | write | `AutoAdd`: flag bits 0-4 (144-151); max hops (v10+) limited to the firmware clamp of 64 (2017). |
| 59 | CMD_GET_AUTOADD_CONFIG | 2021-2026 | 8 | 9 | implemented | read | v10+ replies must include max hops. |
| 60 | CMD_GET_ALLOWED_REPEAT_FREQ | 2027-2035 | 9 | 9 | implemented | read | Part of `RadioOptions` and the modem write check; partial or inverted ranges are rejected. |
| 61 | CMD_SET_PATH_HASH_MODE | 1495-1502 | 10 | 10 | implemented | write | `RadioOptions`: `[61, 0, mode 0-2]`, verified via DEVICE_INFO byte 81. |
| 62 | CMD_SEND_CHANNEL_DATA | 1189-1228 | 11 | — | excluded | transmit | Permanent exclusion (scope): group datagrams are not a MeshBridge feature; received ones are dequeued and discarded. |
| 63 | CMD_SET_DEFAULT_FLOOD_SCOPE | 1980-1996 | 11 | — | excluded | secret | Permanent exclusion (safety): needs the transport-key derivation (`TransportKeyStore::getAutoKeyFor`), which is not verified here; the key is a secret and a mismatch partitions traffic. |
| 64 | CMD_GET_DEFAULT_FLOOD_SCOPE | 1997-2005 | 11 | — | excluded | secret | Permanent exclusion with 63: returns the scope key. |
| 65 | CMD_SEND_RAW_PACKET | 2036-2049 | 13 | — | excluded | transmit | Permanent exclusion (safety): raw packet injection with a caller-chosen priority. |
| 66 | CMD_RUN_CLI_COMMAND | 1107-1120, 2070-2390 | 14 | — | excluded | destructive | Permanent exclusion (safety): a raw passthrough to the local companion CLI, which exposes `get wifi.pwd`, `set pin`, `reboot`, `erase` and `poweroff` and duplicates binary commands MeshBridge verifies. Remote CLI uses code 2. |

Command totals: 44 implemented, 15 excluded, 0 ignored = 59.

### Responses (30)

| Code | Name | Source | Since | Status | Notes |
|---:|---|---|---:|---|---|
| 0 | RESP_CODE_OK | 153-157 | 2 | implemented |  |
| 1 | RESP_CODE_ERR | 158-163; errors 135-140 | 2 | implemented | Error detail names are reported (`rejected`). |
| 2 | RESP_CODE_CONTACTS_START | 1239-1243 | 2 | implemented |  |
| 3 | RESP_CODE_CONTACT | 171-192 | 2 | implemented | Also the reply to code 30. |
| 4 | RESP_CODE_END_OF_CONTACTS | 2583-2586 | 2 | implemented |  |
| 5 | RESP_CODE_SELF_INFO | 1073-1106 | 2 | implemented |  |
| 6 | RESP_CODE_SENT | 1156-1160, 1581-1585, 1633-1637, 1682-1686 | 2 | implemented | The ACK tag and estimated timeout drive ACK correlation; remote-request tags are verified. |
| 7 | RESP_CODE_CONTACT_MSG_RECV | 436 | 2 | implemented | Decoder kept; emitted only when app_target_ver < 3 and MeshBridge sends 3. |
| 8 | RESP_CODE_CHANNEL_MSG_RECV | 554 | 2 | implemented | As code 7. |
| 9 | RESP_CODE_CURR_TIME | 1273-1277 | 2 | implemented |  |
| 10 | RESP_CODE_NO_MORE_MESSAGES | 1412-1413 | 2 | implemented |  |
| 11 | RESP_CODE_EXPORT_CONTACT | 1382-1385, 1394-1395 | 2 | implemented |  |
| 12 | RESP_CODE_BATT_AND_STORAGE | 1509-1518 | 2 | implemented | Storage fields from v6. |
| 13 | RESP_CODE_DEVICE_INFO | 1048-1064 | 2 | implemented | Bytes 80/81 from v9/v10; bytes 4-7 (BLE PIN) never decoded. |
| 14 | RESP_CODE_PRIVATE_KEY | 1521-1524 | 2 | implemented | 0.8: exactly 65 bytes, decoded only into the opaque `IdentityKey`. |
| 15 | RESP_CODE_DISABLED | 165-169 | 2 | implemented | 0.8: key export/import on builds without ENABLE_PRIVATE_KEY_EXPORT/IMPORT is a non-fatal refusal; elsewhere it is unexpected and the session reconnects. |
| 16 | RESP_CODE_CONTACT_MSG_RECV_V3 | 430-453 | 3 | implemented | CLI_DATA (text type 1) is routed to the remote CLI. |
| 17 | RESP_CODE_CHANNEL_MSG_RECV_V3 | 548-570 | 3 | implemented |  |
| 18 | RESP_CODE_CHANNEL_INFO | 1747-1754 | 2 | implemented |  |
| 19 | RESP_CODE_SIGN_START | 1773-1777 | 3 | excluded | With commands 33-35. |
| 20 | RESP_CODE_SIGNATURE | 1799-1800 | 3 | excluded | With commands 33-35. |
| 21 | RESP_CODE_CUSTOM_VARS | 1845-1857 | 5 | implemented |  |
| 22 | RESP_CODE_ADVERT_PATH | 1897-1901 | 6 | implemented |  |
| 23 | RESP_CODE_TUNING_PARAMS | 1475-1478 | 7 | implemented |  |
| 24 | RESP_CODE_STATS | 1909-1952 | 8 | implemented |  |
| 25 | RESP_CODE_AUTOADD_CONFIG | 2023-2026 | 8 | implemented |  |
| 26 | RESP_ALLOWED_REPEAT_FREQ | 2029-2035 | 9 | implemented |  |
| 27 | RESP_CODE_CHANNEL_DATA_RECV | 596-614 | 11 | implemented | Dequeued and discarded. |
| 28 | RESP_CODE_DEFAULT_FLOOD_SCOPE | 1998-2005 | 11 | excluded | With commands 63-64. |
| 29 | RESP_CODE_CLI_REPLY | 1117-1120 | 14 | excluded | With command 66. |

Responses totals: 26 implemented, 4 excluded, 0 ignored = 30.

### Push codes (17)

| Code | Name | Source | Since | Status | Notes |
|---:|---|---|---:|---|---|
| 0x80 | PUSH_CODE_ADVERT | 364-366 | 2 | implemented | Contact resynchronization. |
| 0x81 | PUSH_CODE_PATH_UPDATED | 396-402 | 2 | implemented | Contact resynchronization. |
| 0x82 | PUSH_CODE_SEND_CONFIRMED | 404-425 | 2 | implemented | Tag-correlated ACK tracker; round trip recorded as `Message.AckTripMS`. |
| 0x83 | PUSH_CODE_MSG_WAITING | 456-460, 572-576 | 2 | implemented | Drives message and CLI reply retrieval. |
| 0x84 | PUSH_CODE_RAW_DATA | 819-840 | 2 | ignored | Raw data is excluded. |
| 0x85 | PUSH_CODE_LOGIN_SUCCESS | 681-704 | 2 | implemented | 8-byte legacy or 14-byte `[0x85, is_admin, prefix6, server ts u32, ACL perms, FIRMWARE_VER_LEVEL]`; other lengths are rejected. |
| 0x86 | PUSH_CODE_LOGIN_FAIL | 705-709 | 2 | implemented |  |
| 0x87 | PUSH_CODE_STATUS_RESPONSE | 711-725 | 2 | implemented |  |
| 0x88 | PUSH_CODE_LOG_RX_DATA | 292-303 | 2 | implemented | Observation only (0.7): SNR/RSSI recorded for zero-hop adverts. |
| 0x89 | PUSH_CODE_TRACE_DATA | 842-873 | 3 | implemented | 0.7: matched to the outstanding trace by path length, flags and tag. |
| 0x8A | PUSH_CODE_NEW_ADVERT | 359-363 | 4 | implemented | Bounded pending review. |
| 0x8B | PUSH_CODE_TELEMETRY_RESPONSE | 726-736 | 5 | implemented | `[0x8B, 0, prefix6, Cayenne LPP]`. |
| 0x8C | PUSH_CODE_BINARY_RESPONSE | 737-763 | 7 | ignored | Binary requests are excluded. |
| 0x8D | PUSH_CODE_PATH_DISCOVERY_RESPONSE | 778-788 | 7 | ignored | Path discovery is excluded. |
| 0x8E | PUSH_CODE_CONTROL_DATA | 797-817 | 8 | ignored | Control data is excluded. |
| 0x8F | PUSH_CODE_CONTACT_DELETED | 343-350 | 8 | implemented | The contact inventory is resynchronized. |
| 0x90 | PUSH_CODE_CONTACTS_FULL | 352-357 | 8 | ignored | Informational. |

Push codes totals: 12 implemented, 0 excluded, 5 ignored = 17.
<!-- END GENERATED -->

## Early-ACK correlation (resolves the 0.4 caveat)

Before this change, an incoming 0x82 confirmation was matched only against messages already marked "awaiting ACK". A confirmation processed before the RESP_CODE_SENT that introduces its tag (for example, read while the worker was inside another exchange) was lost. Duplicates were silently ignored, and a confirmation that never arrived left the message waiting forever.

Now `acks.go` keeps three bounded tables keyed by the 32-bit ACK tag:

| Table | Size | Contents |
|---|---|---|
| pending | 32 | Tags from RESP_CODE_SENT → message IDs and a deadline. Deadline is 2 x the firmware estimate + 5 s, clamped to [10 s, 2 min]. |
| early | 32 | Confirmations whose tag is not pending. The oldest entry is evicted when full. Entries expire after 2 min and are then counted as `Unknown`. |
| settled | 64 | Recently confirmed or timed-out tags. Entries expire after 5 min. |

Outcomes, each recorded in `Snapshot.Acks` and on the message status:

- **Normal:** SENT then CONFIRMED gives `mesh acknowledged` with the trip time.
- **Early:** CONFIRMED is buffered; the next SENT with that tag acknowledges immediately (`Acks.Early`).
- **Duplicate** (extra ACKs, firmware note at 419): ignored, never re-buffered, so it cannot be credited to a later message (`Acks.Duplicate`).
- **Timed out:** `ACK timeout; delivery unconfirmed` (`Acks.TimedOut`).
- **Late** (after timeout, within 5 min): `mesh acknowledged after ACK timeout` (`Acks.Late`).
- **Unknown:** buffered, expires, never attributed (`Acks.Unknown`).
- **Ambiguous** (two messages with the same tag): neither is marked delivered (`ACK received; ambiguous message match`).
- **Tag 0:** not tracked.
- **Table overflow:** the earliest-deadline entry is marked `radio accepted; ACK not tracked`.

Tests: `TestAckTrackerOrderings` (injected time, all cases including bounds), `TestClientAckOrderings` (the simulator emits each ordering through the real worker) and `FuzzAckTracker` (invariants: no unknown IDs, at most one acknowledgement per message, bounded tables).

## Remote administration

| Item | Source | MeshBridge behaviour |
|---|---|---|
| Roles | `src/helpers/AdvertDataHelpers.h:7-11` | Contact type is reread with code 30 before every operation. 1 chat: telemetry only (no login, `MyMesh.cpp:626-675`). 2 repeater and 3 room: login, status, telemetry, CLI. 4 sensor: login, telemetry and CLI. Sensor status is excluded: `SensorMesh::handleRequest` answers telemetry, min/max/avg, ACL and subscriptions only, and a zero-length reply sends nothing (`simple_sensor/SensorMesh.cpp:205-319, 707-708`). Anything else is unknown and everything is disabled. |
| Login request | `BaseChatMesh.cpp:620-653`; repeater `simple_repeater/MyMesh.cpp:103-165`; room `simple_room_server/MyMesh.cpp:326-395`; sensor `simple_sensor/SensorMesh.cpp:435-495` | Password is 0-15 UTF-8 bytes; empty means ACL login. It lives in memory only: the protocol layer clears its byte copies and framed buffer after the write, and `RemoteLoginRequest` redacts it in `String`/`GoString`/`MarshalJSON`. It is never logged, persisted or returned. Limits: the caller's Go string cannot be wiped, and the BLE transport queues its own payload copy until the GATT write (`internal/transport/ble.go`). |
| Login reply | `MyMesh.cpp:681-710`; `ClientACL.h:7-11` | Admin flag; access level from ACL bits 0-1 (guest, read-only, read-write, admin); `FIRMWARE_VER_LEVEL` (repeater 2: `simple_repeater/MyMesh.cpp:54`; room 1: `simple_room_server/MyMesh.cpp:15`; sensor 1: `simple_sensor/SensorMesh.cpp:52`). |
| Status (repeater) | `simple_repeater/MyMesh.h:45-61`, `MyMesh.cpp:297-320` | Decoded only at ≥ 52 bytes (repeater-v1.8.0+). Bytes 48-51 are `total_rx_air_time_secs`; bytes 52-55 are `n_recv_errors` when present (v1.12.0+). 48-byte layouts are refused because offset 4 changed meaning in v1.7.0. |
| Status (room) | `simple_room_server/MyMesh.cpp:26-41, 159-182` | 52 bytes: `n_posted`, `n_post_push` at 48/50. Enabled only after a login reporting a firmware level (room-server-v1.9.0+, the release that introduced `noise_floor`). |
| Telemetry | Repeater `MyMesh.cpp:321-342`; room `159-203`; CayenneLPP 1.6.1 `CayenneLPP.h:27-111`, `CayenneLPP.cpp:556-641, 847-869` | Records `[channel, type, MSB-first value]` for 26 fixed-size types. Signedness follows the 1.6.1 table (voltage and current are signed). GPS lat/lon are /10000 and altitude /100. Polylines and unknown types stop decoding and report `Undecoded` bytes. |
| CLI | Repeater `MyMesh.cpp:830-898, 1369-1375`; room `simple_room_server/MyMesh.cpp:476-482, 948-952`; sensor `simple_sensor/SensorMesh.cpp:731-789, 537-541, 608` | Requires an admin, non-legacy login with a known firmware level (≤ pinned) and an admin role. Each line is `"<2 hex>\|<command>"`. The remote reflects the prefix, and only a CLI_DATA message from the same 6-byte key prefix carrying that nonce completes the request. Lines are limited to 156 bytes with no CR, LF or NUL. |
| Logout | `MyMesh.cpp:1739-1742, 1732-1738` | See codes 28/29. |
| Timeouts | — | Reply wait is 1.5 x RESP_CODE_SENT estimate + 4 s, clamped to [6 s, 40 s]. A remote timeout is not fatal to the companion session; late replies fail correlation and are dropped. |

### CLI allowlist

Settings are read with `get <name>` (reply `> value`). Writes use `set <name> <value>` (reply begins `OK`) and are verified by a fresh `get`; a stale `expected` value is rejected first. Source files are in `src/helpers/` at the pin. Repeaters, room servers and sensors all reach CommonCLI, so "all" below means those three roles. Settings marked strand risk also need `acceptStrandRisk: true` in the request.

| Setting | Roles | Writable | Validation | Source |
|---|---|---|---|---|
| name | all | yes | 1-31 bytes; no control chars, no `[]\:,?*`, no surrounding spaces | CommonCLI.cpp:525-532, 729-730 |
| advert.interval | all | yes | 0 or 60-240, even (stored /2) | CommonCLI.cpp:466-475, 704-705 |
| flood.advert.interval | all | yes | 0 or 3-168 | CommonCLI.cpp:456-465, 702-703 |
| advert.loc | all | yes | none / share / prefs | CommonCLI.cpp:476-491, 706-719 |
| repeat | repeater, sensor | yes | on / off | CommonCLI.cpp:533-536, 731-732; sensor forwarding `SensorMesh.cpp:387-388` |
| allow.read.only | room | yes | on / off | CommonCLI.cpp:452-455, 700-701 |
| flood.max, flood.max.advert, flood.max.unscoped | all | yes | 0-64 | CommonCLI.cpp:547-573, 737-742 |
| owner.info | all | yes | 1-119 bytes; `\|` is the firmware's newline | CommonCLI.cpp:574-583, 743-752 |
| loop.detect | all | yes | off / minimal / moderate / strict | CommonCLI.cpp:584-603, 753-762 |
| af | all | yes | 0-9, ≤ 3 decimals; readback within 0.0005 | CommonRadioPrefs.cpp:81-95 |
| rxdelay | all | yes | 0-20 | CommonRadioPrefs.cpp:164-177 |
| txdelay, direct.txdelay | all | yes | 0-2 | CommonRadioPrefs.cpp:217-245 |
| agc.reset.interval | all | yes | 0-1020, multiple of 4 | CommonRadioPrefs.cpp:179-189 |
| path.hash.mode | all | yes | 0-2 | CommonRadioPrefs.cpp:191-205 |
| cad | all | yes | on / off | CommonRadioPrefs.cpp:128-136 |
| lat, lon | all | yes | ±90 / ±180, ≤ 6 decimals; stored as double but printed through float `ftoa`, so readback is within 3e-5° | CommonCLI.cpp:537-546, 733-736; TxtDataHelpers.cpp:54-135 |
| tx | all | yes, **strand risk** | -9 to 22 dBm (the firmware has no bound, `int8_t` via `atoi`, CommonCLI.h:34, 125); applies immediately | CommonRadioPrefs.cpp:153-162 |
| radio | all | yes, **strand risk** | `freq,bw,sf,cr`; must stay in the node's currently reported band, and uses MeshBridge's local modem limits (62.5/125/250/500 kHz, SF 7-12, CR 5-8). Readback is of the stored preferences: the change **applies only when the node next reboots** (`OK - reboot to apply`); the response's `pending` field says so. From 0.8 the operator can trigger that reboot with `RemoteReboot` (below) | CommonRadioPrefs.cpp:48-74; Utils.h:82 |
| role, public.key, freq, dutycycle | all | no | read-only `get`; `set freq` is serial-console only (`sender_timestamp == 0`) | CommonCLI.cpp:604-607, 763-767; CommonRadioPrefs.cpp:76-103 |
| ver, board, clock, power | all | no | read-only commands | CommonCLI.cpp:225-228, 291-307 |
| neighbors | repeater | no | read-only command | CommonCLI.cpp:241-242 |

Never sent:

- **Password reads:** `get guest.password` and `get ro.password` return plaintext (CommonCLI.cpp:720-723), and `get prv.key` is serial-only (724-728). Passwords are write-only through `RemotePassword` (below); `prv.key` and `bridge.secret` are never sent.
- **Destructive or disruptive** (0.8 review below): `poweroff`/`shutdown`, `erase`, `clkreboot`, `start ota`, `log erase`, `setperm`, `neighbor.remove`, `region*`. `tempradio` (CommonCLI.cpp:254-268) switches the radio immediately for a timeout, so the node goes silent on the current parameters with nothing to verify over RF until it reverts. `reboot` and `clear stats` are sent only by `RemoteReboot` and `RemoteClearStats`.
- **Not audited:** `int.thresh`, `multi.acks`, `radio.rxgain`, `adc.multiplier`, `powersaving`, `sensor set`, `gps*`, `bridge.*`.

### Remote maintenance (0.8)

Each state-changing CommonCLI command outside the allowlist was re-evaluated against the pinned source (`src/helpers/CommonCLI.cpp`). Both implemented commands need the same admin session as the CLI (`RemoteCapabilities.Reboot` / `.ClearStats`), send one line once with the reflected nonce, and never retransmit.

| Command | Source | Decision | Risk | MeshBridge behaviour or rationale |
|---|---|---|---|---|
| `reboot` | 196-197 | **implemented**: `RemoteReboot` | disruptive | Requires `confirm` and `acceptStrandRisk`. First reads `get radio` (the stored modem the node uses after restarting) and reports whether it matches the companion's current modem (`radioMatchesCompanion`). `board->reboot()` runs before any reply is formed (the reply is sent only after `handleCommand` returns, `simple_repeater/MyMesh.cpp:873-893`), and the remote sends no acknowledgement for CLI_DATA, so silence for one bounded reply window (1.5 x the RESP_CODE_SENT estimate + 4 s, within 6-40 s) is the expected outcome: `dispatched: true, verified: false`. A correlated reply means the node did not restart and is reported as an error. The local session for the node is discarded; log in again and check `RemoteStatus.uptimeSecs` to confirm the restart. Repeater, room server and sensor (all reach CommonCLI). |
| `clear stats` | 281-283 | **implemented**: `RemoteClearStats` | write | Requires `confirm`. Confirmed only by the exact reply `(OK - stats reset)`, which CommonCLI writes after `clearStats()`; counters keep running, so a later status read is not an exact readback. Repeaters and room servers only: `SensorMesh::clearStats` is a no-op (`simple_sensor/SensorMesh.h:78`) although CommonCLI still replies OK. |
| `poweroff`, `shutdown` | 194-195 | permanently excluded | — | The node stays off until someone restores power on site; nothing over RF can undo it. |
| `erase` | 288-290 | permanently excluded | — | Accepted only from the serial console (`sender_timestamp == 0`); it cannot work remotely. |
| `clkreboot` | 198-201 | permanently excluded | — | Sets the clock back to 15 May 2024, then reboots. A clock moved backwards stamps adverts and replies older than ones already seen; MeshBridge never moves clocks backwards (the companion refuses it too, `examples/companion_radio/MyMesh.cpp:1282`). |
| `start ota` | 221-224 | permanently excluded | — | Starts the board's OTA service (Wi-Fi or BLE DFU) and waits for an image delivered on site; MeshBridge cannot complete or verify it over RF, and the firmware manager owns flashing. |
| `log erase` | 432-434 | permanently excluded | — | The packet log is readable only from the serial console (435-437), so an erase cannot be verified remotely and destroys on-site diagnostic evidence. |

### Remote passwords

`RemotePassword` changes one login password over the current connection's **admin** session. The CLI gates also apply: a known firmware level and a non-legacy login.

| Kind | CLI line | Roles (login handler that uses it) | Confirmation |
|---|---|---|---|
| `admin` | `password <new>` (CommonCLI.cpp:269-280) | repeater `MyMesh.cpp:115`, room `347`, sensor `SensorMesh.cpp:447` | The firmware echoes `password now: <new>` (278-279). MeshBridge compares it in memory and discards it. |
| `guest` | `set guest.password <new>` (492-501) | repeater 119, room 350 (read-write), sensor 451 | `OK` reply (500) |
| `read-only` | `set ro.password [<new>]` (502-511) | repeater 117, sensor 449. The room server has none, so this kind is refused there. | `OK` reply (510) |

Rules:

- Passwords are 1-15 UTF-8 bytes with no control characters or surrounding spaces. Fifteen bytes is the login truncation limit (`BaseChatMesh.cpp:629, 633`); the buffers are 16 bytes (`CommonCLI.h:32, 40-41`).
- Only `read-only` may be empty, which disables read-only logins (504-508). An empty `guest` password is refused because a repeater would then admit blank logins as guest (`simple_repeater/MyMesh.cpp:105-120`).
- The firmware rejects a password equal to one of the node's other passwords (`Error, must differ…`), and MeshBridge reports that as a rejection.
- Passwords are **never read back**: `get guest.password` and `get ro.password` would disclose them (720-723). Guest and read-only changes are therefore confirmed only by the firmware's `OK`; a fresh login is the independent check.
- `RemotePasswordRequest` redacts the password in `String`, `GoString` and `MarshalJSON`. MeshBridge clears the byte buffers it owns, never stores CLI replies in history and never logs them. Go strings supplied by callers cannot be wiped.

## MeshBridge API (protocol layer)

All methods are on `*meshcore.Client`. Nil changes read; writes require `confirm` and identity.

- `Capabilities()`, `CapabilitiesFor(v)`
- `Tuning(*TuningChange)`
- `AutoAdd(*AutoAddChange)`
- `CustomVars(*CustomVarChange)`
- `RadioOptions(*RadioOptionsChange)`
- `Diagnostics()`
- `SendAdvert(AdvertRequest)`
- `ContactDetail(key)`
- `ContactOperation(ContactOperation)`
- `ExportContact(identity, key)`
- `RemoteCapabilities(key)`
- `RemoteSessions()`
- `RemoteLogin(RemoteLoginRequest)`
- `RemoteLogout(RemoteRequest)`
- `RemoteStatus(RemoteRequest)`
- `RemoteTelemetry(RemoteRequest)`
- `RemoteSettings()` (package function, allowlist)
- `RemoteGet(RemoteGetRequest)`
- `RemoteSet(RemoteSetRequest)` (with `AcceptStrandRisk` for strand-risk settings)
- `RemotePassword(RemotePasswordRequest)`
- `SelfTelemetry()`
- 0.8: `Reboot(RebootRequest)`, `FactoryReset(FactoryResetRequest)`, `CheckReconnect(ReconnectExpectation)`, `SetDevicePIN(DevicePINRequest)`, `ExportIdentityKey(IdentityExportRequest)`, `ImportIdentityKey(IdentityImportRequest)`, `RemoteReboot(RemoteRebootRequest)`, `RemoteClearStats(RemoteClearStatsRequest)`; package functions `AdminOperations()`, `CodeMatrix()`, `RenderCodeMatrix()`, `OpenIdentityKey(bundle, passphrase)`. Signatures, inputs, results and error semantics are in `docs/MESHCORE-ADMIN.md`.

## Regional RF limits (firmware limits, not regulatory certification)

MeshBridge's RF checks (`rf.go`, `remoteModemCheck`) keep a radio inside the limits the pinned firmware enforces and inside a conservative band table. **They are not a regulatory certification and do not make a setting lawful**: duty cycle, ERP/EIRP, antenna gain, channel plans and licensing differ by country and are the operator's responsibility. The 0.8 review compared every check with the firmware:

| Parameter | Firmware enforces | MeshBridge enforces |
|---|---|---|
| Frequency | 150-2500 MHz (`CMD_SET_RADIO_PARAMS`, `MyMesh.cpp:1432`; boot sanitiser 976; remote `set radio`, `CommonRadioPrefs.cpp:64`) | The whole channel inside 433.05-434.79, 863-870 or 902-928 MHz, and no change of band (`rfBand`). Remote changes must stay in the node's currently reported band. |
| Bandwidth | 7-500 kHz (1432-1433; boot 977) | 62.5, 125, 250 or 500 kHz |
| Spreading factor | 5-12 (1432; boot 978) | 7-12 |
| Coding rate | 5-8 (1432; boot 979) | 5-8 |
| TX power (local) | -9 dBm to `MAX_LORA_TX_POWER` (1453; boot 980) | 0 dBm to the device-reported maximum (SELF_INFO byte 3 = `MAX_LORA_TX_POWER`, 1077) and at most 22 dBm |
| TX power (remote `tx`) | none (`atoi` into `int8_t`, `CommonRadioPrefs.cpp:157-162`) | -9 to 22 dBm, strand-risk acknowledgement |
| Client repeat frequency | With repeat on, the frequency must be inside an allowed range (1430; ranges 1017-1037, build-configurable `ALLOWED_REPEAT_FREQ_RANGE`) | **New in 0.8:** a modem change with client repeat on is refused before anything is sent (and before the network proof is discarded) unless the new frequency is in `CMD_GET_ALLOWED_REPEAT_FREQ`; enabling repeat already required it. |

No other firmware-enforced RF limit was found at the pin; every MeshBridge bound is equal to or narrower than the firmware's.

`SimulateWithRemoteNodes()` provides a deterministic companion with simulated remote nodes (remote nodes also model `reboot`, with no reply, and `clear stats`):

| Node | Behaviour |
|---|---|
| Repeater `44..` | Normal |
| Room `55..` | Normal |
| Sensor `66..` | Normal |
| Legacy repeater `77..` | 8-byte login reply |
| Silent repeater `88..` | Never answers |
| Unknown-type node `99..` | Unknown role |

The simulator's test passwords are `sim-admin` and `sim-guest`. They are synthetic, and the simulator cannot stand in for firmware interoperability.

`NewSimulatedDevice(remoteNodes)` (0.8) is a companion whose stored state survives reconnects (`Connect()` returns a new link each time). It has a real Ed25519 identity, is built with private key export/import enabled, and models reboot (link dropped, or silent with `SetSilentReboot`), factory reset (new random identity, default settings, no contacts; silent from v9, `OK` at v7-8), key import (derives the public key, rejects 0x00/0xFF prefixes from v9) and BLE PIN storage. `Commands()` records every command code received, which the tests use to prove refusals send nothing and reconnects only read. The default `Simulate()` models a build without key export/import (`RESP_CODE_DISABLED`).
