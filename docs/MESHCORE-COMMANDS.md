# MeshCore companion command matrix (0.6.21 protocol layer)

This is the audit of every companion command, response and push code at the pinned upstream source, with MeshBridge's status and safety class. It covers the protocol layer (`internal/protocol/meshcore`) only. Session, bridge and UI wiring are tracked separately, and the simulator does not substitute for physical firmware validation (`meshcore-hardware` stays blocked).

## Pinned sources

| Source | Reference |
|---|---|
| MeshCore firmware | `github.com/meshcore-dev/MeshCore` commit `a2921870ce519bc05db29e1a8aa6d717ba19624c` (2026-12-03), tags `companion-v1.19.0`, `repeater-v1.19.0`, `room-server-v1.19.0`. These are the latest releases at audit time. `main` was `0ec908371c9e3e6c9244edff323990cfcf794a88` on 2026-12-10, with no diff in `examples/companion_radio`, `examples/simple_repeater`, `examples/simple_room_server`, `src/helpers` or `docs/companion_protocol.md`. |
| Companion protocol version | `FIRMWARE_VER_CODE 14` (`examples/companion_radio/MyMesh.h:7`), reported in `RESP_CODE_DEVICE_INFO` byte 1 (`MyMesh.cpp:1050`) and exposed as `Device.Version`. |
| Telemetry encoder | `electroniccats/CayenneLPP @ 1.6.1` (`platformio.ini:26`), library commit `8ac5a60863c396fd412e68a64f7f935b7422ddd7`. |

Unless stated otherwise, line numbers below refer to `examples/companion_radio/MyMesh.cpp` at the pinned commit. Other files are named in full. All multi-byte integers are little-endian unless stated otherwise. The structs are copied by `memcpy` on little-endian MCUs (ESP32, nRF52, RP2040, STM32).

### Version gating method

Minimum versions were derived empirically, not from documentation alone. For each `companion-v*` release tag, `FIRMWARE_VER_CODE` and the set of `CMD_*`/`RESP_*`/`PUSH_CODE_*` defines were extracted, and each code's minimum is the version code of the first release containing it. Several version codes are shared by releases with different features: 5 (1.6.0 to 1.7.0), 7 (1.7.3 to 1.9.0) and 8 (1.10.0 to 1.12.0). In those cases MeshBridge enables a feature only from the first version code that **every** release carries, and marks the shared code as ambiguous. Firmware reporting a version above 14 is unknown: new administration capabilities are disabled, not guessed (`knownVersion`, `CapabilitiesFor`).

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

Safety classes: **R** read-only; **W** write verified by readback; **A** transmit or session action with no readable state (requires explicit `confirm`); **D** destructive or secret-exposing (excluded unless stated). Every W and A operation requires `confirm`, rereads `SELF_INFO` and compares the public key (`identity`) first. W operations also compare a caller-supplied expected value with a fresh read (stale rejection). All operations run on the single session worker, serialized with messaging, with one outstanding request. A transport timeout closes the session so a late reply cannot be attributed to a later request.

## Commands (59)

Status: **existing** = implemented before 0.6.21; **new** = implemented in this ticket; **excluded** = deliberately not implemented (reason given). "Min" is the minimum `FIRMWARE_VER_CODE` at which MeshBridge enables the command.

| Code | Name | Source | Min | Status | Class | Notes / MeshBridge API |
|---:|---|---|---:|---|---|---|
| 1 | CMD_APP_START | 1065-1106 | 2 | existing | R | `[1, reserved x7, app name]` returns SELF_INFO; session sync and `freshSelf`. |
| 2 | CMD_SEND_TXT_MSG | 1121-1166 | 2 | existing + new | A | Plain text (existing). **New:** `TXT_TYPE_CLI_DATA` (1) remote CLI with the reply correlated by a reflected `xx\|` prefix; companion substitutes its RTC timestamp (1139) and returns ack 0 (1141). |
| 3 | CMD_SEND_CHANNEL_TXT_MSG | 1167-1188 | 2 | existing | A | |
| 4 | CMD_GET_CONTACTS | 1229-1249, 2571-2588 | 2 | existing | R | |
| 5 | CMD_GET_DEVICE_TIME | 1272-1277 | 2 | existing | R | |
| 6 | CMD_SET_DEVICE_TIME | 1278-1287 | 2 | existing | W | Clock cannot go backwards (1282). |
| 7 | CMD_SEND_SELF_ADVERT | 1288-1307 | 2 (MeshBridge v3) | **new** | A | `SendAdvert`: `[7, 0 zero-hop / 1 flood]`. Includes coordinates unless location policy is none (1290-1294). |
| 8 | CMD_SET_ADVERT_NAME | 1250-1256 | 2 | existing | W | |
| 9 | CMD_ADD_UPDATE_CONTACT | 1319-1339, 194-218 | 2 | existing | W | Pending-advert approval only. Path cleared, flags zeroed. Version range widened from v3-v7 to v3-v14: the 148-byte contact layout (171-192) is unchanged at the pin. |
| 10 | CMD_SYNC_NEXT_MESSAGE | 1406-1414 | 2 | existing | R (dequeues) | **New:** CLI_DATA replies are routed to the outstanding CLI request and never stored as chat. `RESP_CODE_CHANNEL_DATA_RECV` is dequeued and discarded instead of dropping the session. |
| 11 | CMD_SET_RADIO_PARAMS | 1415-1450 | 2 (repeat byte 9) | existing + new | W | **Fix:** from v9 an omitted 12th byte disables client repeat (1425-1428, 1438). Modem edits now resend the reported repeat flag. **New:** `RadioOptions` toggles client repeat, verified via DEVICE_INFO byte 80. Enabling repeat is refused unless the current frequency is in `CMD_GET_ALLOWED_REPEAT_FREQ` (1430). |
| 12 | CMD_SET_RADIO_TX_POWER | 1451-1460 | 2 | existing | W | |
| 13 | CMD_RESET_PATH | 1308-1318 | 2 | **new** | W | `ContactOperation{Action:"reset-path"}`. Readback via code 30 requires `out_path_len == 0xFF` (`OUT_PATH_UNKNOWN`, `src/helpers/ContactInfo.h:6`). |
| 14 | CMD_SET_ADVERT_LATLON | 1257-1271 | 2 | existing | W | |
| 15 | CMD_REMOVE_CONTACT | 1340-1349 | 2 | existing | W | |
| 16 | CMD_SHARE_CONTACT | 1350-1361; `src/helpers/BaseChatMesh.cpp:587-599` | 2 | **new** | A | `ContactOperation{Action:"share"}`: zero-hop retransmission of a saved contact's stored, signed advert. |
| 17 | CMD_EXPORT_CONTACT | 1370-1399; `BaseChatMesh.cpp:601-603` | 2 | **new** | R | `ExportContact(identity, key)`. An empty key exports self. Returns the raw signed advert packet as hex: public, but may contain coordinates. |
| 18 | CMD_IMPORT_CONTACT | 1400-1405; `BaseChatMesh.cpp:605-618` | 2 | excluded | — | The import loops back asynchronously "as if received over radio" and its outcome depends on the auto-add/manual policy, so there is no deterministic readback. Contacts are added through the verified pending-advert review instead. |
| 19 | CMD_REBOOT | 1503-1507 | 2 | excluded | D | Drops the session without a reply. Belongs with 0.8 device-maintenance operations under explicit local operator approval. |
| 20 | CMD_GET_BATT_AND_STORAGE | 1508-1518 | 2 (storage 6) | existing + new | R | Battery poll (existing). **New:** `Diagnostics` decodes used/total KB from v6 (`[12, mV u16, used u32, total u32]`). |
| 21 | CMD_SET_TUNING_PARAMS | 1461-1471 | 2 (enabled 7) | **new** | W | `Tuning`: `[21, rx_delay_base x1000 u32, airtime_factor x1000 u32]`. Bounds are the boot sanitiser's (rx 0-20, af 0-9; 972, 975). Values that do not survive the firmware's float32 round trip (1468-1469, 1473) are rejected. Write enabled only where GET (43, v7) can verify it. |
| 22 | CMD_DEVICE_QUERY | 1045-1064 | 2 | existing + new | R | `[22, app_target_ver=3]` returns DEVICE_INFO. **New:** byte 80 client repeat (v9+), byte 81 path hash mode (v10+). Bytes 4-7 (BLE PIN) are never decoded. |
| 23 | CMD_EXPORT_PRIVATE_KEY | 1519-1527 | 2 | excluded | D | Never expose private keys. |
| 24 | CMD_IMPORT_PRIVATE_KEY | 1528-1547 | 2 | excluded | D | Replaces node identity. Never handle private keys. |
| 25 | CMD_SEND_RAW_DATA | 1548-1567 | 2 | excluded | — | Raw payload injection with no validated MeshBridge use. |
| 26 | CMD_SEND_LOGIN | 1568-1589; `BaseChatMesh.cpp:620-653` | 2 | **new** | A | `RemoteLogin`: `[26, pubkey32, password ≤15 bytes]`. Longer passwords are rejected because the firmware truncates silently (629, 633). RESP_CODE_SENT tag must equal pubkey[0:4] (1580-1585). |
| 27 | CMD_SEND_STATUS_REQ | 1621-1641 | 2 | **new** | R | `RemoteStatus`: `[27, pubkey32]`. The reply is matched by key prefix, the firmware's legacy scheme (1631-1632, 711-725). |
| 28 | CMD_HAS_CONNECTION | 1732-1738 | 2 | **new** | R | Used by `RemoteLogout` to verify that no keep-alive connection remains (expects `ERR_CODE_NOT_FOUND`). |
| 29 | CMD_LOGOUT | 1739-1742 | 2 | **new** | A | `RemoteLogout`: `[29, pubkey32]` stops the companion's connection. The remote ACL entry persists (firmware behaviour), and MeshBridge discards its in-memory session. |
| 30 | CMD_GET_CONTACT_BY_KEY | 1362-1369 | 2 | **new** | R | `ContactDetail`, readbacks, and fresh role discrimination for every remote operation. |
| 31 | CMD_GET_CHANNEL | 1743-1757 | 2 | existing | R (secret) | Key redacted except in the encrypted backup path. |
| 32 | CMD_SET_CHANNEL | 1758-1771 | 2 | existing | W | 16-byte secrets only (1758-1759 rejects 32-byte keys). |
| 33-35 | CMD_SIGN_START/DATA/FINISH | 1772-1803 | 3 | excluded | D | Arbitrary-data signing with the node identity key (a signing oracle). |
| 36 | CMD_SEND_TRACE_PATH | 1804-1829; `src/Mesh.cpp:42-65` | 3 | **new** (0.7) | A | `POST observe/traceroute` for a saved **repeater** with a stored path: out_path hashes, the repeater hash, the hashes reversed (out and back); 1-byte hashes, 2-byte (path_sz 1) when the stored path uses 2-3-byte hashes (code 10+). Contact reread first; confirm; one per radio per 30 s. Correlated by `RESP_CODE_SENT` tag and the push. See docs/MAPS-TOPOLOGY.md. |
| 37 | CMD_SET_DEVICE_PIN | 1830-1843 | 3 | excluded | D | BLE pairing credential. Readback would require decoding the PIN from DEVICE_INFO bytes 4-7, which MeshBridge refuses to retain. A wrong value locks out BLE pairing. |
| 38 | CMD_SET_OTHER_PARAMS | 1479-1494 | 4 | existing + new | W | Manual contacts, telemetry modes, location policy, extra ACKs. **New:** environment telemetry mode (bits 4-5, 1484) editable from v6 (first shipped in companion-v1.6.2, which shares code 5). Devices reporting a nonzero env mode no longer block other policy edits. |
| 39 | CMD_SEND_TELEMETRY_REQ | 1671-1690 (remote), 1691-1710 (self) | 5 (enabled 6) | **new** (remote and self) | R | `RemoteTelemetry`: `[39, 0, 0, 0, pubkey32]`. `SelfTelemetry`: `[39, 0, 0, 0]` is answered directly by PUSH_CODE_TELEMETRY_RESPONSE with the companion's own key prefix and all permission bits, so it may include GPS (1691-1710). Both layouts first ship in v1.7.0 (code 5, shared with releases lacking them), so both are enabled from v6. |
| 40 | CMD_GET_CUSTOM_VARS | 1844-1857 | 5 | **new** | R | `CustomVars(nil)`: `"name:value,..."` parsing. Duplicate names or entries without `:` are rejected. |
| 41 | CMD_SET_CUSTOM_VAR | 1858-1883 | 5 | **new** | W | `CustomVars(change)`: only names currently reported can be set. Name and value are printable ASCII without `,`/`:`, so the GET readback stays unambiguous. |
| 42 | CMD_GET_ADVERT_PATH | 1884-1904; `src/Packet.cpp:13-30` | 6 | **new** | R | Part of `ContactDetail`. Path length uses the hash-size encoding (bits 6-7). Lengths are validated, not assumed. |
| 43 | CMD_GET_TUNING_PARAMS | 1472-1478 | 7 | **new** | R | `Tuning(nil)`. |
| 50 | CMD_SEND_BINARY_REQ | 1711-1731 | 7 | excluded | — | Arbitrary remote request payloads (ACL, neighbours, owner info). Not audited per role. |
| 51 | CMD_FACTORY_RESET | 1956-1968 | 7 | excluded | D | Formats the filesystem. Deferred to 0.8 with explicit operator approval. |
| 52 | CMD_SEND_PATH_DISCOVERY_REQ | 1642-1670, 766-795 | 7 (ambiguous) | excluded | — | Flood diagnostic (topology milestone). Version code 7 is shared with releases lacking it. |
| 54 | CMD_SET_FLOOD_SCOPE_KEY | 1969-1979 | 8 / 11 | excluded | D | Session-only transport scope key (secret). Wrong scopes silently partition flood traffic. |
| 55 | CMD_SEND_CONTROL_DATA | 2006-2013 | 8 | excluded | — | Raw control datagrams. |
| 56 | CMD_GET_STATS | 1905-1955 | 8 (enabled 9) | **new** | R | `Diagnostics`: core (11 bytes), radio (14) and packets (30) sub-types. Code 8 is shared with v1.10.0, which lacks the command. |
| 57 | CMD_SEND_ANON_REQ | 1590-1620 | 8 | excluded | — | Creates transient contacts (1594-1602) and carries arbitrary payloads. |
| 58 | CMD_SET_AUTOADD_CONFIG | 2014-2020 | 8 (enabled 9) | **new** | W | `AutoAdd`: flags bits 0-4 only (144-151). Max hops (v10+, first in 1.14.0) is limited to 64 to match the firmware clamp (2017). |
| 59 | CMD_GET_AUTOADD_CONFIG | 2021-2026 | 8 (enabled 9) | **new** | R | v10+ responses must include max hops. |
| 60 | CMD_GET_ALLOWED_REPEAT_FREQ | 2027-2035 | 9 | **new** | R | Part of `RadioOptions`. Partial or inverted ranges are rejected. |
| 61 | CMD_SET_PATH_HASH_MODE | 1495-1502 | 10 | **new** | W | `RadioOptions`: `[61, 0, mode 0-2]`, verified via DEVICE_INFO byte 81. Modem readback must be unchanged. |
| 62 | CMD_SEND_CHANNEL_DATA | 1189-1228 | 11 | excluded | — | Group datagrams are unsupported. Received datagrams are dequeued and discarded. |
| 63 | CMD_SET_DEFAULT_FLOOD_SCOPE | 1980-1996 | 11 | excluded | D | Requires the transport-key derivation (`TransportKeyStore::getAutoKeyFor`), which is not pinned or verified here. The key is a secret, and a mismatch partitions traffic. |
| 64 | CMD_GET_DEFAULT_FLOOD_SCOPE | 1997-2005 | 11 | excluded | D | Returns the scope key. Excluded with 63. |
| 65 | CMD_SEND_RAW_PACKET | 2036-2049 | 13 | excluded | D | Raw packet injection with caller-chosen priority. |
| 66 | CMD_RUN_CLI_COMMAND | 1107-1120, 2070-2390 | 14 | excluded | D | The local companion CLI exposes `get wifi.pwd`, `set pin`, `reboot` and `poweroff`, and its settings duplicate binary commands that MeshBridge verifies. Remote CLI uses code 2 instead. |

Command totals: 18 existing (6 of them extended: codes 2, 10, 11, 20, 22, 38), 20 new, 21 excluded = 59. Code 39 covers both remote and self telemetry. Code 2's CLI_DATA path now also carries remote location, radio, TX power and password commands (see the allowlist).

## Responses (30)

| Code | Name | Source | Status |
|---:|---|---|---|
| 0 | RESP_CODE_OK | 153-157 | existing |
| 1 | RESP_CODE_ERR | 158-163; errors 135-140 | existing. **New:** error detail names are reported (`rejected`). |
| 2 | RESP_CODE_CONTACTS_START | 1239-1243 | existing |
| 3 | RESP_CODE_CONTACT | 171-192 | existing (also reply to code 30) |
| 4 | RESP_CODE_END_OF_CONTACTS | 2583-2586 | existing |
| 5 | RESP_CODE_SELF_INFO | 1073-1106 | existing |
| 6 | RESP_CODE_SENT | 1156-1160, 1581-1585, 1633-1637, 1682-1686 | existing. **New:** expected ACK tag and estimated timeout drive ACK correlation; remote-request tags are verified. |
| 7, 8 | RESP_CODE_CONTACT/CHANNEL_MSG_RECV | 436, 554 | existing (decoder). Emitted only when app_target_ver < 3; MeshBridge sends 3. |
| 9 | RESP_CODE_CURR_TIME | 1273-1277 | existing |
| 10 | RESP_CODE_NO_MORE_MESSAGES | 1412-1413 | existing |
| 11 | RESP_CODE_EXPORT_CONTACT | 1382-1385, 1394-1395 | **new** |
| 12 | RESP_CODE_BATT_AND_STORAGE | 1509-1518 | existing + storage **new** |
| 13 | RESP_CODE_DEVICE_INFO | 1048-1064 | existing + bytes 80/81 **new** |
| 14 | RESP_CODE_PRIVATE_KEY | 1521-1524 | excluded (never requested) |
| 15 | RESP_CODE_DISABLED | 165-169 | excluded. Only for key export/import; unexpected, so the session reconnects. |
| 16, 17 | RESP_CODE_*_MSG_RECV_V3 | 430-453, 548-570 | existing. CLI_DATA (txt type 1) routed to remote CLI (**new**). |
| 18 | RESP_CODE_CHANNEL_INFO | 1747-1754 | existing |
| 19, 20 | RESP_CODE_SIGN_START / SIGNATURE | 1773-1777, 1799-1800 | excluded |
| 21 | RESP_CODE_CUSTOM_VARS | 1845-1857 | **new** |
| 22 | RESP_CODE_ADVERT_PATH | 1897-1901 | **new** |
| 23 | RESP_CODE_TUNING_PARAMS | 1475-1478 | **new** |
| 24 | RESP_CODE_STATS | 1909-1952 | **new** |
| 25 | RESP_CODE_AUTOADD_CONFIG | 2023-2026 | **new** |
| 26 | RESP_ALLOWED_REPEAT_FREQ | 2029-2035 | **new** |
| 27 | RESP_CODE_CHANNEL_DATA_RECV | 596-614 | **new**: dequeued and discarded (previously a fatal "unexpected response"). |
| 28 | RESP_CODE_DEFAULT_FLOOD_SCOPE | 1998-2005 | excluded |
| 29 | RESP_CODE_CLI_REPLY | 1117-1120 | excluded (local CLI) |

Response totals: 16 existing, 8 new, 6 excluded = 30.

## Push codes (17)

| Code | Name | Source | Status |
|---:|---|---|---|
| 0x80 | PUSH_CODE_ADVERT | 364-366 | existing (resync) |
| 0x81 | PUSH_CODE_PATH_UPDATED | 396-402 | existing (resync) |
| 0x82 | PUSH_CODE_SEND_CONFIRMED | 404-425 | existing, **reworked**: tag-correlated tracker (see below); round-trip ms recorded as `Message.AckTripMS`. |
| 0x83 | PUSH_CODE_MSG_WAITING | 456-460, 572-576 | existing. Also drives CLI reply retrieval. |
| 0x84 | PUSH_CODE_RAW_DATA | 819-840 | ignored (raw data unsupported) |
| 0x85 | PUSH_CODE_LOGIN_SUCCESS | 681-704 | **new**: 8-byte legacy form, or 14-byte `[0x85, is_admin, prefix6, server ts u32, ACL perms, FIRMWARE_VER_LEVEL]`. Other lengths are rejected. |
| 0x86 | PUSH_CODE_LOGIN_FAIL | 705-709 | **new** |
| 0x87 | PUSH_CODE_STATUS_RESPONSE | 711-725 | **new** (see status layouts) |
| 0x88 | PUSH_CODE_LOG_RX_DATA | 292-303 | observation only (0.7): `[0x88, int8 snr×4, int8 rssi, raw packet]`; SNR/RSSI recorded only for an ADVERT heard with zero path hashes (docs/MAPS-TOPOLOGY.md) |
| 0x89 | PUSH_CODE_TRACE_DATA | 842-873 | **new** (0.7): `[0x89, 0, path_len, flags, tag, auth, hashes, SNR×4 per forwarding hop, final SNR×4]`, matched to the outstanding trace by path_len, flags and tag; must echo the hashes sent |
| 0x8A | PUSH_CODE_NEW_ADVERT | 359-363 | existing (bounded pending review) |
| 0x8B | PUSH_CODE_TELEMETRY_RESPONSE | 726-736 | **new**: `[0x8B, 0, prefix6, Cayenne LPP]`; also recorded as telemetry history when the prefix matches exactly one saved contact (0.7) |
| 0x8C | PUSH_CODE_BINARY_RESPONSE | 737-763 | ignored (binary requests excluded) |
| 0x8D | PUSH_CODE_PATH_DISCOVERY_RESPONSE | 778-788 | ignored |
| 0x8E | PUSH_CODE_CONTROL_DATA | 797-817 | ignored |
| 0x8F | PUSH_CODE_CONTACT_DELETED | 343-350 | **new**: contact overwritten when the table is full, so the contact inventory is resynchronized. |
| 0x90 | PUSH_CODE_CONTACTS_FULL | 352-357 | ignored (informational) |

Push totals: 5 existing, 5 new, 7 ignored or excluded = 17.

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
| radio | all | yes, **strand risk** | `freq,bw,sf,cr`; must stay in the node's currently reported band, and uses MeshBridge's local modem limits (62.5/125/250/500 kHz, SF 7-12, CR 5-8). Readback is of the stored preferences: the change **applies only when the node next reboots** (`OK - reboot to apply`), which MeshBridge never triggers; the response's `pending` field says so | CommonRadioPrefs.cpp:48-74; Utils.h:82 |
| role, public.key, freq, dutycycle | all | no | read-only `get`; `set freq` is serial-console only (`sender_timestamp == 0`) | CommonCLI.cpp:604-607, 763-767; CommonRadioPrefs.cpp:76-103 |
| ver, board, clock, power | all | no | read-only commands | CommonCLI.cpp:225-228, 291-307 |
| neighbors | repeater | no | read-only command | CommonCLI.cpp:241-242 |

Never sent:

- **Password reads:** `get guest.password` and `get ro.password` return plaintext (CommonCLI.cpp:720-723), and `get prv.key` is serial-only (724-728). Passwords are write-only through `RemotePassword` (below); `prv.key` and `bridge.secret` are never sent.
- **Destructive or disruptive:** `reboot`, `poweroff`, `erase`, `clkreboot`, `start ota`, `clear stats`, `log erase`, `setperm`, `neighbor.remove`, `region*`. `tempradio` (CommonCLI.cpp:254-268) switches the radio immediately for a timeout, so the node goes silent on the current parameters with nothing to verify over RF until it reverts.
- **Not audited:** `int.thresh`, `multi.acks`, `radio.rxgain`, `adc.multiplier`, `powersaving`, `sensor set`, `gps*`, `bridge.*`.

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

`SimulateWithRemoteNodes()` provides a deterministic companion with simulated remote nodes:

| Node | Behaviour |
|---|---|
| Repeater `44..` | Normal |
| Room `55..` | Normal |
| Sensor `66..` | Normal |
| Legacy repeater `77..` | 8-byte login reply |
| Silent repeater `88..` | Never answers |
| Unknown-type node `99..` | Unknown role |

The simulator's test passwords are `sim-admin` and `sim-guest`. They are synthetic, and the simulator cannot stand in for firmware interoperability.
