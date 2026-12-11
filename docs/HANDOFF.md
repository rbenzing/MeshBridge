# Development handoff: MeshBridge 0.6.21

**Application:** v0.6.21, licensed GPL-3.0-only. **Environment used:** Windows 11 Pro x64 10.0.26300, Go 1.27.5 (portable, `%LOCALAPPDATA%\Programs\golang\go1.27.5`), Node 24.22.1, Python 3.14.10, WebView2 158, Wails v2.14.0. **GA status:** not ready. Physical radios have not been available.

| Before 0.7.0 | Count | Criteria |
|---|---:|---|
| Pass | 7 | core-backend, database-foundation, serial-code, meshtastic-subset, meshcore-subset, multi-radio, chat-subset |
| Open (implementation) | 1 | meshcore-admin: Go side complete; the UI for self telemetry, strand-risk and password routes is in progress |
| Blocked | 11 | desktop-stack (Go dependency audit: govulncheck is blocked by the session permission policy, so the operator must run it); generated-protobufs (independent QA review pending; licensing resolved by the GPL-3.0 relicense); sqlite-encrypted-storage (cross-account DPAPI check: run `scripts/dpapi_cross_account.ps1` elevated); cp2102-hardware, meshtastic-config, meshtastic-hardware, meshcore-hardware, native-ble, ble-hardware, notifications-and-network-identity, runtime-chat-validation (physical radios) |

**Operator actions that unblock gates:**
1. In `.` and in `desktop/`, run `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`, then record and review the output.
2. Run `scripts\dpapi_cross_account.ps1` from an elevated PowerShell.
3. Attach verified Heltec boards: two Meshtastic and two MeshCore (USB and BLE), with known firmware (Meshtastic v2.7.26 and MeshCore companion v1.19.0 are the pinned contracts). Then run the hardware criteria in GA-EXECUTION-PLAN Stage A.

**Owner decisions on 2026-12-10:** relicense to GPL-3.0-only; start 0.7.0 code before the earlier gates close (tracked as code complete, verification pending; the gate script is unchanged).

**Verification of 0.6.21** (commit recorded in `docs/evidence/0.6.21-release/commit.txt`, all on this Windows host):
- `desktop/build-windows.ps1 -Locked -NativeSmoke` exit 0;
- `scripts/collect_validation.py` exit 0 (go test, vet, host build, compiled SQLite restart smoke);
- `test/e2e_browser_chat.py` 12/12;
- gate unit tests OK;
- `milestone_gate.py 0.7.0` exit 1 as expected.
- `-race` is unavailable because there is no C toolchain.

Per-workstream evidence is in `docs/evidence/0.6.21-*` and `desktop/evidence/`.

**Team method used:** a coordinator plus role engineers (desktop, Meshtastic, MeshCore, transport, storage/security, QA, GIS) working in isolated git worktrees, with coordinator review and an independent QA review before any ledger change.

---

# Previous handoff: MeshBridge 0.6.20 (historical)

**Application baseline:** v0.6.20. **Handoff:** documentation, agent assignments, and evidence only. **GA status:** not ready. This package preserves the current executable source; no new runtime features or milestone closures are claimed.

## Why development is being transferred

The current environment cannot resolve the Go/npm dependency registries and lacks a Windows runtime and physical Heltec radios. Local simulator and backend development is possible, but completing the earlier milestone gates requires these external resources. The user requested a handoff rather than continuing indefinitely with a fixed gate count. This is the point at which the next environment should take over. Do not repeat twenty incremental patches without targeting gate closure.

| Status before 0.7.0 | Count |
|---|---:|
| Passed | 6 |
| Open implementation | 2 |
| Blocked (dependency/runtime/hardware) | 11 |
| Total unresolved | 13 |

Four later ledger entries (0.7.0, 0.8.0, 0.9.0, 1.0.0) are also open: **17 unresolved overall**. The 13 count is only the existing 0.1–0.6 scope. A blocked label does not guarantee code completion: generated protobufs, native BLE, desktop parity and other code are still missing.

## First actions on the next development machine

Use a Windows 11 x64 environment with network access, Go (root module declares 1.23.2; choose a supported compatible toolchain and record it), Python 3, Node 22/npm, WebView2, CP2102 VCP driver if needed, Bluetooth LE hardware, and access to the firmware repositories and protobuf toolchain. Obtain a Heltec board with verified revision and frequency band, known installed firmware, and a second compatible radio for real interoperability tests. Test MeshCore USB and BLE companion variants separately if the firmware build requires it. Do not assume the requested V3/R8 identifier uniquely establishes the board; verify model and firmware target before any flash. Other OS testing is required if advertised as supported.

From the extracted repository root:

```powershell
# 1. Record environment and confirm dependency access.
go version
node --version
npm --version
python --version
Resolve-DnsName proxy.golang.org
Resolve-DnsName registry.npmjs.org
# 2. Target database/DPAPI first (no desktop module downloads required).
python scripts/collect_validation.py --output validation-0.6.20-windows
# 3. Resolve real desktop dependencies, build, exercise native bindings.
.\desktop\build-windows.ps1 -NativeSmoke
# 4. Review generated desktop/go.sum and desktop/frontend/package-lock.json,
#    then verify repeatability with the locked mode.
.\desktop\build-windows.ps1 -Locked -NativeSmoke
# 5. Check gate status (expected to exit 1 until ledger evidence is accepted).
python scripts/milestone_gate.py 0.7.0
```

Review the evidence; the collector does not edit gates or validate hardware. If the Windows DB and DPAPI/recovery tests pass and the reviewer confirms the actual criterion, the 13 count can fall to 11 even before the native build is complete. Do not promise that reduction until review. Repair any failing tests instead of weakening them. Run native UI parity and real dialog tests, not merely process startup. Inspect `.github/workflows/desktop-preview.yml` and `storage-validation.yml`; these are existing workflow definitions, not proof of completed CI runs.

## Current application state / navigation

| Area | Main paths | State |
|---|---|---|
| Go app and bridge | `cmd/meshbridge`, `internal/application` | Shared core and request bridge implemented |
| Browser host | `internal/webapp`, `internal/webapp/ui` | Current packaged Windows host; runtime UI not signed off |
| Native desktop | `desktop/`, `desktop/frontend/src` | Wails/React source preview, dependency-backed build/parity unverified |
| USB/TCP/BLE | `internal/transport`, `internal/radios`, `internal/session` | Windows/Linux serial and TCP code; browser-mediated BLE only; macOS serial absent |
| Meshtastic | `internal/protocol/meshtastic`, `internal/session/*config*`, `internal/session/display_admin.go` | Hand-coded bounded wire subset, chat, nodes, position, telemetry, some authenticated local settings; official generated protobufs absent |
| MeshCore | `internal/protocol/meshcore` | Companion subset, contacts, messaging, channel and local settings/RF operations; no full repeater/room administration |
| Backups | `internal/radios/settings_backup.go`, `internal/vault/settings.go` | Encrypted scoped backups, not atomic/full firmware snapshots |
| Data protection | `internal/chat`, `internal/storage`, `internal/vault`, `internal/radios/profiles*` | Relational encrypted records, portable key recovery; Windows DPAPI runtime pending; no full-file rollback protection; structural metadata visible |
| Notifications and outbox | `internal/notify`, `internal/networkproof`, `internal/radios/history.go` | Code and simulator tests; native display and full live identity verification pending |
| Roadmap | `docs/MILESTONE-GATES.json`, `docs/PHASE-TRACKER.md`, `PLAN.md` | Authoritative gate ledger; next minor locked |

The historical README and validation notes include descriptions from earlier versions; do not treat those descriptions as the latest capability matrix. Reconcile them with current code as part of the next patches. Do not run both hosts concurrently on the same databases. Preserve the database and its matching key file, along with any old plaintext backups; migrations do not securely erase old disk remnants.

## Evidence from this handoff

`handoff-evidence/` contains the actual Linux Go test, vet, Python gate test and gate command outputs, baseline archive fingerprint and environment notes. Go tests ran successfully (some cached results); no new full race, Windows runtime, native dependency-backed build, browser UI, or physical tests ran in this handoff. The preceding v0.6.20 validation notes are historical evidence, not re-executed results. The executable ZIP from v0.6.20 remains a Windows browser-host cross-build, **not** a native Wails binary.

## Agent workflow

Read `../AGENTS.md`, the execution plan and each role profile. Lead agent assigns a gate ID, owner, allowed paths, required tests and evidence location. Implementer returns code and evidence; QA/reviewer verifies independently, and coordinator updates the acceptance ledger only after review. Use a new patch for code changes. For each milestone finish all subwork, run release gates, and produce source and reproducible build packages. Full GA requires finishing 0.7 maps/topology, 0.8 firmware administration, 0.9 hardening and 1.0 release acceptance, not merely closing the current 13.
