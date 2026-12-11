# Meshtastic administration API (session layer)

For the integrator who exposes these operations through the radio hub and
HTTP routes. Everything here is in `internal/session` (package `session`,
`mt` = `internal/protocol/meshtastic`). Firmware facts are from firmware
v2.7.26.54e0d8d (commit `54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb`) and the
pinned schema (protobufs v2.7.26, `da60cee`); citations are `file:line` in
that firmware revision. The generated inventory of every `AdminMessage`
variant, every maintenance operation and the region table is in
[MESHTASTIC-CONFIG-MATRIX.md](MESHTASTIC-CONFIG-MATRIX.md).

Nothing here has been run against a physical radio. All behaviour is
verified against `mt.SimDevice`, which models the cited firmware code; it is
not independent firmware validation.

## Common contract

Every write and maintenance operation:

1. is refused unless the radio reported a firmware version in the validated
   range during the current session (`mt.ValidatedFirmware()`, today exactly
   2.7.26; reads keep working, see "Firmware gating");
2. needs the operator's node number (`Local`) to match the connected radio,
   `Confirm = true`, and a revision from a fresh read in this session
   (revisions change on every reconnect, resynchronisation and restart);
3. for `disruptive` and `destructive` operations also needs
   `Acknowledge` equal to the risk class (the hub adds its single-use
   approval and typed acknowledgement on top);
4. runs as the only admin exchange in flight, with a bounded timeout
   (5 s per local request) and no retransmission;
5. is verified by reading back (after the restart when the firmware
   restarts); when the outcome cannot be determined the error wraps
   `session.ErrUnverified` (`errors.Is(err, session.ErrUnverified)`): the
   command may have taken effect, so read the state before retrying;
6. a definitive firmware rejection (routing NAK) is reported as
   `not executed: …` / `not written: …` and changed nothing;
7. discards network proofs before any change of RF or channel identity
   (LoRa and channel writes, factory resets).

Risk classes (`mt.Risk`): `read`, `write` (settings, node database; the
radio keeps running), `disruptive` (reboot, shutdown), `destructive`
(factory resets, node database reset).

Secrets (PSKs, private and admin keys, Wi-Fi/MQTT passwords, the session
passkey) never appear in results or errors. Fixed-position coordinates are
not included in results and `mt.FixedPosition` does not print them.

## Firmware gating

```go
func (m *Manager) MeshtasticDeviceState() (MeshtasticDeviceState, error)
type MeshtasticDeviceState struct {
    Local       uint32
    Firmware    string             // DeviceMetadata.firmware_version of this session ("" if not reported)
    Model       string
    RebootCount uint32
    Support     mt.FirmwareSupport // {Reported, Range{Min, Max, Citation}, InRange, Reason}
    Revision    string             // binds MeshtasticCommand
    Operations  []mt.OperationInfo // capability records (risk, restart, effect, verification, citation)
    Regions     []mt.RegionInfo    // firmware region table
}
```

`Support.InRange` is false when the firmware is outside the range, the
version cannot be parsed, or the radio has not reported it in this session;
`Support.Reason` is the user-facing explanation. Every write path
(`WriteMeshtastic`, the legacy display/config writes, `MeshtasticOperation`)
returns that reason as its error. Rationale: every firmware behaviour
MeshBridge relies on for writes was read from 2.7.26 only, and AGENTS.md
forbids probing unknown firmware with write commands. Widening the range
requires auditing the firmware diff first (`internal/protocol/meshtastic/firmware.go`).

## Settings writes (unchanged API, new fields)

`MeshtasticSection`, `PlanMeshtastic`, `WriteMeshtastic`,
`AwaitMeshtasticReboot`, `VerifyMeshtastic` and `EditMeshtastic` keep their
signatures (see DEVICE-SETTINGS.md, 0.6.21). New in 0.8:

- `config.lora`: `region`, `tx_power`, `channel_num`, `use_preset`,
  `bandwidth`, `spread_factor`, `coding_rate` and the `ignore_incoming`
  list are editable (below). Every `config.lora` edit also writes the values
  the firmware derives, so the radio stores exactly what was sent and the
  readback matches; the plan's `RebootFields` therefore can list derived
  fields (for example `spread_factor` with a preset change).
- Editable repeated fields (`FieldMeta.MaxItems > 0`) take a whole list
  (`[]any` of integers); `Expected` for them is the list as read.
- `FieldMeta.Values` lists the only accepted integers where set (bandwidth).

### Regional LoRa settings

These checks mirror the firmware's own limits; they are **not** regulatory
certification. Whether a region, power or frequency is lawful for an
operator, licence, antenna and board remains the operator's responsibility.

| Field | Accepted | Firmware source |
|---|---|---|
| `region` | a row of the firmware table except `UNSET` and `LORA_24` (SX128x only; firmware reverts it to UNSET on other chips, RadioInterface.cpp:477-489). Schema codes without a row (ITU*, EU_866, EU_874, EU_917, EU_N_868) are refused: firmware would use the UNSET row, 902–928 MHz (RadioInterface.cpp:493-506). | RadioInterface.cpp:43-219 |
| `tx_power` | 0 (region maximum) or 1…limit of the (new) region. MeshBridge writes the value the firmware applies: 0 or a value above the limit becomes the limit. | RadioInterface.cpp:832-843 |
| `channel_num` | 0 (slot derived from the primary channel name) or 1…N, N = floor(span / bandwidth) in float32 | RadioInterface.cpp:846-851 |
| `modem_preset` | presets whose bandwidth fits the region span (SHORT_TURBO/LONG_TURBO 500 kHz do not fit EU_868); LITE_*/NARROW_* have no parameters in 2.7.26 | RadioInterface.cpp:508-534, MeshRadio.h:132-182 |
| `use_preset = false` with `bandwidth`, `spread_factor`, `coding_rate` | bandwidth code 31, 62, 125, 250 or 500 (fitting the span); SF 7–12 (5–6 refused: RF95 cannot); CR 5–8 | MeshRadio.h:55-130 |
| `ignore_incoming` | up to 3 distinct node numbers, not 0 or broadcast | nanopb `max_count` 3 |

Kept unsupported, with reasons in the matrix: `override_frequency` (bypasses
the region table), `override_duty_cycle` (lifts the EU/TH/UA duty-cycle limit;
only licensed operation could justify it), `frequency_offset` (crystal
calibration), `pa_fan_disabled`, `fem_lna_mode`, `serial_hal_only`, and the
licensed-operator mode (`owner.is_licensed`, `set_ham_mode`): firmware then
removes channel encryption and lifts the power limit, and MeshBridge cannot
validate a licence.

Firmware behaviour MeshBridge models and writes explicitly:
`coding_rate`/`spread_factor` out of range become 5/11 on every LoRa set
(AdminModule.cpp:767-775); in preset mode bandwidth and spread factor are
rewritten from the preset at boot (NodeDB.cpp:1320-1324); the first region
set from UNSET enables `tx_enabled`, sets `ignore_mqtt` in regions with a duty
cycle below 100 % and generates (or, with a kept private key, regenerates)
the PKI key pair (AdminModule.cpp:817-842). Region, power, slot and modem
changes reboot the radio (AdminModule.cpp:778-787), so they are written in a
transaction (`ConfirmReboot`, automatic reconnect) and verified after the
restart; network proofs are discarded before the set.

**First run.** A factory radio reports region `UNSET` and neither transmits
nor receives (RadioLibInterface.cpp:154-166, 548-552). Read `config.lora`,
then `WriteMeshtastic` with `Changes {"region": "<code>"}`,
`Expected {"region": "UNSET"}`, `ConfirmReboot: true`: the radio reboots and
the result shows the applied `tx_power`, `tx_enabled = true` and
`ignore_mqtt`. The test `TestMeshtasticFirstRunRegion` runs this flow.

## Maintenance operations

```go
func (m *Manager) MeshtasticOperation(op string, c MeshtasticCommand, canReconnect bool) (MeshtasticOperationStart, error)
func (m *Manager) AwaitMeshtasticReboot(t *MeshtasticCommit, alive func() bool) error   // existing
func (m *Manager) VerifyMeshtasticOperation(t *MeshtasticCommit) (MeshtasticOperationResult, error)
func (m *Manager) RunMeshtasticOperation(op string, c MeshtasticCommand) (MeshtasticOperationResult, error) // all three; only when the caller reconnects and holds no lock the reconnect needs

type MeshtasticCommand struct {
    Local         uint32
    Revision      string            // MeshtasticDeviceState.Revision
    Confirm       bool
    Acknowledge   mt.Risk           // "disruptive"/"destructive" for those classes
    Node          uint32            // node commands
    KeepFavorites bool              // nodedb-reset
    Position      *mt.FixedPosition // set-fixed-position: LatitudeI, LongitudeI (1e-7°), Altitude (m)
}
type MeshtasticOperationStart struct {
    Result  *MeshtasticOperationResult // done (verified or, for shutdown, acknowledged)
    Pending *MeshtasticCommit          // restarts: AwaitMeshtasticReboot, then VerifyMeshtasticOperation
}
type MeshtasticOperationResult struct {
    Operation, Status string // "verified" | "acknowledged" (shutdown)
    Risk     mt.Risk
    Local, NewLocal, Node uint32
    Rebooted, SessionEnded, StopReconnect, NewDevice, NetworkInvalidated bool
    Firmware, Detail, Citation string
    Started, Finished time.Time
}
```

Use it like a transactional write: call `MeshtasticOperation` holding the
entry lock; if `Pending` is set, release the lock for
`AwaitMeshtasticReboot` (the hub's reconnect needs it) and then call
`VerifyMeshtasticOperation`. While an operation is pending, other admin calls
are refused. `canReconnect` must be true for restarting operations.

| `op` | Risk | Firmware effect | After the command |
|---|---|---|---|
| `reboot` | disruptive | restart after 7 s (AdminModule.cpp:233-236, 1356-1362) | wait for a higher reboot count with the same node, resynchronise; `Rebooted` |
| `shutdown` | disruptive | deep sleep after 7 s, no wake-up (AdminModule.cpp:286-291, Power.cpp:795-833) | on acknowledgement the session disconnects; `Status "acknowledged"`, `SessionEnded`, `StopReconnect`: **the hub must clear auto-reconnect** (the serial adapter stays present while the radio sleeps). A lost acknowledgement is `ErrUnverified` |
| `factory-reset-config` | destructive | erases configuration, channels, owner, node DB; keeps the private key and Bluetooth bonds; restart (AdminModule.cpp:297-304, NodeDB.cpp:509-555) | network proofs discarded first; wait for a changed reboot count (the node number may differ); verify region `UNSET`; `NewDevice`, `NewLocal`. Treat it as a new device: nothing is written automatically, it must be set up (region first) |
| `factory-reset-device` | destructive | as above plus the private key and, on ESP32, the whole NVS (bonds, reboot counter) (AdminModule.cpp:305-311, NodeDB.cpp:509-555) | as above; a new key pair is created at the next region set, so other nodes must re-learn the key. On ESP32 the reboot counter restarts at 1: if it was already 1 the restart cannot be proven and the result is `ErrUnverified` |
| `nodedb-reset` | destructive | clears the node DB except the local node (favourites kept when `KeepFavorites`, and always for CLIENT_BASE/ROUTER/ROUTER_LATE); restart (AdminModule.cpp:312-323, NodeDB.cpp:1033-1058) | after the restart the node list must hold only the local node (and favourites); nodes heard since the restart make it `ErrUnverified` |
| `remove-node` | write | removes one node, saved without restart (AdminModule.cpp:355-359) | resynchronisation must not list it; removed from the session's node list |
| `set-favorite-node`, `remove-favorite-node`, `set-ignored-node`, `remove-ignored-node` | write | flag a known node; unknown nodes are ignored (AdminModule.cpp:365-408) | resynchronisation must report the flag (unknown node → `ErrUnverified`) |
| `set-fixed-position` | write | stores the position, sets `position.fixed_position`, broadcasts it (AdminModule.cpp:419-434) | `config.position.fixed_position` read back and the resynchronised local node reports the exact coordinates |
| `remove-fixed-position` | write | clears both (AdminModule.cpp:435-441) | flag false and no local coordinates |

"Resynchronisation" is a new `want_config_id` on the same link
(PhoneAPI.cpp:185-189): `Ready` is false for its duration (bounded to 20 s,
after which the link is closed) and outstanding revisions become stale.

Factory resets and the node database reset turn Bluetooth off before the
firmware can acknowledge (`BluetoothOff`), so over BLE the acknowledgement is
lost; the operation is still pending and the restart decides. If the radio
never restarts the result is `ErrUnverified`.

**Reboot counter caveat.** Restart detection uses `MyNodeInfo.reboot_count`,
which firmware 2.7.26 fills from the ESP32 NVS counter (main-esp32.cpp:137-142,
NodeDB.cpp:320-326). The code path for other platforms was not audited;
if a platform reports a constant count, rebooting writes and operations end
`ErrUnverified` there (fail closed).

### Excluded variants

See the "AdminMessage coverage" table of the matrix for every variant and its
rationale. In short: OTA/DFU (firmware manager scope), ham mode (licence),
file deletion, firmware-side preference backup (reboot after 1000 s,
unverifiable), connection status (exposes the Bluetooth PIN), UI/input/
ringtone/canned messages (not administration), `toggle_muted_node` (toggle
semantics with no muted flag to verify), `add_contact` and `key_verification`
(key trust needs out-of-band verification), sensor calibration, `lockdown_auth`
(not handled by AdminModule in 2.7.26), deprecated `reboot_ota_seconds`,
`exit_simulator`.

## Remote node administration (over the mesh)

### How firmware 2.7.26 authorises remote admin

- A request from another node is accepted only if it arrived PKI-encrypted
  from a sender whose public key is one of the target's three
  `security.admin_key` entries (AdminModule.cpp:97-122), or on a channel named
  "admin" with `security.admin_channel_enabled` (the legacy channel admin;
  off by default, NodeDB.cpp:698, otherwise `NOT_AUTHORIZED`,
  AdminModule.cpp:91-96). MeshBridge uses PKI only and never the legacy
  admin channel (`admin_channel_enabled` stays unsupported).
- The local radio encrypts the request with the target's public key from its
  node database; an unknown key fails with `PKI_SEND_FAIL_PUBLIC_KEY`, a
  client-supplied key that differs fails with `PKI_FAILED`
  (Router.cpp:637-680). MeshBridge pins the key the operator confirmed.
- Every get response carries the target's 8-byte session passkey; every
  other request must echo it, else `ADMIN_BAD_SESSION_KEY`
  (AdminModule.cpp:133-139). The target renews the key on a get more than
  150 s after it was made and rejects it 300 s after it was made
  (AdminModule.cpp:1438-1459), so a key from a fresh get is valid for at
  least 150 s. MeshBridge reads immediately before each write, uses the key
  for that one request, clears it, and never returns or logs it.
- With `want_response` the target's AdminModule answers every request itself
  (response, error, or its own routing ACK, AdminModule.cpp:558-561) before
  RoutingModule would (Modules.cpp:124, 254), so an ACK from the target means
  the request was handled. A routing ACK from the local radio is only an
  implicit relay acknowledgement and is ignored.
- To administer a node, its owner must add this radio's public key
  (`owner.public_key` of the local radio) to the node's `security.admin_key`.
  MeshBridge does not edit admin keys (out-of-band verification required).

### API

```go
type mt.RemoteTarget struct { Node uint32; PublicKey []byte } // 32-byte key the operator confirmed

func (m *Manager) MeshtasticRemoteState(t mt.RemoteTarget) (MeshtasticRemoteState, error)        // read: {Node, Firmware, Model, Support}
func (m *Manager) MeshtasticRemoteSection(t mt.RemoteTarget, section string) (MeshtasticSection, error) // read; secrets always redacted
func (m *Manager) PlanMeshtasticRemote(e MeshtasticRemoteEdit) (MeshtasticRemotePlan, error)      // reads only
func (m *Manager) WriteMeshtasticRemote(e MeshtasticRemoteEdit) (MeshtasticRemoteResult, error)   // risk write
func (m *Manager) RebootMeshtasticRemote(c MeshtasticRemoteCommand) (MeshtasticRemoteResult, error) // risk disruptive
func (m *Manager) SetMeshtasticRemoteTiming(timeout, settle time.Duration) // defaults 60 s, 37 s

type MeshtasticRemoteEdit struct {
    Local uint32; Target mt.RemoteTarget; Section, Revision string
    Expected, Changes map[string]any
    Confirm, ConfirmReboot, ConfirmStrandRisk, AllowSecrets bool
}
type MeshtasticRemotePlan struct { mt.WritePlan /* Strategy "remote" */; StrandRisk bool; StrandReason string }
type MeshtasticRemoteCommand struct { Local uint32; Target mt.RemoteTarget; Confirm bool; Acknowledge mt.Risk /* "disruptive" */ }
type MeshtasticRemoteResult struct {
    Node uint32; Operation /* "write" | "reboot" */, Section string; Risk mt.Risk
    Status string // "verified" (write read back) | "reachable" (reboot)
    Plan *MeshtasticRemotePlan; Rebooted bool; Firmware string
    Before, After *MeshtasticSection // redacted
    Detail string; Started, Finished time.Time
}
```

Every remote call holds the session's single admin slot for its whole
duration (a write is: metadata, read, set, optional settle, read); each
exchange is one attempt bounded by the remote timeout.

Checks before anything is sent: the target is another node (not 0,
broadcast or the local node); it is in the radio's node database from the
latest synchronisation and the confirmed key equals the stored key; the local
firmware is in the validated range; for writes and reboot the target's
firmware (`get_device_metadata_request`) is in the validated range (reads work
whatever the remote firmware); the revision and expected values match a fresh
remote read.

**Strand risk** (`mt.StrandRisk`): `config.lora`, every `channel.N`,
`config.security`, `config.power`, and a `config.device` role change can cut
the node off; such writes need `ConfirmStrandRisk`. A set that makes the
remote restart (same firmware table as local) needs `ConfirmReboot`.

**Write.** No edit transaction (a commit always restarts and the remote
reboot cannot be observed): one `set_*` with the fresh passkey. Firmware saves
before it restarts (AdminModule.cpp:1364-1374), so for restarting changes
MeshBridge waits the settle time and then reads again. Outcomes:

| Situation | Result |
|---|---|
| target ACK and the second read matches | `Status "verified"` |
| target NAK (`ADMIN_BAD_SESSION_KEY`, `ADMIN_PUBLIC_KEY_UNAUTHORIZED`, `NOT_AUTHORIZED`, `BAD_REQUEST`) | `not written: remote node rejected the request: <code>` |
| local radio refused to send (`PKI_FAILED`, `PKI_SEND_FAIL_PUBLIC_KEY`, `NO_CHANNEL`, `TOO_LARGE`) | `not written: …` |
| no answer within the timeout, `MAX_RETRANSMIT` from the local radio, or the second read fails | `ErrUnverified` |
| second read differs | `written, but node … reports a different <field>` |

**Reboot.** `reboot_seconds = 7` with the passkey of a fresh metadata read,
then after the settle time a second metadata read. Admin exposes no remote
uptime or reboot counter, so the result is `Status "reachable"`: the command
was acknowledged and the node answers afterwards; the restart itself is not
proven. No answer is `ErrUnverified`.

Not supported remotely: factory resets, node database commands, shutdown,
fixed position (MeshBridge refuses them; they would need their own
verification design), secret reads, and admin-key editing.

## Session end and other API clients

Firmware 2.7.26 shares one to-phone queue (`MeshService::toPhoneQueue`)
between all its API clients (serial, Bluetooth, Wi-Fi/TCP): whichever client
drains it first receives a reply. A serial client counts as connected until
15 minutes after its last message (SerialConsole.cpp:27, 118-121), so a
client that went away silently keeps taking replies meant for another one
(observed on a Heltec V3: a serial session ended, then a Bluetooth session's
`get_config_response` was "downloaded" by the stale serial client and the
read timed out).

MeshBridge therefore writes one framed `ToRadio.disconnect`
(`mt.DisconnectRequest`, mesh.proto:2490-2494; firmware closes the client in
PhoneAPI.cpp:190-192, 112-135) whenever it ends a Meshtastic session
deliberately (`Disconnect`, and `closeGeneration` for forced resynchronisation,
sync timeouts and reboots). It is best effort: sent once, never retried,
bounded to 1 s, skipped when the link already failed (lost-link paths).
MeshCore sessions are unaffected.

Another application attached to the same radio at the same time (the phone
app over Bluetooth, the Python CLI over serial) can still take MeshBridge's
admin replies. Admin timeouts in that situation are expected; the error reads
"local admin response timed out; another client may be connected to this
radio …". Disconnect the other client and read again.
