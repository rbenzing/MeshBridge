# Message history encryption (0.6.7)

SQLite message bodies are encrypted at the application layer using AES-256-GCM with a fresh random 96-bit nonce for each write. Record metadata (including destination, identity, sender, status, unread state and timestamps) is authenticated as associated data, but remains visible in the database. A key verifier rejects a missing, wrong or corrupted key even when history is empty. Message search still happens in process memory after successful authentication and decryption. This is not full-database encryption, SQLCipher, or RF encryption. Profiles, radio/endpoint metadata, conversation identifiers, record counts, and timestamps remain plaintext. Deletion, rollback of an entire archive, or tampering with non-message tables is not prevented by per-message authentication.

## Key handling

`messages.json.sqlite3.key` is created once alongside the history database. Windows uses user-scoped DPAPI (`CryptProtectData`, UI forbidden); use the original Windows account and its DPAPI credentials for restore. Linux/macOS use a 32-byte random key file with owner-only file permissions, not an OS keyring. Protect the entire configuration directory with OS access controls and full-disk encryption. Theft of both database and Unix key file defeats this protection. Malware running as the same user can access decrypted data; this is not a defense against an already compromised host. No cloud escrow, portable passphrase export, or key rotation is implemented.

## Migration and recovery

1. Stop all instances. Back up the history database, profiles, original JSON and any existing key file to a secure location. Never manually remove active SQLite journals.
2. Start 0.6.7. Legacy JSON, SQLite snapshots and the prior plaintext relational schema are supported. Encryption and schema marker (`chat-aead-v1`) are committed in the same transaction. Failure rolls back the database changes. The separate key file can remain after a failed migration, and is reused on retry.
3. Confirm history and drafts; uncertain sends remain non-replayable. Keep the new database and key together when backing up. Do not downgrade in place. If a key is lost, restore the original key; there is no decryption recovery without it. For rollback, restore a verified pre-upgrade backup to a separate directory.
4. SQLite secure-delete is enabled to reduce plaintext remnants in modified pages. It does not guarantee forensic erasure of pre-existing free pages, disk blocks, snapshots, backups, journals, or SSD copies. Original JSON remains unchanged and plaintext; remove or archive it securely only after verifying the migration. Exports, console output, operating-system swap and crash dumps may still contain plaintext. Use OS disk encryption and protect exports.

Linux unit/integration tests cover old relational and snapshot migration, key loss/replacement, row metadata/ciphertext tampering, nonce freshness, rollback, search and crash recovery. Windows DPAPI code cross-compiles; real Windows account/runtime tests remain mandatory. Full archive/metadata protection and portable key recovery are not certified. Milestone 0.6.0 remains open.

## 0.6.8 schema update

Encrypted history migrates to `chat-aead-v2` transactionally. A domain-separated HMAC key is derived from the existing protected history key; network fingerprints are part of message authentication metadata. Old records preserve their original proofless state and cannot be automatically released by the application outbox. The original key remains required. Do not downgrade.

## 0.6.10 saved-profile protection

The `profiles-aead-v1` database encrypts each complete saved profile using AES-256-GCM, a random nonce per write, and an HMAC-SHA256 opaque row identifier authenticated as associated data. Separate derived index and encryption keys prevent cross-purpose key reuse. `profiles.json.sqlite3.key` is a new independent OS-protected key; retain it with the profile database. A verifier fails closed even for empty databases. Prior JSON, snapshot and relational layouts migrate transactionally; legacy JSON is preserved and may remain plaintext. Profile row counts, ciphertext lengths, and equality of opaque identifiers across snapshots remain visible. Deletion and whole-database rollback are not detectable. Windows DPAPI runtime remains unverified. The chat archive still exposes its metadata; full database encryption and key rotation/recovery are not complete. Back up both database/key pairs before upgrading; do not downgrade in place.

## 0.6.11 protected chat schema and portable key recovery

`chat-aead-v3` encrypts complete logical records, radio targets (including endpoint and network proof), binding names and tombstone identifiers using AES-256-GCM with fresh random nonces. Separate derived HMAC-SHA256 index and encryption keys are used; the original key and proof derivation are preserved. An authenticated manifest commits to the logical archive so missing or reordered rows fail verification on reopen. Prior JSON, snapshot, plaintext relational and v1/v2 encrypted schemas migrate transactionally. Prior unauthenticated legacy fields cannot be retroactively authenticated. The schema, ordinal, row counts, equality of opaque identifiers and ciphertext lengths remain observable. This is not page-level encryption or protection against rollback of a complete database to an earlier valid version. Profile deletion or whole-store rollback is not detected by the profile format. Previously retained JSON/backups or filesystem remnants may contain plaintext. Full-disk encryption remains recommended.

For offline key recovery, export each original key separately before losing access to it. Stop all instances. Use a strong unique passphrase (at least 16 UTF-8 bytes) supplied through redirected stdin from a trusted password manager or protected input file. Do not put secrets in command arguments, shell history or unprotected files. Examples (shell syntax; replace paths):

```sh
meshbridge -key-export chat.mbkey -key-file messages.json.sqlite3.key -key-purpose chat < /secure/passphrase-input
meshbridge -key-export profiles.mbkey -key-file profiles.json.sqlite3.key -key-purpose profiles < /secure/passphrase-input
```

Store the bundles, corresponding database backups, and passphrases separately and securely. Each bundle contains only one encryption key (not the SQLite database). It is protected by a random 128-bit salt, PBKDF2-HMAC-SHA256 (600,000 rounds), random 96-bit AES-GCM nonce, and authenticated version/purpose header. Restore into a separate directory containing the matching database backup, with the original key path absent:

```sh
meshbridge -key-restore chat.mbkey -key-file messages.json.sqlite3.key -key-purpose chat < /secure/passphrase-input
meshbridge -key-restore profiles.mbkey -key-file profiles.json.sqlite3.key -key-purpose profiles < /secure/passphrase-input
```

Restore wraps the recovered key for the current OS account (DPAPI on Windows, owner-only key file on Unix). Neither operation overwrites existing files. Verify the recovered database by opening it with MeshBridge; the existing key verifier rejects a mismatched key. Do not remove a working key to test recovery against your only database copy. Lost passphrases and keys cannot be recovered. No automatic key rotation is provided. Linux tests cover both database restores, wrong passwords, wrong purpose, tampering and no-overwrite. Windows cross-compilation is not DPAPI runtime verification.

## 0.7 key recovery for every encrypted store

There are three encrypted stores, each with its own key. **Back up all three.**

| Purpose | Database | Key file |
|---|---|---|
| `chat` | `messages.json.sqlite3` | `messages.json.sqlite3.key` |
| `profiles` | `profiles.json.sqlite3` | `profiles.json.sqlite3.key` |
| `observations` | `observations.sqlite3` (maps, topology and telemetry history) | `observations.sqlite3.key` |

Offline map packages (`maps/`) are not encrypted and have no key.

`meshbridge -key-list` prints every purpose and its key file for the current (or `-history`/`-profiles`) locations. `-key-file` is now optional: without it, the purpose's key file from that list is used. Examples:

```sh
meshbridge -key-list
meshbridge -key-export observations.mbkey -key-purpose observations < /secure/passphrase-input
meshbridge -key-restore observations.mbkey -key-purpose observations < /secure/passphrase-input
```

The purposes come from one registry: `vault.Purposes()` defines the bundle purpose byte (chat 1, profiles 2, observations 3; entries are only appended), and `application.KeyFiles` maps each purpose to its key file. `TestKeyRegistryCoversEveryStore` opens the application and fails if any `.key` file it creates is missing from the registry, or if the registry and the vault purposes differ, so a future encrypted store cannot be left out of key backup. `TestObservationKeyRecoveryRoundTrip` exports the observations key, deletes it, confirms startup refuses without it and creates no replacement, confirms a wrong passphrase and a wrong purpose are refused without writing a key file, restores it, and reads the history back. An older MeshBridge cannot restore an `observations` bundle (unknown purpose byte).

All three stores share one row-encryption implementation (`internal/vault/rows.go`: AES-256-GCM, base64(nonce‖ciphertext‖tag), HMAC-SHA256 indexes, HMAC-derived subkeys). Their on-disk formats are unchanged by the consolidation. Cross-version runs, in which the binary built from main before the change writes and the changed binary reads (and the reverse for profiles), are recorded in `docs/evidence/0.7-maps-backend/`.

## 0.6.21 secrets in transit and in memory

Scope: MeshCore remote-login passwords, Meshtastic channel PSKs and other secret settings fields, MeshCore channel secrets, the Meshtastic admin session passkey, and settings/key backup passphrases.

What is protected (tested):

- **API responses and errors.** No response body echoes a supplied password, PSK, channel secret or passphrase, on success or failure. Failures covered: wrong revision, missing confirmation, invalid encoding or length, wrong JSON type, malformed JSON, a secret sent as the value of an unknown field, a rejected login, an unknown node, a wrong passphrase and a corrupt bundle. Session state, session events and the standard logger were also checked. Every check covers the raw, base64, hex and byte-list forms. Tests: `internal/webapp/secrets_test.go` (`TestMeshtasticSecretsNeverEchoed`, `TestMeshCoreSecretsNeverEchoed`).
- **Remote-login passwords.** These are never logged or stored. `RemoteLoginRequest` formats as `[redacted]`.
- **Meshtastic admin session passkey.** It is cleared after each exchange and never returned.
- **Meshtastic section reads and edit results.** Secrets are redacted unless the client explicitly asks for them (`secrets=1`, or `allowSecrets` for writes).
- **Backup secrets.** These leave the application only inside a passphrase-encrypted bundle, and only when they are explicitly included.
- **HTTP request bodies.** Bodies are read into a handler-owned buffer that is cleared after decoding.
- **Native BLE writes.** A native BLE write hands the OS call a link-owned copy of the frame, never the caller's slice. The copy is zeroed once the OS call returns, including a late return after a timeout. Read buffers are zeroed after delivery or abandonment, and nothing is retransmitted. Tests: `internal/transport/ble_native_buffer_test.go`.

What is not protected:

- **Error-message content.** Error messages may quote a JSON field name, or one offending character of malformed JSON. A secret typed into a field name (key) position is therefore echoed.
- **Go strings and copies.** Passwords and passphrases arrive as Go strings, which cannot be zeroed. The JSON decoder, `net/http`, the garbage collector and the protocol encoders may keep further copies until that memory is reused.
- **A stuck OS call.** An OS Bluetooth call that never returns keeps its buffer, and therefore the frame, until the process exits.
- **Long-running remote operations.** A remote operation that outlives its HTTP deadline still holds its request until it completes.
- **Explicitly requested secrets.** Any holder of the local API token can read secrets explicitly with `secrets=1`.
- **Outside the process.** OS swap, hibernation files, crash dumps, the Windows Bluetooth stack, and webview or browser memory are outside MeshBridge's control.

The audit greps and findings are recorded in `docs/evidence/0.6.21-security/secret-audit.txt`.
## 0.8 administration audit store (code complete, verification pending)

A fourth encrypted store holds the administration receipts, the device inventory and the firmware history: `audit.sqlite3` with key `audit.sqlite3.key`, beside the chat history database. Its recovery purpose is `audit` (bundle purpose byte 4; an older MeshBridge cannot restore an `audit` bundle). **Back up all four database/key pairs.**

| Purpose | Database | Key file |
|---|---|---|
| `audit` | `audit.sqlite3` (receipts, inventory, firmware history) | `audit.sqlite3.key` |

```sh
meshbridge -key-export audit.mbkey -key-purpose audit < /secure/passphrase-input
meshbridge -key-restore audit.mbkey -key-purpose audit < /secure/passphrase-input
```

Format (`audit-aead`, schema 1, `internal/audit`): the same row encryption as the other stores (`internal/vault/rows.go`), with four HMAC-derived subkeys: row encryption, opaque device index, entry/state digests and the receipt chain. A key check fails closed on a wrong or missing key even for an empty store; a key without its database, a database without its key, a foreign database and a newer schema are refused. Encrypted: every receipt's content (radio session name, device identity, addressed node, target, changed field names, acknowledgements, digests, restart plan, error class, application version), every inventory record (identity, model, firmware, transport) and every firmware event. Plaintext, but bound into each entry's digest and authenticated encryption: sequence number, receipt ID (random), entry kind, time, opaque device index (HMAC of protocol and identity), operation ID and outcome; the retention settings are plaintext. Secret values (keys, passwords, PINs, passphrases) are never given to the store: receipts carry field names and keyed digests of redacted states only.

Tamper evidence: receipts are an append-only hash chain (each entry's link is an HMAC over its sequence, digest and the previous link, under a store-derived key), with an authenticated chain-state record (anchor and head). `GET /api/audit/verify` reports the first break: a modified, removed, reordered or inserted entry, a forged deletion, a truncated end or a modified chain state. A damaged chain state blocks new receipts, and so every administrative write, until the operator deletes all receipts. Limits: replacing the whole database and its chain state with an older copy (whole-file rollback) is not detectable; retention and deletion remove entries whose integrity can no longer be checked; anyone holding the key (the user's account) can write a valid chain. See [ADMIN-AUDIT.md](ADMIN-AUDIT.md).

Tests (`internal/audit/store_test.go`): wrong key, missing key, key without database, foreign database, newer schema, tamper cases for each break reason, chain-state tamper fails closed and recovery by delete-all, secrets and identifiers absent from the database file, retention, paging bounds, export redaction, concurrent writers. `internal/application/audit_test.go`: an installation without the audit store opens unchanged and gets a new store (other key files byte-identical), a newer audit schema stops startup, and the `audit` key recovery round trip. `TestKeyRegistryCoversEveryStore` covers the new key file. Windows DPAPI runtime and cross-account behaviour of this key are covered by the same open `sqlite-encrypted-storage` evidence as the other keys; no separate claim is made.
