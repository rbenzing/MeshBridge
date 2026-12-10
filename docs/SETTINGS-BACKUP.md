# Encrypted local settings backup (0.6.19)

This feature restores the local settings for which verified write operations already exist. It is not a full radio backup, a firmware image, a substitute for a vendor recovery procedure, or an identity attestation.

| Firmware | Restorable sections |
|---|---|
| Meshtastic | Display timeout, flip, carousel interval, bold headings, motion wake |
| MeshCore Companion | Name, advertised coordinates, supported discovery/location/telemetry/ACK policy, supported modem and TX power settings, one explicitly selected channel slot or all reported slots and keys |

The Meshtastic preview includes other display fields for context, but they are not written. Unsupported or out-of-range values are rejected by the existing firmware driver. Meshtastic RF settings, module settings, Meshtastic channels, unselected MeshCore channels, private keys, contacts, network credentials, firmware and hardware settings are excluded. MeshCore location data is included only in the explicitly requested encrypted backup and restore preview. No location lookup or automatic advertisement is initiated.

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
