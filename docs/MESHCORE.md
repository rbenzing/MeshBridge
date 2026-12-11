# MeshCore companion integration

MeshBridge targets the serial companion protocol from v3 up to the pinned `FIRMWARE_VER_CODE` 14 (companion-v1.19.0, commit `a2921870`). See `docs/MESHCORE-COMMANDS.md` for the command matrix, the per-command line citations and how the version gates were derived. Newer firmware is not probed: its administration capabilities are disabled.

## Framing and the session worker

- USB direction markers differ between host and device. Frames use little-endian lengths and a bounded payload of 176 bytes; older firmware uses 172.
- One worker owns the command sequence and keeps one outstanding request at a time. Messaging and every administrative operation are serialized through it.
- The worker separates push events from replies. It disconnects on an unexpected reply or a transport timeout, so a late reply is never attributed to a later request.

## Contacts and messages

- Full contact keys are retained, with six-byte prefix collision checks before sending.
- Contact positions are advertised data, not proof of direct RF reachability.
- Public key prefixes in received messages are not assumed to be globally unique.
- The message queue is bounded in app memory. Firmware queue retrieval can be destructive, so persistent storage remains a critical future milestone.

## ACK correlation

PUSH_CODE_SEND_CONFIRMED is matched by ACK tag in bounded tables:

| Case | Result |
|---|---|
| Confirmation arrives before RESP_CODE_SENT | Buffered, then matched when the send is confirmed |
| Duplicate confirmation | Ignored |
| No confirmation within the bounded deadline | Message marked `ACK timeout` |
| Confirmation after the timeout | Status becomes `mesh acknowledged after ACK timeout` |
| Unknown tag | Expires without being attributed to any message |

Counters are reported in the MeshCore snapshot as `acks`.

## Secrets

- The BLE PIN in RESP_CODE_DEVICE_INFO is never decoded. `SetDevicePIN` (0.8) verifies a PIN write by comparing those bytes with the requested value in memory, then clears them; the PIN is never returned, logged or retained.
- Private keys (0.8) leave the protocol layer only inside the opaque `IdentityKey`, which cannot be marshalled, printed or logged and is persisted only through `IdentityKey.Seal` (the `vault.SealSettings` envelope). Signing (commands 33-35) stays excluded.
- Factory reset and reboot (0.8) end the session; the next session re-verifies the identity (`CheckReconnect`).
- Remote login passwords are held only for the request. The protocol layer, HTTP handler, bridge and BLE queue clear the byte buffers they own. A Go string supplied by a caller cannot be wiped.
- Remote CLI replies are never stored as chat history.

## Local administration API

All routes are under `/api/` and are also available through the in-process bridge.

- **Reads use GET.** Writes are POST bodies carrying `identity`, `confirm` and the expected current value.
- **Write checks.** The protocol client rereads the radio identity and the current value before every write. It rejects stale or wrong-radio requests and verifies the result by readback.

| Route | Request | Response |
|---|---|---|
| `GET meshcore/capabilities` | — | `Capabilities` (version gates) |
| `GET meshcore/tuning` | — | `{rxDelayBaseMilli, airtimeFactorMilli}` |
| `POST meshcore/tuning/set` | `{identity, expected, tuning, confirm}` | Tuning |
| `GET meshcore/autoadd` | — | `{flags, maxHops?}` |
| `POST meshcore/autoadd/set` | `{identity, expected, config, confirm}` | AutoAddConfig |
| `GET meshcore/customvars` | — | `[{name, value}]` |
| `POST meshcore/customvars/set` | `{identity, name, expected, value, confirm}` | `[{name, value}]` |
| `GET meshcore/radio-options` | — | `{clientRepeat?, pathHashMode?, repeatFrequencies}` |
| `POST meshcore/radio-options/set` | `{identity, clientRepeat, expectedClientRepeat}` or `{identity, pathHashMode, expectedPathHashMode}`, plus `confirm` | RadioOptions |
| `GET meshcore/diagnostics` | — | `{batteryMV, storageUsedKB?, storageTotalKB?, core?, radio?, packets?}` |
| `GET meshcore/telemetry` | — | `{records:[{channel, type, name, values}], undecoded}`: the companion's own sensors (v6+); may include GPS |
| `POST meshcore/advert` | `{identity, flood, confirm}` | `{ok}` |
| `GET meshcore/contact?key=` | — | `{contact, advertPath?}` |
| `POST meshcore/contact/operation` | `{identity, key, action: "reset-path" \| "share", confirm}` | ContactDetail |
| `GET meshcore/contact/export?identity=&key=` | — | `{advert}` (hex; an empty key exports this radio) |

## Maintenance and identity (0.8)

Go API only; routes and UI are integrated separately. See `docs/MESHCORE-ADMIN.md` for signatures, inputs, risk classes, results and error semantics.

| Operation | Protocol / session API | Risk | Effect |
|---|---|---|---|
| Reboot | `Reboot` / `CoreReboot` | disruptive | `[19, "reboot"]`, no reply; session ends; reconnect must report the same identity |
| Factory reset | `FactoryReset` / `CoreFactoryReset` | destructive | `[51, "reset"]` erases the filesystem; session ends; the radio returns with a new identity and is treated as new |
| Reconnect check | `CheckReconnect` / `CoreCheckReconnect` | read | Rereads SELF_INFO on the new session and applies the operation's identity rule |
| Identity export | `ExportIdentityKey` / `CoreExportIdentityKey` | secret | `[23]` returns the private key as an opaque `IdentityKey`, checked against SELF_INFO |
| Identity import | `ImportIdentityKey` / `CoreImportIdentityKey` | destructive | `[24, prv]`; verified by SELF_INFO; network proof and remote logins discarded; session ends |
| BLE PIN | `SetDevicePIN` / `CoreSetDevicePIN` | write | `[37, pin]`; applies from the next boot; never echoed |
| Remote reboot | `RemoteReboot` / `CoreRemoteReboot` | disruptive | One `reboot` CLI line; unverified by nature |
| Remote statistics reset | `RemoteClearStats` / `CoreRemoteClearStats` | write | `clear stats`, repeaters and room servers |

## Remote administration API

Remote routes act on a saved repeater, room server or sensor. The contact's advertised type is reread before every operation.

| Route | Request | Response |
|---|---|---|
| `GET meshcore/remote/capabilities?key=` | — | `{key, role, login, status, telemetry, cli, logout, reason, session?}` |
| `GET meshcore/remote/sessions` | — | `[RemoteSession]` (never includes the password) |
| `GET meshcore/remote/settings` | — | CLI allowlist `[{name, roles, writable, kind, options, min, max, step, zeroAllowed, source}]` |
| `POST meshcore/remote/login` | `{identity, key, password (0-15 bytes), confirm}` | `{key, name, role, admin, accessLevel, permissions?, firmwareLevel?, serverTime?, legacy, loggedInAt}` |
| `POST meshcore/remote/logout` | `{identity, key}` | `{ok}` |
| `POST meshcore/remote/status` | `{identity, key}` | RemoteStatus |
| `POST meshcore/remote/telemetry` | `{identity, key}` | `{records:[{channel, type, name, values}], undecoded}` |
| `POST meshcore/remote/get` | `{identity, key, name}` | `{key, name, value}` |
| `POST meshcore/remote/set` | `{identity, key, name, expected, value, confirm, acceptStrandRisk?}` | `{key, name, value, pending?}`. Settings marked `strandRisk` (`radio`, `tx`) are refused unless `acceptStrandRisk` is true. `pending` explains a deferred effect: `radio` applies at the node's next reboot. |
| `POST meshcore/remote/password` | `{identity, key, kind: "admin" \| "guest" \| "read-only", password, confirm}` | `{ok}`. Requires a current admin session. The password is never returned or read back. |

Timeouts:

- `remote/login`, `remote/status`, `remote/telemetry`, `remote/get`, `remote/set` and `remote/password` wait for a reply relayed from the mesh. Each is bounded at 160 s: the handler sets its own write deadline, and the bridge allows 165 s.
- Every other route keeps its existing timeout (bridge: 30 s).
- On a route timeout the outcome is uncertain. Refresh before retrying.

## Simulator

The simulator is a synthetic companion reporting `FIRMWARE_VER_CODE` 14, with fixed keys: each key is one byte repeated 32 times. It answers every implemented command with the pinned layouts. It is not a substitute for firmware interoperability tests.

**Connection:** The `simulator` transport (`meshcore.Simulate()`) saves these chat contacts (role 1), listed in key order:

| Contact | Key (byte ×32) | Behaviour on a direct message |
|---|---|---|
| Demo peer | `22` | Normal ACK right after RESP_CODE_SENT (`mesh acknowledged`). A channel send gets one `Demo channel reply` on channel 0. |
| Sim no-ACK | `a1` | Never pushes PUSH_CODE_SEND_CONFIRMED, like an unreachable recipient. Shows `ACK timeout; delivery unconfirmed` after the 10 s minimum deadline plus up to one 2 s tick (about 10–12 s). `acks.timedOut` +1. |
| Sim late-ACK | `a2` | Pushes the ACK 15 s after RESP_CODE_SENT. Shows the timeout label first (about 10–12 s), then `mesh acknowledged after ACK timeout`. `acks.timedOut` +1 and `acks.late` +1. |
| Sim duplicate-ACK | `a3` | Pushes the same ACK tag twice. Shows `mesh acknowledged` once; the second push is counted in `acks.duplicate` and never credited to another message. Firmware basis: two expected-ACK table entries holding one tag, each cleared on its own match (MyMesh.cpp:411-421). |
| Sim DM reply | `a4` | Normal ACK, then queues an incoming direct message `Reply: <your text>` from this contact (RESP_CODE_CONTACT_MSG_RECV_V3 with PUSH_CODE_MSG_WAITING, MyMesh.cpp:427-460). |

**Pending advert:** Demo pending (key `33`) is offered once manual contact approval is enabled.

**Remote nodes:** The default simulator has no repeater, room server or sensor contacts; the desktop smoke relies on this. `meshcore.SimulateWithRemoteNodes()`, used by Go integration tests, adds these on top of the contacts above:

| Node | Key (byte ×32) | Behaviour |
|---|---|---|
| Sim repeater | `44` | Firmware level 2; full status, telemetry and CLI |
| Sim room | `55` | Firmware level 1 |
| Sim sensor | `66` | Login, telemetry and CLI; status has no firmware reply |
| Sim legacy | `77` | Repeater with an 8-byte legacy login reply |
| Sim silent | `88` | Repeater that never answers (remote timeout) |
| Sim unknown | `99` | Type 9, so all remote capabilities are disabled |

The simulated passwords are `sim-admin` (admin) and `sim-guest`. A read-only password is unset until one is set through `remote/password`. The simulated nodes also emulate `set lat/lon/tx/radio` and the password commands. In both simulators, `GET meshcore/telemetry` returns 4.12 V and 21.5 °C.

**Persistent device (0.8):** `meshcore.NewSimulatedDevice(remoteNodes)` keeps its state across `Connect()` calls and models reboot, factory reset, key export/import and the BLE PIN with a real Ed25519 identity. The default simulator answers key export/import with RESP_CODE_DISABLED, like a build without `ENABLE_PRIVATE_KEY_EXPORT`/`IMPORT`.

## Limits

- Hardware interoperability is unverified. Test fixtures are synthetic, not captures from hardware.

References:
- https://docs.meshcore.io/companion_protocol/
- https://github.com/meshcore-dev/MeshCore/blob/a2921870ce519bc05db29e1a8aa6d717ba19624c/docs/companion_protocol.md
- https://github.com/meshcore-dev/MeshCore/issues/3022 (frame size change context)
- `docs/MESHCORE-COMMANDS.md`, `third_party/meshcore/PROVENANCE`
