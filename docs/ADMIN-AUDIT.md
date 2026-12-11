# Radio administration: authorisation, audit receipts and capabilities (0.8, code complete, verification pending)

This document is the contract for the administration core of milestone 0.8 (`radio-administration`): how privileged operations are authorised, what an audit receipt records, what the tamper evidence does and does not prove, retention, and the HTTP API that both user interfaces build on. Nothing here has been validated on physical radios; all tests use the Meshtastic and MeshCore simulators.

Packages: `internal/approval` (approvals), `internal/audit` (encrypted store), `internal/radios` (`audit.go` receipts on every write path, `admin_operations.go` privileged-operation registry, `capabilities.go`), `internal/webapp/admin_routes.go` (routes).

## 1. Authorisation model

Every administrative action has a risk class:

| Risk | Meaning | Authorisation |
|---|---|---|
| `write` | Changes settings. May restart the radio as a side effect of the firmware's own save rules (Meshtastic transactional writes). | The existing contract: a fresh read (revision), the expected current values, `confirm: true`, plus `confirmReboot`, `allowSecrets` or `acceptStrandRisk` where the server says they are needed. No approval token. |
| `disruptive` | Drops the link or restarts the radio on purpose (reboot, shutdown). | A server-issued approval from the plan step. |
| `destructive` | Loses data or identity (factory reset, node database reset, identity key import, firmware flash or erase). | A server-issued approval **and** the typed acknowledgement text the plan response defines. |

Settings and node-database routes are `write`. The disruptive and destructive operations are registered at hub creation (section 8) and run only through `admin/plan` and `admin/execute`. A fourth receipt risk, `secret`, marks an operation that releases secret material (the sealed MeshCore identity key export); it needs no approval token but the confirm flag and a passphrase.

### Approvals

`POST /api/admin/plan` checks the session and the operation's own preconditions, asks the operation for a plain-language impact statement, and issues an approval. An approval is:

- **single use**: the first execute attempt consumes it, whether or not that attempt succeeds (a mistyped acknowledgement needs a new plan);
- **short lived**: valid for 120 seconds (`approval.TTL`);
- **bound** to the radio session ID, the session identity and generation (protocol, device identity and the hub's connection counter, so any reconnect invalidates it), the operation ID, the canonical encoding of the exact parameters (JSON with sorted keys; equal parameters in another order bind to the same approval) and the risk class;
- **verified in constant time**: the token is a random 128-bit identifier and a keyed digest (`networkproof.Digest`, HMAC-SHA256) over that binding, under a per-process random key. Approvals do not survive a restart.

At most 64 approvals may be outstanding. A destructive approval carries an `acknowledgement` phrase chosen by the operation; the operator must type it exactly (case and spaces matter) and the client sends it with the execute request.

### Go API for operations implemented in other packages

```go
// internal/radios
type AdminOperation struct {
    ID              string        // lower-case dotted, e.g. "meshtastic.reboot" (audit.ValidOperation)
    Protocol        string        // "meshtastic" or "meshcore"
    Area            string        // capability area, e.g. "maintenance", "firmware"
    Risk            approval.Risk // approval.Disruptive or approval.Destructive
    Acknowledgement string        // destructive only: the exact text to type
    Available func(OperationContext) (bool, string)                  // no radio writes
    Plan      func(OperationContext, json.RawMessage) (string, error) // impact statement; no writes
    Execute   func(OperationContext, json.RawMessage) (any, error)   // after receipt + approval
    Target    func(json.RawMessage) string                            // optional receipt target
}
type OperationContext struct { Hub *Hub; Entry *Entry; Session session.Snapshot }

func (h *Hub) RegisterOperation(op AdminOperation) error
func (h *Hub) Operations() []AdminOperation
func (h *Hub) PlanOperation(e *Entry, id string, params json.RawMessage) (approval.Approval, error)
func (h *Hub) ExecuteOperation(e *Entry, id string, params json.RawMessage, token, acknowledgement string) (any, error)
```

Rules for `Execute`: it is called without the entry lock (a reboot or flash must let the hub reconnect; it may call `Hub.Disconnect`/`Hub.Connect`); errors after which the radio's state is unknown must wrap `session.ErrUnverified`; errors returned before anything was sent should say so plainly. Registration refuses invalid or reserved IDs, write-class operations, a destructive operation without an acknowledgement (or a disruptive one with one), missing functions and duplicates. `ExecuteOperation` refuses to run when no audit store is attached.

The approval package itself, for code that needs approvals outside the hub:

```go
// internal/approval
func New() *Authority
func Params(v any) ([]byte, error)                                   // canonical parameter encoding
func (a *Authority) Issue(b Binding, r Request) (Approval, error)
func (a *Authority) Consume(b Binding, token, acknowledgement string) (Risk, error)
func (a *Authority) Outstanding() int
type Binding struct { Radio, Session, Operation string; Params []byte }
type Request struct { Risk Risk; Impact, Acknowledgement string }
var ErrUnknown, ErrExpired, ErrMismatch, ErrAcknowledgement error
```

## 2. Receipts

Every administrative write made through the hub records a receipt. A **pending** receipt is written before anything is sent to the radio; the receipt is **finalised** with the outcome afterwards.

- **Fail closed.** If the pending receipt cannot be written (store closed, disk error, damaged chain state), the operation is refused with an error beginning `audit receipt could not be recorded, so nothing was sent to the radio` and nothing is sent. The application does not start without the audit store.
- **Finalising fails.** The caller receives the radio result *and* a `radios.ReceiptError`; over HTTP the response is status 400 with `{"error": ..., "receiptError": true, "outcome": "verified", "result": {...}}` (`result` only when the operation succeeded). The receipt stays pending, which honestly records an unknown outcome.
- **Leftover pending receipts** (crash, power loss, store failure between the two steps) record that the outcome is unknown. They are never finalised later.
- One receipt per attempted write: refusals after confirmation, stale revisions, identity mismatches and refused approvals all get one. Reads, plans and restore previews get none. A MeshCore remote login is not a write and gets none; remote `set` and `password` do.

### Outcomes and error classes

| Outcome | Meaning |
|---|---|
| `pending` | Recorded before the operation; not (yet) finalised. |
| `verified` | Written and the readback matched (or, for an advert or contact share, the radio acknowledged). |
| `unverified` | Something may have reached the radio but the result is unknown (lost acknowledgement, the radio did not return after a restart, link dropped mid-operation). |
| `refused` | Rejected before anything was written: validation, confirmation, stale state, identity, availability, approval, or the receipt itself. |
| `failed` | The radio rejected the write, or the readback differs from the request. |

A successful call can still be recorded as `unverified` when its effect cannot be read back: class `pending-reconnect` (a MeshCore reboot, factory reset or identity import ended the session; the next connection's `meshcore.reconnect-check` receipt records the check) and `not-confirmable` (MeshCore remote reboot, a statistics reset without the exact firmware confirmation).

`errorClass` is one of `confirmation`, `stale`, `identity`, `unavailable`, `unsupported`, `validation`, `approval`, `audit`, `radio-rejected`, `readback-mismatch`, `unverified`, `refresh-failed` (written and verified, but the read that refreshes the response failed) and `unclassified`. Error text is never stored (it can contain identifiers).

Classification: Meshtastic writes follow the session contract (`session.ErrUnverified` prefixes every error after which the radio may hold the new settings); the named post-send cases are classified explicitly and every other error is a refusal before sending. The MeshCore client does not export typed errors, so its documented messages are matched (`radios.classify`, pinned by `TestClassify`); a MeshCore error that matches nothing is recorded as `unverified`/`unclassified`, because MeshBridge cannot show that nothing reached the radio.

### Built-in operations

| Operation | Route | Target | Subject |
|---|---|---|---|
| `meshtastic.section.set` | `meshtastic/section/set` | section | |
| `meshtastic.display.set` | `meshtastic/display/set` | `display` | |
| `meshtastic.config.set` | `meshtastic/config/set` | legacy section | |
| `meshtastic.restore` | `meshtastic/restore` (apply) | section | |
| `settings.restore` | `settings/restore` (apply) | section | |
| `meshcore.device.set` | `meshcore/device/set` | | |
| `meshcore.channel.set` | `meshcore/channel/set` | `channel:N` | |
| `meshcore.contacts.set` | `meshcore/contacts/set` | action | contact key |
| `meshcore.contact.operation` | `meshcore/contact/operation` | action | contact key |
| `meshcore.tuning.set`, `meshcore.autoadd.set`, `meshcore.radio-options.set` | `meshcore/*/set` | | |
| `meshcore.customvar.set` | `meshcore/customvars/set` | variable name | |
| `meshcore.advert` | `meshcore/advert` | `flood` or `zero-hop` | |
| `meshcore.remote.set` | `meshcore/remote/set` | setting name | remote node key |
| `meshcore.remote.password` | `meshcore/remote/password` | password kind | remote node key |
| `audit.retention`, `audit.delete` | the store's own actions (protocol `meshbridge`) | | |

### What a receipt contains

```json
{
  "id": "5b1e0c8f2a7d4e6b9c3a1f0e2d4c6b8a",
  "seq": 41,
  "time": "2026-12-11T14:02:03.120Z",
  "finished": "2026-12-11T14:02:21.884Z",
  "device": "8c4f…(64 hex)",
  "radio": "default",
  "identity": "0a1b2c3d",
  "subject": "",
  "protocol": "meshtastic",
  "operation": "meshtastic.section.set",
  "target": "config.lora",
  "risk": "write",
  "outcome": "verified",
  "errorClass": "",
  "changes": ["modem_preset"],
  "acknowledged": ["confirmReboot"],
  "approved": false,
  "before": "3f9a…(64 hex)",
  "after": "a07c…(64 hex)",
  "plan": {"strategy": "transaction", "reboot": true, "rebooted": true, "reason": "firmware reboots when modem_preset change"},
  "appVersion": "0.6.21"
}
```

- `device` is an opaque per-installation ID (HMAC of protocol and identity under a store key); it is stable for a device on this installation and cannot be linked to the device elsewhere.
- `identity` (the radio's node number or public key) and `subject` (the addressed contact or remote node) are returned only when identifiers are requested (`identifiers=1`, `includeIdentifiers`).
- `changes` are field names, never values. `before` and `after` are keyed digests of the redacted states (secrets removed): equal digests mean equal states; nothing about the values can be read from them. MeshCore positions and remote coordinates appear only as digests.
- `plan` is the restart plan as executed (Meshtastic writes).

## 3. Tamper evidence and its limits

Receipt entries (a begin entry and a final entry per receipt) are appended to a chain: each entry's link is HMAC-SHA256 over its sequence number, its content digest and the previous link, under a key derived from the store key; an authenticated chain-state record holds the anchor (where retention cut the chain) and the head (the last entry). `GET /api/audit/verify` checks the chain state, the authenticated encryption and digest of every entry, every link, every deletion tombstone, and that the chain ends at the recorded head, and reports the first break:

| Reason | Cause |
|---|---|
| `chain state record is missing or was modified` | The anchor/head record was edited or replaced. |
| `entries exist before the chain anchor` | Rows below the anchor were (re)inserted. |
| `entry failed authentication (modified content or columns)` | Encrypted content, or a plaintext column bound to it (outcome, operation, time, device), was changed. |
| `entry does not match its digest` | The stored digest was replaced. |
| `chain link broken: an earlier entry was removed, reordered or modified` | A middle entry is missing or out of order. |
| `deleted entry has an invalid tombstone (not deleted by MeshBridge)` | An entry was blanked outside MeshBridge. |
| `chain ends before the recorded head: entries were removed from the end` | Truncation. |
| `entries exist after the recorded head` | Rows appended outside MeshBridge. |

A damaged chain state blocks every new receipt, and therefore every administrative write, until the operator verifies and, if they accept the loss, deletes all receipts (which starts a new chain from a fresh anchor and records the deletion).

Limits, stated plainly:

- **Whole-file rollback** to an older copy of the database (with its matching chain state) is not detectable.
- **The key holder can write a valid chain.** The key is protected by the operating system for the user account (DPAPI on Windows, an owner-only file elsewhere); malware running as that user can forge or rewrite receipts.
- **Retention and deletion** remove entries; their integrity can no longer be checked afterwards (the anchor records how many were removed). Deletion by device leaves authenticated tombstones, so the chain still verifies and shows that entries were deleted.
- **Classification is best effort for MeshCore** (message matching; unmatched errors are recorded as `unverified`).
- Receipts record what MeshBridge did. They are not radio attestation and do not prove what the radio firmware did beyond the readback.

## 4. Inventory and firmware history

When a session becomes ready the hub records the device (protocol, identity, model or hardware, firmware version, transport kind, radio session name, first and last seen); a reconnect updates it. A firmware history event is appended when a device is first seen (`first-seen`), when it reports a different firmware version (`observed`), and when the firmware manager reports a flash job's end:

```go
// internal/audit
func (s *Store) RecordFirmwareFlash(f audit.FlashReport) error
type FlashReport struct {
    Protocol, Identity, Model, From, To string
    Outcome  audit.Outcome // verified, unverified, failed or refused
    Artifact string        // image name and digest, never a local path
    Detail   string        // short, non-secret explanation
}
```

A verified flash also updates the inventory's firmware, so the next connection is not reported as an outside change. Other store methods used by the hub and routes: `Open(path, Options{AppVersion})`, `Begin(Begin) (id, error)`, `Finish(id, Final)`, `List(Query)`, `Verify()`, `Export(ExportRequest)`, `RecordDevice(DeviceReport)`, `Devices(n, offset, identifiers)`, `Firmware(device, before, n, identifiers)`, `Retention()`, `SetRetention(Retention)`, `Enforce()`, `Delete(DeleteRequest)`, `DeviceID(protocol, identity)`, `LastError()`.

## 5. Retention and deletion

Defaults: receipts for 365 days and at most 100,000 receipts; devices (with their firmware history) not seen for 730 days. Bounds: `receiptDays` and `deviceDays` 1–3650, `maxReceipts` 1000–1,000,000. Fixed caps: 4096 devices, 1000 firmware events per device. Retention applies at open, at most hourly while receipts are written, and immediately when changed; it removes receipts from the start of the chain (prefix only), as `internal/observe` removes history older than its window. Changing retention is itself recorded (`audit.retention`, changed field names).

Schema rules: the store records its kind (`audit-aead`) and schema version (1). A database with a newer version is refused (MeshBridge does not start; do not downgrade). A later version that changes the schema must migrate older versions in place inside one transaction, keeping the chain verifiable (or recording an explicit new anchor), and must keep the key and purpose. An installation without the store gets a new, empty store and key on first open; the other stores are not touched.

Operator deletion: one device (its receipts become authenticated tombstones; its inventory record and firmware history are removed) or everything (receipts, inventory, firmware history; the chain restarts from a new anchor). Each deletion is recorded as an `audit.delete` receipt that names only `device` or `all`. Deletion is not secure erasure (see `secure_delete` and the limits in ENCRYPTION.md).

## 6. HTTP API

All routes are under `/api/`, need the bearer token, the expected `Host`, and (when present) the expected `Origin`, and act on the radio session selected by `?radio=` (default `default`; the desktop bridge supplies it). Errors are status 400 with `{"error": "..."}`; authentication failures are 401, origin or host failures 403 (plain text). GET routes refuse unknown or repeated query parameters; POST bodies are `application/json` (at most 16 KiB) and refuse unknown fields and trailing data. Desktop bridge route names are the same paths; `audit/retention/set` is the bridge name of `POST audit/retention`. `admin/execute` is a long route (160 s).

### `GET capabilities[?key=<MeshCore contact key>]`

The capability document for the selected radio, built from the Meshtastic section table, MeshCore `CapabilitiesFor` and remote capabilities, and the registered operations (no separate table).

```json
{
  "version": 1,
  "radio": "default",
  "protocol": "meshcore",
  "connected": true,
  "ready": true,
  "firmware": {"reported": "v1.19.0", "code": 14, "basis": "companion-protocol-version", "validated": {"min": "3", "max": "14"}, "inRange": true},
  "areas": [
    {"id": "local-admin", "items": [
      {"id": "tuning", "read": true, "write": true, "risk": "write"},
      {"id": "auto-add", "read": false, "write": false, "risk": "write", "unavailable": "requires companion protocol version 9-14 (radio reports 7)"}
    ]},
    {"id": "backup", "items": [{"id": "settings.restore", "read": true, "write": true, "risk": "write", "requires": ["previewRevision"]}]},
    {"id": "remote-admin", "items": [{"id": "remote:tx", "read": true, "write": true, "risk": "write", "requires": ["acceptStrandRisk"]}]},
    {"id": "maintenance", "items": [{"id": "meshcore.reboot", "read": false, "write": true, "risk": "disruptive", "requires": ["approval"]}]}
  ]
}
```

- `firmware.basis` is `firmware-release` for Meshtastic and `companion-protocol-version` for MeshCore (the audited `FIRMWARE_VER_CODE` range). For Meshtastic the values come from the session's `MeshtasticDeviceState` (`mt.ValidatedFirmware`, `mt.CheckFirmware`): `reported`, `inRange` and `note` (the session's reason). Outside the range every Meshtastic write and maintenance item is `write: false` with that reason as `unavailable` (the session refuses them).
- Meshtastic areas are `config`, `module`, `channels`, `owner` (one item per section; `reboot` is `always`, `never` or `when-changed`; for `when-changed` the plan route says whether a particular change restarts the radio) and `backup`. MeshCore areas are `local-admin`, `backup` and `remote-admin`; with `key`, `remote-admin` lists that contact's gates and every allowlisted remote setting for its role and session. Registered operations appear in their own areas (`requires` is `approval`, plus `typedAcknowledgement` when destructive).
- `unavailable` explains why an item cannot be read or written now (not connected, unsupported section, version gate, role, login).

Errors: `radio removed`; `remote capabilities require a MeshCore radio`; an invalid contact key.

### `GET audit/receipts`

Query: `device` (opaque ID) or `current=1` (the selected radio's connected device; not both), `operation`, `outcome`, `from`, `to` (RFC 3339 or Unix milliseconds), `before` (cursor), `limit` (default 100, capped at 500), `identifiers=1`. Response: `{"receipts": [Receipt...], "next": 39}`; `next` is absent on the last page; pass it as `before` for the next page. Newest first.

Errors: `audit store unavailable`, `unknown query parameter "x"`, `invalid limit`, `invalid device`, `outcome must be pending, verified, unverified, refused or failed`, `from must not be after to`, `no synchronized radio: ...` (with `current=1`).

### `GET audit/verify`

Response: `{"ok": true, "entries": 84, "deleted": 0, "pruned": 0, "anchorSeq": 0, "headSeq": 84}`, or with `"ok": false` and `"break": {"seq": 42, "reason": "chain link broken: ..."}`.

### `POST audit/export`

Request: `{"format": "json"|"csv", "includeIdentifiers": false, "device": "", "current": false, "operation": "", "outcome": "", "from": "", "to": ""}`. Response: `{"filename": "meshbridge-audit-20261211-140203.json", "mime": "application/json", "content": "..."}`. Redacted by default: `identity`, `subject` and `radio` are included only with `includeIdentifiers`; the opaque device ID and digests are always included. The JSON export is `{"format": "meshbridge-audit-export-v1", "generated", "identifiers", "chain": VerifyReport, "receipts": [...]}`. The CSV has the columns `seq,id,time,finished,protocol,operation,target,risk,outcome,errorClass,changes,acknowledged,approved,planStrategy,planReboot,planRebooted,before,after,appVersion,device` (plus `radio,identity,subject` with identifiers); lists are `;`-separated and cells starting with `= + - @` are prefixed with `'`. At most 20,000 receipts and 8 MiB.

### `GET audit/devices`

Query: `limit` (default 100, at most 500), `offset`, `identifiers=1`. Response: `{"devices": [{"id", "protocol", "identity"?, "model", "firmware", "transport", "radio", "firstSeen", "lastSeen"}], "lastError": ""}`, most recently seen first. `lastError` reports the last inventory or retention failure.

### `GET audit/firmware`

Query: `device` or `current=1`, `before`, `limit` (default 100, at most 1000), `identifiers=1`. Response: `[{"seq", "device", "identity"?, "protocol", "time", "from", "to", "source": "first-seen"|"observed"|"flash", "outcome"?, "artifact"?, "detail"?}]`, newest first.

### `GET audit/retention`, `POST audit/retention`

Body and response: `{"receiptDays": 365, "maxReceipts": 100000, "deviceDays": 730}`. Errors: `retention days must be 1–3650`, `maxReceipts must be 1000–1000000`.

### `POST audit/delete`

Request: `{"device": "<id>"}` or `{"current": true}` or `{"all": true}`, with `"confirm": true`. Response: `{"entries": 4, "devices": 1, "firmwareEvents": 2}`. Errors: `deleting audit records requires explicit confirmation`, `specify exactly one of device or all`, `invalid device`.

### `POST admin/plan`

Request: `{"operation": "meshcore.factory-reset", "params": {...}}` (`params` must be a JSON object or absent). Response (an `approval.Approval`):

```json
{"token": "…", "operation": "meshcore.factory-reset", "risk": "destructive", "impact": "Erases …", "acknowledgement": "ERASE RADIO", "expiresAt": "2026-12-11T14:04:03Z"}
```

Errors: `unknown operation "x"`, `<id> requires a synchronized <protocol> radio`, `<id> unavailable: <reason>`, the operation's own plan errors, `too many outstanding approvals; wait for them to expire`.

### `POST admin/execute`

Request: `{"operation": "...", "params": {...}, "approval": "<token>", "acknowledgement": "ERASE RADIO"}`. The params must be equal to the planned ones. Response: `{"operation": "...", "result": <operation result>}`. Errors (each also recorded as a refused receipt): `approval unknown, already used or issued before a restart; plan the operation again`, `approval expired; ...`, `approval does not match this radio, session, operation or parameters; ...`, `acknowledgement text does not match; ...`, and `audit receipt could not be recorded, so nothing was sent to the radio: ...`.

## 8. Maintenance, identity and remote operations (second pass)

Registered privileged operations (`admin/plan` + `admin/execute`; parameters in `params`):

| Operation | Risk | Typed acknowledgement | `params` | After |
|---|---|---|---|---|
| `meshtastic.reboot` | disruptive | | `local`, `revision` (from `GET meshtastic/device-state`) | restart verified after automatic reconnect |
| `meshtastic.shutdown` | disruptive | | `local`, `revision` | acknowledged; the session ends and the hub turns automatic reconnect off for that radio |
| `meshtastic.factory-reset-config` | destructive | `RESET CONFIGURATION` | `local`, `revision` | verified region UNSET; the inventory record is retired and the radio is inventoried as a new device |
| `meshtastic.factory-reset-device` | destructive | `ERASE DEVICE` | `local`, `revision` | as above (new key pair at the next region set) |
| `meshtastic.nodedb-reset` | destructive | `RESET NODE DATABASE` | `local`, `revision`, `keepFavorites` | node list verified after the restart |
| `meshtastic.remote-reboot` | disruptive | | `local`, `target {node, publicKey}` | `reachable` (the node answers again; a remote restart cannot be proven) |
| `meshcore.reboot` | disruptive | | `identity` | session ends; next connection checks the same identity |
| `meshcore.factory-reset` | destructive | `FACTORY RESET` | `identity` | session ends; next connection must show a new identity, which retires the old inventory record |
| `meshcore.identity-import` | destructive | `REPLACE IDENTITY` | `identity`, `bundle` (sealed key, base64), `passphrase` | session ends; next connection must show the imported identity |
| `meshcore.remote-reboot` | disruptive | | `identity`, `key` | dispatched only (`unverified`/`not-confirmable`); the approval stands for the strand-risk acknowledgement |

Local Meshtastic restarts need automatic reconnect (`Available` says so otherwise). The plan checks the device revision and returns a plain-language impact statement. The identity-import passphrase is part of the approved parameters: it is bound by keyed digest only, never stored or echoed, and the plan's impact statement shows only shortened public keys.

Write-class routes (confirm contract, receipt per attempt):

| Route | Body | Receipt |
|---|---|---|
| `GET meshtastic/device-state` | | none (read): `{local, firmware, model, rebootCount, support, revision, operations, regions}` |
| `POST meshtastic/operation` | `{operation, local, revision, confirm, node?, position?}` for `remove-node`, `set-favorite-node`, `remove-favorite-node`, `set-ignored-node`, `remove-ignored-node`, `set-fixed-position`, `remove-fixed-position`; other operations are refused with a pointer to `admin/plan` | `meshtastic.<operation>`; the node is the subject; coordinates are never recorded |
| `POST meshtastic/remote/state`, `meshtastic/remote/section`, `meshtastic/remote/plan` (long) | `{target}`, `{target, section}`, a `MeshtasticRemoteEdit` | none (reads, plan) |
| `POST meshtastic/remote/set` (long) | `MeshtasticRemoteEdit` (`confirmStrandRisk`, `confirmReboot`, `allowSecrets` as the plan says) | `meshtastic.remote.set`, subject the node |
| `POST meshcore/device-pin` | `{identity, pin | resetToDefault, confirm}` | `meshcore.device-pin`, change `pin`; the PIN is never recorded or returned |
| `POST meshcore/remote/clear-stats` (long) | `{identity, key, confirm}` | `meshcore.remote.clear-stats` |
| `POST meshcore/identity/export` | `{identity, confirm, passphrase}` (16-1024 bytes) | `meshcore.identity-export`, risk `secret`; returns `{bundle (base64 of the sealed key), identity}` |
| `GET meshcore/reconnect-check` | | none: `{pending?, last?, error?, at?}` |

The desktop save dialog accepts the kinds `audit-json`, `audit-csv` and `meshcore-identity` (`application.ExportFormat`).

Remote Meshtastic writes can take longer than the 160 s long-route bound in the worst case (four 60 s exchanges plus the settle time); the HTTP response then says the outcome is uncertain while the receipt still records the final outcome.

**Inventory after a reset.** `audit.Store.RetireDevice(protocol, identity, reason)` moves the record and its firmware history to a new opaque ID with `retired` and `retiredBy` set and appends a `reset` firmware event; the next connection records the radio as a new device (`first-seen`). Receipts keep the device ID of protocol and identity, so receipts of a Meshtastic radio whose node number survived a reset share that ID with its new incarnation.

**MeshCore error classification.** The MeshCore package still exports no typed errors or sentinels for these outcomes (its remote timeout sentinel is unexported), so `radios.classify` keeps matching its documented messages.

## 7. Verification status

Implemented and tested with simulators only (`internal/approval`, `internal/audit`, `internal/radios/audit_test.go`, `internal/webapp/admin_routes_test.go`, `internal/application/audit_test.go`). Not verified: physical radios, Windows DPAPI behaviour of the new key under another account, the desktop UI (being redesigned; it builds on this API), and the firmware manager integration (firmware jobs), which is not implemented yet.
