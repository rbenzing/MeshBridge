# MeshCore administration for integrators (0.8 `radio-administration`)

This is the contract for exposing the 0.8 MeshCore operations through the hub, HTTP routes and the approval layer. The protocol layer (`internal/protocol/meshcore`) and the session wrappers (`internal/session/meshcore_maintenance.go`) are implemented and tested against the simulator. **Nothing here has been run against a physical radio**; `meshcore-hardware` stays blocked until it is. No route, hub function or UI exists for these operations yet.

Firmware citations are `examples/companion_radio/MyMesh.cpp` at the pin (`a2921870`, companion-v1.19.0, `FIRMWARE_VER_CODE` 14) unless a file is named. The full command matrix, version gates and excluded commands are in `docs/MESHCORE-COMMANDS.md`.

## Common contract

Every operation below:

- runs on the single session worker (`Client.run`/`runOp`), serialized with messaging and every other command, one outstanding request, no retransmission;
- is gated by `Capabilities()` (version code from DEVICE_INFO; firmware above the pin gets nothing) and by the write guard in `Client.write`, which refuses any command the matrix does not mark `implemented`;
- rereads `SELF_INFO` and requires the caller's `Identity` (the radio's public key, hex) before sending anything;
- requires explicit confirmation inputs (below); a missing input is refused before any radio traffic;
- returns a JSON-serializable result the integrator can record in an audit receipt. Results and errors never contain a PIN, password or private key.

Risk classes (`meshcore.RiskClass`) and required inputs, also available at run time from `meshcore.AdminOperations()`:

| Operation (`Op*`) | Command | Risk | Required inputs |
|---|---|---|---|
| `reboot` | 19 | `disruptive` | `identity`, `confirm` |
| `factory-reset` | 51 | `destructive` | `identity`, `confirm`, `acceptDataLoss` |
| `identity-export` | 23 | `secret` | `identity`, `confirm` |
| `identity-import` | 24 | `destructive` | `identity`, `key`, `confirm`, `acceptIdentityReplace` |
| `device-pin` | 37 | `write` | `identity`, `pin` or `resetToDefault`, `confirm` |
| `remote-reboot` | 2 (CLI_DATA) | `disruptive` | `identity`, `key`, admin session, `confirm`, `acceptStrandRisk` |
| `remote-clear-stats` | 2 (CLI_DATA) | `write` | `identity`, `key`, admin session, `confirm` |

The approval package should map `destructive` to the typed acknowledgement and pass `confirm` plus the operation's acknowledgement flag only after the operator approved it. The protocol layer checks its own inputs regardless.

Errors:

| Error | Meaning | Session |
|---|---|---|
| validation / "explicit confirmation required" / "requires confirm and …" | refused before any traffic | unchanged |
| "radio identity changed; refresh before editing" | the radio is not the one the operator saw | unchanged |
| "… requires companion protocol vX-v14" / "… not validated for this companion protocol version" | capability gate | unchanged |
| "radio rejected … (detail)" | RESP_CODE_ERR; nothing changed | unchanged |
| "this firmware build disables private key export/import" | RESP_CODE_DISABLED (build without `ENABLE_PRIVATE_KEY_EXPORT`/`IMPORT`, `platformio.ini:32-33`) | unchanged |
| "MeshCore response timeout; reconnect …", "operation outcome uncertain; reconnect and verify" | reply stream untrusted | ended |
| "operation interrupted; refresh before retrying" | the session closed during the operation | ended |

`MeshCore not connected` / `MeshCore not synchronized` come from the session wrapper when no ready client exists.

## Capability gates

`Capabilities` gained `reboot`, `factoryReset`, `identityExport`, `identityImport` and `devicePin` (JSON names). They are derived from the matrix's `Enabled` column:

| Gate | Enabled from | Why |
|---|---|---|
| `reboot` | v3 | CMD_REBOOT with the `"reboot"` magic is unchanged since companion-v1.0.0a |
| `identityExport` | v3 | 65-byte reply unchanged since v1.0.0a |
| `devicePin` | v3 | Range check in firmware only from companion-v1.6.0; MeshBridge always validates |
| `factoryReset` | v7 | First in companion-v1.7.3, the first code-7 release |
| `identityImport` | v8 | Contacts' shared secrets are reloaded after import only from companion-v1.8.0 (code 7 also covers v1.7.3-v1.7.4) |

`RemoteCapabilities` gained `reboot` (any admin CLI session: repeater, room server, sensor) and `clearStats` (repeater and room server only).

## Local reboot

```go
func (m *session.Manager) CoreReboot(r meshcore.RebootRequest) (meshcore.MaintenanceResult, error)
func (c *meshcore.Client) Reboot(r meshcore.RebootRequest) (meshcore.MaintenanceResult, error)

type RebootRequest struct {
	Identity string `json:"identity"`
	Confirm  bool   `json:"confirm"`
}
```

Firmware: `[19, "reboot"]` (1503-1507). Pending contact changes are saved, then `board.reboot()` restarts the MCU (`esp_restart()` on ESP32, `src/helpers/ESP32Board.h:162-164`; `NVIC_SystemReset()` on nRF52, `src/helpers/NRF52Board.h:54`). No reply is sent; a missing magic gets `ERR_CODE_UNSUPPORTED_CMD` (2050-2052).

MeshBridge sends the command, then watches the link for 2 s. Outcomes:

| Observation | Result |
|---|---|
| link dropped (native USB re-enumerates, BLE disconnects) | `sent: true, linkDropped: true, sessionEnded: true`, no error |
| silence (a USB-UART bridge keeps the port open) | `sent: true, linkDropped: false, sessionEnded: true`, no error |
| RESP_CODE_ERR | error "radio rejected reboot", session unchanged |
| other reply | error, session ended |
| write failed | error "reboot command may not have been delivered", session ended |

`verified` is always false: a restarting radio cannot confirm. The session always ends (`Snapshot.error` says why). The result's `reconnect` is `{operation: "reboot", identity: <key>}`.

## Factory reset

```go
func (m *session.Manager) CoreFactoryReset(r meshcore.FactoryResetRequest) (meshcore.MaintenanceResult, error)

type FactoryResetRequest struct {
	Identity       string `json:"identity"`
	Confirm        bool   `json:"confirm"`
	AcceptDataLoss bool   `json:"acceptDataLoss"`
}
```

Firmware: `[51, "reset"]` (1956-1968). From companion-v1.12.0 every host interface is disabled first (`MultiSerialInterface::disable`, `src/helpers/MultiSerialInterface.h:103-111`; `writeFrame` then drops every frame, 160-164), so nothing reaches the host. `DataStore::formatFileSystem` (`DataStore.cpp:166-182`) formats the whole filesystem (identity `_main`, `DataStore.cpp:188-190`; preferences, contacts, channels; on ESP32 it also erases NVS with `nvs_flash_erase`), writes OK into the disabled interface, waits 1 s and reboots. On the next boot the radio creates a **new random identity** (935-943), the default name (the first four public key bytes in upper-case hex, 945-953), build-default settings and only the public channel (991). Firmware v7 to companion-v1.11.0 does not disable the interfaces: it replies OK (then reboots) or ERR 5 if formatting failed (no reboot). If formatting fails on current firmware, the radio stays up with its interfaces disabled: it is unreachable until power-cycled.

MeshBridge discards the network proof and remote logins, sends the command and watches the link for 15 s (a flash format can be slow):

| Observation | Result |
|---|---|
| silence or link dropped | `sent: true, acknowledged: false, sessionEnded: true`, no error |
| OK (older firmware) | `acknowledged: true`, no error |
| ERR 1 (command not recognised) | error, nothing erased, session unchanged |
| any other ERR | error "radio rejected factory reset (…)", storage state unknown, session ended |

`reconnect` is `{operation: "factory-reset", identity: <old key>, identityMayChange: true}`. Export the identity key first if it must survive (see below).

## Reconnect check

```go
func (m *session.Manager) CoreCheckReconnect(x meshcore.ReconnectExpectation) (meshcore.ReconnectCheck, error)

type ReconnectExpectation struct {
	Operation         string `json:"operation"` // reboot, factory-reset or identity-import
	Identity          string `json:"identity"`
	IdentityMayChange bool   `json:"identityMayChange"` // true only for factory-reset
}
type ReconnectCheck struct {
	Operation, PreviousIdentity, Identity string
	IdentityChanged, Fresh                bool
}
```

After the session ends, reconnect through the normal path (`Manager.Connect`/`ConnectUsing`); `Connect` already discards a disconnected client. Then pass the result's `reconnect` to `CoreCheckReconnect` on the **new** session. It rereads `SELF_INFO` only:

- reboot and identity import: the identity must equal `identity`, else an error ("radio identity differs …; do not write until the device is identified") with `identityChanged: true`;
- factory reset: the radio must report a different identity (the firmware always creates a new random one); an unchanged identity is an error with `fresh: false`, because the erase most likely did not happen. Otherwise `fresh: true` tells the integrator to treat the radio as a new device: discard cached state and previews bound to the old identity (existing settings-backup previews already compare the public key and are bound to the session), and do not restore anything automatically.

MeshBridge performs no automatic writes on connect: the initial sync sends only DEVICE_QUERY, APP_START, GET_CHANNEL (when a network key is set), GET_CONTACTS and SYNC_NEXT_MESSAGE. The tests assert this against the matrix risk classes after every reconnect. The network proof of the new session is computed from the radio's current channels and RF settings, so a proof from before a factory reset never matches.

## Identity key export and the opaque secret

```go
func (m *session.Manager) CoreExportIdentityKey(r meshcore.IdentityExportRequest) (meshcore.IdentityKey, error)

type IdentityExportRequest struct {
	Identity string `json:"identity"`
	Confirm  bool   `json:"confirm"`
}
```

Firmware: `[23]` returns `[14, prv 64]` (1519-1524). The 64 bytes are the private half only (`LocalIdentity::writeTo`, `src/Identity.cpp:139-145`): the orlp/ed25519 expanded key (clamped scalar and hash prefix), not an RFC 8032 seed. Builds without `ENABLE_PRIVATE_KEY_EXPORT` reply RESP_CODE_DISABLED. MeshBridge requires exactly 65 bytes, derives the public key from the scalar and requires it to equal the `SELF_INFO` key before returning; the reply frame is cleared. Export does not apply the import-only prefix rule, so a radio whose key starts with 0x00/0xFF (accepted by firmware before companion-v1.12.0) can still be backed up; such a key cannot be imported into current firmware.

`meshcore.IdentityKey` is opaque:

| Surface | Behaviour |
|---|---|
| `fmt` (every verb, including `%x`, `%q`, `%#v`), `String`, `GoString`, `log` | `meshcore.IdentityKey{public:<hex> private:[redacted]}` |
| `json.Marshal`, `MarshalText`, `MarshalBinary`, `gob` | error (fails closed, even nested in a struct or map) |
| `json.Unmarshal`, `UnmarshalText` | error: a key cannot be constructed from JSON |
| `PublicKey()`, `Valid()` | the public identity it belongs to; whether it holds material |
| `Destroy()` | overwrites the secret; copies share it, so every copy becomes empty |
| `Seal(passphrase []byte) ([]byte, error)` | the only way out (below) |

Sealing: `key.Seal(passphrase)` builds the payload `"MBMCID01" || public key (32) || private key (64)`, encrypts it with `vault.SealSettings` (the `MBCFG001` envelope: PBKDF2-HMAC-SHA256, 600,000 rounds, AES-256-GCM, authenticated header) and clears the plaintext. The passphrase must be 16-1024 bytes, like the settings backup. `meshcore.OpenIdentityKey(bundle, passphrase)` reverses it and refuses bundles whose magic, length or key pair do not check out (wrong passphrase and tampering fail authentication). The sealed bytes can be stored as their own file or embedded (base64) as a field of the settings backup payload; they are double-encrypted in that case, which is harmless. Never place the unsealed key in a response, log, event, audit receipt or database row: record only `PublicKey()`.

Limits: the transport's read buffer may hold the reply bytes until it is reused, the BLE transport queues its own copies, and a passphrase given as a Go string cannot be wiped. The host-side key-pair check uses `math/big` and is not constant-time; it only validates material the operator already holds.

## Identity key import

```go
func (m *session.Manager) CoreImportIdentityKey(r meshcore.IdentityImportRequest) (meshcore.IdentityImportResult, error)

type IdentityImportRequest struct {
	Identity              string      `json:"identity"` // current public key
	Key                   IdentityKey `json:"-"`        // from OpenIdentityKey or ExportIdentityKey
	Confirm               bool        `json:"confirm"`
	AcceptIdentityReplace bool        `json:"acceptIdentityReplace"`
}
type IdentityImportResult struct {
	Risk                         RiskClass
	PreviousIdentity, Identity   string
	Verified, SessionEnded       bool
	Outcome                      string
	Reconnect                    ReconnectExpectation
	At                           time.Time
}
```

Firmware: `[24, prv 64]` (1528-1547). The public key is derived from the scalar (`src/Identity.cpp:151-159`); from companion-v1.12.0 `validatePrivateKey` rejects keys whose public key starts with 0x00 or 0xFF (78-120) with ERR 6. The identity is saved, OK is sent, and contacts are reloaded to recompute shared secrets (from companion-v1.8.0).

MeshBridge checks locally that the scalar derives the key's public key, that the scalar is below 2^255 (the firmware's ref10 `ge_scalarmult_base` requires `prv[31] <= 127`) and that the public key has no 0x00/0xFF prefix; it refuses a key equal to the current identity, rereads `SELF_INFO`, discards the network proof and remote logins, sends the key (the command buffer is cleared), and on OK rereads `SELF_INFO` without the usual "identity unchanged" rule. `verified: true` means the radio now reports exactly the key's public identity. The session always ends afterwards (its identity no longer exists); reconnect and call `CoreCheckReconnect(result.Reconnect)`. Errors after the key was sent always end the session: no reply (identity unknown; `reconnect` empty), ERR other than 1 (unsupported) or 6 (key refused), such as ERR 5 when saving failed (storage may hold part of the new identity; `reconnect` empty), a failed re-read after OK (`reconnect` set, unverified) and a readback mismatch. ERR 1/6 and RESP_CODE_DISABLED change nothing and keep the session (and its remote logins). Remote nodes that knew the previous identity treat the radio as a different node; ACL entries made for the previous identity do not apply.

Typical preservation workflow: export and seal the key; factory reset or install firmware; reconnect and `CoreCheckReconnect` (fresh); open the sealed key; import with `acceptIdentityReplace`; reconnect and `CoreCheckReconnect` (identity must match).

## BLE pairing PIN

```go
func (m *session.Manager) CoreSetDevicePIN(r meshcore.DevicePINRequest) (meshcore.DevicePINResult, error)

type DevicePINRequest struct {
	Identity       string `json:"identity"`
	PIN            string `json:"pin"` // six digits 100000-999999
	ResetToDefault bool   `json:"resetToDefault"`
	Confirm        bool   `json:"confirm"`
}
type DevicePINResult struct {
	Risk     RiskClass `json:"risk"`
	Verified bool      `json:"verified"`
	Default  bool      `json:"default"`
	Pending  string    `json:"pending"`
}
```

Firmware: `[37, pin u32 LE]` (1830-1843) accepts 0 or 100000-999999 (range checked from companion-v1.6.0; earlier releases store any value, so MeshBridge validates locally). The value is stored in preferences and used **from the next boot** (`examples/companion_radio/main.cpp:192-219`): 0 means the build's `BLE_PIN_CODE`, or a random PIN shown on the display each boot when that default is 123456 and a display exists. Builds without BLE store but never use it. A PIN the operator does not know blocks new BLE pairings; recover over USB serial. Bonds already stored may keep working (firmware bond storage was not verified).

Verification: DEVICE_INFO bytes 4-7 report the stored PIN (1053). MeshBridge compares them with the requested value in memory (constant-time), never decodes them into any structure, and clears both buffers. If the write is acknowledged but the re-read fails, the error says the PIN was accepted but not verified and the session ends. The PIN is redacted in `String`, `GoString`, `Format` (every verb) and `MarshalJSON` of the request and never appears in results, errors or events. The firmware offers no other readback; this comparison is the only verification and it never echoes the PIN.

## Remote reboot

```go
func (m *session.Manager) CoreRemoteReboot(r meshcore.RemoteRebootRequest) (meshcore.RemoteRebootResult, error)

type RemoteRebootRequest struct {
	Identity         string `json:"identity"`
	Key              string `json:"key"`
	Confirm          bool   `json:"confirm"`
	AcceptStrandRisk bool   `json:"acceptStrandRisk"`
}
type RemoteRebootResult struct {
	Key                   string
	Risk                  RiskClass // disruptive
	Dispatched, Verified  bool      // verified is always false
	Outcome               string
	StoredRadio           string    // "freq,bw,sf,cr" the node uses after restarting
	RadioMatchesCompanion bool
	SessionDropped        bool
	SentAt                time.Time
}
```

Requires a current admin session with a known firmware level (the CLI gate). MeshBridge reads `get radio` first: a pending `set radio` takes effect at this reboot, and `radioMatchesCompanion: false` means the node will come back on parameters the companion is not using (the strand risk). It then sends `reboot` once and waits one reply window (1.5 x the RESP_CODE_SENT estimate + 4 s, within 6-40 s). CommonCLI calls `board->reboot()` before any reply is formed (`src/helpers/CommonCLI.cpp:196-197`; replies are sent after `handleCommand` returns, `simple_repeater/MyMesh.cpp:873-893`), and CLI_DATA gets no acknowledgement, so silence is the expected result: `dispatched: true, verified: false`, and the local session for the node is discarded. A correlated reply means the node did not restart (error). To confirm the restart, log in again and check that `RemoteStatus.uptimeSecs` restarted. The whole operation is bounded by the 150 s remote operation wait; routes should allow at least 160 s, like the other remote routes.

## Remote statistics reset

```go
func (m *session.Manager) CoreRemoteClearStats(r meshcore.RemoteClearStatsRequest) (meshcore.RemoteClearStatsResult, error)

type RemoteClearStatsRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Confirm  bool   `json:"confirm"`
}
type RemoteClearStatsResult struct {
	Key       string    `json:"key"`
	Risk      RiskClass `json:"risk"` // write
	Confirmed bool      `json:"confirmed"`
}
```

Repeaters and room servers with an admin session. `confirmed` means the exact firmware reply `(OK - stats reset)` (`CommonCLI.cpp:281-283`). Sensors are refused: their `clearStats` is a no-op (`simple_sensor/SensorMesh.h:78`) although CommonCLI still replies OK.

## Remote commands that stay excluded

`poweroff`/`shutdown`, `erase`, `clkreboot`, `start ota` and `log erase` are permanently excluded; the rationale for each is in `docs/MESHCORE-COMMANDS.md` ("Remote maintenance").

## Simulator for integration tests

`meshcore.NewSimulatedDevice(remoteNodes bool)` returns a device whose state survives reconnects: use `ConnectUsing(ctx, spec, func(...) (transport.Link, error) { return dev.Connect(), nil })` for each connection. It has a real Ed25519 identity and key export/import enabled, records every command code (`Commands`, `ClearCommands`), counts restarts (`Reboots`) and can keep the link open but silent after a reboot (`SetSilentReboot`). The default `meshcore.Simulate()` models a build without key export/import. `internal/session/meshcore_maintenance_test.go` is a complete example of the reboot, factory reset, export-seal-import and remote flows through the session API.

## Not verified

- No physical radio has run any of these operations. Timing (flash format duration, link behaviour on each board and transport), BLE bond behaviour after a PIN change and remote reboot on real repeaters are unverified.
- The simulator models the pinned firmware from source reading; it shares MeshBridge's public key derivation code, which is tested independently against `crypto/ed25519`.
