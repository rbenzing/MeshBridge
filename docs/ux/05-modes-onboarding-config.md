# 05 — Experience levels, onboarding and the configuration-editing model

Three behaviours that every page relies on. They are specified once here and implemented once
([07 §2](07-implementation-plan.md#2-module-architecture)); pages only declare their fields.

## 1. Standard and Advanced experience

### 1.1 Goals

- **Standard:** essentials with plain language, safe choices and guidance. Enough to set up and use a radio and
  to keep it healthy (P1, P2).
- **Advanced:** everything the backend can do: low-level parameters, raw identifiers, diagnostics, operator
  workflows (P3).
- Invariants (tested, [07 §8.5](07-implementation-plan.md#85-mode-switch-invariants)):
  1. Switching level never sends a request that changes the radio and never changes or resets any value, draft or
     preference other than `experienceLevel`.
  2. The level persists across sessions (preferences file).
  3. Warnings, errors, unverified results, unsaved changes and critical information are never hidden by the level.
  4. When an Advanced-only value is customised, Standard says so where the setting lives.

### 1.2 Options evaluated

| Option | Strengths | Weaknesses |
|---|---|---|
| Global toggle only | One clear mental model; persists; easy to test | A Standard user who needs one advanced value must flip the whole app; hides context |
| Contextual "advanced" sections only | Advanced values sit next to the related essentials; no global state | Every panel grows a disclosure; operators expand dozens every session; Advanced-only *pages* (console, remote nodes, modules) have no place |
| Dedicated Advanced pages only | Clean Standard UI | Splits related settings across pages (hop limit vs. boosted gain); duplicates panels |
| **Combination (chosen)** | Global level for the whole app; per-panel disclosure for one-off access; Advanced-only tabs/pages for operator workflows | More rules to specify (below) |

### 1.3 Mechanisms

1. **Global experience level** (`standard` | `advanced`, default `standard`):
   - Controls: the switch at the bottom of the sidebar ("Advanced options", with the current level as secondary
     text), Settings › Appearance (segmented control with a description of each level), the command palette
     action "Switch to Advanced/Standard experience".
   - Takes effect immediately; announced politely ("Advanced options shown").
   - In Advanced: all tabs and pages render; every panel shows its advanced rows inline, under an "Advanced"
     divider, without a disclosure; raw field paths and enum names appear as secondary text.
2. **Per-panel disclosure in Standard:** a panel that has advanced rows ends with "Show N advanced settings"
   (plus " · M customised" when applicable). Expanding shows those rows in place for this visit; it is not
   persisted and collapses when the user leaves the page. Edits made there are normal drafts.
3. **Advanced-only tabs and pages** are not rendered in Standard navigation: Configuration › Modules (MT) and
   Advanced (MC), Maintenance › Firmware, Remote nodes, Diagnostics › Console / Crash logs / Data.
4. **Reaching Advanced items from Standard without switching:** the command palette and settings search list
   them with an "Advanced" tag. Opening one shows it with an info banner: "This is an advanced page. You are
   viewing it without switching your experience level. [Switch to Advanced]". The page stays reachable until the
   user navigates elsewhere. Contextual links (e.g. node detail "Administer this node") behave the same.
5. **Never hidden** (regardless of level or disclosure state): a row with a draft, a row with a validation
   error, a row with a pending/unverified write, any banner, any required acknowledgement, and the count of
   hidden advanced rows. If such a row is advanced, the panel's advanced group is forced open and the disclosure
   button reads "Advanced settings shown because one has unsaved changes".
6. **Level does not gate actions that a Standard page already offers** (for example the Reboot action on
   Maintenance › Device actions is Standard; Factory reset is Advanced).

### 1.4 Classification rule for a field or feature

Apply in order; the first rule that matches decides.

1. **Required for a working, legal radio** (region, modem preset, channel name/key/role, owner/advertised name,
   MeshCore modem parameters) → **Standard**, even if technical, with plain help and impact warnings.
2. **Can strand a node or break the mesh in ways not recoverable over the current connection** (remote `radio`/
   `tx`, firmware, factory reset, shutdown) → **Advanced**, with a typed acknowledgement.
3. **Hardware-specific or protocol-internal** (GPIOs, boosted gain, PA fan, path hash mode, tuning milli-units,
   custom variables, bit fields, MQTT topic root, syslog, IPv6, debug log API) → **Advanced**.
4. **Diagnostics and raw data** (console, counters, ingestion statistics, received section numbers, raw keys,
   session keys) → **Advanced**.
5. **Read-only or not editable in MeshBridge** → hidden in Standard (counted), shown in Advanced in a collapsed
   "Not editable in MeshBridge" group with value and reason. Exception: read-only identity values users need
   (node ID, public key, hardware model, firmware) are Standard and shown as text.
6. **Everyday preference with a one-sentence explanation and recoverable if wrong** (display timeout, units,
   time zone, location broadcast interval, Wi-Fi on/off) → **Standard**.
7. Anything else → **Advanced**.

Unknown fields (present in the backend metadata but not in the catalog) default to **Advanced** with the raw path
as label; a unit test fails when an editable field has no catalog entry, so the catalog stays complete.

### 1.5 Field catalog

One TypeScript module per protocol (`src/config/catalog/meshtastic.ts`, `meshcore.ts`) holds presentation
metadata only. Bounds, allowed options, access, secrecy and reboot behaviour stay authoritative in the backend
metadata and plan; the catalog never repeats them.

```ts
type FieldEntry = {
  path: string;              // backend path, e.g. 'config.lora.hop_limit' (section + field path)
  label: string;             // "Hop limit"
  help: string;              // one sentence shown under the label
  more?: string;             // extended help shown on "More"
  level: 'standard'|'advanced';
  tab: string; panel: string;// placement (must match a write unit)
  order: number;
  optionLabels?: Record<string,string>; // enum name -> plain label, e.g. LONG_FAST -> "Long Fast"
  unit?: string;             // "s", "dBm"
  dependsOn?: {path:string; when:(v:unknown)=>boolean; reason:string}[]; // UI enable/disable only
  aliases?: string[];        // search terms
  editor?: 'bitflags'|'seconds'|'coordinate'|'base64-key'; // special editors
  flags?: {bit:number; label:string}[];                     // for bitflags editors
};
```

Dependency rules here only enable/disable controls and explain why; the server still validates cross-field rules
and its message is shown if a combination is refused.

### 1.6 Meshtastic placement and classification

Standard fields are listed; every other field of the section is Advanced (or hidden if not editable, rule 5).

| Tab › Panel (write unit) | Standard fields (label) | Notable Advanced fields | Dependencies |
|---|---|---|---|
| General › Owner (`owner`) | `long_name` "Long name", `short_name` "Short name"; `id` "Node ID", `hw_model` "Hardware" (read-only text) | `is_unmessagable` | — |
| General › Device (`config.device`) | `role` "Device role" (help: most radios should be Client; router roles affect the whole mesh), `tzdef` "Time zone" | `rebroadcast_mode`, `node_info_broadcast_secs`, `buzzer_mode`, `led_heartbeat_disabled`, `double_tap_as_button_press`, `disable_triple_click` | — |
| General › Display (`config.display`) | `screen_on_secs` "Screen timeout" (0 = firmware default, "Always on" extra value), `units`, `use_12h_clock`, `flip_screen` | carousel, bold heading, wake on motion, compass, long names, message bubbles | — |
| General › Power (`config.power`) | — (panel shown collapsed with "Show 3 advanced settings") | all editable fields | — |
| Radio › LoRa (`config.lora`) | `region` "Region" (0.8, when editable), `modem_preset` "Modem preset", `hop_limit` "Hop limit", `tx_enabled` "Transmit", `tx_power` "Transmit power" (0.8, when editable) | `sx126x_rx_boosted_gain`, `ignore_mqtt`, `config_ok_to_mqtt` | — |
| Channels › Slot N (`channel.N`) | `settings.name` "Name", `role` "Role" (slot 0 fixed Primary), `settings.psk` "Key" (secret flow), `settings.module_settings.position_precision` "Location precision", `settings.module_settings.is_muted` "Mute" | `settings.uplink_enabled`, `settings.downlink_enabled` | Key required before enabling a slot whose stored key is one byte (server message drives "Set a key for this channel") |
| Position › Position (`config.position`) | `gps_mode` "GPS", `position_broadcast_secs` "Share position every", `position_broadcast_smart_enabled` "Smart position updates" | `gps_update_interval`, smart minimum distance/interval, `position_flags` (bit-flag editor) | Smart minimums enabled only when smart updates are on |
| Connectivity › Bluetooth (`config.bluetooth`) | `mode` "Pairing", `fixed_pin` "PIN" (secret) | — | PIN enabled only when Pairing = Fixed PIN; panel warns that changing Bluetooth settings over a Bluetooth connection drops it |
| Connectivity › Network (`config.network`) | `wifi_enabled` "Wi-Fi", `wifi_ssid` "Network name", `wifi_psk` "Password" (secret) | `ntp_server`, `eth_enabled`, `address_mode`, `rsyslog_server`, `enabled_protocols` (bit flags), `ipv6_enabled` | SSID/password enabled only when Wi-Fi is on |
| Connectivity › MQTT (`module.mqtt`) | `enabled` "MQTT", `address`, `username`, `password` (secret), `encryption_enabled`, `tls_enabled`, `map_reporting_enabled` | `root`, `proxy_to_client_enabled`, map report settings | All fields enabled only when MQTT is on; panel notes it is refused over Bluetooth (server message) |
| Security › Security (`config.security`) | `public_key` "Public key" (read-only, copy) | `debug_log_api_enabled` | — |
| Security › Session key (`config.sessionkey`) | — | read-only, Advanced | — |
| Modules › each `module.*` (Advanced tab) | — | all editable fields | Each module's fields enabled only when its `enabled` is on |

### 1.7 MeshCore placement and classification

| Tab › Panel (write unit) | Standard | Advanced | Gating |
|---|---|---|---|
| General › Name (`device/set` name) | Name | — | — |
| General › Clock (`device/set` syncClock) | Radio clock vs this computer (difference shown), action "Sync clock to this computer" | — | — |
| General › Advertised position (`device/set` position) | Latitude, longitude, privacy note | — | — |
| Radio › Modem (`device/set` rf) | Frequency (MHz with kHz precision), bandwidth, spreading factor, coding rate | — | Band/range limits from the server message |
| Radio › Transmit power (`device/set` rf power) | TX power (dBm) | — | — |
| Radio › Repeat options (`radio-options/set`, one option per request) | — | Client repeat, path hash mode, allowed repeat frequencies (read-only) | v9/v10 capability reasons |
| Channels › Slot N (`channel/set`) | Name, key (secret, hex), delete slot | — | Slot 0 cannot be deleted (reason shown) |
| Privacy & contacts › Sharing policy (`device/set` policy) | Approve contacts manually, share location in adverts, telemetry sharing, location telemetry | Extra acknowledgements | v3/v5/v7 capability reasons in descriptions (not in labels) |
| Privacy & contacts › Automatic contact add (`autoadd/set`) | Overwrite oldest when full, auto-add chat nodes/repeaters/room servers/sensors | Max hops | v9/v10 |
| Security › Device PIN (0.8) | PIN (write-only secret) | — | per 0.8 contract |
| Advanced › Tuning (`tuning/set`) | — | RX delay base, airtime factor | v7 |
| Advanced › Custom variables (`customvars/set`, per variable) | — | One row per firmware variable | v5 |

### 1.8 "Customised" indicator

- A field is **customised** when its value differs from a **known default**. Today the only known defaults are
  fields whose backend metadata has `zeroDefault` (0 means firmware default). The UI must not invent defaults
  for other fields.
- Backend request ([07 §5.6](07-implementation-plan.md#56-backend-requests-outside-desktop)): add an optional
  `default` to Meshtastic field metadata (firmware default with citation). When present, the indicator uses it.
- Where shown: "Customised" tag on the row (Advanced and expanded Standard); " · M customised" on the panel's
  disclosure; a dot on the tab in Standard when the tab has customised hidden rows; Overview › Configuration
  summary line "Advanced settings customised: M (Radio, Position)" in Standard.

### 1.9 Persistence

`experienceLevel` is stored in the Go preferences file ([07 §5.1](07-implementation-plan.md#51-preferences)), read
before first render, written on change. Per-panel disclosure state is not persisted.

## 2. Onboarding

### 2.1 First-run detection

Evaluated once after the first successful `radios` + `profiles` poll:

| Condition | Result |
|---|---|
| Preferences have `onboarding.state` = `completed` or `dismissed` | Returning user: restore last radio/page |
| No onboarding record, but saved connections exist or any radio is connected | Existing user upgrading: set `onboarding.state = "dismissed"` (`reason: "existing-data"`) and restore normally |
| No onboarding record, no saved connections, no connected radio | **First run**: show the Welcome step |

Onboarding never blocks the app: the sidebar remains visible and every page works; onboarding occupies the content
area as a full-page flow with its own breadcrumb ("Setup"). It is also the "Add radio" flow without the Welcome
step.

### 2.2 Steps

| # | Step | What the user does | Backend calls | Validation / outcome |
|---|---|---|---|---|
| 1 | Welcome | Chooses "Connect a radio", "Try the simulator", or "Skip setup" | — | "Try the simulator" connects the `default` session to a named Meshtastic simulator (`kind:"simulator"`, address `"demo"`, `protocol:"meshtastic"`, auto reconnect) and jumps to step 7 with a note that it is simulated |
| 2 | Connection type | USB, Bluetooth, or Network (TCP) — each with one-line help and an icon | — | — |
| 3 | Find your radio | **USB:** port list from `devices` (runs on entry; "Rescan"); single port pre-selected; shows name and VID:PID. **Bluetooth:** "Scan" (10 s default) with progress and Cancel; results show name, signal (dBm with bars) and firmware. **Network:** host and port (default 4403) | `devices`; `ble/scan/start`, `ble/scan` (500 ms), `ble/scan/cancel` | Empty USB list → guidance (cable, CP210x driver, open Diagnostics › Troubleshooting). Bluetooth failure → classified help (adapter off, pairing required). Host must be non-empty; port 1–65535 |
| 4 | Firmware | Meshtastic or MeshCore (pre-selected from the Bluetooth result) with "Not sure?" help | — | Raw console is not offered here (Advanced users use Radios › Connection settings) |
| 5 | Connect | Progress lines: "Connecting…", "Synchronizing…" | `connect` on the `default` session (first run) or `radios/add` + `connect` (Add radio); poll `radios` and `state` | Success when `state.ready` (MeshCore: `state.meshcore.ready`) within 45 s. On error: classified message + "Try again" / "Back". Timeout: "The radio connected but did not finish synchronizing. Check the firmware choice." |
| 6a | Region (Meshtastic) | Shown when `config.lora.region` is `UNSET`. Choose the region where the radio is used | `meshtastic/section?section=config.lora`; on apply: `section/plan` + `section/set` (restarts radio) | **Requires 0.8** (region editable in metadata). Before 0.8, the step shows a warning "This radio has no region and cannot transmit. This version of MeshBridge cannot set the region yet." and continues; the summary and Overview keep the warning. No placeholder control is shown. |
| 6b | Name (Meshtastic) | Long name and short name, pre-filled from the radio | `meshtastic/section?section=owner`; apply via plan/set (restarts radio) | Byte limits from metadata; if both 6a and 6b change, one review lists both units and says "The radio will restart twice" |
| 6c | Essentials (MeshCore) | Name; "Sync clock" pre-checked when the radio clock differs from this computer by more than 60 s; location sharing shown with a plain explanation and a link to change it later | `meshcore/device`; `meshcore/device/set` name; `meshcore/device/set` syncClock | Each applied as its own verified write through one review |
| 7 | Save connection | "Save this connection" (on by default) with name = radio display name; "Reconnect automatically" (on for USB/Bluetooth) | `profiles/save` | Name 1–40 characters |
| 8 | Summary | List of what was done with Verified / Skipped / Not available; next steps: "Send a message", "Back up settings", "Open the map" | — | Writes `onboarding.state = "completed"`; lands on Overview |

Every step has **Back** and **Skip setup** (confirmation-free; records `onboarding.state="dismissed"`; already
applied changes stay). Closing the app mid-way resumes at Welcome next time only if nothing was completed;
otherwise the app opens normally with an Overview attention item "Setup not finished — Continue setup".

### 2.3 Revisiting

- Help & support › Getting started › "Run setup again".
- Radios › Sessions › "Add radio" (steps 2–8 for a new session; step 5 uses `radios/add`).
- Overview empty state "Connect a radio".

### 2.4 Returning users

Restore the last selected radio (if the session exists) and its last page/tab. Saved connections with automatic
reconnect are reconnected by the backend as today; the Overview shows progress. No onboarding, no tour.

## 3. The configuration-editing model

One model, used by every editable panel: Meshtastic sections, every MeshCore operation, channel slots, remote
node settings, observation retention and restore sections.

### 3.1 Write units

A **write unit** is the smallest thing the backend writes and verifies in one request. Every panel maps to exactly
one write unit (a slot editor is one unit per slot).

| Unit | Read | Write | Contract fields the model fills |
|---|---|---|---|
| Meshtastic section `S` | `GET meshtastic/section?section=S` → `{local, revision, fields}` | `POST meshtastic/section/plan` then `POST meshtastic/section/set` | `local`, `section`, `changes` (edited non-secret + secret edits), `expected` (baseline values of changed non-secret fields), `revision`, `confirm:true`, `confirmReboot: plan.reboot`, `allowSecrets` (true when a secret is in `changes`, on plan and set) |
| MeshCore name / clock / position / policy / modem / power | `GET meshcore/device` | `POST meshcore/device/set` (one operation) | `identity: self.key`, `expectedName`, `confirm:true`; plus `name` · `syncClock:true` · `position`+`expectedPosition` · `policy`+`expectedPolicy` · `rf`+`expectedRF` (power-only sends the read `rf` with the new `power`) |
| MeshCore channel slot N | `GET meshcore/channel?index=N` | `POST meshcore/channel/set` | `identity`, `index`, `expectedName`, `revision`, `name`, `secret`, `delete`, `confirm:true` |
| MeshCore tuning / auto-add | `GET meshcore/tuning` / `meshcore/autoadd` | `…/set` | `identity`, `expected` (read object), `tuning`/`config`, `confirm:true` |
| MeshCore custom variable V | `GET meshcore/customvars` | `POST meshcore/customvars/set` | `identity`, `name`, `expected`, `value`, `confirm:true` |
| MeshCore client repeat / path hash mode | `GET meshcore/radio-options` | `POST meshcore/radio-options/set` | `identity`, `clientRepeat`+`expectedClientRepeat` or `pathHashMode`+`expectedPathHashMode`, `confirm:true` |
| MeshCore contact action | `GET meshcore/contacts` | `POST meshcore/contacts/set` | `identity`, `key`, `revision` (pending) or empty (remove), `action`, `confirm:true` |
| Remote setting R | `POST meshcore/remote/get` (on demand) | `POST meshcore/remote/set` | `identity`, `key`, `name`, `expected` (value read), `value`, `confirm:true`, `acceptStrandRisk:true` when the catalogue marks strand risk |
| Restore section (MT) | `POST meshtastic/restore` preview | same route with `section` | `bundle`, `passphrase`, `section`, `revision` (preview), `confirm:true`, `confirmReboot: plan.reboot`, `allowSecrets` |
| Restore section (MC / legacy) | `POST settings/restore` preview | same route with `section` | `bundle`, `passphrase`, `revision`, `section`, `confirm:true` |
| Observation retention | `GET observe/retention` | `POST observe/retention/set` | retention object |

**The UI never asks the user for a revision, expected value, identity or confirm flag.** They are taken from the
baseline read. `confirm:true` is sent only after the user presses Apply in the review dialog; `confirmReboot` only
after the restart acknowledgement is checked; `allowSecrets` only when the user edited a secret field in this
draft; `acceptStrandRisk` only after the typed acknowledgement.

### 3.2 Lifecycle

```mermaid
stateDiagram-v2
  [*] --> Reading: panel shown and radio ready
  Reading --> Clean: read ok (baseline = values + revision/identity, readAt)
  Reading --> ReadError: read failed
  ReadError --> Reading: Try again
  Clean --> Dirty: user edits a value
  Dirty --> Clean: edits equal baseline / Discard
  Dirty --> Invalid: client check fails
  Invalid --> Dirty: user fixes value
  Dirty --> Reviewing: Review and apply
  Reviewing --> Dirty: Cancel
  Reviewing --> Applying: Apply (acknowledgements given)
  Applying --> Verified: readback matches
  Applying --> Unverified: "written, unverified"
  Applying --> Stale: changed since read
  Applying --> Refused: server validation / capability / transport error
  Applying --> Unknown: remote timeout (no response)
  Verified --> Clean: baseline = result.after
  Unverified --> Reading: Read again (required before further edits)
  Unknown --> Reading: Read again
  Stale --> Dirty: re-read baseline, keep edits, mark conflicts
  Refused --> Dirty: draft kept, error shown
  Clean --> Reading: Refresh, reconnect, or tab revisit after 5 min
```

### 3.3 Drafts and dirty tracking

- Drafts live in a store keyed by `radioId + unitId` (e.g. `base|mt:config.lora`, `base|mc:rf-modem`,
  `base|mc:channel:3`). A draft holds `baseline` (values, revision/identity, `readAt`), `edits` (path → value),
  `secretEdits` (path → string, memory only, never persisted), `errors`, `conflicts`.
- A field is dirty when its edit is not deep-equal to its baseline; editing a value back clears it.
- Drafts survive tab changes, page changes and radio switches; they are lost only by Discard, a verified apply,
  closing the app (after the close guard), or removing the radio.
- **Indicators:** dirty row (left bar + "Was: …"), panel meta "N unsaved", tab dot, sidebar dot on
  Configuration/Maintenance/Remote nodes, radio switcher marker, status bar centre ("3 unsaved changes in
  Configuration"), close guard.
- **Reconnect or refresh with a draft:** the model re-reads the baseline. For each edited field: if the new
  baseline equals the old baseline, the edit is kept silently with the new revision; if it differs, the row shows
  a conflict ("Changed on the radio to X since you edited it") and the user's value is kept; the review lists the
  conflict and requires it to be acknowledged.
- **Secret edits** are cleared when the window loses the draft (app close) and are never written to preferences or
  logs.

### 3.4 Validation

- **Immediate client feedback** uses the existing `validateField(meta, value)` and `boundsText(meta)` (moved to
  `src/config/validate.ts`) for Meshtastic metadata, and the existing per-input bounds for MeshCore and remote
  settings (`RemoteSetting` kind/min/max/step). Feedback appears on blur or after 600 ms idle, never while the
  first character is typed.
- **Dependency rules** from the catalog disable dependent controls with the stated reason.
- **The server is authoritative.** Server refusals are shown on the row when the message names a field path
  (Meshtastic messages start with the path, e.g. "hop_limit must be 1–7"), otherwise at the top of the panel.
- An invalid draft cannot be reviewed: "Review and apply" stays enabled but opens the review with the invalid
  rows listed first and Apply disabled ("Fix 1 setting before applying"), and focus moves to the first invalid row
  on Cancel. This preserves today's message "Not sent: fix the highlighted fields" as the panel alert.

### 3.5 Review and apply

1. **Trigger:** footer "Review and apply…" (or `Ctrl+S`) on the page. The review covers all dirty units **on the
   current page** for the selected radio; dirty units elsewhere are listed as a link ("2 more changes in
   Maintenance").
2. **Plan:** for every Meshtastic unit the review calls `section/plan` (same body as the write) and shows its
   reason, strategy, reboot fields, Bluetooth drop and citation. For MeshCore units, the impact text is the
   static description of that operation (today's prompt texts, e.g. "Modem changes require reconnecting"),
   centralised in `src/config/impact.ts`.
3. **Content per unit:** title (panel name), table Setting · Current · New (plain labels; secrets as "Changed (not
   shown)"), impact callouts: restart, Bluetooth drop, network fingerprint change (channel and LoRa units; queued
   messages for the old network will not be released), location sharing, RF authorisation ("Use only settings
   authorised for your location, board and antenna").
4. **Acknowledgements:** a checkbox per unit that restarts the radio, plus one for RF authorisation where today's
   prompt requires it. Apply is enabled when all are checked.
5. **Order:** non-restarting units first, restarting units last; the review states "The radio will restart N
   times".
6. **Apply** runs the units sequentially as one job ("Applying 3 changes to Base station"), each its own verified
   write; the dialog shows per-unit progress and can be moved to the background ("Continue in background"); the
   rest of the app stays usable. If a unit fails, later units are not sent; the result lists Verified / Failed /
   Not sent per unit.
7. **One write per radio at a time:** while a job writes to a radio, Apply for that radio is disabled with the
   reason; reads continue.

### 3.6 Results

| Outcome | Detection (today's server texts, centralised in `src/bridge/errors.ts`) | UI |
|---|---|---|
| Verified | `status:"verified"` / normal return | Panel meta "Verified hh:mm" (+ "after restart"); success toast; Activity entry; baseline replaced by `after` |
| Unverified | error contains `written, unverified` (`isUnverified`) | Warning banner pinned in the panel: "Written, unverified. The radio may or may not have applied the change. Nothing was retried. Read the settings again before any further change." + "Read again". Edits disabled in that unit until re-read. Status bar "1 change unverified". |
| Stale | `changed since it was read`, `refresh before editing` | Info banner "These settings changed on the radio since they were read." Automatic re-read; conflict rule of §3.3 |
| Needs a key | `set an explicit settings.psk` | Row message with "Set a key for this channel" (opens the key editor) |
| Unknown (remote) | `remoteError` patterns (no response, timed out, deadline) | Warning "No response from the node (timed out). The outcome is unknown; read the value again before retrying." |
| Refused / failed | anything else | Error on the row (if a path is named) or the panel, verbatim server message; draft kept |
| Connection lost during apply | job error + radio state disconnected/retrying | Treated as Unverified unless the server said otherwise |

The backend error strings are an interface; a backend request asks for stable error codes
([07 §5.6](07-implementation-plan.md#56-backend-requests-outside-desktop)). Until then, the fragments live only in
`src/bridge/errors.ts` with tests that use the exact current server texts.

### 3.7 Secrets

- Stored secrets are never shown by default: the row shows "Set" / "Not set".
- "Change…" opens an inline password field for this draft only (the per-write opt-in of today). The review shows
  "Key: changed (not shown)" and states "This change includes a secret".
- "Reveal" (Advanced) re-reads the section with `secrets=1`, shows values for this read only, and offers "Hide"
  (today's behaviour). Revealed values are never copied, logged or persisted.
- Backup creation with secrets requires an explicit checkbox and a confirmation dialog ("Include channel keys,
  Wi-Fi and MQTT passwords and the Bluetooth PIN in the encrypted backup? Keep the file and passphrase
  separate.").

### 3.8 Defaults and reset

- The backend has no "reset section to defaults" command. The UI therefore offers **no panel-level reset**.
- Per field: when metadata has `zeroDefault`, the row's menu offers "Use firmware default (0)", which sets the
  draft value to 0 (still reviewed and applied).
- Device-wide reset is the 0.8 Factory reset action (Maintenance › Device actions).

### 3.9 Import and export of configuration

- Export: Maintenance › Backup & restore › Create backup (encrypted) and Export configuration report (redacted).
- Import: Maintenance › Backup & restore › Restore (preview, then per-section apply through §3.5).
- The Configuration page header overflow menu links to both ("Back up settings…", "Restore from backup…") rather
  than duplicating them.

### 3.10 Where the model is not used

Actions that are not settings keep their own confirmation tier ([04 §5.13](04-design-system.md#513-dialog-confirmation-and-typed-acknowledgement)):
send/release message, send advert, traceroute, reset contact path, share contact, delete local data, remove radio,
remote login/logout/status/telemetry, 0.8 device actions and firmware flashing.
