# Encrypted local settings backup (0.6.19)

This feature restores the local settings for which verified write operations already exist. It is not a full radio backup, a firmware image, a substitute for a vendor recovery procedure, or an identity attestation.

| Firmware | Restorable sections |
|---|---|
| Meshtastic | Display timeout, flip, carousel interval, bold headings, motion wake |
| MeshCore Companion | Name, advertised coordinates, supported discovery/location/telemetry/ACK policy, supported modem and TX power settings, one explicitly selected channel slot or all reported slots and keys. From 0.6.21, when the companion version supports readback: tuning parameters, auto-add configuration, client repeat, path hash mode and reported custom variables |

The Meshtastic preview includes other display fields for context, but they are not written. Unsupported or out-of-range values are rejected by the existing firmware driver. Meshtastic RF settings, module settings, Meshtastic channels, unselected MeshCore channels, private keys (see "MeshCore identity key" below), contacts, network credentials, firmware and hardware settings are excluded. MeshCore location data is included only in the explicitly requested encrypted backup and restore preview. No location lookup or automatic advertisement is initiated.

## Procedure
1. Connect to and synchronize the intended radio. Verify its physical identity yourself.
2. For MeshCore only, optionally select one slot (0 through the reported maximum minus one, capped at 63), or explicitly select all channels; blank excludes channels. Confirm inclusion of the channel secret. An empty non-primary slot may be backed up and restoring it clears the same slot; primary deletion is prohibited. A named slot must have a nonzero 16-byte key. Enter a unique passphrase (16–1024 UTF-8 bytes), then export the encrypted JSON backup. Store the passphrase separately; there is no reset or recovery feature for a lost passphrase.
3. Select the bundle and enter its passphrase. Preview the current and desired settings. The preview has no write effects.
4. Confirm one changed section. The server rereads the settings, verifies the time-limited preview and radio identity, applies the selected existing local operation, and verifies firmware readback. Preview again before restoring another section. Channel restore overwrites the selected slot and verifies the exact secret returned by the radio. A same-name key change appears as `channelKeyChanged`; neither current nor saved secrets are returned to the preview. Older backups without a slot leave channels untouched. This is not an atomic multi-section transaction. If a timeout or disconnect occurs, reread before retrying. Some firmware may reboot during writes.

Meshtastic identity is the reported node number; firmware version and physical hardware are not attested. MeshCore matches the reported public key, model, firmware version and companion protocol version. Simulator backups cannot be applied to real devices. A preview is bound to the active radio session and current/desired values, and expires after approximately 2–4 minutes. Reconnect and attempted writes invalidate prior previews. Cloned identities cannot be independently distinguished. The user must verify the target device and firmware.

## Format
JSON object with a single `bundle` field, containing standard base64. Binary format `MBCFG001`: eight-byte magic, 16-byte random salt, 12-byte random nonce, AES-256-GCM ciphertext and tag. Header is authenticated as AAD. PBKDF2-HMAC-SHA256 with 600,000 rounds yields the 32-byte key. The encrypted UTF-8 JSON payload is limited to 32 KiB; input file limit is 64 KiB. The format has a separate magic from key-recovery bundles. No plaintext settings backup is persisted by the application. The preview is decrypted in memory and visible in the UI; avoid screen sharing if it contains sensitive location data. Passphrase strings may remain in process memory; this is not secure memory erasure. Password strength remains the user's responsibility. Backups do not provide protection against a malicious firmware or compromised host.

## Verification
Go simulator and bridge tests cover round trips for display/name/position/policy, wrong passphrase, invalid encoding, tampering, stale preview, cross-protocol rejection, confirmation, replay and reconnect invalidation. Channel tests cover exact key readback, same-name key changes, wrong identity, stale key edits, restoring an empty secondary slot, primary deletion rejection and preview redaction. Native Wails/React and physical radio runtime are not validated. Full administration and backups remain acceptance requirements.

### Full inventory (0.6.18)
All-channel export reads each slot sequentially, including empty secondary slots. The radio capacity must match on restore. The preview lists changed slots and key changes, never key material. Restore one slot, then preview the entire inventory again. This is not a firmware-side atomic snapshot or transaction.

### RF settings (0.6.19)
New MeshCore backups contain reported modem and TX power settings. Legacy backups without `rf` remain valid and do not alter RF settings. Restore preview lists `rf-modem` and `rf-power` separately when changed. Each requires explicit confirmation and fresh preview; the same device-set validation and readback rules apply. Check legal region and board/antenna before restoring; reconnect after a modem change.

### Extended Meshtastic settings (0.6.20)

Pass `extended: true` in backup creation to include the editable values of all three local device, position and power sections. Unsupported reads or values outside the writable allowlist fail the backup rather than silently omitting fields. Restore preview reports `mt-device`, `mt-position`, `mt-power` as needed; each write requires a new preview. The firmware reads are sequential, not atomic. Earlier display-only files remain supported. No raw configuration or session keys stored.

### Additional MeshCore settings (0.6.21)

New MeshCore backups include any of these settings that the companion's protocol version can read back:

| Setting | Minimum protocol version |
|---|---|
| Tuning parameters (`rx delay base`, `airtime factor`) | v7 |
| Auto-add configuration (max hops from v10) | v9 |
| Client repeat | v9 |
| Path hash mode | v10 |
| Firmware-reported custom variables | v5 |

Restore preview lists each changed setting as its own section: `tuning`, `auto-add`, `client-repeat`, `path-hash-mode` and `custom-var:<name>`.

Each restore follows the same rules as the other sections:

- It needs a fresh preview and explicit confirmation.
- The radio's identity, firmware and protocol version must match the backup.
- MeshBridge checks the current value against the preview before writing.
- It verifies the result by reading it back from the firmware.

Some settings depend on each other. Client repeat can only be enabled on a frequency the firmware allows, so restore `rf-modem` before enabling `client-repeat`. When disabling repeat, restore `client-repeat` first.

Older backups without these fields remain valid and leave the settings untouched. A custom variable that the firmware no longer reports is shown in the preview but cannot be restored.

These settings are not restorable:

| Setting | Reason |
|---|---|
| Allowed repeat frequencies | Read-only firmware build constants |
| Diagnostics and statistics | Read-only measurements |
| Contacts and pending adverts | Contacts are managed through the verified pending-advert review |
| Advert transmission, path reset, contact share and export | Actions, not settings |
| Local CLI-only settings | The local CLI is excluded (it exposes Wi-Fi and BLE secrets) |
| BLE PIN, private key and flood-scope keys | Secrets that MeshBridge never reads or stores |
| Remote repeater or room-server settings | They belong to another node and require its password, which is never stored |
| Settings below their minimum protocol version | They cannot be verified by readback, so they are not backed up |
| Companion self telemetry | A read-only measurement (CMD_SEND_TELEMETRY_REQ self form), not a setting |
| Remote location, TX power, radio and passwords | They belong to the remote node, need its admin session, and passwords are never readable (CommonCLI.cpp:720-723) |

The 0.6.21 completion ticket added no new local setting, so the backup scope is unchanged.


## 0.6.21 — Full Meshtastic backup and restore

`POST /api/meshtastic/backup` `{passphrase (16–1024 bytes), includeSecrets}` reads every readable section — all `config.*` and `module.*` variants except the three unsupported ones (`config.device_ui`, `module.traffic_management`, `module.tak`), the eight channels and the owner — and returns `{bundle}`, sealed with the existing passphrase-based settings vault (format `meshbridge-meshtastic-settings-v2`). It stores the node number, hardware model and firmware version for identity checks. Secret fields are stored only with `includeSecrets: true`.

`POST /api/meshtastic/restore` `{bundle, passphrase}` returns a preview: `{local, model, firmware, secrets, revision, sections:[{section, changes:[{path, current, desired}], secretChanges:[path], skipped:[{path, reason}]}], unsupported:[...]}`. `skipped` lists every difference that will not be restored: read-only or unsupported fields and secrets absent from the bundle. Secret values never appear in a preview. The bundle must come from the same node number, model and firmware.

Each preview section carries the server's `plan` (direct or transaction, with its reason). Apply one section at a time with `{bundle, passphrase, section, revision, confirm: true, allowSecrets}`, adding `confirmReboot: true` when the plan restarts the radio. The preview revision is valid for about two minutes and for one write; secret changes are applied only with `allowSecrets`. Each section is written with the same planned strategy as an edit (direct with immediate readback, or transaction with reboot, reconnect and readback); the response carries `applied` and the verified `result`. Preview again before the next section.

Compatibility: bundles of the earlier `meshbridge-local-settings-v1` format (display and extended device/position/power) still restore through `POST /api/settings/restore`, which also requires `confirmReboot: true` when a Meshtastic section's restore would restart the radio. The new restore route refuses them with a pointer to that route.

### MeshCore identity key (0.8, protocol and session layers)

The settings backup still never contains a private key. A MeshCore companion's identity key is backed up separately and only on explicit request, so the identity can survive a factory reset or firmware installation:

1. `CoreExportIdentityKey` (risk class `secret`, `identity` + `confirm`) reads the key with CMD_EXPORT_PRIVATE_KEY and checks it against the radio's public key. It returns an opaque `meshcore.IdentityKey`: JSON, text, binary and gob encoding fail, and every `fmt` verb prints only the public key.
2. `IdentityKey.Seal(passphrase)` (16-1024 bytes) is the only way to persist it: the payload `MBMCID01 || public key || private key` is encrypted with `vault.SealSettings`, the same `MBCFG001` envelope (PBKDF2-HMAC-SHA256, 600,000 rounds, AES-256-GCM) as this backup, and the plaintext is cleared. The sealed bytes may be stored on their own or embedded (base64) in a settings backup payload.
3. `meshcore.OpenIdentityKey(bundle, passphrase)` authenticates the bundle and checks that the private key derives the recorded public key.
4. `CoreImportIdentityKey` (risk class `destructive`, `identity` + `confirm` + `acceptIdentityReplace`) writes it with CMD_IMPORT_PRIVATE_KEY, verifies that the radio then reports the key's public identity, and ends the session; reconnect and call `CoreCheckReconnect`.

Firmware built without `ENABLE_PRIVATE_KEY_EXPORT`/`IMPORT` refuses both (RESP_CODE_DISABLED). Import is enabled from protocol v8. Routes, the approval step and the UI are integrated separately (`docs/MESHCORE-ADMIN.md`); none of this has been run against a physical radio.
