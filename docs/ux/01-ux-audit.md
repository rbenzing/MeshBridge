# 01 — UX audit of the MeshBridge desktop UI (phase A)

Status: phase A deliverable for the UI/UX modernization directive (`docs/PHASE-TRACKER.md`, 2026-12-11).
Scope: the native desktop React app in `desktop/frontend/src` on `main` (v0.6.21), plus the 0.7 map,
topology and telemetry UI read from the `desktop-07` worktree. The browser host UI (`internal/webapp/ui`) is
out of scope except where it shares code (`desktop/frontend/src/observe/`).

The document set:

| Doc | Content |
|---|---|
| 01-ux-audit.md (this) | Method, findings with severity, strengths to keep, personas and workflows |
| [02-feature-inventory.md](02-feature-inventory.md) | Every bridge route and native call mapped to a capability, level and destination |
| [03-information-architecture.md](03-information-architecture.md) | Layout concepts, the chosen shell, navigation tree, page specs, journeys |
| [04-design-system.md](04-design-system.md) | Tokens (light/dark, measured contrast), icons, component specifications |
| [05-modes-onboarding-config.md](05-modes-onboarding-config.md) | Standard/Advanced, onboarding, the single configuration-editing model |
| [06-accessibility.md](06-accessibility.md) | WCAG 2.2 AA criteria, per-component requirements, test method |
| [07-implementation-plan.md](07-implementation-plan.md) | Module architecture, Go/Wails additions, migration, work packages, QA |

## 1. Method

1. Read all of `desktop/frontend/src` (`main.tsx`, `api.ts`, `ui.tsx`, `settings.tsx`, `meshtastic.tsx`,
   `meshcore.tsx`, `ble.tsx`, `style.css`), `desktop/*.go`, `desktop/PARITY.md`, `desktop/README.md`,
   `internal/application/bridge.go`, the 0.7 `observe/` module and `observe-tab.tsx`, and the domain documents
   (CHAT, CHANNELS, DEVICE-SETTINGS, SETTINGS-BACKUP, NETWORK-IDENTITY, BLE, MAPS-TOPOLOGY,
   MESHTASTIC-CONFIG-MATRIX, MESHCORE, MESHCORE-COMMANDS, GA-EXECUTION-PLAN).
2. Mapped what the UI tests depend on (`test/desktop_frontend_smoke.py`, `desktop/native_smoke.js`,
   `desktop/smoke_enabled.go`, the 0.7 `test/observe_ui_smoke.py`). Summary in
   [07 §9](07-implementation-plan.md#9-test-migration-map).
3. Ran the current UI for real: built `cmd/meshbridge` (console host) and `desktop/frontend` (`npm ci`,
   `npm run build`, both exit 0), then drove the React bundle with Playwright Chromium against the real Go core
   and the built-in simulators only (raw, Meshtastic, MeshCore, Bluetooth transport selection), using the same
   test binding shim as `test/desktop_frontend_smoke.py`. Screenshots were taken at 1280×800 and 1024×700 and
   kept outside the repository. For each state the script recorded document height, visible controls,
   headings, axe-core 4.14.1 violations and controls smaller than 24 px, plus Tab-key counts to reach key
   controls.
4. Not run: the real WebView2 window (the Playwright run is Chromium with a shim, not WebView2), physical
   radios, screen readers.

### Measurements (1280×800 window unless stated)

| State (screenshot id) | Document height | Viewports to scroll | Visible buttons (enabled) | Inputs | Sections | axe violations |
|---|---:|---:|---:|---:|---:|---:|
| First launch, nothing connected (01) | 1231 px | 1.5 | 15 (10) | 13 | 3 | 0 |
| Raw console connected (02) | 1231 px | 1.5 | 15 (9) | 13 | 3 | 0 |
| Meshtastic chat (03) | 1335 px | 1.7 | 13 (8) | 12 | 3 | 0 |
| History and outbox (04) | 1498 px | 1.9 | 20 (13) | 15 | 3 | 0 |
| Meshtastic settings, `config.device` read (05) | 2887 px | 3.6 | 20 (14) | 22 | 8 | 0 |
| Meshtastic settings, `config.lora` read (06) | 3294 px | 4.1 | 20 (14) | 20 | 8 | 0 |
| MeshCore chat (07) | 1145 px | 1.4 | 13 (8) | 12 | 3 | 0 |
| MeshCore settings, device read (08) | **4254 px** | **5.3** | **39 (29)** | **37** | **17** | 0 |
| Bluetooth transport selected (09) | 1453 px | 1.8 | 16 (10) | 13 | 3 | 0 |

- Tab presses from the top of the page to the **Connect** button on first launch: 11. Tab presses to the
  chat **Message** field: 11 (every view first walks the session and connection controls).
- At **1024×700** the radio sessions and connection sections occupy the first ~530 px. On the History view
  only ~170 px of the actual task is visible without scrolling (screenshot 04 at 1024).
- With the OS colour scheme emulated as **light**, the page background stays `rgb(16, 23, 34)`: there is no
  light theme.
- No horizontal overflow at a 640 px wide viewport (a proxy for 200 % zoom at 1280).

## 2. Severity scale

| Severity | Meaning |
|---|---|
| Critical | Blocks a primary workflow or risks an unintended RF/device change or data loss |
| High | Makes a primary workflow slow, error-prone or hard to understand for the target persona |
| Medium | Noticeable friction, inconsistency or accessibility weakness with a workaround |
| Low | Polish |

## 3. Findings

### Structure and navigation

**F1 — High — One long page; settings are a 5-viewport scroll.** `RadioWorkspace` (`main.tsx:56-110`)
renders four tab buttons, but each tab is itself a vertical stack of panels. The MeshCore Settings tab stacks 17
sections (`settings.tsx:47-55` → `DevicePanel`, `ContactAdminPanel`, `ChannelSettings`, `CoreAdmin` with eight
sub-panels in `meshcore.tsx:25`, `RemoteAdmin`, `ReportPanel`, `BackupPanel`) into 4254 px with 39 buttons
(screenshot 08). Device configuration, contact approval, diagnostics, advert transmission, remote
administration of *other* nodes, reports and backups all live in one scroll. Users cannot see where they are or
what the page is for.

**F2 — High — Connection chrome is always on screen and pushes the task below the fold.** The "Radio
sessions" and "Connection & profiles" sections (`main.tsx:35-47`, `80-103`) render above every view. After a
radio is connected these controls are rarely needed, yet at 1024×700 they leave ~170 px for chat or history.
They also put 11 tab stops in front of every task.

**F3 — High — Navigation reflects backend structure, not intent.** Tabs are "Console", "Live chat & nodes",
"History & outbox", "Settings" (`main.tsx:53`); 0.7 adds "Map & topology" (desktop-07 `main.tsx:54`). Inside
Settings, headings mirror the API: "MeshCore local administration", "Meshtastic settings" with a section picker of
raw ids such as `config.lora` (`meshtastic.tsx:30`), "Configuration report", "Encrypted local settings backup".
Backup/restore, reports and remote administration are not settings but are found there.

**F4 — Medium — Nested tabs in 0.7.** The Map & topology tab mounts the shared observe view, which has its own
tablist (Map & nodes, Topology, Telemetry, Export, Privacy & maps; desktop-07 `observe/index.ts:46-57`): two tab
levels. Export and retention/map-package management are utilities placed as peer tabs of the map.

**F5 — Medium — Changing radio or section silently discards work.** `<RadioWorkspace key={active}>`
(`main.tsx:48`) remounts on radio change and `<SectionEditor key={selected}>` (`meshtastic.tsx:32`) on section
change: unsaved edits and read values are dropped without notice, and the view resets to Console.

### Configuration workflows

**F6 — High — Read-before-edit with empty forms.** Most MeshCore panels render empty inputs until the user
presses a "Read …" button (`settings.tsx:90` "Read device", `meshcore.tsx:35` "Read tuning", `:49`, `:61`, `:77`,
`:92`, `:204`). Screenshot 08 shows blank Tuning, Auto-add and Custom variable fields with enabled-looking
buttons. The backend contract needs a fresh read (revision/expected values); the UI exposes this as a manual step
instead of reading on open.

**F7 — High — Inconsistent apply model.** There are at least 14 different apply verbs and scopes: "Rename and
verify", "Sync clock", "Set advertised position", "Apply modem and verify", "Apply power and verify", "Apply policy
and verify", "Write and verify", "Apply tuning and verify", "Apply auto-add and verify", "Set gps and verify",
"Apply client repeat and verify", "Apply path hash mode and verify", "Apply config.lora and verify", "Set and
verify". Each sub-form applies independently; there is no page-level unsaved-change indicator, no discard and no
preview of what will change before the confirmation.

**F8 — High — Protocol-level labels and unsupported fields mixed with editable ones.** Meshtastic rows are
labelled by protobuf path and type (`hop_limit` `uint32 · 1–7`, `sx126x_rx_boosted_gain`; `meshtastic.tsx:117`).
In `config.lora` 12 of 20 rows are "unsupported (not editable in MeshBridge)" (screenshot 06), so the few useful
controls are lost among read-only text. Region, the single most important LoRa setting for a new radio, is one of
the unsupported rows today.

**F9 — High — Confirmations are native message boxes with long prose.** Every write calls `ask()` → Win32
Yes/No (`api.ts:141`, `native.go:127`). The text is capped at 2048 bytes, cannot show a structured old → new list,
uses uppercase emphasis ("REBOOTS the radio", `api.ts:121`) and cannot host the typed acknowledgement required
for 0.8 destructive actions. Reboot, transmit, delete and "include secrets" prompts all look identical.

**F10 — Medium — Restore preview is raw JSON.** The MeshCore restore preview is a `<pre>` of
`JSON.stringify(current/desired)` (`settings.tsx:218`). The Meshtastic preview is a list of `path: a → b` lines
(`meshtastic.tsx:173`). Neither uses plain labels.

**F11 — Medium — Version gating leaks into labels.** "Share location in adverts (v5+)", "Extra ACKs (v7+)",
"Max hops (0–64; v10+)", "Client repeat (v9+)" (`settings.tsx:121-125`, `meshcore.tsx:51,80`). The reason a control
is disabled should be in its description, not its name.

### Status, feedback and errors

**F12 — High — Global action lock.** `run()` (`main.tsx:26`) allows one action at a time across the whole
application and disables every control that reads `busy`. Reading tuning blocks chat send, radio switching and
connection controls on other radios. Long Meshtastic writes and remote operations already use a panel-local
`useLongOp` (`ui.tsx:31`), so two concurrency models coexist.

**F13 — Medium — No overview or attention summary.** The header shows only the selected radio's
Connected/Reconnecting/Disconnected (`main.tsx:32`) and a total unread count. Errors appear as red paragraphs
in whichever section raised them (`main.tsx:45`, `:102`, and per panel). There is no place that answers "is
everything OK, and what needs me?", no list of running operations and no record of what was changed this
session.

**F14 — Medium — Disabled controls without reasons.** Buttons are disabled at 50 % opacity (`style.css:19`)
with no explanation for, for example, Connect while connected, Add radio before an ID is typed, Preview restore
before a file is loaded, Send before synchronisation. MeshCore capability gates are the exception and state a
reason (`meshcore.tsx:9-13`).

**F15 — Low — Empty reserved space.** Empty `role=status`/`role=alert` paragraphs keep their height
(`.statusline{min-height:1.4em}`), visible as dead space under "Radio sessions" (screenshot 01).

**F16 — Low — Development label in the header.** "Native desktop (Wails / WebView2)" (`main.tsx:30`).

### First run and connection

**F17 — Critical — No first-run guidance, and the defaults connect the wrong thing.** On first launch the
`default` radio is selected with Transport = Simulator and Protocol = Raw console (`api.ts:144`). Pressing the
most prominent button connects a simulated raw console. Nothing tells a new owner to pick USB or Bluetooth,
which firmware their radio runs, or that a new Meshtastic radio cannot transmit until a LoRa region is set.

**F18 — Medium — Connection form exposes irrelevant fields.** Baud is shown (disabled) for simulator, TCP and
Bluetooth; the Address placeholder is truncated ("Optional name: keeps sett…"); "Scan ports" silently switches the
transport to serial (`main.tsx:94`); Raw console is a protocol choice equal to the real firmwares.

**F19 — Medium — Sessions are identified by technical IDs.** The selector shows `default`, `radio-2`, … with
" · connected" appended (`main.tsx:38`). The device's own name (Meshtastic owner, MeshCore advertised name) is
never used to identify it.

### Messaging

**F20 — High — Two chat surfaces with different rules.** "Live chat & nodes" sends with a hex node ID
destination (default `ffffffff`) and a channel number (`main.tsx:129-144`); "History & outbox" has a "Direct
message" checkbox, a "Node ID or full contact key" field and its own composer (`main.tsx:165-212`). The live view
shows session-only messages; the history view shows the persistent archive. Users must understand both to answer
"did my message arrive?".

**F21 — Medium — Raw identifiers instead of names.** Recipients are typed as hex node IDs or 64-character
MeshCore keys; message rows read "Received !87654321 → !12345678 · received · ch 0" (screenshot 03).

### Visual design and accessibility

**F22 — Medium — Dark only; no system theme.** `:root{color-scheme:dark}` with fixed colours
(`style.css:1`); the 0.7 observe CSS hard-codes the same palette (desktop-07 `observe/observe.css`).

**F23 — Medium — Low-density, card-like stacking.** Every panel is a 9 px-rounded card with 18 px padding;
cards contain fieldsets that contain fieldsets (MeshCore policy, `settings.tsx:118-127`). Labels sit above
controls in wrapping flex rows, so related controls drift across the width (screenshot 08, "Policy").

**F24 — Medium — Keyboard path length and landmarks.** No skip link; the primary task region is not the
first landmark after the header; every view begins with 11 stops of session/connection controls. Radio views use
`<button aria-current="page">` inside `<nav>` (acceptable) while 0.7 uses the ARIA tabs pattern: two patterns for
the same concept.

**F25 — Low — Small native checkboxes.** Up to 10 visible controls per view render under 24×24 px (native
checkboxes). They are wrapped in their `<label>`, so the effective click target is larger and WCAG 2.5.8 is met,
but the visual affordance is small.

**F26 — Low — Polling cost.** The app polls `radios`, `profiles`, `version` and `history/unread` every 1.2 s,
`notifications` every 2 s, `state` every 0.6 s and `history` every 1.5 s (`main.tsx:21-23,68,177`). `version` and
`profiles` change only on user action.

**F27 — Medium — Notifications toggle is misplaced and its reset is unexplained.** "Enable native
notifications" sits among radio-session controls (`main.tsx:42`); the backend turns notifications off at every
launch (NETWORK-IDENTITY.md "Notifications"), which the UI never says.

**F28 — Low — Window state is not remembered.** Fixed 1200×850 default, 800×600 minimum (`desktop/main.go:114`);
size, position and the last view are lost on restart.

## 4. Strengths to preserve

These are deliberate product qualities. The redesign keeps each one and the tests that prove it.

1. **Honest delivery states.** `deliveryClass` (`api.ts:154`) never lets an implicit relay ACK look delivered; the
   exact backend labels ("acknowledged by destination", "relayed (implicit acknowledgment; delivery
   unconfirmed)", "routing failed: …") are shown.
2. **Server-planned writes.** Meshtastic writes are planned by the server (`section/plan`) and only rebooting
   writes ask for reboot confirmation, naming reason, fields, citation and Bluetooth drop.
3. **"Written, unverified" is never success** (`meshtastic.tsx:15-17`); remote timeouts read "No response from
   remote node … The outcome is unknown" (`api.ts:54`).
4. **Stale-edit protection.** Every write sends the values read as `expected` plus a revision or identity.
5. **Secrets discipline.** Redacted by default, revealed only per read and hidden on demand, edited only with a
   per-write opt-in; passwords cleared on submit and never echoed.
6. **Capability gating with a reason** for MeshCore panels and remote nodes.
7. **Device text is inert.** All device-supplied strings are React text; native dialogs show plain text.
8. **Long operations do not freeze the UI** (Meshtastic writes, remote administration up to 160 s).
9. **Privacy defaults.** Location excluded from exports unless opted in; no online maps; content-free
   notifications.
10. **Zero axe-core violations** in all nine captured states; every control has a visible label.

## 5. Personas

### P1 — First-time radio owner

- **Situation:** owns one Heltec-class board flashed with Meshtastic (or MeshCore) by a friend or vendor.
  Connects by USB or Bluetooth. Little RF knowledge; does not know what a modem preset or hop limit is.
- **Goals:** see that the radio works, set it up legally, send a first message, join a friend's channel.
- **Fears:** breaking the radio, transmitting illegally, losing a setup they do not understand.
- **Primary workflows:**
  1. Install and launch, find and connect the radio (USB port or Bluetooth scan, firmware choice).
  2. Meshtastic: set the LoRa region (required before it can transmit), set the owner name.
     MeshCore: set the advertised name, sync the clock, review location sharing.
  3. Send a test message on the primary channel and read the delivery state.
  4. Add a private channel with a key received from a friend.
  5. Save the connection so next time is one click; back up the settings.
- **Needs from the UI:** a guided first run, plain-language labels, safe defaults, Standard experience only,
  clear "what happens if I apply this".

### P2 — Regular chat user

- **Situation:** uses one or two radios daily, often over Bluetooth, sometimes offline.
- **Goals:** read new messages across radios, reply on channels and directly, know whether a message arrived,
  draft while disconnected, glance at who is nearby on the map.
- **Primary workflows:**
  1. Launch; the saved radio reconnects automatically; see unread counts.
  2. Open a conversation, reply, watch the delivery state.
  3. Start a direct message by choosing a node or contact by name.
  4. Draft to the outbox while offline; release after reconnecting.
  5. Search history; export a conversation page.
  6. Check the map or node list for recently heard nodes.
- **Needs:** messaging is the home screen in practice; quick radio switching; unread badges; no settings
  clutter.

### P3 — Mesh operator / administrator

- **Situation:** runs several radios and infrastructure nodes (repeaters, room servers), maintains channel
  keys and RF settings for a community mesh, diagnoses problems, will flash firmware (0.8).
- **Goals:** change settings precisely and verifiably, back up and restore, administer remote nodes, review what
  was changed, diagnose connection and device faults, keep firmware current without bricking hardware.
- **Primary workflows:**
  1. Compare and change LoRa/channel settings with a preview; understand reboot and network-proof impact.
  2. Encrypted backup before changes; per-section restore.
  3. Log in to a repeater; read status and telemetry; change allowlisted settings (with strand-risk awareness);
     set passwords; (0.8) reboot it remotely.
  4. (0.8) Reboot, shut down, reset the node database or factory reset a radio with explicit authorization.
  5. (0.8) Import firmware plus manifest, verify hash/signature and exact board target, review the flash
     plan, run the flash job, recover after interruption.
  6. Inspect the raw console, diagnostics and crash logs; export a redacted report.
  7. (0.8) Review the audit log and its tamper check; keep the device inventory and firmware history.
- **Needs:** Advanced experience, dense tables, keyboard shortcuts and command palette, multi-radio context
  always visible, non-blocking long operations, precise error text.

### P4 — Helper diagnosing someone else's setup (secondary)

- Uses Diagnostics and Help to find the connection problem (pairing, driver, adapter off, wrong firmware),
  exports a redacted report, and walks the owner through onboarding again.

## 6. Implications carried into the architecture

| Finding(s) | Consequence in phases B/C |
|---|---|
| F1, F3, F4 | Intent-based pages in a persistent sidebar; one tab level per page; utilities moved out of the map ([03](03-information-architecture.md)) |
| F2, F17, F18, F19 | Connections managed on a Radios page and in a guided Add-radio/onboarding flow; a radio switcher with device names ([03](03-information-architecture.md), [05 §2](05-modes-onboarding-config.md#2-onboarding)) |
| F5, F6, F7, F9, F10 | One configuration-editing model with auto-read, dirty tracking, review-and-apply, in-app confirmation and verified/unverified results ([05 §3](05-modes-onboarding-config.md#3-the-configuration-editing-model)) |
| F8, F11 | Plain-language field catalog, Standard/Advanced classification, unsupported fields out of the way ([05 §1](05-modes-onboarding-config.md#1-standard-and-advanced-experience)) |
| F12, F13 | Scoped pending state, a job centre, status bar and Overview with attention items ([03](03-information-architecture.md), [07 §4](07-implementation-plan.md#4-state-jobs-and-backend-updates)) |
| F20, F21 | One Messages page over the persistent history with name-based recipients ([03](03-information-architecture.md#45-messages)) |
| F22–F25 | Token-based design system with light/dark/system themes and AA contrast ([04](04-design-system.md), [06](06-accessibility.md)) |
| F26–F28 | Central poller, persisted preferences and window state ([07](07-implementation-plan.md)) |
