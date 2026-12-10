# Validation — 0.6.0
- PASS: Go unit/integration tests, vet, race detector (Linux, Go 1.23.2).
- PASS: both firmware simulators: offline queue, explicit release after reconnect, incoming/outgoing archive and process-store reopen; duplicate dispatch rejected; cross-radio and target mismatch rejected.
- PASS: storage lock, uncertain state after reopening an in-flight record, search, pagination, unread tracking, tombstone/late status handling, corrupt queue rejection and failed persistence without in-memory commit.
- PASS: authenticated history API, immediate send, offline queue, cross-radio delete rejection, search and cancel.
- PASS: JavaScript syntax checks (app.js, ble.js, history.js).
- PASS: Linux build and version output; Windows amd64 cross-compilation (not executed on Windows).
- BLOCKED: Chromium browser smoke test in test/browser_smoke.py, `ERR_BLOCKED_BY_ADMINISTRATOR` at local application URL. No visual/runtime or notifications certification.
- OUTSTANDING: physical USB/CP2102/BLE, native BLE, generated protobufs, full firmware administration, Wails/React, SQLite, archive encryption, map/topology, signed packaging. Existing MeshCore early ACK correlation caveat remains. No GA claim.

## 0.6.1 remediation
- PASS: all Go tests, vet, race detector; Meshtastic fuzz run (17,651 executions).
- PASS: routing variant, destination, source and channel regression fixtures; invalid text rejection.
- PASS: milestone gate tests (4), current 0.7.0 gate correctly blocks with 13 unresolved criteria.
- PASS: Linux build and version output, Windows amd64 cross-build only.
- CI workflow added but not executed on GitHub. The gate enforces ledger completeness and status, not independent proof of evidence.
- BLOCKED: original external dependencies (DNS resolution failed), physical hardware, runtime browser verification. No milestones closed.
- Schema reference used for routing: https://github.com/meshtastic/protobufs/blob/master/meshtastic/mesh.proto (Routing, Data, MeshPacket). This does not replace official generated bindings.

## 0.6.2 SQLite foundation remediation
- PASS: Linux Go unit/integration tests, vet and race detector, including SQLite transaction rollback, restart, corruption rejection, profile/history import, lock isolation, and persistence failure without in-memory commit.
- PASS: compiled Linux executable with actual SQLite-backed simulator chat and profile API; restart preserves both stores; independent Python SQLite integrity check passed.
- PASS: Windows x64 cross-build and cross-vet (not runtime execution); four existing milestone gate tests.
- BLOCKED: Wails/React and other module downloads (DNS resolution failure), Windows runtime and hardware, browser runtime. Windows/Linux CI workflow added but not executed remotely.
- OPEN: normalized schema, application-level storage encryption and remaining milestones. Gate 0.7.0 still blocks with 13 unresolved acceptance criteria.

## 0.6.3 relational SQLite remediation
- PASS: Linux Go unit and integration tests, vet, and race detector; original JSON imports plus 0.6.2 SQLite snapshot upgrade, Unicode/quoted/NUL bound values, nullable channels, 32-bit unsigned radio fields, migration DDL rollback, multi-row write rollback, identity history preservation, schema/downgrade guards and restart recovery.
- PASS: compiled Linux executable HTTP persistence and restart smoke; independent Python SQLite integrity/foreign-key checks and relational table assertions.
- PASS: Windows x64 application cross-build, cross-vet, and test binary compilation (using `-exec=true`, no Windows tests executed). Four milestone gate tests pass; 0.7.0 correctly blocked with 13 criteria unresolved.
- BLOCKED: dependency downloads still fail DNS resolution; no Windows/macOS runtime or real Heltec/BLE validation. No minor milestone sign-off. Relational current-scope schema implemented; app-level encryption, desktop stack, and remaining acceptance criteria outstanding.

## 0.6.4 desktop architecture remediation
- PASS: Root Go unit/integration tests, vet, race detector, and native-bridge tests for raw/Meshtastic/MeshCore simulators, history, profile persistence, session isolation, invalid operations, path collisions and closed lifecycle rejection.
- PASS: Linux compiled application SQLite API/restart smoke; Windows x64 browser-host cross-build; milestone gate tests. No Windows execution performed.
- PASS: TypeScript TS/TSX syntax transpilation (not dependency-backed typecheck), JavaScript build script syntax and Python smoke test syntax.
- BLOCKED: Go proxy DNS lookup and npm registry EAI_AGAIN; no Wails binary, dependency lockfiles, full TS typecheck or UI runtime results. Connected Windows build and UI test workflow provided but not executed. Real hardware, native BLE and native notifications remain open. No milestone sign-off.

## 0.6.5 desktop verification remediation
- PASS: Linux root Go unit/integration tests, vet and race detector, including new native export type/size and exclusive file-write tests.
- PASS: Linux compiled executable SQLite API persistence/restart smoke, Windows x64 browser-host cross-build, cross-vet and test binary cross-compilation (not runtime). Four milestone gate unit tests pass; 0.7.0 remains blocked with 13 unresolved criteria.
- PASS: standalone TypeScript API strict typecheck, TS/TSX syntax transpilation, native smoke JS and other JS syntax checks, Python smoke syntax.
- BLOCKED: DNS resolution for proxy.golang.org and registry.npmjs.org. Actual Wails and React dependency-backed build, native smoke, browser runtime, Windows hardware and lockfiles remain unverified. The tagged smoke harness, Windows build script and CI changes are source-only and have not executed on Windows. No milestone closed.

## 0.6.6 configuration remediation
- Linux unit/integration tests include MeshCore slot lifecycle, key redaction, stale revision including same-name key change, mismatched slot, invalid key, wrong radio identity, and bridge integration; Meshtastic channel decode, redaction, section inventory, and simulator synchronization.
- Full firmware settings, physical hardware, native Wails/React build, and the existing 13 acceptance criteria remain unclosed. No minor advancement.
- PASS: Go unit/integration suite, vet, race detector, compiled Linux SQLite process/API/restart test, 4 milestone gate tests, browser JavaScript syntax, standalone API TypeScript typecheck, TSX syntax transpilation, Windows x64 browser-host cross-compilation. No Windows execution or full React dependency-backed typecheck.

## 0.6.7 — Message encryption and all-radio unread
- PASS: Linux Go tests, race detector, vet; old relational migration, legacy JSON/snapshot migration, authenticated encryption and metadata, nonce uniqueness, missing/incorrect key even for an empty archive, tamper rejection, transaction rollback, restart recovery, search, and all-radio unread accounting/bridge tests.
- PASS: compiled Linux executable HTTP/SQLite restart smoke, including independently inspected SQLite metadata, no plaintext test message in the current database, and intact decrypted history on restart; JavaScript syntax, standalone strict API TypeScript typecheck, TSX syntax transpilation and four milestone-gate tests.
- PASS: Windows x64 cross-build, cross-vet, and test binary compilation (not Windows execution). Browser smoke attempted: navigation failed with ERR_BLOCKED_BY_ADMINISTRATOR. Registry DNS resolution still unavailable. Native desktop build, Windows SQLite/DPAPI runtime, browser UI/notification runtime and hardware validation not performed.
- Message encryption is field-level, not whole database; metadata and profiles are visible, Unix key is permission-restricted only, retained legacy data may be plaintext, and secure erasure is not guaranteed. Native notifications and network identity verification still open. All 13 prior acceptance criteria remain unresolved; minor gate stays locked.

## 0.6.8 — Network binding and notification remediation
- PASS: Go unit/integration tests on Linux, vet, race detector, installation-keyed proof domain separation, Meshtastic simulated RF changes/missing active keys, MeshCore same-name PSK changes and stale outbox rejection, encrypted v1-to-v2 migration and persistence, fake-sink native notification opt-in/coalescing/failure/cleanup, and compiled SQLite HTTP/restart smoke.
- PASS: Windows x64 cross-build, cross-vet, and test binary cross-compilation (`-exec=true`, not Windows execution). Browser JavaScript syntax and standalone API TypeScript strict typecheck. Native React build and actual OS notification display remain unverified.
- No acceptance criteria closed: 3 open implementation criteria, 10 blocked validation/dependency criteria. Criterion 12 now has implemented network binding and notification code but remains externally blocked because firmware report completeness/freshness and native/browser runtime are unverified. The 0.7.0 gate remains locked. See NETWORK-IDENTITY.md for limitations and validation procedure.

## 0.6.9 — Device configuration
- Go unit/integration tests, vet and race detector passed on Linux.
- MeshCore simulator tests: fresh identity and name verification, confirmation, readback, stale edit refusal and clock update; desktop Go bridge route tested.
- Meshtastic fixed-byte OLED fixture, malformed wire rejection and session snapshot tests passed.
- Browser JS syntax and Windows x64 cross-build checked. Native dependency-backed UI and physical radio validation are not claimed.

## 0.6.10 — Profile encryption and settings reports
- Linux `go test ./...`, `go vet ./...`, `go test -race ./...`, compiled SQLite process/API restart smoke: PASS.
- Profile migration from JSON, snapshot and relational schemas; missing/wrong keys (including empty store), ciphertext tampering, restart and failed mutations: PASS.
- Both firmware simulator report exports, disconnected-session rejection, redaction and native bridge integration: PASS.
- Windows x64 browser-host cross-compilation: PASS; Windows runtime, native Wails/React build and physical radio tests not run.

## 0.6.11 — Protected chat schema and recovery
- PASS Linux Go tests, vet, race detector, compiled SQLite process/API/restart smoke, four milestone gate tests.
- PASS plaintext and v1/v2 encrypted migration, raw file marker absence, record/index/binding/target/manifest tamper and deletion rejection, rollback, recovery of both SQLite key files, PBKDF2 known-answer vector, wrong password/purpose, no overwrite.
- PASS Windows x64 cross-build, cross-vet and test binary cross-compilation (`-exec=true`, not test execution).
- Windows SQLite/DPAPI and native runtime, dependencies and physical validation remain outstanding. No formal gate closes; 2 implementation criteria open, 11 externally blocked, 6 passed (13 unresolved of 19).

## 0.6.12 — Local display admin
- PASS Linux Go unit/integration tests, vet, race detector, fixed-byte get-config request, unknown display field preservation, malformed/duplicate fields, wrong-radio/stale/unconfirmed edits, local simulator ACK and readback, correlation and timeout cleanup, Go bridge integration and compiled SQLite process/API restart smoke.
- PASS browser settings JavaScript syntax, standalone strict API TypeScript typecheck, Windows x64 browser-host compilation, four gate tests. Native desktop dependency-backed build, browser runtime, physical firmware validation and Windows runtime remain unverified. No gates closed: 6 passed, 2 open, 11 blocked, 13 unresolved before 0.7.0.

## 0.6.13 — Extended local firmware settings
- PASS Linux Go unit/integration tests, vet and race detector; signed-coordinate command fixture, invalid coordinates and ambiguous operation rejection, stale-position refusal, reset/readback; display carousel/bold/motion edits, default values, duplicate/overflow rejection and untouched-field preservation; both protocol simulator/bridge integration and position exclusion from status/report.
- PASS compiled SQLite process/API/restart smoke, browser JS syntax, TypeScript transpile syntax (not dependency-backed typecheck), Windows x64 browser-host cross-build and four milestone gate tests. Native desktop and physical device runtime unverified. No formal gate closed (6 passed, 2 open, 11 blocked before 0.7.0).

## 0.6.14 — Companion policy and host evidence
- Linux host validation collector passed Go version, fresh Go tests, vet, race, compiled host build and SQLite process/API/restart smoke. Additional fixed-byte and simulator fixtures exercise v3/v5/v7 policy writes, stale identity/policy, invalid and ambiguous edits; bridge integration tested.
- Browser JS syntax, standalone API TypeScript strict typecheck and TSX syntax transpilation; Windows x64 browser-host cross-build. Actual React/Wails build, Windows runtime and physical firmware not executed.
- Host collector is evidence gathering only, not a sign-off. `python scripts/collect_validation.py --output validation-0.6.14 --native` on Windows attempts storage/DPAPI tests and native smoke; report and logs require review. No formal acceptance gate closed.

## 0.6.16 — Scoped encrypted settings backup
- PASS: Linux Go unit/integration tests, vet, race detector, compiled SQLite process/API/restart smoke, four milestone-gate tests. New backup round-trip tests for both simulator protocols (display, name, position and policy), tamper/wrong-passphrase/invalid-size rejection, stale preview, cross-protocol and reconnect invalidation, explicit confirmation and replay rejection.
- PASS: browser JavaScript syntax, standalone strict TypeScript API check, TSX transpilation syntax and Windows x64 browser-host compilation. No Windows runtime, dependency-backed native desktop compilation or physical firmware validation.
- Gate count unchanged: 6 passed, 2 implementation open, 11 externally blocked. Scope is deliberately restricted to settings with implemented read/write/readback operations. The next minor remains locked.

## 0.6.17 — MeshCore encrypted channel backup
- PASS Go unit/integration tests, vet, targeted race checks for protocol/meshcore, radios, session and new application channel round-trip test; exact key readback, wrong identity, stale key edit, empty secondary slot restore, primary deletion rejection and preview redaction. Full race suite exceeded execution window; no full-race sign-off.
- PASS compiled SQLite process/API/restart smoke, browser settings JavaScript syntax, standalone API TypeScript strict check, TSX transpilation syntax, Windows x64 browser-host compilation, four milestone-gate tests. Native dependency-backed build and runtime, browser runtime, Windows execution and hardware not verified.
- Gate count unchanged: 6 pass, 2 open, 11 blocked.

## 0.6.18 — Inventory backup
Simulator bridge regression covers full inventory export, redaction, same-name key differences, per-slot restore and stale preview rejection. Native and physical validation remain required.

## 0.6.19 — RF administration
- PASS fresh Linux Go suite and vet; fixed-byte RF command fixture, invalid/cross-band/power bounds, stale settings, wrong radio, explicit confirmation, separate modem/power writes and readback, old network proof invalidation and replacement after reading channel inventory. Simulator-backed Go bridge encrypted RF backup and separate restore round trip.
- PASS targeted race detector for MeshCore protocol, radios, session and application settings backup round trip; compiled Linux HTTP RF read/write smoke and SQLite process/API/restart smoke; Windows x64 browser-host cross-build (no Windows runtime); standalone API strict TypeScript typecheck, TSX transpilation and browser settings JS syntax; four milestone gate tests.
- Dependency access remains unavailable; native desktop, actual radio/firmware and Windows runtime verification still blocked. RF band/power constraints are conservative client policy, not regulatory or hardware certification. 6 passed, 2 open, 11 blocked; no formal gate closed. To target the database and encryption gates without needing desktop dependencies, run `python scripts/collect_validation.py --output validation-0.6.19` on a Windows 11 host with Go and Python installed and return the evidence logs for review.

## 0.6.20 — Meshtastic typed local administration
- PASS fresh Linux `go test -count=1 ./...` and `go vet ./...`; fixed-byte device read request, malformed/duplicate/read-only/out-of-range rejection, unknown-field preservation, variant and radio correlation, stale session rejection, three-section simulator and Go bridge writes/readback, encrypted extended backup and per-section restore with stale-preview rejection.
- PASS targeted race tests in Meshtastic, session and application packages; browser JS syntax and React TSX transpilation (not full dependency-backed typecheck); compiled SQLite process/API/restart smoke; Windows x64 browser-host cross-build (not runtime); four milestone gate tests.
- Unresolved: other configuration/module variants and channels, generated schema dependencies, independent hardware, native desktop compilation and external runtime verification. The acceptance ledger remains 6 passed, 2 open and 11 blocked, with 13 unresolved before 0.7.0. No gate status changed. The backup is a supported-field snapshot, not an atomic or full radio backup.
