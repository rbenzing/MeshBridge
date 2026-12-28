# Browser host vs native desktop UI parity (0.6.21 candidate)

Browser host: `internal/webapp/ui/{index.html,app.js,history.js,settings.js,ble.js}` over the token-protected
localhost API. Native desktop: `desktop/frontend/src/{main,settings,ui,api}.tsx?` over the in-process Wails binding
`Desktop.Request` (route allowlist in `internal/application/bridge.go`) plus the native-only bindings
`Export`, `OpenBackup`, `Confirm`, `SetUnreadTitle` in `desktop/native.go`.

Verification keys:

- **NS** = native WebView2 smoke (`desktop/build-windows.ps1 -NativeSmoke`, tag-gated `native_smoke.js` +
  `smoke_enabled.go`): real WebView2 window, real React bundle, real Wails binding, real Go core, isolated
  simulator radios. OS prompt *windows* are scripted (fixed answers/paths); everything behind them is the
  production code path. The Go harness independently re-reads radio state, exported files and prompts.
- **NS-Go** = additionally asserted by the Go harness through the bridge after the UI reports PASS.
- **UT** = `desktop/native_test.go` unit tests (`go test ./...` in `desktop/`).
- **PW** = `test/desktop_frontend_smoke.py` (Playwright Chromium, real Go core, test binding shim; not WebView2).
- **PW-host** = the browser host UI part of `test/desktop_frontend_smoke.py` (built-in MeshCore simulator).
- **PR** = `desktop/test-production-restart.ps1` (production exe, isolated APPDATA, close/reopen).
- **Code** = present in code and type-checked, not exercised by an automated test.

All device-supplied strings are rendered as React text children (no `dangerouslySetInnerHTML`, no HTML
strings); native confirmation text is shown by Win32 `MessageBox` as plain text.

## Bridge routes used by the browser UI

| Route | Browser | Desktop | Verified |
|---|---|---|---|
| `version`, `radios`, `profiles`, `history/unread` | yes | yes (App poll) | NS |
| `devices` (scan serial ports) | yes | yes | Code (no serial hardware attached) |
| `state` | yes | yes | NS |
| `connect`, `disconnect` | yes | yes | NS (simulator raw, Meshtastic, MeshCore) |
| `send` (raw terminal) | yes | yes | NS |
| `chat` (Meshtastic) | yes | yes | NS, NS-Go |
| `meshcore/chat` | yes | yes | NS (channel message and simulator reply) |
| `radios/add`, `radios/remove` | yes | yes (page Radios) | NS (add x4, declined + accepted removal), PW |
| `profiles/save`, `profiles/delete` | yes | yes | save: NS, PW, NS-Go after restart; delete: PW |
| `notifications` (GET/POST) | yes | yes (`notifications/set`) | Code; native notification display is owned by the notifications engineer |
| `history/conversations` (0.6.32) | no | yes | NS, PW; Go: `internal/chat/summary_test.go`, `internal/application/bridge_test.go` |
| `history`, `history/queue`, `history/dispatch`, `history/read`, `history/delete` | yes | yes | queue/dispatch/read/search: NS, NS-Go; queue/release/read/delete: PW |
| `settings/report` | yes | yes | NS (exported file checked by NS-Go) |
| `settings/backup`, `settings/restore` (preview + apply) | MeshCore | MeshCore | NS, NS-Go (name, tuning, all channels); Meshtastic uses the full backup below |
| `meshtastic/display[/set]`, `meshtastic/config[/set]` (legacy) | no (replaced) | no (replaced) | Both UIs now use the section API; legacy routes stay for API clients |
| `meshtastic/sections`, `meshtastic/section[?secrets=1]`, `meshtastic/channels` | yes | yes | NS, PW-host, NS-Go (redaction) |
| `meshtastic/section/plan` then `meshtastic/section/set` (expected, revision, confirm; confirmReboot only when the plan reboots; allowSecrets per write) | yes | yes | Direct (channel rename, no reboot prompt): NS, PW-host. Rebooting (position, owner) with reconnect: NS, PW-host. Stale value refused: NS, PW-host. Secret write with opt-in: NS. "Written, unverified": NS only (simulator held down by the tag-gated `smoke_hold.go`) |
| `meshtastic/backup`, `meshtastic/restore` (preview; per-section apply with its plan) | download / upload | native save / open dialogs | NS, PW-host (preview with changes and skipped secrets, direct restore); secrets opt-in: Code |
| `meshcore/device`, `meshcore/device/set` (name/clock/position/policy/RF modem/RF power) | yes | yes | NS (desktop: all in one review, then re-read), PW (RF modem with client repeat, unknown outcome), NS-Go (restored name) |
| `meshcore/contacts`, `meshcore/contacts/set` (approve/dismiss/remove) | yes | yes | approve + declined remove: NS, NS-Go; approve + accepted remove: PW; dismiss: Code |
| `meshcore/channel`, `meshcore/channel/set` (read/write/delete) | yes | yes | read/write/delete: NS (desktop: key required for every change, key never shown); NS-Go |
| `meshcore/capabilities` | yes (auto on sync) | yes (auto on sync) | NS ("Companion protocol v14"), PW-host |
| `meshcore/tuning`, `meshcore/tuning/set` | yes | yes | NS, NS-Go, PW-host (write, stale value refused, backup restore) |
| `meshcore/autoadd`, `meshcore/autoadd/set` (flags, max hops v10+) | yes | yes | NS, NS-Go, PW-host |
| `meshcore/customvars`, `meshcore/customvars/set` (per variable) | yes | yes | NS, NS-Go, PW-host |
| `meshcore/radio-options`, `meshcore/radio-options/set` (client repeat OR path hash mode) | yes | yes | path hash: NS, NS-Go, PW-host; client repeat: refusal on a disallowed frequency rendered (NS, PW-host), switched on and off together with the frequency (PW) |
| `meshcore/diagnostics` (read only) | yes | yes (Diagnostics › Device health) | NS, PW (also a failed refresh), PW-host |
| `meshcore/advert` (zero-hop / flood) | yes | yes | zero-hop: NS, PW-host (location warning in the confirmation checked), PW; flood: Code |
| `meshcore/contact`, `meshcore/contact/operation` (reset-path, share) | yes | yes | NS, PW-host; reset-path: PW |
| `meshcore/contact/export` (hex advert card; own and contact) | download | native save dialog (`meshcore-advert` kind, new file only) | NS, NS-Go (files), PW-host (downloads), UT |
| `meshcore/remote/capabilities`, `meshcore/remote/sessions`, `meshcore/remote/settings` | yes | yes | React: NS against simulated remote nodes (disabled reasons "login required", "legacy login reply; remote CLI disabled"); browser host: Code + Go bridge tests |
| `meshcore/remote/login` | yes | yes | React: NS (bad password, over-15-byte password refused, admin login, input cleared and never echoed, legacy node, silent node renders "The node did not answer in time."); browser host: Code + Go bridge tests |
| `meshcore/remote/status`, `meshcore/remote/telemetry` (records + undecoded count) | yes | yes | React: NS; browser host: Code + Go bridge tests |
| `meshcore/remote/get`, `meshcore/remote/set` (set needs a prior get; that value is `expected`) | yes | yes | React: NS (get, set, stale value refused); browser host: Code + Go bridge tests |
| `meshcore/telemetry` (self telemetry, gated on `selfTelemetry`) | yes | yes | NS (21.5 °C), PW-host |
| `meshcore/remote/set` with `strandRisk` (native/confirm strand-risk prompt, `acceptStrandRisk`) and `pending` shown; `coordinate` and `radio` editors | yes | yes | React: NS (radio set within band, pending note, strand prompt; out-of-band value refused with the server reason seen during development); browser host: Code (no remote nodes in the plain simulator) |
| `meshcore/remote/password` (admin session; admin/guest/read-only, read-only hidden for room servers; cleared on submit, never echoed) | yes | yes | React: NS (read-only password set, input cleared, not echoed); browser host: Code |
| `meshcore/remote/logout` | yes | yes | Code + Go bridge tests only. Over the test's browser-BLE lease it deadlocks in the core (see "Core defect" below) |
| `ble/scan/start`, `ble/scan`, `ble/scan/cancel` (native OS discovery) | yes (native panel) | yes | NS and PW (both UIs): start, status, settled outcome; adapter off on this host → classified failure rendered and cancel disabled; NS-Go checks the final status. Running → cancel: Code + PW branch, not exercised here (radio off) |
| `connect` with `kind: ble-native` (profiles may store `ble-native`) | yes | yes | Profile save with `ble-native` + auto: NS, NS-Go; connect: Code (no radio attached) |
| `ble/next`, `ble/push`, `ble/close` (Web Bluetooth lease) | yes | n/a | Browser-owned GATT only; the bridge refuses `kind: ble` and the desktop uses native Bluetooth |

## Feature matrix

| Feature | Browser | Desktop | Verified |
|---|---|---|---|
| Version and connection status (desktop: status bar; browser: header) | yes | yes | NS |
| Multiple radio sessions, per-radio isolation of console/state/history | yes | yes | NS |
| Radio selection (desktop: switcher with status, firmware and transport, Ctrl+Shift+O; browser: select) | yes | yes | NS, PW |
| Settings search (Ctrl+F), settings in the command palette (Meshtastic 0.6.27, MeshCore 0.6.28), Modules list with the modules that are not editable | no (desktop only) | yes | PW (with axe); NS (palette, search) |
| Overview (0.6.34): state of the radio, what needs a look, key settings, latest messages, connect and disconnect | no (desktop only) | yes | NS (state, settings, opening a setting), PW (with axe) |
| Activity (0.6.35): every action of this session with its result, filters by radio and result | no (desktop only) | yes | PW (with axe) |
| Settings (0.6.35): theme, start page, notifications; offline maps, limits and deletion of observations | maps and data only (Privacy & maps) | yes | NS (theme, start page, maps, limits), PW (with axe) |
| Guided setup (0.6.37): first start, Add radio, run again; region and name (Meshtastic), name, location sharing and clock (MeshCore) | no (plain form) | yes | NS (first start, adding radios), PW (both firmwares, with axe) |
| Help (0.6.35): first steps, shortcuts, version and licence | no (desktop only) | yes | NS (opens with F1), PW (with axe) |
| Breadcrumb, last page per radio, Ctrl+1–7, command palette (Ctrl+K), long operations listed as jobs in the status bar | no (desktop only) | yes | PW (with axe); NS (jobs) |
| Unread count per radio and total | yes | yes | NS (Mark page read → 0 unread) |
| Unread count in window title | `document.title` | native title via `SetUnreadTitle` | UT (format/validation); Code (title call) |
| Reconnect/last-error details | yes | yes | Code |
| Saved connection profiles (select/save/delete) | yes | yes (Radios › Saved connections: connect, edit, delete; delete asks for native confirmation) | NS save and edit; PW connect, edit and delete |
| Transports: simulator / TCP / USB-COM with baud, auto-reconnect | yes | yes | NS simulator; TCP/USB: Code (no hardware) |
| Serial port scan | yes | yes | Code |
| Bluetooth (native): transport option, firmware picker (no raw console), scan with progress/cancel, results with name/RSSI/firmware and address shown only as identifier, select → connect, auto-reconnect, save as profile | yes | yes (the desktop search always takes 10 s, the browser host lets you choose 1–30 s) | NS, PW (the search needs a powered adapter to show results) |
| Native BLE error guidance: pairing required (pair and enter PIN in Windows Settings › Bluetooth), firmware profile mismatch, link lost, payload too large, adapter off, timeout, unsupported OS | yes | yes | Adapter off: NS, PW; others: Code (classification of core error text) |
| Web Bluetooth lease (browser-owned GATT) | yes | n/a | n/a (desktop uses native Bluetooth) |
| Raw terminal: send, hex input, append LF, hex view, clear | yes | yes | NS (send, hex view); Code (hex input, LF) |
| Console log export | browser download | native save dialog, new file only | NS (export, overwrite refused, cancel), NS-Go, UT |
| Meshtastic chat (desktop: page Messages, 0.6.32: conversations by name, delivery in words); nodes with SNR/position/battery/voltage/utilization (desktop: Nodes & map, Diagnostics) | yes | yes | NS (channel, direct, three delivery outcomes), PW (with axe) |
| Meshtastic channel list with role names (Channels tab, opens a slot in a slide-out) | yes (section list) | yes (0.6.26) | NS ("Primary", slot rows, Edit) |
| Meshtastic received configuration sections, OLED diagnostics | yes | no (0.6.26: the Display panel shows the display settings; the received-sections line is gone) | n/a |
| Meshtastic Configuration page (0.6.26): tabs of panels, rows from the field catalog with editors from field metadata (enum select of allowed options, integer bounds with firmware-default and extra values, byte limits and exact key lengths, bool); read-only and secret fields shown distinctly; drafts across tabs; one reviewed apply. Differs from the browser host, which keeps the section picker and reveals stored secrets per read: the desktop never reveals a stored secret and accepts a new one only for the write being made | section picker | tabs and review | NS (enum options, bounds refusal in the row and the review, key length refusal, secret never shown), PW (a write through the review) |
| Meshtastic restart named in the review (acknowledgement required), Bluetooth drop and network-change callouts; progress during the write, continue in background; "written, unverified" as a distinct warning that stays on the panel; mqtt/serial over Bluetooth refusal shown | native confirmation text | review dialog | NS (restart, progress, unverified), PW-host (reboot); refusal over Bluetooth: Code (server message shown) |
| Meshtastic channels (8 slots, role, name, key) and owner (long/short name, restart noted) | yes | yes | NS (slots 0–2, owner), PW-host |
| MeshCore companion chat (channel/direct; desktop: page Messages), contacts list (desktop: Nodes & map › Contacts) | yes | yes | NS (channel), PW (channel, direct with confirmation) |
| MeshCore device: read, rename, clock sync | yes | yes | NS, NS-Go |
| MeshCore advertised position | yes | yes | NS, NS-Go |
| MeshCore RF modem (freq/BW/SF/CR) and TX power | yes | yes | frequency and power: NS, PW; BW/SF/CR: UT (request body) |
| MeshCore privacy/contact policy (manual approval, location, telemetry, extra ACKs, version gating) | yes | yes | manual approval: NS, NS-Go; others: Code |
| MeshCore contact approval admin (pending/saved, approve/dismiss/remove) | yes | yes | NS, NS-Go |
| MeshCore channel slot admin (read/write key/delete) | yes | yes | NS, NS-Go |
| MeshCore capability gating with a stated reason for every disabled panel | yes | yes | NS (v14 all enabled), Code (lower versions) |
| MeshCore tuning, auto-add, custom variables, radio options, diagnostics, advert, contact detail/reset/share/export | yes | yes | NS, PW-host |
| MeshCore remote administration (repeater, room server, sensor; desktop: page Remote nodes, 0.6.30) with progress up to 160 s, rest of the UI usable, timeouts never shown as success | yes | yes | React: NS, PW (with axe); browser host: Code (no remote nodes in the plain simulator) |
| Backup restore preview: new sections (tuning, auto-add, client-repeat, path-hash-mode, custom-var:*), restore-order caveat, not-restorable list (desktop: page Maintenance, 0.6.30, differences in words) | yes | yes | NS (tuning restore), PW (both firmwares, wrong passphrase, unknown outcome, with axe), PW-host (tuning restore, list and caveat visible) |
| Configuration report export (redacted) | download | native save dialog | NS, NS-Go |
| Encrypted settings backup export (selected slot / all channels / Meshtastic extended) | download | native save dialog | NS, NS-Go (extended, all channels); selected slot: Code |
| Backup restore import | `<input type=file>` | native open dialog; Go reads ≤64 KiB, exact `{"bundle"}` shape | NS, UT |
| Restore preview diff and per-section restore with confirmation | yes | yes | NS, NS-Go |
| History: search, conversation list (desktop: with unread counts), messages of earlier connections, older pages | yes | yes | search: NS; all: PW |
| Outbox: offline draft, explicit release with confirmation, cancel/delete | yes | yes | NS (declined + accepted release), PW (release, delete, refused over another connection) |
| History page export JSON | download | native save dialog | NS, NS-Go |
| Destructive/transmit confirmations | `window.confirm` | native Win32 Yes/No (default No) via `Confirm` | NS (decline and accept paths), UT |
| Browser notifications (Web Notification API) | yes | n/a (replaced by native notifications toggle) | n/a |
| Native OS notifications toggle | yes | yes | Code; display owned by the notifications engineer |
| Accessibility: labelled controls, keyboard-reachable actions, visible focus | partial | yes: every control wrapped in its `<label>`, native buttons only, `:focus-visible` ring on all focusable elements, focusable scroll regions with `aria-label`, `role=status`/`role=alert` regions, `aria-current` tabs | NS uses label text to find every control; manual keyboard pass not recorded |

## Rows not at parity

1. **Web Bluetooth lease**: browser-only by design (the browser owns GATT). Both UIs offer native Bluetooth
   (`ble-native`). Not verified here: a native BLE connection to a physical radio, the scan's running → cancel
   path on a powered adapter (the Windows Bluetooth radio was off on this host, so the smoke tests took the
   classified "adapter off or unavailable" path), and the pairing/profile/link/payload error renderings, which
   are exercised only through their message classification in code.
2. **Notifications**: browser Web Notification API has no desktop equivalent by design; the native toggle exists
   but native display/E2E is owned by the notifications work package.

## MeshCore remote administration test path and core defect

The built-in `simulator` transport has no remote nodes. The native smoke therefore connects a radio named
`remote` to `meshcore.SimulateWithRemoteNodes()` through a tag-gated adapter (`desktop/smoke_remote.go`, excluded
from production) that carries the companion stream over the existing browser-Bluetooth lease routes
(`connect` kind `ble`, `ble/next`, `ble/push`) of a second in-process API handler. No production hook is added.

**Core defect (fixed on main in def9efe):** on a browser-Bluetooth lease radio, local admin routes and remote logout used to deadlock (`Entry.mu` held across the device round trip while `ble/next` needed it). The native smoke and `TestRemoteSimSynchronizes` now drive logout, diagnostics and tuning over the lease.
## Meshtastic settings: test paths and remaining gaps

- The native smoke connects the Meshtastic radio to a *named* simulator with automatic reconnect, so settings survive
  the simulated reboot. For "written, unverified" it calls the tag-gated `SmokeControl.HoldMeshtasticSimulator`
  (`desktop/smoke_hold.go`): after the radio reboots, a test-only poller takes the simulator's single connection
  through the exported `meshtastic.SimulateAt`, so the hub cannot reconnect within 90 s; the UI must show the
  warning, never success, and the radio reconnects after the hold is released. Not available to the Playwright
  host test (no test hook in the console host).
- Field metadata (main 4d4bdd8) drives the editors: enum selects offer only `allowed` options plus the current
  value marked deprecated/not allowed; integers show min–max, "0 = firmware default" and extra values; strings and
  bytes show byte limits and exact PSK lengths. Client-side checks only give early feedback (a refused value is
  never sent); the server stays authoritative, and cross-field rules (preset/use_preset, FIXED_PIN, channel roles,
  Wi-Fi SSID) show the server message.
- Channel enable: only changed fields are sent, so enabling an empty slot is a role-only write (no secret opt-in;
  an empty key uses the primary key, stated in the UI). Enabling a slot whose stored key is one byte is refused by
  MeshBridge (firmware Channels.cpp:208-256); the UI shows the message and offers the key editor. NS and PW-host
  drive role-only enable, the one-byte refusal, a client-side PSK length refusal and the explicit-key retry.
- `section/plan` parses the full edit, so a change set containing a secret needs `allowSecrets` on the plan request as
  well; both UIs send it.

## Accessibility checks

- QA D1 fixed: every element with `aria-label` has a role (`log` for the console and message streams, `region` for
  history, scan results, diagnostics, remote data, sessions, channel slots and restore previews; React lists use
  `list`/`listitem`). `test/e2e_browser_chat.py` (axe-core 4.14.1) passes all 9 scenarios; the Playwright smoke
  runs axe on the React console view and the browser host MeshCore and Meshtastic views when `AXE_CORE` is set.
- QA D2 fixed: composer validation errors stay in the alert region until the user edits the composer or a send
  succeeds (browser `#historyError`; React composer alert).

## 0.7 maps-topology views (shared rules and drawings, real backend)

Both front ends offer the same functions: map, node list, topology, telemetry, export, retention and deletion. Since
0.6.33 the desktop has React views of its own (`features/nodes`, page "Nodes & map"); the browser host keeps the views
of `observe/index.ts`, loaded as the emitted bundle `internal/webapp/ui/observe.js` + `observe.css` through
`observe-host.js`. The API contract, geometry, map and SVG drawings (`contract.ts`, `geo.ts`, `map.ts`, `draw.ts` in
`desktop/frontend/src/observe/`, framework-free TypeScript) are shared; that both offer the same is checked by
`test/observe_ui_smoke.py`, not given by the structure. The platforms differ here:

| | Desktop (Wails) | Browser host |
|---|---|---|
| Routes | `Bridge.Request(route, radio, body)`; retention write `observe/retention/set` | `/api/<route>?radio=`; retention write POST `observe/retention` |
| Map import | `Desktop.ImportMapPackage`: native open dialog, then `Application.ImportMapPackage` (validated copy) | upload to POST `/api/maps/import` |
| Tiles and styles | `Application.MapHandler` on the Wails asset server at `/maps/` (no StripPrefix) | `/api/maps/` behind the token; MapLibre `transformRequest` adds `Authorization` only to same-origin `/api/maps/` URLs (`mapRequest`, unit tested; scheme-relative tile URLs resolved first) |
| Export | native save dialog, new file only | download |
| Traceroute identity | Meshtastic `!xxxxxxxx` / MeshCore companion key from the radio state | same, from `state` |

**Verification (simulators and a BSD-3 PMTiles fixture only; no hardware):**

- `test/observe_ui_smoke.py`, both front ends against the real Go host and simulators (React through a
  `window.go` shim that calls the real HTTP API): planted stray package reported by `maps/problems`; broken import
  refused with the server's message; real import of `internal/maps/testdata/test_fixture_1.pmtiles` and offline
  tile rendering (any other origin, CSP violation or page error fails the test; the browser tile requests carry the
  token); markers only for valid positions, reduced precision marked; the simulator's dateline track as one segment
  and the great-circle distance; confirmed neighbour links; Meshtastic traceroute and history; route-path links of
  the remote-node MeshCore simulator (`desktop/cmd/remotesim`, test-only build tag) drawn dashed and never as a
  direct link; MeshCore trace refused for a chat contact with the server's reason (browser host) or not offered for it
  (desktop) and run to a saved repeater with hash-labelled hops; telemetry gaps from real reconnects (chart breaks and a gap row); export location opt-in,
  refused positions export without it and no KML telemetry; retention and delete; multi-radio separation; axe on
  each view; render timings. Evidence: `evidence/0.7-ui-real-backend/`.
- Native WebView2 smoke (`build-windows.ps1 -NativeSmoke`): the same flows through the real React UI, Wails binding,
  native dialogs (scripted answers only) and Go core, on a dedicated Meshtastic simulator radio `obs`, the MeshCore
  radio `third` and the remote-node radio `remote`; the page also fetches the style and a tile from the production
  `/maps/` route and checks that every style tile URL is on the page's origin. Go then checks the stored package
  (also after restart), the exported files (null geometry without the opt-in, coordinates with it), retention, the
  deleted history, the traceroute records and radio separation. MapLibre fetches tiles in its worker, which page
  scripts cannot observe, so offline rendering in WebView2 rests on the rendered-tiles state, the local-only style,
  and the absence of off-origin main-thread resources and CSP violations; Playwright's network guard covers worker
  requests in Chromium.
- Go: `desktop/maps_test.go` (import through the dialog seam, rejection, cancel, not ready; `/maps/` routing).
