# Browser host and desktop app: what each offers and how it is verified (0.6.42)

Two front ends use one Go core:

- **Browser host:** `internal/webapp/ui/` (`index.html`, `app.js`, `history.js`, `settings.js`, `ble.js`) over the
  token-protected localhost API.
- **Desktop app:** the React UI in `desktop/frontend/src/` over the in-process Wails binding `Desktop.Request` (route
  allowlist in `internal/application/bridge.go`) and the bindings `Export`, `OpenBackup`, `ImportMapPackage`,
  `SetUnreadTitle`, `SetCloseGuard`, `GetPreferences` and `SetPreferences`.

All text from a radio is rendered as React text children (no `dangerouslySetInnerHTML`, no HTML strings), also in the
questions before an action.

## How it is verified

| Key | Test | What is real |
|---|---|---|
| **NS** | `desktop/build-windows.ps1 -NativeSmoke` (`native_smoke.js`, `smoke_enabled.go`, tag-gated) | WebView2 window, React build, Wails binding, Go core; simulated radios; the answers of the system's file dialogs are scripted |
| **NS-Go** | The Go side of the same run | Reads radio state, exported files and native questions again after the UI reports success |
| **PW** | `test/desktop_frontend_smoke.py` | React build in Chromium with a test binding, Go core |
| **MX** | `test/desktop_matrix.py` | The same, for every page and tab: 4 window sizes, dark, light, high contrast, text spacing, keyboard, axe |
| **CP** | `test/desktop_components.py` | The components on their own, in both themes |
| **OB** | `test/observe_ui_smoke.py` | The map, topology and readings in both front ends |
| **PW-host** | The browser host part of `test/desktop_frontend_smoke.py` | Browser host UI, Go core |
| **ND** | `desktop/test-native-dialogs.ps1` | The production program and the real file dialogs of Windows |
| **PR** | `desktop/test-production-restart.ps1` | The production program, closed and opened again |
| **UT** | `go test ./...` in `desktop/`, `npm test` in `desktop/frontend/` | Units |
| **Code** | None | Written and type-checked, not exercised by an automated test |

No test of this list uses a radio. Checks with two Heltec V3 radios were made by hand (`CHANGELOG.md`, 0.6.36).

## Where each function is

The browser host shows everything on one page; the desktop column names the page and the tab. All desktop pages are
covered by **MX**; the last column names what tests the function itself.

### Pages of the selected radio

| Function | Browser host | Desktop | Verified |
|---|---|---|---|
| State of the radio, what needs a look, key settings, latest messages | no | Overview | NS, PW |
| Send to a channel or a node, delivery in words | yes | Messages | NS (channel, direct, three outcomes), PW |
| Conversations with unread counts, search, older messages, messages of earlier connections | list and search | Messages | NS (search, mark as read), PW |
| Outbox: write offline, release after a question, delete | yes | Messages | NS (No and Yes), PW |
| Export of a page of messages (JSON) | download | Messages › menu of the conversation | NS, NS-Go |
| Heard nodes with signal, position, battery | list | Nodes & map › Nodes, with details | NS, PW, OB |
| Offline map, several maps as one, track, distance | yes | Nodes & map › Map | NS, OB |
| Links, traceroute (Meshtastic), trace (MeshCore) | yes | Nodes & map › Topology | NS, NS-Go, OB |
| Readings as a chart or a list | yes | Nodes & map › Readings | NS, OB |
| Export of nodes, positions, links and readings; locations only on request | download | Nodes & map › Export… | NS, NS-Go, OB |
| MeshCore contacts: decide about new ones, details, reset route, share, contact card, remove | yes | Nodes & map › Contacts | NS, NS-Go, PW, PW-host; dismiss: Code |
| MeshCore adverts: nearby, whole mesh | yes | Nodes & map › Contacts | nearby: NS, PW, PW-host; whole mesh: Code |
| Meshtastic settings, typed from the field data of the firmware | one section at a time | Configuration › General, Radio, Channels, Position, Connectivity, Security, Modules | NS, NS-Go, PW, PW-host |
| MeshCore settings | panels | Configuration › General, Radio, Channels, Privacy & contacts, Advanced | NS, NS-Go, PW, PW-host; lower firmware versions: Code |
| One review of all changes, checked on the radio; restart announced; "written, not checked" as its own result | question per section | Configuration › Review and apply | NS (also "not checked"), PW |
| Search in the settings | no | Configuration (`Ctrl+F`), command palette | NS, PW |
| Encrypted backup of the settings | download | Maintenance › Create a backup | NS, NS-Go, ND (open); one channel only: Code |
| Restore with the differences first, one section at a time | upload | Maintenance › Restore a backup | NS, NS-Go, PW, PW-host, ND |
| Configuration report without secrets | download | Maintenance › Configuration report | NS, NS-Go |
| MeshCore repeaters, room servers and sensors: login, status, telemetry, settings, passwords | yes | Remote nodes | NS, PW; browser host: Code |
| Battery, signal and traffic of the radio | yes | Diagnostics › Device health | NS, PW, PW-host |
| Raw console: send, hex, export of the log | yes | Diagnostics › Console | NS, NS-Go, PW, ND; hex input, line feed: Code |
| Meshtastic: list of received configuration sections, OLED diagnostics | yes | no (the settings show the values) | n/a |

### Pages of the application

| Function | Browser host | Desktop | Verified |
|---|---|---|---|
| Several radios, each with its own console, messages and settings | yes | Switcher (`Ctrl+Shift+O`), Radios › Radios | NS, PW |
| First start, adding a radio, region and name | plain form | Guided setup | NS, PW |
| Saved connections | yes | Radios › Saved connections | NS, NS-Go, PW |
| Simulator, network, USB with speed, reconnect | yes | Guided setup, Radios › connection settings | simulator: NS; network, USB: Code |
| Native Bluetooth: search, connect, plain errors | yes | Guided setup, Radios › connection settings | NS, PW (search and a switched-off adapter); others: Code |
| Web Bluetooth (the browser owns the connection) | yes | no, native Bluetooth instead | n/a |
| Every action of this session with its result | no | Activity; running ones in the status bar | PW |
| Theme and start page | no | Settings › General | NS, PW |
| Notifications of the system | Web Notification API | Settings › General | Code |
| Offline maps, limits and deletion of what was heard | Privacy & maps | Settings › Maps & data | NS, NS-Go, OB |
| First steps, shortcuts, version, licence | no | Help (`F1`) | NS, PW |
| Command palette, `Ctrl+1`–`7`, last page of each radio | no | everywhere | NS, PW |
| Unread count in the window title | page title | title bar | UT; the call: Code |
| Questions before something is sent, changed or deleted | `window.confirm` | dialogs of the app, Cancel selected; the start of the key typed when a change can cut a node off | NS and PW (No and Yes), UT |
| Question before quitting with unfinished work | no | dialog of Windows | NS |

## Differences that stay

1. **Web Bluetooth** exists only in a browser. Both front ends offer native Bluetooth.
2. **Notifications** use the means of each platform. That Windows really shows one is not covered by a test.
3. **Not verified with a radio by an automated test:** native Bluetooth to a radio, a search that is cancelled with the
   adapter on, and the errors for pairing, wrong firmware, a lost link and a message that is too long.

## Routes of the core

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
| `meshcore/remote/set` with `strandRisk` (browser: `confirm`; desktop: the start of the node's key typed; `acceptStrandRisk`) and `pending` shown; `coordinate` and `radio` editors | yes | yes | React: NS (radio set within band, pending note, strand prompt; out-of-band value refused with the server reason seen during development); browser host: Code (no remote nodes in the plain simulator) |
| `meshcore/remote/password` (admin session; admin/guest/read-only, read-only hidden for room servers; cleared on submit, never echoed) | yes | yes | React: NS (read-only password set, input cleared, not echoed); browser host: Code |
| `meshcore/remote/logout` | yes | yes | React: NS, PW; browser host: Code + Go bridge tests |
| `ble/scan/start`, `ble/scan`, `ble/scan/cancel` (native OS discovery) | yes (native panel) | yes | NS and PW (both UIs): start, status, settled outcome; adapter off on this host → classified failure rendered and cancel disabled; NS-Go checks the final status. Running → cancel: Code + PW branch, not exercised here (radio off) |
| `connect` with `kind: ble-native` (profiles may store `ble-native`) | yes | yes | Profile save with `ble-native` + auto: NS, NS-Go; connect: Code (no radio attached) |
| `ble/next`, `ble/push`, `ble/close` (Web Bluetooth lease) | yes | n/a | Browser-owned GATT only; the bridge refuses `kind: ble` and the desktop uses native Bluetooth |

## Remote nodes: how they are tested

The built-in simulator has no remote nodes. The native smoke connects a radio named `remote` to
`meshcore.SimulateWithRemoteNodes()` through a tag-gated adapter (`desktop/smoke_remote.go`, not in the production
program), which uses the browser-Bluetooth routes (`connect` kind `ble`, `ble/next`, `ble/push`) of a second in-process
API handler. The Playwright suites use `desktop/cmd/remotesim` in the same way.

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

## Accessibility

The target is WCAG 2.2 AA (`docs/ux/06-accessibility.md`). **MX** checks every page and tab: no serious or critical
axe-core 4.14.1 violation in dark, light and high contrast, nothing cut off at 200 % zoom or with the text spacing of
SC 1.4.12, a visible and uncovered focus, and no animation under reduced motion. The browser host is scanned by
`test/e2e_browser_chat.py` and **PW-host**. Not done: the manual checks with NVDA and Narrator.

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
