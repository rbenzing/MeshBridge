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
