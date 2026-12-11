# 03 — Information architecture (phase B)

This document defines the structure of the new desktop UI: the layout concept, the navigation tree, where the
multi-radio context lives, what each page is for and how the main journeys flow. Visual details are in
[04](04-design-system.md); the Standard/Advanced rules, onboarding and the editing model in
[05](05-modes-onboarding-config.md); capability destinations in [02](02-feature-inventory.md).

## 1. Principles

1. **Organise by intent.** Pages answer user questions ("what is happening?", "talk to people", "who is
   out there?", "change how the radio behaves", "keep it healthy", "something is wrong"), not API groups.
2. **The selected radio is always visible.** Almost every page is per radio; the radio switcher and breadcrumb
   always name it, and the status bar always shows its health.
3. **One level of tabs, at most.** A page has either no tabs or one tab row. Deeper detail opens in a slide-out
   panel or a master-detail pane, never a second tab row.
4. **Read automatically, write deliberately.** Opening a page reads what it needs; every change goes through the
   same review-and-apply step.
5. **Never hide state.** Unsaved changes, running jobs, unverified writes, warnings and errors stay visible in
   Standard and Advanced alike.
6. **No dead ends.** Every empty, disconnected or unsupported state says why and offers the next action.

## 2. Layout concepts considered

### Concept A — Radio-centric sidebar (recommended)

A persistent left sidebar with the radio switcher at the top, a **Workspace** group of pages scoped to the
selected radio and an **Application** group of app-wide pages. Content area with breadcrumb, page header, one tab
row, panels and a sticky action footer. Status bar along the bottom.

```
┌──────────────┬───────────────────────────────────────────────────────────────┐
│ ● Base stn ⇅ │ Base station / Configuration                                   │
│ Meshtastic·USB│ Configuration                               [Search settings ] │
│              │ Settings stored on this radio. Changes are reviewed first.     │
│ Workspace    │ General  Radio•  Channels  Position  Connectivity  Security    │
│ ▣ Overview   │ ───────────────────────────────────────────────────────────── │
│ ✉ Messages  3│ ⚠ Applying these changes restarts the radio …                  │
│ ◫ Nodes & map│ ┌ LoRa ──────────────────────────────── Read 14:02 ┐           │
│ ≡ Config…   •│ │ Region            …                    [US      ▾] │           │
│ ⚒ Maintenance │ │ Modem preset  Restarts radio …         [Med Fast▾] │           │
│ ∿ Diagnostics│ │ › Show 4 advanced settings · 1 customised          │           │
│              │ └────────────────────────────────────────────────────┘           │
│ Application  │                                                                 │
│ ▤ Radios   2 │ 1 unsaved change · restarts the radio   Discard [Review & apply]│
│ ◷ Activity   │                                                                 │
│ ⚙ Settings   │                                                                 │
│ ? Help       │                                                                 │
│ Advanced  ◯  │                                                                 │
├──────────────┴───────────────────────────────────────────────────────────────┤
│ ● Connected · synchronized     1 unsaved change in Configuration   3 unread  v0.6.21 │
└──────────────────────────────────────────────────────────────────────────────┘
```

| Advantages | Disadvantages |
|---|---|
| Matches the owner's mock and Windows Settings / developer-tool conventions users already know | Sidebar costs 208 px; needs a collapse rule for 800–1023 px windows |
| The radio context is in one fixed place and every workspace page inherits it | Switching radio while deep in a page must preserve per-radio navigation state |
| Room for 10–11 pages with labels, badges and a dirty marker without a second level | Two groups must be explained by their labels |
| App-wide pages (Radios, Activity, Settings) are clearly separate from per-radio pages | |

### Concept B — Fleet rail plus per-radio sidebar

A narrow rail of radio avatars on the far left (one per session, like chat-app workspaces) and a per-radio sidebar
next to it.

| Advantages | Disadvantages |
|---|---|
| Every connected radio and its unread/health state is always visible; one-click switching | Two navigation columns (≥ 260 px) leave too little content width at 1024 px |
| Scales to many radios | Most owners have one or two radios; the rail is mostly empty for P1 and P2 |
| | Avatars need identifiers users recognise; MeshBridge has names only when synchronized |
| | Two stacked navigation systems are a form of deep navigation the owner asked to avoid |

### Concept C — Top task tabs with a radio selector in the header

No sidebar. A header row with the radio selector and top-level tabs (Messages, Map, Configure, Maintain,
Diagnose, Settings).

| Advantages | Disadvantages |
|---|---|
| Maximum content width; closest to today's structure, so migration is small | Pages that need their own tabs produce two tab rows (nested tabs) |
| Familiar from browser-style apps | No room for groups, badges per page, dirty markers or an experience-level switch |
| | Six to ten top tabs overflow at 1024 px |
| | Looks like a web dashboard, not a desktop tool |

### Concept D — Dashboard with slide-out editors

A single overview canvas of cards (radios, messages, map, health); every task opens a slide-out panel or dialog.

| Advantages | Disadvantages |
|---|---|
| Strong operational awareness at a glance | Long configuration and chat do not fit in slide-outs; becomes modal-heavy |
| Few navigation concepts | Card nesting and dashboard styling are explicitly unwanted |
| | Hard to deep-link, search and restore navigation state |

### Recommendation

**Concept A.** It is the only concept that keeps one tab level, makes the multi-radio context unmissable, gives
every capability in [02](02-feature-inventory.md) a home without nesting, fits 1024×700 with a collapsible
sidebar, and follows the owner's mock. Concept B's strength (seeing all radios at once) is covered by the Radios
page and the switcher's list with live status and unread counts; Concept D's strength by the Overview page and
the status bar.

## 3. Shell anatomy

| Region | Content | Behaviour |
|---|---|---|
| Native title bar | "MeshBridge" (+ " · N unread"), Windows controls | Native, follows the window theme (no frameless window: keeps snap layouts, accessibility and system menus) |
| Sidebar (208 px; 48 px rail when collapsed) | Radio switcher; Workspace group; Application group; Experience level switch | Collapse toggle at the bottom (also `Ctrl+B`); auto-collapses below 1024 px window width; state persisted |
| Breadcrumb | `<radio display name> / <page>` (workspace) or `<page>` (application); a third segment only for a full-page flow (e.g. `Radios / Add radio`) | Each segment except the last is a link |
| Page header | Title (20 px), one-line description, page actions on the right (search field, primary page action) | Description text is fixed per page (§4) |
| Tab row | One row; active tab underlined; a dot marks tabs with unsaved changes; overflow menu "More ▾" when tabs exceed the width | Tabs hidden in Standard are not rendered; protocol-specific tabs appear only for that protocol |
| Content | Banners, panels, tables, master-detail panes | Scrolls independently of sidebar and status bar; max text-panel width 960 px, tables and maps use full width |
| Action footer | Unsaved-change summary, Discard, Review and apply | Sticky at the bottom of the content area; present only on pages with editable panels |
| Slide-out panel (440 px, right) | Details and secondary editors (node detail, channel slot, connection, export) | Non-modal: page remains usable; Esc closes; one at a time |
| Status bar (28 px) | Left: health dot + text for the selected radio. Centre: save state. Right: running jobs, unread, version | Each item is a button that opens its context (connection panel, the dirty page, Activity › Recent, Messages, About) |
| Toast region | Bottom-right above the status bar | Transient confirmations only; never the only record of an outcome |

Responsive rules (window content width):

| Width | Sidebar | Content |
|---|---|---|
| ≥ 1280 px | Expanded | Master-detail panes side by side; slide-out overlays content |
| 1024–1279 px | Expanded | Messages conversation list 240 px; settings rows label column shrinks |
| 800–1023 px | Collapsed rail (icons + tooltips; badges as dots); expands as an overlay on demand | Master-detail becomes list-then-detail with a Back button; slide-out takes full content width |

## 4. Navigation tree

`[S]` = shown in Standard and Advanced; `[A]` = Advanced only (see [05 §1](05-modes-onboarding-config.md#1-standard-and-advanced-experience) for
how an Advanced item is reached from Standard). `MT` = Meshtastic only, `MC` = MeshCore only, `0.8` = built with
milestone 0.8.

```
Radio switcher (top of sidebar)
Workspace                                   (scoped to the selected radio)
├─ Overview                       [S]
├─ Messages                       [S]       conversation list + thread (no tabs)
├─ Nodes & map                    [S]
│   ├─ Nodes                      [S]
│   ├─ Map                        [S]
│   ├─ Topology                   [S]
│   ├─ Telemetry                  [S]
│   └─ Contacts                   [S] MC
├─ Configuration                  [S]
│   ├─ (Meshtastic) General [S] · Radio [S] · Channels [S] · Position [S] · Connectivity [S] · Security [S] · Modules [A]
│   └─ (MeshCore)   General [S] · Radio [S] · Channels [S] · Privacy & contacts [S] · Security [S] 0.8 · Advanced [A]
├─ Maintenance                    [S]
│   ├─ Backup & restore           [S]
│   ├─ Device info                [S]  (full capability matrix [A]) 0.8
│   ├─ Device actions             [S]  (shutdown, resets [A]) 0.8
│   └─ Firmware                   [A] 0.8
├─ Remote nodes                   [A]       node list + detail (Status · Telemetry · Settings · Access · Actions 0.8)
└─ Diagnostics                    [S]
    ├─ Device health              [S]
    ├─ Troubleshooting            [S]
    ├─ Console                    [A]
    ├─ Crash logs                 [A] 0.8
    └─ Data                       [A]
Application                                 (app-wide)
├─ Radios                         [S]
│   ├─ Sessions                   [S]
│   ├─ Saved connections          [S]
│   └─ Inventory                  [S] 0.8
├─ Activity                       [S]
│   ├─ Recent                     [S]
│   └─ Audit log                  [S] 0.8
├─ Settings                       [S]
│   ├─ General                    [S]
│   ├─ Appearance                 [S]
│   └─ Maps & data                [S]
└─ Help & support                 [S]       (no tabs)
Experience level switch (bottom of sidebar)
```

Until a 0.8 tab exists in code it is **not rendered** (no placeholder tabs). Page IDs and tab IDs used by the
router, preferences, search and the command palette are listed in [07 §3](07-implementation-plan.md#3-navigation-and-routing).

### 4.1 The radio switcher (multi-radio context)

- **Location:** top of the sidebar, 44 px high, always visible (in the collapsed rail it becomes a 32 px status
  dot button with the radio's initials).
- **Shows:** status dot (connected/synchronizing/reconnecting/disconnected/error, with text in the tooltip and
  accessible name), radio display name, and a second line `<Firmware> · <transport label>` (e.g.
  "Meshtastic · USB COM5", "MeshCore · Bluetooth", "Not connected").
- **Display name rule:** the device-reported name when known (Meshtastic owner long name of the local node;
  MeshCore advertised `self.name`), otherwise the session ID. The session ID is always shown as secondary text in
  the list, tooltips and the Radios page, because history is scoped to it.
- **Opens:** a listbox popover (also `Ctrl+Shift+O`): one row per session with status, display name, session ID,
  unread badge and an "unsaved changes" marker; then "Add radio…" and "Manage radios" (→ Radios › Sessions).
  Type-ahead filters the list. Enter switches; Esc closes.
- **Switching radio:** keeps unsaved drafts of the previous radio (they are per radio, [05 §3.3](05-modes-onboarding-config.md#33-drafts-and-dirty-tracking)),
  restores the new radio's last page and tab, and announces "Switched to <name>" in the polite live region.
  Running jobs continue and stay in the status bar.
- **Persistence:** the selected radio ID is stored in preferences; on launch, if that session no longer exists
  (sessions other than `default` are not persisted by the backend), the switcher selects `default`.

### 4.2 Page-level states shared by workspace pages

| State | Detection | Treatment |
|---|---|---|
| Not connected | `radios[].connected=false`, not retrying | Info banner "Not connected" + **Connect** (uses the session's spec) + "Connection settings…". Pages still show persistent data (Messages history, Nodes & map observations, Activity). Configuration/Maintenance device panels show an empty state "Connect to read this radio's settings". |
| Reconnecting | `retrying=true` | Info banner with progress indicator "Reconnecting automatically…" and the last error if any; Disconnect button |
| Synchronizing | connected and `state.ready=false` | Device-reading panels show skeleton rows; Send/apply disabled with reason "Waiting for the radio to finish synchronizing" |
| Raw console session | `spec.protocol='raw'` | Workspace pages other than Overview and Diagnostics show "This session is a raw serial console. Mesh features need Meshtastic or MeshCore selected as the firmware." with "Open console" and "Connection settings…" |
| Connection error | `lastError` or classified Bluetooth problem | Danger banner with the classified title and help (existing `bleProblem` texts), Retry, and "Open troubleshooting" |
| Write in progress | job for this radio running | The originating panel shows progress; other panels stay usable; a second write to the same radio is disabled with "Another change to this radio is in progress" |

### 4.3 Overview

- **Purpose (description line):** "Health, configuration and recent activity for this radio."
- **Scope:** selected radio. Default landing page for a returning user with a connected radio.
- **Layout (no tabs):** one full-width status strip, then two columns at ≥ 1280 px (one column below).
  1. **Status strip** (single bordered panel with 4–5 columns, no nested cards): Connection (state, transport,
     address label, auto-reconnect, last error); Identity (node ID or shortened public key with copy;
     firmware/model when reported); Network (synchronized, "network fingerprint recorded / unverified" from the
     history target); Battery (MeshCore `batteryMV`; Meshtastic local node metrics); Nodes heard (from
     `observe/nodes` count, 0.7).
  2. **Needs attention** (list; hidden when empty and replaced by a success banner "Everything looks fine"):
     ordered critical → warning → info. Items with their action:
     connection error (Retry / Troubleshoot); region not set (Set region) 0.8; unverified write this session
     (Read again); queued drafts (Review outbox, count only when the backend can report it,
     [07 §5.6](07-implementation-plan.md#56-backend-requests-outside-desktop)); MeshCore contacts pending
     approval (Review); radio clock differs from this computer by more than 60 s (Sync clock); map package
     problems (Open maps settings); notifications failed (Open settings).
  3. **Configuration summary**: Meshtastic: region and modem preset (read of `config.lora` when the page opens),
     hop limit, channels (names and roles from `state.channels`), owner name. MeshCore: name, frequency/SF/BW,
     TX power, location sharing, channel count. Each line links to its Configuration tab. Shows "Read at hh:mm"
     and a Refresh button.
  4. **Recent messages**: last five history records with delivery state; "Open Messages".
  5. **Background activity**: running and last five finished jobs for this radio; "Open Activity".
- **Primary actions (header):** Connect/Disconnect (state-dependent), "Send message" (→ Messages composer).
- **Empty/disconnected:** status strip shows "Not connected" with Connect; summary shows the last values read in
  this app session, labelled "Last read hh:mm (may have changed)", or "Not read yet".

### 4.4 Messages

- **Purpose:** "Conversations on this radio. Messages are stored on this computer."
- **Layout (no tabs):** master-detail. Left pane (280 px; 240 px at 1024–1279): search field (`Ctrl+F`),
  "Current radio identity only" toggle (Advanced; default on as today), conversation list ("All conversations" +
  one entry per `history.conversations` value, display-named where the value is a known node/contact/channel),
  "New message" button. Right pane: thread for the selected conversation, newest at the bottom, "Load older"
  at the top (`before` paging), then the composer.
- **Thread rows:** sender display name (with ID on hover/secondary text), time, text, delivery state (icon +
  exact backend label, e.g. "acknowledged by destination"), unread marker. Queued drafts show "In outbox" with
  **Release to radio** and **Cancel draft**; other rows have a menu with "Copy text", "Copy sender ID",
  "Delete local record…".
- **Composer:** recipient is implied by the selected conversation (channel N or a direct peer); in "All
  conversations" a recipient picker is shown (channels by name from the radio, nodes/contacts by name; raw node ID
  or full contact key entry is Advanced). Message field with byte counter (200 Meshtastic, 133 MeshCore).
  - Radio connected and synchronized → primary **Send** (`chat` / `meshcore/chat`); split-button option "Save to
    outbox instead".
  - Otherwise, with a verified target → primary **Save to outbox** (`history/queue`) with the line "Not
    connected: the message is kept in the outbox until you release it."
  - No verified identity → composer disabled with the reason.
- **Thread menu:** Mark all as read, Export this page… (`Export history`), Show earlier identities (toggles
  `current`).
- **Read marking:** records visible in the focused thread for 1 s are marked read (`history/read`); the explicit
  "Mark all as read" remains.
- **Empty states:** no conversations ("No messages yet. Send one on the primary channel to start."); search
  without results; history error (danger banner with the error text).

### 4.5 Nodes & map

- **Purpose:** "Nodes this radio has heard, where they are and how they connect. Not complete mesh visibility."
- **Tabs:** Nodes (default), Map, Topology, Telemetry, Contacts (MeshCore).
- **Page toolbar (all tabs):** search, freshness filter (All / Recently heard / Stale / No location), "Refresh",
  "Export…" (opens the Export slide-out with format, data, time range and the location opt-in, off by default).
- **Nodes tab:** sortable table (Name, ID, Last heard, Hops, SNR, RSSI, Battery, Position source). Row click opens
  the **node detail** slide-out: identity, measurements (labelled "measured"), position with precision and
  source, telemetry sparkline + "Open in Telemetry", earlier traceroutes, actions: "Show on map", "Trace route…"
  (confirm, RF), "Send message", (MC) contact actions (Share contact, Export advert card…, Reset route [A]),
  "Administer this node" [A] (→ Remote nodes, preselected), "Delete this node's history…".
- **Map tab:** offline map (MapLibre) filling the content area, package picker, markers, two-node distance,
  trail for the selected node; a side list of nodes without position ("never placed on the map"). Empty state
  when no map package: "No offline map installed. Import a PMTiles package to see nodes on a map." with "Import
  map package…" and a link to Settings › Maps & data.
- **Topology tab:** evidence graph, link table, traceroute tool (destination picker + note on rate limit and RF).
- **Telemetry tab:** node and metric pickers, time range, chart with gaps, sample table disclosure.
- **Contacts tab (MeshCore):** pending advertisements first (Approve / Dismiss with the full key visible),
  saved contacts table; toolbar "Announce this radio ▾" (Nearby only / Whole mesh; confirm shows the location
  warning) and "Export my advert card…".
- These views reuse the shared `observe/` module through per-view mounts ([07 §2.3](07-implementation-plan.md#23-the-shared-observe-module)).

### 4.6 Configuration

- **Purpose:** "Settings stored on this radio. Changes are reviewed before they are sent."
- **Header actions:** "Search settings" field (`Ctrl+F`), filtering rows across all tabs of this page.
- **Meshtastic tabs and panels** (each panel = one backend write unit; field-level placement in
  [05 §1.6](05-modes-onboarding-config.md#16-meshtastic-placement-and-classification)):

  | Tab | Panels (section) |
  |---|---|
  | General | Owner (`owner`), Device (`config.device`), Display (`config.display`), Power (`config.power`) |
  | Radio | LoRa (`config.lora`) |
  | Channels | Channel list (`meshtastic/channels`) → slot editor slide-out (`channel.N`) |
  | Position | Position (`config.position`) |
  | Connectivity | Bluetooth (`config.bluetooth`), Network (`config.network`), MQTT (`module.mqtt`) |
  | Security | Security (`config.security`), Session key (`config.sessionkey`, read-only, Advanced) |
  | Modules [A] | Master-detail list of the remaining `module.*` sections; unsupported sections (`config.device_ui`, `module.traffic_management`, `module.tak`) listed as "Not editable in MeshBridge" |

- **MeshCore tabs and panels** (each panel = one request type):

  | Tab | Panels |
  |---|---|
  | General | Name, Clock (action row "Sync clock to this computer"), Advertised position |
  | Radio | Modem (frequency, bandwidth, SF, CR), Transmit power, Repeat options [A] (client repeat, path hash mode, allowed frequencies) |
  | Channels | Slot list → slot editor slide-out |
  | Privacy & contacts | Sharing policy (manual contact approval, location in adverts, telemetry, extra ACKs), Automatic contact add |
  | Security 0.8 | Device PIN |
  | Advanced [A] | Tuning, Custom variables |

- **Footer:** unsaved summary, Discard, Review and apply ([05 §3](05-modes-onboarding-config.md#3-the-configuration-editing-model)).
- **States:** not connected → empty state with Connect; capability-gated panel → panel body replaced by the reason
  ("Requires companion protocol v7 or newer (this radio reports v5)."); unverified write → warning banner pinned
  to the panel until re-read.

### 4.7 Maintenance

- **Purpose:** "Back up, restore and look after this radio."
- **Backup & restore tab:** "Create backup" panel (passphrase with strength guidance and 16–1024 byte rule,
  include secrets / channel slots options, "Create backup…" → native save); "Restore" panel ("Open backup
  file…", passphrase, "Preview", then a review table per section with old → new in plain labels, plan impact and
  a Restore button per section; "Preview again" after each restore; not-restorable list as a disclosure);
  "Configuration report" panel ("Export configuration report…"); 0.8 "Identity key" panel (MeshCore).
- **Device info tab (0.8):** model, firmware, protocol version, capability summary (Standard) and full capability
  matrix with reasons (Advanced), firmware history. Before 0.8 lands, the existing data (MeshCore
  `capabilities`, Meshtastic received config sections and display report) is shown here.
- **Device actions tab (0.8):** Reboot [S]; Shut down, Reset node database, Factory reset [A], each with its
  description, impact and typed acknowledgement ([04 §5.13](04-design-system.md#513-dialog-confirmation-and-typed-acknowledgement)).
- **Firmware tab (0.8) [A]:** the stepper in §6.6.

### 4.8 Remote nodes [A]

- **Purpose:** "Administer repeaters, room servers and sensors you have access to, over the mesh."
- **Layout:** master-detail. Left: remote-capable nodes (MeshCore saved contacts with role repeater/room/sensor;
  Meshtastic nodes when 0.8 lands) with session indicator. Right: header (name, role, capability chips, login
  state, Log in / Log out), then tabs **Status**, **Telemetry**, **Settings**, **Access** (passwords), **Actions**
  (0.8 remote reboot). Every remote request is a job with the 160 s bound shown as "Waiting for the node (up to
  160 s)"; timeouts show the existing unknown-outcome text.
- **Settings tab:** one row per allowlisted setting from `meshcore/remote/settings`; a row is read on demand
  ("Read"), edited, and applied through the same review step; strand-risk settings require a typed
  acknowledgement; `pending` notes ("applies after the node reboots") are shown on the row.
- **Empty:** "No repeaters, room servers or sensors are saved on this radio." with a link to Nodes & map ›
  Contacts.

### 4.9 Diagnostics

- **Purpose:** "Measurements, logs and tools for finding problems."
- **Device health tab:** MeshCore diagnostics (battery, storage [S]; uptime, error flags, queue, noise floor,
  RSSI/SNR, airtime, packet counters [A]) and self telemetry; Meshtastic local node metrics from `state.nodes`.
  Values carry "Read at hh:mm" and Refresh (no polling of device reads).
- **Troubleshooting tab:** connection state and last error with classified guidance; Bluetooth adapter and pairing
  guidance; serial ports found (`devices`) with VID:PID; 0.8 driver/Bluetooth probes and "Export diagnostic
  report…".
- **Console tab [A]:** event log viewer (all sessions) with filter by kind, hex view, Clear view, Export log…;
  composer (text/hex, append LF) enabled only for raw sessions.
- **Crash logs tab [A] 0.8:** capture, decode, export.
- **Data tab [A]:** observation ingestion statistics (`observe/stats`).

### 4.10 Radios (application)

- **Purpose:** "Radios connected to MeshBridge and the connections you have saved."
- **Sessions tab:** table — Status, Name (display name + session ID), Firmware, Transport/address, Unread, Last
  error; row actions Connect/Disconnect, "Open" (select + Overview), menu: Connection settings…, Save as saved
  connection…, Remove radio…. Toolbar: **Add radio** (full-page flow, §6.2).
- **Connection settings slide-out:** Transport (USB / Bluetooth / Network (TCP) / Simulator), port picker with
  scan results or Bluetooth scan, firmware (Meshtastic / MeshCore; Raw console in Advanced), baud [A] (serial
  only), automatic reconnect, Connect/Disconnect, Save as saved connection. Fields are locked while connected,
  with the reason.
- **Saved connections tab:** table — Name, Transport/address, Firmware, Auto-reconnect; actions "Connect"
  (rule below), Edit, Delete….
  - **Connect rule:** if a session with the same ID as the saved connection's name exists and is disconnected,
    connect it; if none exists, create it with that ID (`radios/add`) and connect; if it is connected, select it.
    If the name is rejected as a session ID, ask for a session name. (Decision D5.)
- **Inventory tab (0.8):** devices ever connected, firmware history.

### 4.11 Activity (application)

- **Purpose:** "What MeshBridge has done and is doing."
- **Recent tab:** this app session's journal: jobs and writes with radio, action, start, duration, result
  (Verified / Unverified / Failed / Cancelled / No response), and the server message; filter by radio and result.
  In-memory only (it is not an audit record).
- **Audit log tab (0.8):** persisted administrative actions with tamper-check status banner, filters, export.

### 4.12 Settings (application)

- **Purpose:** "How MeshBridge looks and behaves on this computer."
- **General:** Notifications (switch; "Shows a count of new messages, never their content. Turns off when
  MeshBridge restarts." — wording follows decision D2), Start-up (open the last page; open Overview).
- **Appearance:** Theme (System / Light / Dark), Experience level (Standard / Advanced, with explanation),
  sidebar collapsed by default.
- **Maps & data:** Offline maps (installed packages with attribution, size, zoom; Import map package…; Delete…;
  package problems banner), Observation history (retention days per kind and max rows, applied via review with
  the "deletes older data immediately" warning; "Delete observation history for <radio>…").

### 4.13 Help & support (application)

- **Purpose:** "Guides, shortcuts and information about this version."
- **Sections (no tabs):** Getting started ("Run setup again"), Keyboard shortcuts (table), Troubleshooting
  (links into Diagnostics), About (version, licence GPL-3.0-only, third-party notices, data location description
  in words), 0.8 "Export diagnostic report…".

## 5. Cross-cutting navigation aids

### 5.1 Command palette (`Ctrl+K`)

One input over four groups: **Go to** (every page and tab visible at the current level), **Radios** (switch to
each session; Connect/Disconnect selected), **Actions** (Add radio, Send message, Create backup, Sync clock (MC),
Toggle experience level, Toggle theme, Turn notifications on/off, Run setup again), **Settings** (every field in
the field catalog, by label, help text, aliases and raw path). Results show their location
(`Configuration › Radio › LoRa`). Advanced-only items are listed in Standard with an "Advanced" tag; choosing one
opens it with a banner instead of changing the level ([05 §1.3](05-modes-onboarding-config.md#13-mechanisms)).

### 5.2 Settings search (`Ctrl+F` on Configuration)

Filters rows across every tab of the Configuration page for the selected radio; tabs show match counts;
non-matching panels collapse; matched rows are highlighted; `Enter` moves to the next match; `Esc` clears.

### 5.3 Keyboard shortcuts

| Shortcut | Action |
|---|---|
| `Ctrl+K` | Command palette |
| `Ctrl+F` | Search on the current page (settings, messages, nodes) |
| `Ctrl+1` … `Ctrl+7` | Workspace pages in sidebar order (hidden pages skipped) |
| `Ctrl+,` | Settings |
| `Ctrl+Shift+O` | Radio switcher |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | Next / previous tab on the page |
| `Ctrl+S` | Review changes on the current page (opens the review; never applies directly) |
| `Ctrl+B` | Collapse / expand the sidebar |
| `Ctrl+N` | New message (Messages) |
| `F1` | Help & support |
| `Esc` | Close the topmost popover, dialog or slide-out |
| `F5`, `Ctrl+R`, `Ctrl+Shift+R`, `Ctrl+P` | Suppressed (WebView reload/print would drop state) |

### 5.4 Context menus

Right-click (and `Shift+F10` / the Menu key) on: message rows, conversation entries, node rows and markers,
contacts, radio rows (switcher and Radios table), saved connections, map packages, activity entries. Every item
duplicates an action reachable without the context menu.

## 6. User journeys

### 6.1 First-run onboarding

```mermaid
flowchart TD
  A["Launch"] --> B{"First run?<br/>no onboarding record,<br/>no saved connections,<br/>no connected radio"}
  B -- "No" --> R["Restore last page and radio"]
  B -- "Yes" --> W["Welcome: Connect a radio / Try the simulator / Skip setup"]
  W -- "Skip setup" --> O["Overview with 'Connect a radio' empty state"]
  W -- "Try the simulator" --> SIM["Connect simulator (Meshtastic)"] --> SUM
  W -- "Connect a radio" --> T["How is it connected?<br/>USB / Bluetooth / Network"]
  T --> F["Find the radio<br/>USB: port scan runs, choose port<br/>Bluetooth: scan, choose result<br/>Network: host:port"]
  F --> FW["Firmware: Meshtastic or MeshCore<br/>(pre-selected from Bluetooth scan)"]
  FW --> C["Connect and synchronize<br/>progress, classified errors"]
  C -- "error" --> E["Show guidance: pairing, adapter off,<br/>wrong firmware, port busy"] --> F
  C -- "synchronized" --> ESS{"Firmware?"}
  ESS -- "Meshtastic" --> REG{"Region set?"}
  REG -- "Not set" --> SR["Set LoRa region (required to transmit)<br/>review and apply, radio restarts, verify"]
  REG -- "Set" --> NM["Name the radio (owner long/short name)<br/>optional"]
  SR --> NM
  ESS -- "MeshCore" --> MC["Name, sync clock if it differs,<br/>review location sharing"]
  NM --> SV["Save this connection<br/>(auto-reconnect on by default for USB/Bluetooth)"]
  MC --> SV
  SV --> SUM["Summary: what was set and verified,<br/>next steps: send a message, back up, open map"]
  SUM --> OV["Overview"]
```

Every step has "Skip setup" (records `onboarding.dismissed`) and "Back". Details in
[05 §2](05-modes-onboarding-config.md#2-onboarding).

### 6.2 Connect a radio (returning user, from Radios or the switcher)

```mermaid
flowchart TD
  A["Radios › Add radio<br/>or switcher › Add radio…"] --> S{"Saved connection?"}
  S -- "Yes" --> P["Choose saved connection"] --> R["Apply connect rule:<br/>reuse or create session named after it"]
  S -- "No" --> T["Choose transport"] --> F["Find radio (scan)"] --> FW["Choose firmware"] --> N["Session name<br/>(prefilled, unique, ≤ 40)"]
  N --> R2["radios/add then connect"]
  R --> C["Connecting… then Synchronizing…"]
  R2 --> C
  C -- "synchronized" --> D["Select radio, open Overview, toast 'Connected to (radio name)'"]
  C -- "error" --> G["Error banner with classified help,<br/>Retry / Change settings"]
  D --> Q{"Saved?"}
  Q -- "No" --> SQ["Offer 'Save this connection' in the success banner"]
```

### 6.3 Send a message

```mermaid
flowchart TD
  A["Messages (Ctrl+2)"] --> B["Select conversation or New message (Ctrl+N)"]
  B --> C["Type message (byte counter)"]
  C --> D{"Radio connected and synchronized?"}
  D -- "Yes" --> E["Send → chat / meshcore/chat"] --> F["Row appears: 'submitted to transport'"]
  F --> G{"Routing result"}
  G -- "destination ACK" --> H["✓ acknowledged by destination"]
  G -- "relay only" --> I["? relayed (implicit acknowledgment; delivery unconfirmed)"]
  G -- "failure" --> J["✗ routing failed: (reason)"]
  D -- "No, verified target" --> K["Save to outbox → history/queue"]
  K --> L["Later: reconnect → Release to radio (confirm) → history/dispatch"]
  L -- "network proof changed" --> M["Refused: draft stays queued, banner explains,<br/>offer to copy text into a new message"]
  D -- "No identity" --> N["Composer disabled with reason"]
```

### 6.4 Change a setting that reboots the radio

```mermaid
flowchart TD
  A["Configuration › Radio (values read on open)"] --> B["Change Modem preset<br/>row marked 'Restarts radio', footer shows 1 unsaved change"]
  B --> C["Review and apply (Ctrl+S)"]
  C --> D["section/plan → review dialog:<br/>old → new, impact: restart, Bluetooth drop,<br/>reconnect, network proof change, citation"]
  D --> E{"Acknowledge 'The radio will restart' and Apply?"}
  E -- "Cancel" --> B
  E -- "Apply" --> F["section/set as job: 'Applying… restarting… reconnecting… verifying' (up to 160 s)<br/>rest of the app usable"]
  F -- "verified" --> G["Success: panel shows 'Verified hh:mm after restart'; toast; Activity entry"]
  F -- "written, unverified" --> H["Warning banner pinned to panel:<br/>'May or may not be applied. Nothing was retried.' → Read again"]
  F -- "stale" --> I["'Changed on the radio since you opened this page' → Reload values; your edits are kept"]
  F -- "refused / failed" --> J["Error on the row or panel with server message; draft kept"]
```

### 6.5 Restore a backup

```mermaid
flowchart TD
  A["Maintenance › Backup & restore"] --> B["Open backup file… (native open dialog)"]
  B -- "cancelled" --> A
  B --> C["Enter passphrase → Preview"]
  C -- "wrong passphrase / other radio" --> X["Error with reason; nothing written"]
  C --> D["Review table by section:<br/>setting, current → backup, secrets 'differs (not shown)',<br/>plan impact, skipped and not-restorable lists"]
  D --> E["Restore one section → review dialog (reboot acknowledgement if planned)"]
  E --> F["Job → verified / unverified / failed"]
  F --> G["Preview refreshes automatically (preview is single-use, ~2 min)"]
  G --> H{"More sections differ?"}
  H -- "Yes" --> E
  H -- "No" --> I["'All restorable settings match this backup'"]
```

The restore-order caveat (MeshCore RF modem before client repeat) is shown above the section list and the
sections are listed in the safe order.

### 6.6 Flash firmware (0.8)

```mermaid
flowchart TD
  A["Maintenance › Firmware (Advanced)"] --> B["Step 1 Select: Import firmware file + manifest (native dialog)"]
  B --> C["Step 2 Verify: hash, signature (when available), provenance"]
  C -- "fails" --> X1["Stop: reason, no flashing possible"]
  C --> D["Step 3 Target: detected board vs manifest target<br/>exact match required"]
  D -- "mismatch / unidentified" --> X2["Stop: 'This firmware is not for this board' — no override"]
  D --> E["Step 4 Plan: steps, what is preserved/erased,<br/>backup recommendation (link), recovery guidance"]
  E --> F["Typed acknowledgement of radio identifier → Start flash"]
  F --> G["Step 5 Flash job: progress by stage and bytes,<br/>Cancel while the stage allows, close guard active"]
  G -- "cancelled before write" --> H["Nothing written"]
  G -- "interrupted during write" --> I["Recovery guidance page; job marked 'Recovery required'"]
  G -- "completed" --> J["Reconnect and verify firmware version → Summary; audit record"]
```

## 7. Desktop patterns: evaluation and decisions

| Pattern | Decision | Rationale |
|---|---|---|
| Native menu bar | **Not used on Windows** | A Win32 menu bar looks dated next to Windows 11 apps, duplicates the sidebar and palette, and Wails renders it outside the themed WebView. Revisit with a macOS application menu if macOS support is claimed. |
| Native title bar vs frameless | **Native title bar**, themed by `options.Windows.Theme` | Keeps snap layouts, system menu, accessibility and drag behaviour without custom hit-testing; the owner's "compact title bar" is satisfied by the 32 px Windows 11 caption. |
| Context menus | **In-app menus** (§5.4); WebView default context menu stays disabled in production | Consistent styling; every item duplicates a visible action |
| Keyboard shortcuts | **Yes** (§5.3) | Operators work from the keyboard |
| Command palette | **Yes**, `Ctrl+K` (§5.1) | One entry point for navigation, actions and settings search |
| Global and settings search | **Yes**: palette for global, `Ctrl+F` per page (§5.2) | Settings search covers 125+ Meshtastic fields |
| Native file dialogs | **Yes**, existing `Export`, `OpenBackup`, `ImportMapPackage`; 0.8 firmware import | The renderer never sees paths |
| Window size/position persistence | **Yes**, Go-side ([07 §5.2](07-implementation-plan.md#52-window-geometry)) | Expected of desktop apps |
| Navigation state persistence | **Yes**: last radio, per-radio last page and tab, sidebar state | Returning users land where they left |
| System theme detection | **Yes**: System (default), Light, Dark | Owner requirement |
| Native notifications | **Keep existing content-free notifications**; no click action (the backend icon registers none) | Privacy; changing click behaviour is backend work outside this redesign |
| Clipboard | **Yes** for identifiers and message text; never for secrets | Common operator need |
| Responsive window layouts | **Yes** (§3) | Window can be 800×600 |
| Non-blocking long operations | **Yes**: job centre, scoped pending state, status bar | Remote and rebooting operations take up to 160 s |
| Drag and drop of files | **Not in 1.0** | Wails delivers dropped paths to Go only; adds a second import path per feature without user benefit over the dialogs |
| Tray icon / minimise to tray | **No** | Not requested; the notification icon is owned by the notifications backend |
| Single instance | **Recommended (P2)**: focus the running window | A second instance currently fails to open the databases with an error dialog |

