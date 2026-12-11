# SQLite relational storage (0.6.3)

Production message history and saved profiles now use relational SQLite tables instead of JSON snapshots. Windows x64/arm64 use the OS-provided System32 `winsqlite3.dll`; Linux and macOS use cgo and system `libsqlite3`. No third-party Go module is needed. Linux x64 is tested; Windows x64 is cross-built, not executed. macOS and Windows arm64 are not certified.

## Schema

Each database has a `meshbridge_meta` singleton recording store kind and schema version (currently 1). The profile database has `device_profiles` (one row per saved device profile). The chat database has:

- `radio_targets`: unique immutable protocol/identity/transport/address combinations.
- `radio_bindings`: current radio name to target mapping, independent of historical messages.
- `messages`: individual message, destination, optional channel, sender, timestamp, delivery state and unread state; foreign key to the historical target and indexes for radio, conversation and identity.
- `message_tombstones`: deleted outgoing IDs for late-event suppression during a running session; cleared during startup as in previous versions.

Foreign keys, bound parameters, full synchronization, transaction rollback and row/result bounds are enforced. Only changed rows are written; deletion may shift subsequent ordinal values. Existing in-memory archive/search logic and JSON-serialized size checks are retained; this is not an unbounded or SQL-paginated archive. Limits remain 10,000 records and 32 MiB serialized history, 64 profiles and 256 KiB serialized profiles. Tables for future mapping, telemetry, devices and firmware milestones are not yet implemented.

## Upgrade and backup

1. Stop every MeshBridge instance. Back up both `.sqlite3` databases and any original JSON files before upgrading. Do not manually delete SQLite journal files.
2. Start the current version. On first open, a 0.6.2 snapshot is preferred over legacy JSON. If neither exists a new empty store is initialized. Validated data is imported, schema metadata is committed, and the legacy snapshot table is retired in one transaction per database. Original JSON files are not changed. Invalid data, schema conflicts and failed writes cause startup failure or rollback, not silent replacement. The two independent databases are not migrated as a single cross-database transaction.
3. Verify history, profiles and pending sends. In-flight sends recover as uncertain; they are not automatically replayed.
4. Do not downgrade against the upgraded database. Older releases can recreate snapshot tables and import stale JSON. 0.6.3 refuses a database where both schema metadata and legacy snapshot coexist. Restore a verified pre-upgrade backup into a separate directory to roll back instead. Do not delete the relational database to clear history; stale JSON could be re-imported.

Paths remain `profiles.json.sqlite3` and `messages.json.sqlite3` in the user configuration directory. `-profiles PATH` and `-history PATH` specify legacy JSON paths with `.sqlite3` appended for database paths. History lock: `messages.json.lock`; profile lock: `profiles.json.sqlite3.lock`. After a crash, verify all instances have stopped before removing stale lock directories. Use distinct local paths, not shared/remote filesystems. Old versions of the JSON profile writer do not participate in the new profile lock; do not run them concurrently.

As of 0.6.7, SQLite message bodies use authenticated encryption; profiles, metadata and retained legacy files remain plaintext. Back up the database with `messages.json.sqlite3.key`. See [ENCRYPTION.md](ENCRYPTION.md) for the migration and recovery requirements. File permissions are restricted on new Unix files; Windows uses inherited directory ACLs and DPAPI for the key. Use OS disk encryption. Deleting records is not secure erasure.

Linux: install Go and `libsqlite3-dev` (or equivalent), build with `CGO_ENABLED=1`. Windows x64: `go build -o MeshBridge.exe ./cmd/meshbridge`. Runtime validation on target OS: `go test ./...`, `go vet ./...`, `python test/storage_smoke.py ./MeshBridge.exe`. On Linux use the appropriate executable name. Windows runtime and physical hardware gates remain open.

References: https://sqlite.org/c3ref/open.html, https://sqlite.org/capi3ref.html, https://learn.microsoft.com/en-us/dotnet/standard/data/sqlite/custom-versions.

0.6.8: encrypted history schema `chat-aead-v2` adds `network_proof` to messages and radio bindings. Migration preserves old ciphertext and key, and does not assign invented network evidence to old drafts.

0.6.10: saved profiles migrate from `device_profiles` to `encrypted_profiles` and `profile_key_check`; each profile is encrypted in full. The key file is `profiles.json.sqlite3.key`. The preceding plaintext schema descriptions are historical. Both database/key pairs must be retained; the original JSON is not deleted.

0.6.11: `chat-aead-v3` retains relational references but replaces sensitive plaintext columns with authenticated encrypted row payloads and opaque keyed indexes. A logical archive manifest detects record deletion and reorder on reopen. Ordinal, counts, relationships and ciphertext lengths remain visible. See ENCRYPTION.md for portable key backup/restore and limitations.

0.7 backend (verification pending): observation histories use a third encrypted database, `observations.sqlite3` with key `observations.sqlite3.key`, in the history directory, and offline map packages live in its `maps` subdirectory. Back up the database and key together. See [MAPS-TOPOLOGY.md](MAPS-TOPOLOGY.md).

0.8 backend (code complete, verification pending): administration receipts, the device inventory and firmware history use a fourth encrypted database, `audit.sqlite3` with key `audit.sqlite3.key`, in the history directory (schema `audit-aead` version 1: tables `audit_schema`, `audit_settings`, `audit_chain`, `audit_entries`, `audit_devices`, `audit_firmware`). An installation without it gets a new, empty store and key on first open; existing databases are not touched. A newer schema is refused (do not downgrade). Queries are paged and bounded (receipts 100 by default, 500 at most; devices 500; firmware events 1000), the inventory is capped at 4096 devices and 1000 firmware events per device, and exports at 20,000 receipts and 8 MiB. Retention (default: receipts 365 days and at most 100,000; devices not seen for 730 days) is applied at open, at most hourly on new receipts, and when changed; it removes receipts from the start of the chain and records the new anchor. Back up the database and key together. See [ADMIN-AUDIT.md](ADMIN-AUDIT.md) and [ENCRYPTION.md](ENCRYPTION.md).

0.8 stale-lock recovery: the single-instance lock directories (`messages.json.lock`, `profiles.json.sqlite3.lock`) now hold `owner.json` with the owner's process ID, its start time (Windows creation time; Linux `/proc/<pid>/stat` field 22) and executable name (`internal/storage/lock.go`). On start, a lock whose owner is still running (same PID and start time) is refused as before; a lock whose owner is gone (a force-terminated console or desktop) is taken over without manual cleanup. Rule for locks without an owner record (written by 0.6.21 and earlier, or by an instance killed between creating the directory and writing the record): stale only if the directory is older than 30 s **and** no other process whose executable name starts with `meshbridge` is running (Windows process snapshot, Linux `/proc/*/comm`); if processes cannot be listed (macOS, other platforms) the lock is kept and the error names the directory to remove by hand. Take-over is serialised by a short-lived `<lock>.takeover` directory so concurrent starts cannot both win. Older MeshBridge versions do not understand owner records: do not run them concurrently with this one.
