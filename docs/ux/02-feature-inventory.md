# 02 — Feature inventory and destinations

The bridge allowlist in `internal/application/bridge.go` (85 routes on `main`, identical in every worktree checked
on 2026-12-11) plus the methods bound by `desktop/native.go` and `desktop/main.go` are the authoritative list of
what the desktop app can do. This document maps **every** route and native call to the capability a user would
name, its experience level and its destination in the new architecture ([03](03-information-architecture.md)).
Nothing in the current app may lose its destination; any capability without a row here is a defect in this
document.

## Levels

| Level | Meaning | Shown in |
|---|---|---|
| **E** Essential | Needed by most owners for a working radio and everyday use | Standard and Advanced, in primary positions |
| **I** Intermediate | Useful, understandable in one sentence, recoverable if wrong | Standard and Advanced, in secondary positions (tabs, menus, panels) |
| **A** Advanced | Low-level parameters, diagnostics, manual overrides, operator workflows, anything that can strand a node | Advanced only, or in Standard behind an explicit "Show advanced settings" disclosure ([05 §1](05-modes-onboarding-config.md#1-standard-and-advanced-experience)) |

Destinations use `Page › Tab › Element`. Page names: Overview, Messages, Nodes & map, Configuration, Maintenance,
Remote nodes, Diagnostics (radio workspace); Radios, Activity, Settings, Help & support (application). The shell
elements are the radio switcher, status bar, command palette and toasts.

## 1. Bridge routes (85)

### 1.1 Application, sessions and connection (19)

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `version` | GET | Application version | E | Status bar (right), Help & support › About. Read once at start (not polled). |
| `radios` | GET | List radio sessions with connection state, retrying flag, last error, spec | E | Shell poller → radio switcher, Radios › Sessions table, status bar, Overview |
| `radios/add` | POST | Create a radio session | E | Radios › Sessions › "Add radio" flow (also onboarding) |
| `radios/remove` | POST | Remove a radio session (history retained) | I | Radios › Sessions row menu "Remove radio…" (confirm dialog; disabled for `default` with the reason) |
| `profiles` | GET | Saved connections | E | Radios › Saved connections; Add-radio flow "Use a saved connection"; Overview quick connect |
| `profiles/save` | POST | Save a connection | E | Add-radio flow final step "Save this connection"; Connection panel "Save as saved connection…" |
| `profiles/delete` | POST | Delete a saved connection | I | Radios › Saved connections row menu "Delete…" (confirm dialog) |
| `devices` | GET | Scan USB/COM serial ports (name, VID:PID) | E | Add-radio flow › USB step (runs on entry, "Rescan"); Connection panel; Diagnostics › Troubleshooting › Serial ports |
| `connect` | POST | Connect a session with transport, address, firmware, baud, auto-reconnect | E | Add-radio flow; Connection panel; Overview "Connect"; switcher row menu; Radios row action |
| `disconnect` | POST | Disconnect | E | Same places as connect |
| `state` | GET (cursor) | Live session state: connection, sync, local node, nodes, channels, display, MeshCore device/self/contacts/messages, event log | E | Shell poller for the selected radio → Overview, Messages (identity/target), Nodes & map, Configuration context, Diagnostics › Console |
| `ble/scan` | GET | Bluetooth scan status and results | E | Add-radio flow › Bluetooth step; Connection panel |
| `ble/scan/start` | POST | Start an OS Bluetooth scan (1–30 s) | E | Same; duration is Advanced (default 10 s) |
| `ble/scan/cancel` | POST | Cancel the scan | E | Same; also the job indicator |
| `notifications` | GET | Native notification state and last error | I | Settings › General › Notifications (read on open and at start) |
| `notifications/set` | POST | Turn content-free native notifications on/off | I | Settings › General › Notifications switch; command palette |
| `history/unread` | GET | Unread total and per radio | E | Shell poller → sidebar Messages badge, switcher rows, status bar, window title |
| `send` | POST | Raw console send (text or hex, optional LF) | A | Diagnostics › Console composer (raw-protocol sessions) |
| `chat` | POST | Send a Meshtastic text (channel or direct) | E | Messages composer "Send" (Meshtastic, connected and synchronized) |

### 1.2 Messages and history (6)

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `meshcore/chat` | POST | Send a MeshCore text (channel or contact) | E | Messages composer "Send" (MeshCore, synchronized) |
| `history` | GET | Persistent messages: search, conversation filter, current-identity filter, paging, target, readiness | E | Messages (conversation list + thread); Overview › Recent messages |
| `history/queue` | POST | Save a draft to the outbox (never transmits) | I | Messages composer "Save to outbox" (shown when the radio cannot send now, or chosen from the Send split button) |
| `history/dispatch` | POST | Release a queued draft to the recorded radio (transmits once) | I | Messages › thread › queued message "Release to radio" (confirm dialog) |
| `history/read` | POST | Mark records read | E | Messages: records become read when shown in the focused thread; "Mark all as read" in the thread menu |
| `history/delete` | POST | Delete a local record or cancel a draft | I | Messages › message context menu and row menu "Delete local record…" / "Cancel draft" (confirm) |

### 1.3 Reports and settings backups (3)

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `settings/report` | GET | Redacted configuration report (JSON) | I | Maintenance › Backup & restore › "Export configuration report…" |
| `settings/backup` | POST | Encrypted local settings backup (MeshCore; optional slot or all channels) | I | Maintenance › Backup & restore › Create backup (MeshCore) |
| `settings/restore` | POST | Preview and per-section restore (MeshCore; legacy Meshtastic `meshbridge-local-settings-v1` bundles) | I | Maintenance › Backup & restore › Restore. For a Meshtastic radio the flow uses `meshtastic/restore`; when that route refuses a v1 bundle with its pointer, the flow offers "Restore with the earlier backup format" and continues on this route. |

### 1.4 Meshtastic configuration (11)

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `meshtastic/sections` | GET | Section list with access, notes, firmware reboot rules, field metadata | E | Configuration (Meshtastic): builds the tabs and panels via the field catalog ([05 §1.5](05-modes-onboarding-config.md#15-field-catalog)); read once per connection |
| `meshtastic/section` | GET (`secrets=1` opt) | Read one section with metadata, revision; secrets redacted unless revealed | E | Configuration panels read automatically on open; "Reveal" for secret fields is an explicit per-read action |
| `meshtastic/channels` | GET | Read all eight channel slots | E | Configuration › Channels (list); Overview › Configuration summary |
| `meshtastic/section/plan` | POST | Server plan: direct vs transaction, reboot, reason, citation, Bluetooth drop | E | Configuration › Review changes dialog (impact section); Maintenance › Restore review |
| `meshtastic/section/set` | POST | Verified write (expected, revision, confirm, confirmReboot, allowSecrets) | E | Configuration › Review changes › Apply |
| `meshtastic/backup` | POST | Full encrypted backup (secrets opt-in) | I | Maintenance › Backup & restore › Create backup (Meshtastic) |
| `meshtastic/restore` | POST | Full restore preview and per-section apply with plan | I | Maintenance › Backup & restore › Restore (Meshtastic) |
| `meshtastic/config` | GET | Legacy device/position/power typed read | — | **No UI by design.** Superseded by the section API in both UIs (PARITY.md); retained for API clients. Not called by the desktop. |
| `meshtastic/config/set` | POST | Legacy write | — | **No UI by design** (as above) |
| `meshtastic/display` | GET | Legacy display read | — | **No UI by design** (as above). The `state.display` summary it overlaps is shown on Overview. |
| `meshtastic/display/set` | POST | Legacy display write | — | **No UI by design** (as above) |

### 1.5 MeshCore local administration (21)

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `meshcore/device` | GET | Name, clock, advertised position, policy, RF modem and power | E | Configuration (MeshCore) › General, Radio, Privacy & contacts panels (read on open) |
| `meshcore/device/set` | POST | One operation per request: name (E), clock sync (E), position (I), policy (I), RF modem (I), TX power (I) | E/I | Configuration (MeshCore): General › Name, Clock ("Sync clock to this computer" action row), Advertised position; Radio › Modem, Transmit power; Privacy & contacts › Sharing policy |
| `meshcore/contacts` | GET | Saved and pending contacts with revisions | I | Nodes & map › Contacts (MeshCore); Overview attention item "N contacts waiting for approval" |
| `meshcore/contacts/set` | POST | Approve / dismiss pending, remove saved | I | Nodes & map › Contacts › pending row actions; saved row menu "Remove…" |
| `meshcore/channel` | GET | Read one channel slot (name, key configured, revision) | I | Configuration › Channels (MeshCore) slot list and slot editor |
| `meshcore/channel/set` | POST | Write or delete a slot (name, 16-byte key) with readback | I | Configuration › Channels › slot editor (slide-out) › Review and apply |
| `meshcore/capabilities` | GET | Companion protocol version and capability flags | E | Implicit gating everywhere (disabled reason text); Maintenance › Device info |
| `meshcore/tuning` | GET | RX delay base, airtime factor | A | Configuration › Advanced (MeshCore) › Tuning |
| `meshcore/tuning/set` | POST | Write tuning | A | Same, via Review and apply |
| `meshcore/autoadd` | GET | Automatic contact-add flags, max hops | I | Configuration › Privacy & contacts › Automatic contact add (flags Standard; max hops Advanced) |
| `meshcore/autoadd/set` | POST | Write auto-add | I | Same |
| `meshcore/customvars` | GET | Firmware custom sensor variables | A | Configuration › Advanced › Custom variables |
| `meshcore/customvars/set` | POST | Write one custom variable | A | Same |
| `meshcore/radio-options` | GET | Client repeat, path hash mode, allowed repeat frequencies | A | Configuration › Radio › advanced rows (client repeat, path hash mode); allowed frequencies as read-only help |
| `meshcore/radio-options/set` | POST | Write one option per request | A | Same |
| `meshcore/diagnostics` | GET | Battery, storage, uptime, error flags, queue, noise floor, RSSI/SNR, airtime, packet counters | I | Diagnostics › Device health (battery and storage are Standard; counters Advanced); Overview health strip (battery) |
| `meshcore/telemetry` | GET | Companion self telemetry (v6+) | I | Diagnostics › Device health › Sensors |
| `meshcore/advert` | POST | Send this radio's advertisement (zero-hop or flood) | I | Nodes & map › Contacts toolbar "Announce this radio" split button (Nearby only / Whole mesh); confirm dialog shows the location warning |
| `meshcore/contact` | GET | Contact detail with last advert path | I | Nodes & map › node detail panel (MeshCore contact section) |
| `meshcore/contact/operation` | POST | Reset path (A) / share contact zero-hop (I) | I/A | Node detail panel actions "Share contact" and (Advanced) "Reset route" |
| `meshcore/contact/export` | GET | Advert card (hex) of this radio or a contact | I | Node detail panel "Export advert card…"; Contacts toolbar "Export my advert card…" |

### 1.6 MeshCore remote administration (10; long routes)

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `meshcore/remote/capabilities` | GET | What a repeater/room server/sensor allows, with disabled reason and session | A | Remote nodes › node header (capability chips, reason banner) |
| `meshcore/remote/sessions` | GET | Logged-in remote sessions on this connection | A | Remote nodes › node list (session indicator) and Sessions panel |
| `meshcore/remote/settings` | GET | Allowlisted remote settings catalogue (roles, kinds, bounds, strand risk, pending) | A | Remote nodes › Settings tab (drives the rows) |
| `meshcore/remote/login` | POST | Log in (password ≤ 15 UTF-8 bytes, never stored) | A | Remote nodes › Log in form (header) |
| `meshcore/remote/logout` | POST | Log out | A | Remote nodes › header "Log out" |
| `meshcore/remote/status` | POST | Request status | A | Remote nodes › Status tab "Request status" (job, up to 160 s) |
| `meshcore/remote/telemetry` | POST | Request telemetry (records + undecoded count) | A | Remote nodes › Telemetry tab |
| `meshcore/remote/get` | POST | Read one remote setting | A | Remote nodes › Settings tab: each row reads on demand ("Read"), the value read becomes `expected` |
| `meshcore/remote/set` | POST | Write one setting (strand risk acknowledgement, pending note) | A | Same row › Review and apply (typed acknowledgement for strand-risk settings) |
| `meshcore/remote/password` | POST | Set admin / guest / read-only password (admin session) | A | Remote nodes › Access tab |

### 1.7 Observations and maps (0.7; 15)

On `main` these routes are allowlisted but have no desktop UI; the 0.7 UI (desktop-07) uses all of them.

| Route | Method | Capability | Level | Destination |
|---|---|---|---|---|
| `observe/nodes` | GET | Nodes heard by this radio with freshness, position, signal, battery | E | Nodes & map › Nodes (table) and Map (markers); Overview "Nodes heard" count |
| `observe/positions` | GET | Position history of a node | I | Node detail panel "Show trail" (Map tab) |
| `observe/links` | GET | Evidence-based links (confirmed vs path) | I | Nodes & map › Topology (graph + link table) |
| `observe/routes` | GET | Earlier traceroutes to a node | I | Node detail panel › Routes; Topology › Traceroute tool |
| `observe/telemetry/metrics` | GET | Metrics recorded for a node | I | Nodes & map › Telemetry (metric picker); node detail panel |
| `observe/telemetry` | GET | Time series with gaps | I | Nodes & map › Telemetry chart and table |
| `observe/stats` | GET | Ingestion statistics (written, dropped, rejected, failed, last error) | A | Diagnostics › Data (Advanced) |
| `observe/retention` | GET | Retention days and row limits | I | Settings › Maps & data › Observation history |
| `observe/retention/set` | POST | Apply retention (deletes older rows immediately) | I | Same (Review and apply with warning) |
| `meshtastic/request-user` | POST | Tell a node this radio's name and key and ask for its own (RF; rate-limited) | I | Node detail panel "Request name and key"; below a message that failed because the key is missing |
| `observe/traceroute` | POST | Send a traceroute (RF; rate-limited; up to 60 s) | I | Node detail panel "Trace route…"; Topology › Traceroute tool (confirm dialog) |
| `observe/export` | POST | GeoJSON / KML / CSV export (location opt-in) | I | Nodes & map toolbar "Export…" (slide-out) |
| `observe/delete` | POST | Delete one node's or the radio's observation history | I | Node detail panel "Delete this node's history…"; Settings › Maps & data › "Delete observation history for <radio>…" |
| `maps/packages` | GET | Installed offline map packages | I | Settings › Maps & data › Offline maps; Nodes & map › Map package picker |
| `maps/problems` | GET | Problems found opening the package store | I | Settings › Maps & data (warning banner); Map tab notice |
| `maps/delete` | POST | Delete a map package | I | Settings › Maps & data › package row menu "Delete…" |

**Route count check:** 19 + 6 + 3 + 11 + 21 + 10 + 15 = 85.

## 2. Native calls

| Binding / mechanism | Source | Capability | Destination |
|---|---|---|---|
| `Request(route, radio, body)` | `desktop/main.go:84` | Allowlisted in-process API | `bridge/` module only ([07 §2](07-implementation-plan.md#2-module-architecture)) |
| `Export(kind, contents)` kinds `console`, `history`, `settings`, `settings-backup`, `meshcore-advert` | `desktop/native.go:38` | Native save dialog, new file only | Diagnostics › Console "Export log…"; Messages thread menu "Export this page…"; Maintenance "Export configuration report…" and "Create backup…"; node detail / Contacts "Export advert card…" |
| `Export` kinds `observe-geojson`, `observe-kml`, `observe-csv` (0.7) | desktop-07 `native.go:81` | Observation export file | Nodes & map › Export slide-out |
| `OpenBackup()` | `desktop/native.go:77` | Native open dialog for an encrypted backup; returns the opaque bundle | Maintenance › Backup & restore › "Open backup file…" |
| `Confirm(message)` | `desktop/native.go:127` | Native Yes/No | **Replaced** by in-app confirmation and review dialogs ([04 §5.13](04-design-system.md#513-dialog-confirmation-and-typed-acknowledgement), decision D1 in [07 §10](07-implementation-plan.md#10-decisions-for-the-coordinator)). The binding is removed in the final cleanup step unless the coordinator keeps it. |
| `SetUnreadTitle(total)` | `desktop/native.go:143` | Unread count in the window title | Kept; called from the shell when the unread total changes |
| `ImportMapPackage()` (0.7) | desktop-07 `native.go:90` | Native open dialog + Go import of a PMTiles package | Settings › Maps & data › "Import map package…"; Map tab empty state |
| Map asset handler `/maps/style/{id}`, `/maps/tile/{id}/…` (0.7) | desktop-07 `main.go:112` | Same-origin offline tiles and styles | Nodes & map › Map (MapLibre); not user-facing |
| Wails runtime `window.runtime.ClipboardSetText` | Wails v2.14 runtime JS | Copy identifiers | "Copy node ID", "Copy public key", "Copy message text" actions (falls back to `navigator.clipboard`; never used for secrets) |
| `SmokeControl.*` | tag-gated `smoke_*.go` | Test-only | Not part of the product; must stay absent from release builds |

### 2.1 Native additions proposed by this redesign

Specified exactly in [07 §5](07-implementation-plan.md#5-gowails-additions).

| Addition | Capability | Destination |
|---|---|---|
| `GetPreferences()` / `SetPreferences(json)` | Persist theme, experience level, onboarding state, sidebar state, last radio, per-radio last page/tab | Shell; Settings › Appearance; onboarding |
| Window geometry persistence (Go-internal, no binding) | Restore size, position, maximised state | Automatic |
| `SetCloseGuard(message)` + `OnBeforeClose` prompt | Warn before quitting with unsaved changes or running jobs (firmware flash in 0.8) | Automatic |
| Window theme from preferences (inside `SetPreferences`) | Title bar follows Light/Dark/System | Settings › Appearance |
| `SingleInstanceLock` (optional, P2) | Focus the running window instead of failing to open the databases | Automatic |

## 3. Planned 0.8 capabilities (`radio-administration`)

Route names are not yet defined on any branch; destinations are fixed so that the 0.8 screens are built directly in
the new shell. Each row lists what the UI needs from the backend contract.

| Capability | Level | Destination | UI needs from the 0.8 contract |
|---|---|---|---|
| Unified capability view per radio (what this firmware version supports) | I (summary) / A (full matrix) | Maintenance › Device info; capability-driven disabled reasons everywhere | One read returning model, firmware version, protocol version, per-capability `{supported, reason}` |
| Reboot | I | Maintenance › Device actions | Plan (what happens, reconnect expectation), `confirm`, verified-back-online result |
| Shut down | A | Maintenance › Device actions (typed acknowledgement) | `confirm`, warning that power-on needs physical access |
| Factory reset | A | Maintenance › Device actions (typed acknowledgement; recommends backup first) | Plan listing what is erased, `confirm`, result |
| Node database reset | A | Maintenance › Device actions (typed acknowledgement) | Same |
| Meshtastic LoRa region and TX power with regional validation | E (region) / I (power) | Configuration › Radio (Meshtastic); onboarding Region step; Overview attention "Region not set" | Region editable in field metadata with allowed options; server-side regional validation errors; plan (reboot) |
| Meshtastic remote-node administration | A | Remote nodes (Meshtastic node list from Nodes) | Capability/permission per node, read/plan/set with expected values, long-route timing |
| MeshCore identity key backup | A | Maintenance › Backup & restore › Identity key | Native save via `Export` (new kind) or a dedicated binding; passphrase rules; never shown on screen |
| MeshCore device PIN | I | Configuration › Security (MeshCore) | Write-only secret field, verification semantics |
| MeshCore remote repeater reboot | A | Remote nodes › Actions | Admin session, `confirm`, timeout/unknown-outcome semantics |
| Firmware manager: import file + manifest | A | Maintenance › Firmware | Native open dialog binding returning an opaque handle (no paths to the renderer) |
| Hash/signature verification, exact board-target validation | A | Maintenance › Firmware › Verify step | Verification result with provenance, target match `{expected, detected, match}` |
| Flash plan | A | Maintenance › Firmware › Plan step (typed acknowledgement) | Ordered steps, data-loss statement, recovery guidance |
| Long-running flash job with progress, cancel, recovery guidance | A | Maintenance › Firmware › Flash step; job centre; status bar; close guard | Job id, progress (bytes/stages), cancellable flag per stage, terminal states incl. "interrupted — recovery required" |
| Boot/crash log capture and decoding | A | Diagnostics › Crash logs | Capture start/stop, decoded frames, export (redacted) |
| Connection, driver and Bluetooth troubleshooting | I | Diagnostics › Troubleshooting | Probe results with classified problem + help (extends the current `bleProblem` classification) |
| Redacted diagnostic report export | I | Diagnostics › Troubleshooting "Export diagnostic report…"; Help & support | `Export` kind `diagnostic-report` |
| Audit log of administrative actions with tamper check | I | Activity › Audit log | Paged read, filter by radio/action, tamper-check result, export |
| Device inventory | I | Radios › Inventory | List of devices ever connected with identity, model, firmware |
| Firmware history | I | Radios › Inventory › device detail; Maintenance › Device info | Per device list of firmware versions with dates and source |

## 4. Coverage check against PARITY.md

Every row of `desktop/PARITY.md` "Feature matrix" maps to a destination above. Rows that change shape (not
function):

| PARITY row | New shape |
|---|---|
| Version and connection status in header | Status bar + radio switcher (no header) |
| Multiple radio sessions | Radio switcher + Radios page |
| Unread per radio and total | Switcher rows, sidebar badge, status bar, title |
| Destructive/transmit confirmations via native Yes/No | In-app confirmation dialogs (decision D1) |
| Meshtastic received configuration sections, OLED diagnostics | Maintenance › Device info (Advanced: received sections) and Overview (display summary) |
| Raw terminal | Diagnostics › Console (Advanced) |
| Native OS notifications toggle | Settings › General |
| Restore preview diff | Structured review table instead of JSON |
