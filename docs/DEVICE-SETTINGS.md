# Device settings (0.6.9)

MeshCore Companion v3 local operations use command 1 for fresh self information, 5 for reading UTC epoch seconds, 6 for setting the host clock, and 8 for editing the advertised name. Device settings are serialized with other command exchanges. Identity and expected name must match a fresh read before writing. No write is retried automatically. A successful write requires name or clock readback. Name length is conservatively limited to 31 UTF-8 bytes. Clock updates can affect message timestamps; check host time before use. These actions do not explicitly transmit an advertisement. The actual firmware behavior remains to be tested on physical radios.

Meshtastic radio Config field 5 contains display settings. The typed public view exposes screen timeout, carousel interval, vertical flip, units, OLED type, mode, bold heading and motion wake. Missing scalar fields use protobuf defaults; missing display section is shown as unreported. Unsupported enum values remain numeric. This is not an authenticated settings write or a diagnosis of a physical screen fault. Unknown fields are not exported.

Reference: https://github.com/meshcore-dev/MeshCore/wiki/Companion-Radio-Protocol and https://github.com/meshtastic/protobufs/blob/master/meshtastic/config.proto . The manual decoder remains a subset until generated protobuf support is validated.

## 0.6.10 diagnostic settings report

Both firmware clients can export a JSON `meshbridge-settings-report-v1` after synchronization. Meshtastic exports the local ID, reported display, redacted channel inventory and configuration section identifiers. MeshCore exports reported device and self settings including public identity, name and RF parameters. The report excludes raw frames, secret keys, transport endpoints, messages, contact positions and network fingerprints. Names and public IDs may still be sensitive. This is a snapshot of reported session state, not an independent fresh read of every setting and not a restorable backup. No new RF write command was added.

## 0.6.12 Meshtastic local display administration

In the Meshtastic settings panel, read live display settings, adjust screen-on timeout (0 for firmware default, 1–86400 seconds, or 4294967295 for always on) and/or flip, then explicitly confirm Apply and verify. The backend targets only the connected node, uses a fresh correlated ADMIN_APP get_config_response, and includes a returned 8-byte session passkey when supplied by firmware. Local client authentication remains firmware/transport dependent; this does not bypass managed-device restrictions. A per-connection random HMAC revision prevents stale edits and reconnect replay. The write retains other reported display fields, including unknown wire fields, and requires a matching local routing acknowledgment followed by another correlated read. Known display fields must match. No remote administration, RF configuration, reset, or automatic retry is provided. Firmware may reboot/disconnect, reject an admin operation, or omit the expected response; an unverified write must be manually re-read before retry. Raw configuration and passkeys are not returned by the API or recorded in structured console logs. TLS is not provided for TCP radio connections; use trusted transports only.

References: https://github.com/meshtastic/protobufs/blob/master/meshtastic/config.proto ; https://github.com/meshtastic/protobufs/blob/master/meshtastic/admin.proto ; https://github.com/meshtastic/meshtastic-sdk/blob/main/docs/protocol.md (admin protocol). Simulator and fixed-byte tests cover the bounded subset; real-device and generated-schema validation remain required. This is not a restorable full configuration backup.

## 0.6.13 — Extended local settings
Meshtastic display edits additionally accept `carouselSeconds` (0 or 15–900, client policy), `bold`, and `wakeOnMotion`. Motion wake requires hardware support. The existing local read, stale revision, ACK and readback flow is reused. Fields 3, 9 and 10 follow the upstream [Config schema](https://github.com/meshtastic/protobufs/blob/master/meshtastic/config.proto).

MeshCore `GET /api/meshcore/device` now returns `position: {latE6, lonE6}`. To edit it, POST to `/api/meshcore/device/set` with `identity`, `expectedName`, `confirm: true`, `position` and `expectedPosition`. Both position objects contain signed integer millionths of a degree. Only one operation per request: name and clock changes cannot be combined with position. The device client reads SELF_INFO, verifies identity/name/expected position, writes command 14, reads SELF_INFO again and verifies the result. The 9-byte request format and coordinate offsets follow the [companion protocol](https://github.com/meshcore-dev/MeshCore/wiki/Companion-Radio-Protocol/b4082efe838c8eee8464a8edf9190f93c07a4b21). The edit may affect future RF advertisements. No explicit advertisement or computer location lookup is performed. Normal state and redacted reports omit the local position. Real firmware and native UI runtime are not verified.

## 0.6.14 — Companion policy
`GET /api/meshcore/device` returns `self.policy`. Submit `policy` and `expectedPolicy` to the existing device-set endpoint with fresh identity/name and confirmation; do not combine with position, clock or name edits. The backend checks the complete expected policy against a fresh SELF_INFO response. Protocol v3 supports the manual-contact flag; v5 adds telemetry and location sharing; v7 adds extra acknowledgments. Unknown values are refused instead of silently normalizing future firmware modes. The wire command follows the official [companion protocol](https://github.com/meshcore-dev/MeshCore/wiki/Companion-Radio-Protocol), including version-dependent optional fields. No write retries or automatic advertisement. Manual approval and newer type-specific auto-add settings are not supported; use a compatible external client to approve contacts. Actual firmware behavior, including newer protocol versions, still requires physical tests.

## 0.6.15 — Contact administration
GET `/api/meshcore/contacts` refreshes the local companion identity and saved contacts and returns `identity`, `saved` and `pending` (each pending entry contains a contact and session-scoped revision). POST `/api/meshcore/contacts/set` accepts `identity`, `key` (full lowercase hex public key), `revision`, `action` (`approve`, `dismiss`, `remove`), and `confirm:true`. Approve/dismiss require the current pending revision; remove requires an empty revision and a currently saved key. `0x8a` advertisements are accepted only with the 148-byte known record shape, bounded to 128 entries; no persistent queue, and future advertisements may reappear after dismissal. Approval uses command 9 with the reported fields through coordinates, resetting flags and cached path. Removal uses command 15. Both require fresh inventory readback of membership. This does not authenticate advertised names or prove RF interoperability. Newer path formats and remote role administration remain unsupported. Reference: https://github.com/meshcore-dev/MeshCore/wiki/Companion-Radio-Protocol .

## 0.6.19 — Local RF configuration
`GET /api/meshcore/device` now includes `rf` with integer `frequencyKHz`, `bandwidthHz`, `sf`, `cr`, and `power` (dBm). POST the existing device-set route with `identity`, `expectedName`, `confirm:true`, `rf` and `expectedRF`. Exactly one modem or power edit per request. The fresh self-info RF settings must match the complete expected RF settings; power is capped at 22 dBm and the reported maximum. Nominal bandwidth must fit the existing supported band (433.05–434.79, 863–870 or 902–928 MHz); supported bandwidths 62.5/125/250/500 kHz, SF7–12 and CR5–8. This is a conservative application policy, not an RF certification, a hardware band detector or region-specific compliance checker. User must verify authorized operation, antenna gain and board-specific power limits. Modem writes invalidate the old network proof before the command is sent; reconnect or reread all channel slots before releasing queued messages. Power-only writes do not change the network fingerprint. Firmware rejection or readback mismatch is never retried automatically. Real RF application/persistence after reboot must be verified independently. Commands 11 and 12 follow the [published companion protocol](https://github.com/meshcore-dev/MeshCore/wiki/Companion-Radio-Protocol/b4082efe838c8eee8464a8edf9190f93c07a4b21).

## 0.6.20 — Meshtastic local configuration

`GET /api/meshtastic/config?section=device|position|power` returns typed public fields, local node and revision. `POST /api/meshtastic/config/set` accepts `local`, `section`, `revision`, `confirm` and a `changes` object with allowlisted integer values (0/1 booleans). Live read and correlated ACK/readback required; no retry on ambiguous write. Device node info interval, double tap, GPS triple-click shortcut and LED heartbeat; position interval, smart broadcast and GPS interval; power shutdown delay and minimum wake are editable. Role, rebroadcast mode, position flags, GPS mode, fixed position and sleep mode are diagnostic only. Unknown wire fields are preserved in the outgoing config. Numeric ranges are conservative app constraints, not complete firmware compatibility. Wire references: https://github.com/meshtastic/protobufs/blob/master/meshtastic/config.proto and https://github.com/meshtastic/protobufs/blob/master/meshtastic/admin.proto. Simulator tests are not firmware verification.


## 0.6.21 — Meshtastic settings writes: direct or transactional (planned per edit)

Every Meshtastic settings write — the generic section API and the older display and `config` routes — first reads the section (session passkey, local node number, revision, expected values), applies the changes and then **plans** the write on the server from the live settings and the firmware v2.7.26 table (`internal/protocol/meshtastic/reboot.go`, each row cited to `AdminModule.cpp`):

| Strategy | When | Sequence | Needs |
|---|---|---|---|
| `direct` | the section never reboots (channels, `config.security`, `module.statusmessage`), or none of the section's reboot fields changes | `set_*` → routing ACK → immediate readback in the same session | `confirm` |
| `transaction` | the set would reboot anyway: position, network, bluetooth, every module except statusmessage, owner name/licence/unmessagable changes, or a changed reboot field (device: role, rebroadcast_mode, GPIOs; power: sleep/wake/shutdown/power-saving/INA; display: screen_on_secs, flip_screen, oled, displaymode; lora: preset, region, modem, power, frequency, channel_num, boosted gain) | `begin_edit_settings` → `set_*` → `commit_edit_settings` → reboot → hub reconnect → readback | `confirm`, `confirmReboot`, automatic reconnect |

Firmware facts behind this: a set saves immediately and reboots only per the table; `commit_edit_settings` always turns Bluetooth off and reboots after 7 s (`AdminModule.cpp:335-339`, `1364-1374`, `AdminModule.h:44`). A changed owner name reboots too: `handleSetOwner` marks a non-empty long or short name that differs, a licence change or an unmessagable change as changed and then calls `saveChanges` with its default reboot (`AdminModule.cpp:597-630`).

`POST /api/meshtastic/section/plan` takes the same body as a write (`local`, `section`, `changes`; no confirmation) and returns `{section, strategy, reboot, rebootFields, bluetoothDropOnSet, reason, requiresConfirmReboot, autoReconnect}`, so the UI asks for reboot confirmation only when it applies. It is a POST because a change set may contain a PSK. The write always recomputes the plan; a client cannot supply one.

Results: `{section, status:"verified", rebooted, plan, before, after}`. A direct write is verified in the same session. A transactional write returns only after the radio disconnected, the hub reconnected it, it reported a higher `reboot_count` and a fresh read matched. If it does not come back within 90 s, the error starts with `written, unverified: radio rebooting/unreachable`; nothing is retried. A rebooting write without `confirmReboot`, or on a connection without automatic reconnect, is refused before anything is sent. mqtt and serial module writes are refused over Bluetooth (firmware turns Bluetooth off on those sets even inside a transaction, `AdminModule.cpp:934`, `947`).

Interrupted transactions: only `commit_edit_settings` or a restart closes a firmware edit transaction (`AdminModule.cpp:330-339`; nothing else writes `hasOpenEditTransaction`, and a disconnect does not clear it). If the set after `begin` is rejected, MeshBridge sends the already confirmed commit, which closes the transaction and restarts the radio without changes. If `begin` or the set goes unanswered, or the commit is rejected, all settings writes to that radio are blocked (reads still work) until it reports a higher reboot count, because direct writes inside an open transaction would be neither saved nor applied.

### Routes

| Route | Body / query | Response |
|---|---|---|
| `GET /api/meshtastic/sections` | — | `[{id, access, note, firmware:{section, rebootWithoutTransaction, rebootFields, bluetoothDropOnSet, rebootOnCommit}}]`. Firmware source references are not part of any response (they are kept in the Go tables for the generated docs; `TestUserFacingTextHasNoDeveloperReferences` enforces this) |
| `GET /api/meshtastic/section?section=<id>[&secrets=1]` | ids: `config.*`, `module.*`, `channel.0`–`channel.7`, `owner` | `{local, revision, section, fields:[{path, type, access, secret, redacted, set, value}], unknownFields, firmware}`; secrets redacted unless `secrets=1` |
| `GET /api/meshtastic/channels[?secrets=1]` | — | array of 8 section reads |
| `POST /api/meshtastic/section/plan` | `{local, section, changes}` | plan (above) |
| `POST /api/meshtastic/section/set` | `{local, section, revision, expected:{path:value}, changes:{path:value}, confirm, confirmReboot, allowSecrets}` | `{section, status, rebooted, plan, before, after}` (redacted) |
| `GET/POST /api/meshtastic/display[/set]`, `GET/POST /api/meshtastic/config[/set]` | as before; `confirmReboot` only when the plan reboots | as before, after verification |

Field metadata: every field in `GET /api/meshtastic/section` and in each entry of `GET /api/meshtastic/sections` (`fields`) carries `{path, type, access, secret, note}` plus, for editable fields, `min`/`max` (integers; `zeroDefault` when 0 means firmware default, `extra` for further accepted values such as 4294967295 for an always-on screen), `minBytes`/`maxBytes` (strings and bytes; `lengths` when only exact lengths are valid, e.g. a PSK of 0, 1, 16 or 32 bytes), `printableAscii`, `notBlank`, and for enums `options: [{name, number, deprecated, allowed}]` in schema order (`allowed: false` for deprecated values and values MeshBridge policy excludes, e.g. LITE_*/NARROW_* presets). The metadata is generated from the same rule data the edit validation uses (`internal/protocol/meshtastic/metadata.go`), and a test checks every editable field at its edges. Cross-field checks (preset needs use_preset, FIXED_PIN needs a PIN, channel role rules, Wi-Fi SSID) are enforced on write only.

`expected` must hold the current value of every changed non-secret field (stale protection); secret fields (channel PSK, Wi-Fi passphrase, MQTT password, Bluetooth PIN) are written only with `allowSecrets: true`. Bytes are base64, enums are names (numbers accepted), integers must be integral. Field paths, bounds and editability are in `docs/MESHTASTIC-CONFIG-MATRIX.md` (125 editable fields in 0.6.21; 133 in 0.8, see below). Owner names: `section: "owner"`, fields `long_name` (1–39 bytes) and `short_name` (1–4 bytes); firmware rejects whitespace-only names. Writes are long routes (`webapp.LongRoutes`, 160 s bound). The simulator reproduces the table, commit reboots, PhoneAPI resynchronisation, open transactions and the passkey rule (checked only for remote requests); it is not firmware validation.

## 0.8 — Meshtastic radio administration (session layer)

Full API, inputs, risk classes and result/error semantics: [MESHTASTIC-ADMIN.md](MESHTASTIC-ADMIN.md). Generated inventory: [MESHTASTIC-CONFIG-MATRIX.md](MESHTASTIC-CONFIG-MATRIX.md) ("AdminMessage coverage", "Maintenance operations", "LoRa regions").

- **Firmware gating.** Writes and maintenance commands are refused unless the radio reported firmware 2.7.26 (the validated range, `mt.ValidatedFirmware()`) in the current session; reads keep working. `MeshtasticDeviceState()` reports the range, the reported version and the decision.
- **Regional LoRa.** `config.lora` `region`, `tx_power`, `channel_num`, `use_preset` and the custom `bandwidth`/`spread_factor`/`coding_rate` are editable, validated against the firmware v2.7.26 region table (pinned by test to RadioInterface.cpp) and the firmware's accepted values. These checks mirror firmware limits; they are not regulatory certification. Setting the region from `UNSET` (first run) reboots the radio, enables transmit and applies the region's power limit. `override_frequency`, `override_duty_cycle`, `frequency_offset` and licensed (ham) mode stay unsupported. Every LoRa edit writes the values firmware derives (coding-rate clamp, preset bandwidth/SF, applied power), so the readback matches.
- **Lists.** `config.lora.ignore_incoming` (≤ 3 node numbers) is editable as a whole list (`maxItems`, `unique` in the field metadata; `values` lists the only accepted integers where set).
- **Permanent exclusions.** `module.remote_hardware.available_pins`, `config.device_ui`, `module.traffic_management`, `module.tak` — firmware rationale in the matrix.
- **Maintenance operations.** reboot and shutdown (disruptive); factory reset of configuration or of the whole device, node database reset (destructive); remove/favourite/ignore a node and set/remove the fixed position (write). Each is verified by readback (after the restart where firmware restarts); shutdown ends the session and must not be reconnected automatically; a factory reset is treated as a new device.
- **Remote nodes.** Read sections of, write sections to and reboot another node over the mesh with PKI admin: explicit node number and confirmed public key, remote firmware gate, strand-risk acknowledgement for RF/channel/security/power changes, one attempt per request, verification by a second read, `ErrUnverified` without an answer; passkeys never leave the session.
- **Session end.** A deliberate end of a Meshtastic session sends one `ToRadio.disconnect` so the firmware releases its API client; another application connected to the same radio can still take admin replies (timeouts then say so).

## 0.8 — MeshCore device maintenance (protocol and session layers)

Local maintenance for the MeshCore companion, exposed as Go APIs on the session manager (routes and UI are integrated separately; contract in `docs/MESHCORE-ADMIN.md`):

- **Reboot** (`CoreReboot`, disruptive): requires the radio identity and `confirm`. The companion restarts without a reply and the session ends; after reconnecting, `CoreCheckReconnect` requires the same public key.
- **Factory reset** (`CoreFactoryReset`, destructive): also requires `acceptDataLoss`. The companion erases its filesystem (identity, settings, contacts, channels) and reboots with a new identity. The session ends and the next one reports `fresh: true`; nothing is restored automatically. Export the identity key first to keep the identity.
- **Identity key** (`CoreExportIdentityKey`, `CoreImportIdentityKey`): export returns an opaque key that can only be sealed with a passphrase; import (destructive, `acceptIdentityReplace`) is verified by re-reading the public key and ends the session.
- **BLE pairing PIN** (`CoreSetDevicePIN`, write): six digits 100000-999999, or the build default. Stored now, used from the next boot, verified without ever being returned.
- **Remote nodes** (admin session): `CoreRemoteReboot` (disruptive, strand-risk acknowledgement, unverified by nature) and `CoreRemoteClearStats` (repeaters and room servers).

RF checks are firmware-limit checks against the pinned firmware plus a conservative band table, not regulatory certification; see "Regional RF limits" in `docs/MESHCORE-COMMANDS.md`. From 0.8 a modem change is refused before sending when client repeat is on and the new frequency is not an allowed repeat frequency, and the device policy (command 38) is no longer sent to companions below protocol v4, which do not implement it.

## Simulated Meshtastic radio (test target for QA)

`kind: "simulator", protocol: "meshtastic"` connects to `internal/protocol/meshtastic/simulator.go`. A non-empty `address` selects a persistent simulated radio (settings survive reconnects); an empty address gives a fresh one. It is deterministic: every response is triggered by a client action, never by wall-clock randomness. It is not firmware validation.

| Node | ID | Behaviour |
|---|---|---|
| Simulated Heltec (local) | `!12345678` | firmware 2.7.26.54e0d8d-sim, HELTEC_V3; channel 0 "Demo" (one-byte key) |
| Demo peer | `!87654321` | reachable; position reported in sync |
| Chatty peer | `!13572468` | reachable; talks on channels and sends unsolicited direct messages |
| Offline node | `!0badc0de` | listed in the node database but unreachable |
| Distant node | `!0d15ea5e` | reported 3 hops away; relays are heard but it never acknowledges |

Text traffic, following firmware v2.7.26 semantics (`src/mesh/ReliableRouter.cpp`, `NextHopRouter.cpp`, `MeshModule.cpp`):

| Client sends | Simulator answers, in order |
|---|---|
| direct text to Demo peer or Chatty peer (MeshBridge sets `want_ack`) | ROUTING_APP `Routing{error_reason: NONE}` from the destination, `request_id` = packet id, same channel (destination ACK, ReliableRouter.cpp:96-111, packet built by MeshModule.cpp:48-74); then direct text `Echo: <text>` from that node |
| direct text to Distant node | ROUTING_APP `Routing{error_reason: NONE}` from the **local** node (implicit ACK: the sender heard a relay rebroadcast, ReliableRouter.cpp:54-57); no destination ACK, no echo |
| direct text to a node that is not in the node database | ROUTING_APP `Routing{error_reason: PKI_SEND_FAIL_PUBLIC_KEY}` (39) from the local node: without the recipient's key firmware refuses to send (`src/mesh/Router.cpp:660-665`) |
| direct text to Offline node | ROUTING_APP `Routing{error_reason: MAX_RETRANSMIT}` (5) from the local node, `request_id` = packet id (sent after NUM_RELIABLE_RETX = 3 attempts fail, NextHopRouter.cpp:280-285, NextHopRouter.h:93); no echo |
| channel (broadcast) text on channel c | no ACK (broadcasts are not acknowledged); direct text `Echo: <text>` from Demo peer; channel text `Chatty peer heard: <text>` from Chatty peer to `!ffffffff` on channel c |
| every 4th text on one connection (`SimUnsolicitedEvery`) | additionally a direct text `Unsolicited #n from Chatty peer` |

Reply packet ids are the request id + 1 (echo), + 2 (channel text) and + 3 (unsolicited).

Delivery labels for outgoing direct messages (session and persisted history use the same strings; `internal/session/meshtastic_delivery.go`):

| Routing packet for the message | Label |
|---|---|
| none yet (including every broadcast) | `submitted to transport`, in the session and in history. Both live sends and outbox releases go through `dispatchLocked`, where the driver reports this status before `chat.Store.Finish` runs. `submitted; delivery unconfirmed` is written by `Finish` only as a fallback when a send returns without any driver status; it is never a delivery claim either. |
| error_reason NONE from the destination node | `acknowledged by destination` — delivery confirmed |
| error_reason NONE from the local node or another relay | `relayed (implicit acknowledgment; delivery unconfirmed)` |
| error_reason ≠ NONE | `routing failed: <name>` from the pinned schema, e.g. `routing failed: MAX_RETRANSMIT`; undefined codes `routing failed: unknown error code <n>` |

Transitions: a destination ACK is final (later implicit ACKs or errors never change it) and also replaces an implicit ACK or an earlier failure (it proves delivery); an implicit ACK never upgrades to delivered and never hides a failure; a failure replaces a pending or implicit state; the first failure is kept. Broadcasts are never acknowledged and keep their submitted label. Settings administration, reboots after commit and the passkey rule are described above. The simulator also models the maintenance commands, the node database, firmware LoRa normalisation, `SimOptions.Firmware` (reported version), `SimOptions.Factory` (start in factory state) and API clients (`OpenClient`): a client that drops without `ToRadio.disconnect` keeps draining mesh packets meant for a different client for `APIClientTimeout` (15 min).
