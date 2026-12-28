# 07 — Implementation plan (for phase D)

How engineers build the design of [03](03-information-architecture.md)–[06](06-accessibility.md) in
`desktop/frontend` and `desktop/`, keeping the app working and every test green at each step, and how several
engineers work in parallel after the foundations land.

## 1. Constraints

- **No new runtime dependencies.** React 18.3.1, react-dom, TypeScript 5.7.3, esbuild 0.25.12 and maplibre-gl
  (0.7) only. State management, routing, dialogs, icons and tests use platform features and small local modules.
  The only third-party addition is vendored icon path data (Lucide subset, ISC; decision D9), not a package.
- **Backend access only through the bridge:** `Request(route, radio, body)` and the native bindings. No business
  rules move into React; the UI orchestrates existing routes.
- **CSP unchanged** (`default-src 'self'; script-src 'self'; style-src 'self'`): no inline scripts or styles; CSS
  files only; `style` attributes set from JS are allowed by CSP but avoided except for computed geometry.
- **Browser host UI (`internal/webapp/ui`) keeps its layout.** The shared `desktop/frontend/src/observe/` module
  keeps its public `mountObserve` behaviour and DOM for the browser host; its emitted bundle
  (`internal/webapp/ui/observe.js`) is regenerated and committed whenever `observe/` changes
  (`build-windows.ps1 -Locked` fails otherwise).
- **Prerequisite:** the 0.7 desktop UI (desktop-07) is merged to `main` before step S3 below (decision D10).
  Steps S0–S2 can start earlier.

## 2. Module architecture

```
desktop/frontend/
  index.html                 links style.css and app.css; loads theme-boot.js then app.js
  build.mjs                  + emits app.css (CSS imported from TS), theme-boot.js; optional --gallery build
  src/
    main.tsx                 bootstrap only: read preferences, apply theme, render <App/>
    theme-boot.ts            sets <html data-theme> before first paint (no React)
    app/
      App.tsx                shell composition: Sidebar, Breadcrumb, PageHost, StatusBar, ToastRegion, DialogHost, Announcer
      pages.ts               page registry (ids, tabs, protocol, level, shortcut, component) — one line per feature
      router.ts              navigation store: {radio, page, tab, params}, back stack, per-radio last location
      shortcuts.ts           global key handling (§3.3 of 03), suppression of F5/Ctrl+R/Ctrl+P
      commands.ts            command palette sources (pages, radios, actions, settings index)
      preferences.ts         typed wrapper over GetPreferences/SetPreferences with in-memory cache
      theme.ts               system/light/dark resolution and media-query listener
      closeGuard.ts          derives the close-guard message from drafts and jobs → SetCloseGuard
    bridge/
      native.ts              typed Wails binding (Request, Export, OpenBackup, SetUnreadTitle, ImportMapPackage,
                             GetPreferences, SetPreferences, SetCloseGuard); clipboard helper via window.runtime
      api.ts                 api<T>(route, radio, body) (moved from src/api.ts)
      types.ts               response types (moved from src/api.ts)
      errors.ts              result classification (§3.6 of 05): isUnverified, isStale, needsKey, remoteError, bleProblem
      delivery.ts            deliveryClass (moved)
      identity.ts            nodeID, parseNode, sameTarget, targetText, display-name rule
    state/
      store.ts               createStore<T>() + useStore(selector) on useSyncExternalStore (~40 lines)
      poller.ts              single scheduler for all polling (§4.2)
      session.ts             radios, profiles, unread, version, notifications
      radioState.ts          `state?after=cursor` for the selected radio; event log buffer per radio
      drafts.ts              draft store (05 §3.3)
      jobs.ts                job centre (§4.3)
      activity.ts            in-memory activity journal (Activity › Recent)
      toasts.ts              toast queue
      announcer.ts           polite/assertive live-region messages (06 §2)
    ui/                      design-system components (04 §5), one file each + one CSS file each
      Icon.tsx icons.ts Button.tsx IconButton.tsx SplitButton.tsx TextField.tsx NumberField.tsx SecretField.tsx
      Checkbox.tsx RadioGroup.tsx Segmented.tsx Select.tsx Switch.tsx Combobox.tsx SettingsRow.tsx Panel.tsx
      PageHeader.tsx Tabs.tsx Breadcrumb.tsx Banner.tsx Badge.tsx StatusDot.tsx Tag.tsx Table.tsx Listbox.tsx
      Dialog.tsx ConfirmDialog.tsx TypedConfirmDialog.tsx ReviewDialog.tsx SlideOut.tsx Toast.tsx Progress.tsx
      Spinner.tsx EmptyState.tsx Skeleton.tsx Menu.tsx ContextMenu.tsx CommandPalette.tsx SearchField.tsx
      Tooltip.tsx Disclosure.tsx Stepper.tsx Kbd.tsx DeliveryState.tsx
    config/                  the configuration-editing model (05 §3)
      useWriteUnit.ts        read → baseline → draft → review → apply → result, per write unit
      units/meshtastic.ts    unit adapters: read/plan/write builders for sections and restore
      units/meshcore.ts      unit adapters for device ops, channels, tuning, auto-add, custom vars, radio options
      units/remote.ts        remote setting unit adapter
      units/observe.ts       retention unit adapter
      validate.ts            validateField, boundsText, intRanges (moved from src/api.ts)
      impact.ts              static impact texts for MeshCore operations and RF authorisation
      catalog/meshtastic.ts  field catalog (05 §1.5–1.6)
      catalog/meshcore.ts    field catalog (05 §1.7)
      SettingsPanel.tsx      renders a unit's rows from catalog + metadata, disclosure, states
      ReviewController.tsx   collects dirty units on the page, plans, renders ReviewDialog, runs the apply job
    features/
      overview/  messages/  nodes/  configuration/meshtastic/  configuration/meshcore/  maintenance/
      remote/  diagnostics/  radios/  onboarding/  activity/  settings/  help/
      (each: index.ts exporting its page descriptor(s) for app/pages.ts, components, feature CSS, tests)
    observe/                 shared with the browser host (see §2.3)
    styles/
      tokens.css             04 §2.1 verbatim
      base.css               reset, typography, focus ring, scrollbars, forced-colours rules
    gallery/                 dev-only component gallery entry (not embedded in the Wails build)
```

`src/api.ts`, `src/ui.tsx`, `src/main.tsx` (current content), `src/settings.tsx`, `src/meshtastic.tsx`,
`src/meshcore.tsx`, `src/ble.tsx`, `src/observe-tab.tsx` and the old `style.css` rules are removed at the end
(§11). Pure helpers they contain move unchanged into `bridge/` and `config/` in step S1 so every later step
imports from the new locations.

### 2.1 Bridge layer rules

- Only `bridge/` touches `window.go`. Features call typed functions per domain (e.g. `history.query(radio, q)`),
  implemented as thin wrappers around `api()`; they add no logic beyond building the documented request body.
- Every new native method is feature-detected (`typeof binding.X === 'function'`) and the UI degrades with a
  stated reason; test shims add the method ([§5.7](#57-test-shims)).

### 2.2 CSS organisation

- `styles/tokens.css` + `styles/base.css` are concatenated into `dist/style.css`.
- Component and feature CSS files are imported from their TSX modules; esbuild emits `dist/app.css`, linked from
  `index.html` (desktop-07 already does this for `observe.css`).
- Class names are BEM-like and prefixed by component (`mb-row`, `mb-row__label`, `mb-row--dirty`). No CSS-in-JS.

### 2.3 The shared observe module

> Built differently in 0.6.33: no `ObserveSession` and no per-view mounts. See the WP-3 note at the end of §13.

`observe/index.ts` today mounts all five observation views with its own tablist. The desktop shell needs the
views separately (Map, Topology and Telemetry tabs; Export slide-out; retention, deletion and map packages in
Settings › Maps & data). Change, owned by WP-3:

1. Extract an `ObserveSession` (shared state: nodes, links, selection, refresh) and per-view mount functions:
   `mountMap(root, session)`, `mountTopology(root, session)`, `mountTelemetry(root, session)`,
   `mountExport(root, session)`, `mountPrivacy(root, session, {packages, retention, deletion})`.
2. Keep `mountObserve(root, host)` as the composition of those mounts with the existing tablist, ids, labels and
   texts, so the browser host DOM is identical and `test/observe_ui_smoke.py` passes unchanged for the host.
3. Replace hard-coded colours in `observe.css` with `var(--obs-<role>, <current value>)`; the desktop defines the
   `--obs-*` variables from the tokens; the browser host does not, so it keeps its look.
4. The Nodes tab table and node-detail slide-out are React, built on the module's pure helpers
   (`contract.ts` `freshnessOf`, `seconds`; `geo.ts`), not on its DOM list.
5. Regenerate and commit `internal/webapp/ui/observe.js`/`.css`; run the module's `node --test` suite.

## 3. Navigation and routing

### 3.1 Route state

```ts
type Location = {page: PageId; tab?: TabId; params?: Record<string,string>}; // params: node, conversation, unit, highlight
type NavState = {radio: string; current: Location; back: Location[]; lastByRadio: Record<string, Location>};
```

No URL router library. Sidebar items are `<a href="#<page>">` whose click is handled by the router; the hash is
not read back as state. `Alt+Left` and mouse button 4 go back within the in-memory stack (max 50).

### 3.2 Page registry

| PageId | Tabs (TabId) | Scope | Level | Shortcut | Protocol condition |
|---|---|---|---|---|---|
| `overview` | — | radio | S | Ctrl+1 | — |
| `messages` | — | radio | S | Ctrl+2 | not raw |
| `nodes` | `nodes`, `map`, `topology`, `telemetry`, `contacts` | radio | S | Ctrl+3 | `contacts`: MeshCore |
| `configuration` | MT: `general`, `radio`, `channels`, `position`, `connectivity`, `security`, `modules`(A); MC: `general`, `radio`, `channels`, `privacy`, `security`(0.8), `advanced`(A) | radio | S | Ctrl+4 | per protocol |
| `maintenance` | `backup`, `device-info`(0.8), `device-actions`(0.8), `firmware`(A, 0.8) | radio | S | Ctrl+5 | — |
| `remote` | detail tabs `status`, `telemetry`, `settings`, `access`, `actions`(0.8) | radio | A | Ctrl+6 | MeshCore (Meshtastic in 0.8) |
| `diagnostics` | `health`, `troubleshooting`, `console`(A), `crash-logs`(A, 0.8), `data`(A) | radio | S | Ctrl+7 | — |
| `radios` | `sessions`, `connections`, `inventory`(0.8) | app | S | — | — |
| `activity` | `recent`, `audit`(0.8) | app | S | — | — |
| `settings` | `general`, `appearance`, `maps` | app | S | Ctrl+, | — |
| `help` | — | app | S | F1 | — |
| `setup` | step ids | app | S | — | full-page flow (onboarding / add radio) |

`Ctrl+1…7` map to the visible workspace items in order, so in Standard `Ctrl+6` is Diagnostics.

### 3.3 Persistence

`lastRadio` and `lastByRadio` (bounded to 32 radios) are written to preferences on change (debounced 1 s).
Unknown page/tab ids from older preferences fall back to `overview`.

## 4. State, jobs and backend updates

### 4.1 Stores

A store is `createStore(initial)` returning `{get, set(updater), subscribe}`, read in components with
`useStore(store, selector)` built on `useSyncExternalStore`. No context providers except one for the dialog host.
Stores are module singletons (one window), reset by tests through an exported `resetForTests()`.

### 4.2 Polling (replaces today's per-component timers)

| Data | Route | Interval | Notes |
|---|---|---|---|
| Sessions | `radios` | 1.2 s | Drives switcher, status bar, Radios page |
| Unread | `history/unread` | 1.2 s (same tick) | Title via `SetUnreadTitle` on change |
| Selected radio state | `state?after=cursor` | 0.6 s | Only the selected radio; event log buffer (1000) kept per radio while the app runs |
| History (open thread) | `history?…` | 1.5 s | Only while Messages is visible |
| BLE scan | `ble/scan` | 0.5 s | Only while a scan runs |
| Profiles | `profiles` | on start and after profile changes | Not polled |
| Version | `version` | once | Not polled |
| Notifications | `notifications` | on start and on Settings › General | Not polled |
| Device reads (sections, MeshCore device, diagnostics, contacts) | various | on panel open, refresh, reconnect | Never polled |

When the window is minimised or hidden (`document.visibilityState`), intervals stretch to 5 s; the unread poll
keeps running so the title stays current.

### 4.3 Job centre

```ts
type Job = {id:string; radio?:string; kind:'write'|'remote'|'restore'|'traceroute'|'scan'|'export'|'firmware';
  label:string; startedAt:number; boundSeconds?:number; cancellable:boolean;
  state:'running'|'verified'|'unverified'|'failed'|'unknown'|'cancelled'; message?:string; finishedAt?:number};
jobs.run(spec, task:(signal)=>Promise<Outcome>): Promise<Outcome>
```

- Every call that can take longer than 2 s runs as a job: Meshtastic writes/backup/restore, MeshCore restore,
  remote requests, traceroute, BLE scan, observation export, map import, 0.8 firmware.
- **Write exclusivity:** a `write`/`restore`/`firmware` job for a radio blocks further writes to that radio
  (reason shown); reads and other radios are unaffected. This replaces the global `run()` lock (F12).
- Jobs appear in the originating panel, the status bar, the sidebar item and Activity › Recent; finished jobs go
  to the activity journal (in memory, last 500).
- **Cancellation:** only where the backend supports it (BLE scan; 0.8 firmware stages). Long routes cannot be
  cancelled; their UI says "This cannot be cancelled; the result is shown when the radio answers or after 160 s".
- **Backend events:** none are introduced. Polling stays authoritative and testable with the existing shims. A
  0.8 firmware job is followed by polling its status route.

## 5. Go/Wails additions

All in `desktop/` unless noted; each with unit tests in `desktop/*_test.go`.

### 5.1 Preferences

- **File:** `<config dir>/MeshBridge/desktop-preferences.json`, where `<config dir>` is `os.UserConfigDir()`; when
  `Desktop.profilePath` is set (tests, isolated runs), the file is placed next to it
  (`filepath.Dir(profilePath)`). Written atomically (temp file in the same directory + `os.Rename`), mode 0600.
- **Bindings:**

  ```go
  // GetPreferences returns the renderer-visible preferences as JSON ({} defaults when the file is missing).
  func (d *Desktop) GetPreferences() (string, error)
  // SetPreferences validates and stores renderer-visible preferences and applies the window theme.
  func (d *Desktop) SetPreferences(prefs string) error
  ```

- **Schema (version 1), strict:** unknown keys rejected; total size ≤ 16 KiB.

  ```json
  {
    "version": 1,
    "theme": "system",               // "system" | "light" | "dark"
    "experienceLevel": "standard",   // "standard" | "advanced"
    "sidebarCollapsed": false,
    "onboarding": {"state": "completed", "reason": "", "at": "2026-12-11T10:00:00Z"}, // state: "completed" | "dismissed"; reason ≤ 32 chars
    "lastRadio": "default",          // ≤ 40 chars
    "lastByRadio": {"default": {"page": "overview", "tab": ""}},  // ≤ 32 entries; page/tab ≤ 32 chars [a-z-]
    "startPage": "last"              // "last" | "overview"
  }
  ```

- Window geometry is stored in the same file under `"window"` but is **Go-owned**: `GetPreferences` omits it and
  `SetPreferences` rejects it.
- The file contains no secrets, radio identities or message content.

### 5.2 Window geometry

- On `run()`: read `"window"` `{x, y, width, height, maximised}`; set `options.App.Width/Height` from it when
  `width ≥ 800 && height ≥ 600` (else defaults 1280×800); `WindowStartState = options.Maximised` when maximised.
- `OnDomReady`: if a saved position exists and the rectangle intersects a screen from `runtime.ScreenGetAll` by at
  least 100×100 px, `runtime.WindowSetPosition(x, y)`; otherwise `WindowCenter`.
- `OnBeforeClose` (also used by §5.3): unless minimised, store `WindowGetSize`, `WindowGetPosition`,
  `WindowIsMaximised` (when maximised keep the last normal size).
- Defaults change from 1200×850 to 1280×800; minimum stays 800×600.

### 5.3 Close guard

```go
// SetCloseGuard sets the reason shown before quitting ("" clears it). ≤ 512 bytes, valid UTF-8.
func (d *Desktop) SetCloseGuard(message string) error
```

`OnBeforeClose` returns `prevent=true` unless the guard is empty or the user answers Yes to
`MessageDialog{Type: QuestionDialog, Title: "Quit MeshBridge?", Message: <guard> + "\n\nQuit anyway?", DefaultButton: "No"}`
through the existing `nativeDialogs.message` seam (so the native smoke can script it). The renderer sets messages
like "2 unsaved changes in Configuration will be lost." or "A firmware update is running. Quitting now can leave
the radio unusable."

### 5.4 Window theme, zoom and background

- `options.App.Windows = &windows.Options{Theme: windows.SystemDefault, IsZoomControlEnabled: true}`.
  **`IsZoomControlEnabled: true` is required:** once `Windows` options are non-nil, Wails calls
  `PutIsZoomControlEnabled(opts.IsZoomControlEnabled)` (`internal/frontend/desktop/windows/frontend.go:582` in
  v2.14.0), so leaving it false would disable WebView zoom, which today is enabled by default (WCAG 1.4.4).
- `options.App.BackgroundColour` from the saved theme (dark `#191b1f`, light `#f6f7f9`; system: dark) to avoid a
  white flash.
- `SetPreferences` applies `WindowSetDarkTheme` / `WindowSetLightTheme` / `WindowSetSystemDefaultTheme` when the
  theme changes.

### 5.5 Single instance (optional, P2)

`options.App.SingleInstanceLock = &options.SingleInstanceLock{UniqueId: "<fixed UUID>", OnSecondInstanceLaunch: d.focusWindow}`
where `focusWindow` calls `WindowUnminimise` and `WindowShow`. Smoke builds use a different `UniqueId`.

### 5.6 Backend requests outside desktop

None is required for the redesign to ship; each removes a stated limitation. Owners: coordinator assigns.

| Request | Where | Limitation without it |
|---|---|---|
| Stable error `code` next to `error` in API error JSON (`unverified`, `stale`, `needs_key`, `remote_timeout`, `ble_*`) | `internal/webapp`, `internal/application/bridge.go` (pass through) | Result classification matches message fragments in `bridge/errors.ts` |
| Optional `default` in Meshtastic field metadata | `internal/protocol/meshtastic/metadata.go` | "Customised" only for `zeroDefault` fields |
| Queued (outbox) count per radio in `history/unread` | `internal/radios/history.go` | Overview cannot show an outbox count |
| Per-conversation summary (last time, unread) | new `history/conversations` route | Conversation list has no previews or per-conversation unread |
| Meshtastic model and firmware in `state` (or the 0.8 capability view) | `internal/session` | Overview shows model/firmware only for MeshCore before 0.8 |
| Multi-section Meshtastic transaction (one restart for several sections) | `internal/session/meshtastic_settings.go` | A review with several restarting sections restarts the radio once per section |

### 5.7 Test shims

Add every new binding to the shims in the same commit as the binding:

- `test/desktop_frontend_smoke.py` line 181 and `test/observe_ui_smoke.py` (React part): `GetPreferences`
  (returns a JSON string held in the page; first-run tests start with `{}`), `SetPreferences` (stores it),
  `SetCloseGuard` (records), plus `ImportMapPackage` where already present.
- `desktop/native_smoke.js` binding readiness check: add the new methods.
- `desktop/smoke_enabled.go`: the close-guard dialog goes through the scripted `message` seam; the harness closes
  the window with no guard set, or asserts the guard text when testing it.

### 5.8 Native `Confirm`

After all confirmations use in-app dialogs (decision D1), remove `Confirm` from `desktop/native.go`, its tests,
the shims and `PARITY.md`, and replace the `smoke_enabled.go` prompt-text assertions (L287) with assertions on the
in-app dialog texts collected by `native_smoke.js` (§9).

## 6. Migration sequence

Each step is one or more reviewed commits; at the end of **every** step: `npm run typecheck`, `npm run build`,
`npm test` (unit), `go test ./...` in `desktop/`, `python test/desktop_frontend_smoke.py`, the native smoke
(`build-windows.ps1 -Locked -NativeSmoke`), and, once 0.7 is merged, `test/observe_ui_smoke.py` all pass.

| Step | Change | Tests touched |
|---|---|---|
| S0 | Add `node --test` script for new pure modules; add the component gallery build (`build.mjs --gallery`, output `dist-gallery/`, never embedded); vendor icons | New unit tests only |
| S1 | Move pure helpers from `api.ts`/`ui.tsx` into `bridge/` and `config/` (no behaviour change); old files re-export from the new modules | None (imports only) |
| S2 | Go additions §5.1–5.4 (+5.5 optional) with unit tests; shims updated; tokens.css + base.css introduced and the **old** UI restyled through the tokens (same structure, new colours, light/dark/system working) | Shims; no locator changes |
| S3 | Design-system components in `ui/` with gallery tests (Playwright on the gallery: keyboard, axe, visual) | New gallery tests |
| S4 | **Shell:** sidebar, switcher, breadcrumb, page host, status bar, command palette skeleton, router, preferences, stores, poller, job centre. Existing views mounted as pages: Messages = current chat + history components side by side as an interim layout; Configuration = current `SettingsView`; Diagnostics › Console = current `Console`; Radios = current sessions + connection sections. The connection area is no longer above every view. | **Test migration point:** `desktop_frontend_smoke.py`, `native_smoke.js` and `observe_ui_smoke.py` move from "tabs under a persistent connection area" to page navigation (§9). |
| S5 | Configuration engine (`config/`), field catalogs with completeness tests, `SettingsPanel`, `ReviewDialog`, results; Meshtastic configuration pages replace `MeshtasticAdmin` | Settings flows in native smoke rewritten to the review dialog |
| S6 | Parallel work packages WP-1…WP-9 (§7) replace the remaining interim views | Each WP updates its own test sections |
| S7 | Onboarding and Add-radio flow; first-run detection | New flow tests; existing tests start with an onboarding preference of `dismissed` |
| S8 | Delete old components (§11), remove `Confirm` (D1), remove interim layouts | Remove obsolete helpers in tests |
| S9 | Full QA pass (§8) in both themes and sizes; PARITY.md rewritten to the new destinations | Visual goldens accepted |

0.8 screens are built directly as pages/tabs in S6 or later, as their backend routes land.

Phone-sized layouts and mobile use are not part of S0–S9. They are an open investigation task:
[08 — Mobile users](08-mobile-investigation.md).

## 7. Work packages (after S5)

File ownership does not overlap. `app/pages.ts` is owned by WP-0; it is created in S4 with one import line per
feature and later edited only by WP-0 on request (one-line changes).

| WP | Scope | Owns (paths under `desktop/frontend/src/` unless stated) | Depends on | Tests owned |
|---|---|---|---|---|
| WP-0 Shell & design system (lead) | S2–S4, review of all PRs touching `ui/` | `app/**`, `ui/**`, `state/**`, `styles/**`, `bridge/native.ts`, `gallery/**`, `main.tsx`, `theme-boot.ts`, `index.html`, `build.mjs`, `desktop/*.go` (preferences, window, close guard) | — | gallery tests, `test/desktop_keyboard_walk.py` shell scripts, shim updates |
| WP-0b Configuration engine | S5 | `config/**` (except catalog content owned below), `bridge/errors.ts` | WP-0 | unit tests for drafts, review, errors |
| WP-1 Radios & onboarding | Radios page, connection slide-out, Add radio, onboarding, BLE/serial pickers | `features/radios/**`, `features/onboarding/**` | WP-0 | onboarding/first-run flows; connection parts of the smoke |
| WP-2 Messages | Messages page, composer, recipient picker, thread | `features/messages/**`, `bridge/delivery.ts`, `bridge/identity.ts` | WP-0 | chat/history/outbox parts of the smoke |
| WP-3 Nodes & map | Nodes table, node detail, map/topology/telemetry mounts, export slide-out, Contacts tab, observe split | `features/nodes/**`, `observe/**`, `internal/webapp/ui/observe.*` (generated) | WP-0 | `observe_ui_smoke.py`, observe unit tests |
| WP-4 Meshtastic configuration | Catalog content and pages | `config/catalog/meshtastic.ts`, `features/configuration/meshtastic/**` | WP-0b | Meshtastic settings parts of the smoke |
| WP-5 MeshCore configuration | Catalog content and pages | `config/catalog/meshcore.ts`, `features/configuration/meshcore/**` | WP-0b | MeshCore admin parts of the smoke |
| WP-6 Maintenance | Backup & restore (both firmwares), report, device info; 0.8 device actions, identity key, firmware | `features/maintenance/**` | WP-0b | backup/restore parts of the smoke |
| WP-7 Remote nodes | Remote page | `features/remote/**`, `config/units/remote.ts` | WP-0b | remote admin parts of the smoke |
| WP-8 Diagnostics, Activity, Settings, Help | Those pages; Settings › Maps & data uses WP-3's `mountPrivacy` | `features/diagnostics/**`, `features/activity/**`, `features/settings/**`, `features/help/**` | WP-0, WP-3 (mount API) | console/export parts of the smoke |
| WP-9 Overview | Overview page | `features/overview/**` | WP-0, read-only use of other features' bridge wrappers | overview flow |
| WP-QA | Visual regression, axe matrix, keyboard walks, mode invariants | `test/desktop_*.py` new files, `test/visual/**` | all | §8 |

Shared test files (`desktop/native_smoke.js`, `test/desktop_frontend_smoke.py`) are split in S4 into one function
per area so each WP edits only its own functions; WP-0 owns the helpers at the top of each file.

## 8. QA plan

### 8.1 Unit tests (`node --test`, TypeScript stripped by Node 24)

`bridge/errors.ts` (every current server error text → outcome), `bridge/delivery.ts`, `bridge/identity.ts`
(display-name rule, node ID parsing), `config/validate.ts` (existing behaviours), draft store (dirty, rebase,
conflict rule), review builder (ordering, restart count, acknowledgement requirements), catalog completeness
against a captured `meshtastic/sections` fixture from the simulator (every editable field has an entry; every entry
names an existing field), router (fallbacks), preferences validation mirror, close-guard message derivation.

### 8.2 Component tests

The gallery (`dist-gallery/`) renders every component in every state with fixed data. A Playwright suite
(`test/desktop_components.py`) checks keyboard behaviour per [04 §5](04-design-system.md#5-components), ARIA
attributes, axe, and screenshots in both themes.

### 8.3 Flow tests (Playwright, real Go console host, simulators, test shim)

| Flow | Asserts |
|---|---|
| First run | Empty preferences → Welcome; simulator path → Summary → Overview; preferences record `completed` |
| Returning user | Preferences with `completed` and a last page → that page opens; no Welcome |
| Existing data upgrade | No onboarding record but a saved connection → no Welcome; record `dismissed` / `existing-data` |
| Connect (USB list empty in CI) | Classified empty-state guidance; simulator connect works |
| Send message | Delivery labels for Demo peer (delivered), Distant node (relayed, unconfirmed), Offline node (routing failed) |
| Outbox | Disconnect → Save to outbox → Connect → Release (confirm) → echo |
| Rebooting setting | Modem preset change → review with restart acknowledgement → verified after reconnect |
| Unverified | Native smoke only (simulator hold): unverified banner, Read again required |
| Stale | Change on radio between read and apply → stale banner, edits kept, conflict shown |
| Restore | Meshtastic and MeshCore preview table, per-section restore, preview refresh |
| Remote admin | Login, status, telemetry, get/set, strand-risk typed acknowledgement, timeout unknown outcome |
| Map & data | Existing `observe_ui_smoke.py` scenarios through the new pages |
| Multi-radio | Drafts on radio A survive switching to B and back; jobs on A continue while on B |

### 8.4 Visual regression

- Screens: every page and tab (Standard and Advanced variants where they differ), dialogs, slide-outs, onboarding
  steps; at **1280×800 and 1024×700**, in **dark and light**; plus 800×600 for the shell.
- Deterministic data: simulators with fixed addresses; dynamic text (times, elapsed seconds, version) masked
  with a CSS class `data-visual-mask` that the test hides before capture.
- Comparison without new dependencies: load golden and actual PNGs into a Chromium page and diff with canvas
  `getImageData`; fail above 0.1 % changed pixels or any changed pixel in a non-masked text box. Goldens live in
  `test/visual/golden/`, updated only with reviewer approval.

### 8.5 Mode-switch invariants

For each Configuration tab and Maintenance tab on Meshtastic and MeshCore simulators:

1. Record all bridge requests (shim wrapper). Toggle Standard → Advanced → Standard. Assert **no POST** was sent and
   no GET other than ones already scheduled by polling.
2. Make an edit to an Advanced field (via disclosure in Standard), switch levels twice, assert the draft value,
   the dirty markers and the status-bar count are unchanged and the row is visible in both levels.
3. Put a panel into an error/unverified state, switch level, assert the banner remains.
4. Restart the app (new page with the same preferences object): level persisted.
5. With a customised advanced `zeroDefault` field, Standard shows the "customised" count on the disclosure and the
   tab marker.

### 8.6 Accessibility

Axe matrix and keyboard walks per [06 §4](06-accessibility.md#4-test-method); run in CI for every PR touching
`desktop/frontend`.

### 8.7 Native smoke and parity

`desktop/native_smoke.js` covers the same capabilities as today through the new UI, including exports (keep the
seven files and their order, or update `smoke_enabled.go` L262-283 in the same commit), backups, declined and
accepted confirmations (now in-app), remote nodes, BLE controls and radio removal. `PARITY.md` is rewritten in S9
with the new destinations; the browser host column is unchanged.

### 8.8 Browser host regression

`test/e2e_browser_chat.py`, `test/browser_smoke.py` and the host part of `desktop_frontend_smoke.py` and
`observe_ui_smoke.py` must pass unchanged (they touch only the host UI and the shared module's host DOM).

## 9. Test migration map

What the current tests depend on and how each dependency is carried over (source: the test-dependency review,
summarised; line numbers refer to the files on `main` and desktop-07).

| Current dependency | New behaviour | Test change |
|---|---|---|
| Tabs as `button`s in `nav[aria-label="Radio views"]`: Console, Live chat & nodes, History & outbox, Settings, Map & topology | Sidebar links and page tabs | Helpers `tab(name)` → `go(page, tab)` that clicks the sidebar link by accessible name and then the tab |
| Connection and session controls always visible (`Active radio`, `New radio ID`, `Add radio`, `Remove radio`, `Transport`, `Address`, `Protocol`/`Firmware`, `Baud`, `Auto reconnect`, `Connect`, `Disconnect`, profile fields) | Radios page + connection slide-out; switcher for selection; Connect/Disconnect also on Overview and in banners | Helpers `radio(id)` → switcher; `connectWith(spec)` → Radios › connection slide-out; label texts kept: "Transport", "Address" (or "Bluetooth address (identifier)"), "Firmware", "Baud", "Automatic reconnect" (was "Auto reconnect") |
| `#status` exact text "Connected" | Status bar left item keeps an element `#status` whose text is exactly `Connected` / `Reconnecting` / `Disconnected` (detail in a sibling span) | Unchanged |
| `header` contains `v<version>`; `get_by_text('v'+version, exact)` | Status bar version button text `v<version>` | Locator scope changes from `header` to the status bar |
| Global alert = first `section p.error[role=alert]` | Errors appear in the originating panel/dialog banner with `data-testid="error"`; the shell assertive region mirrors them | Helper `alertText()` reads `[data-testid=error]` in the active view |
| Console `[aria-label="Radio console"]` (`role=log`) | Kept on Diagnostics › Console | Navigate to Diagnostics › Console (Advanced) first; tests set `experienceLevel: "advanced"` in preferences |
| Section filters by first heading ("Meshtastic chat", "Persistent chat & outbox", "Device administration", …) | Pages/panels with new titles | Replace with page navigation + panel locators by `aria-labelledby` title (new titles in [03](03-information-architecture.md)) |
| Field helper: `label` whose first text node equals the name | `SettingsRow` renders `<label for>` with the plain label; raw path in a separate element | Helper `field(name)` → `get_by_label(name, exact=True)`; names change to catalog labels (e.g. `hop_limit` → "Hop limit") with a mapping table in the test helpers |
| Apply buttons per sub-form ("Apply config.lora and verify", "Rename and verify", …) | Footer "Review and apply…" + review dialog "Apply N changes" | Helper `applyChanges({acknowledgeRestart})` |
| Native prompt texts recorded by `SmokeControl.LastPrompt` and the harness list (L287): "Remove this radio session", "Rename", "RF settings", "REBOOTS the radio", "Restore config.lora", "Restore name", "approve contact", "Apply change to third, slot 2", "Transmit", "Include every channel secret", "Change tuning", "location sharing", "Reset the stored route", "Change advert.interval on remote node", "Restore tuning"; JS checks for 'REBOOTS', 'secret', 'STRAND RISK' | In-app dialogs carry the same facts in plain language | `native_smoke.js` collects dialog texts; the required list becomes: "Remove this radio", "name", "authorised for your location", "restart", "Restore … LoRa", "Restore … Name", "Approve", "slot 2", "Release", "Include every channel secret", "Tuning", "location", "Reset route", "advert.interval", "Restore … Tuning"; restart and secret and strand-risk checks assert the review dialog's impact callouts and the typed-acknowledgement dialog |
| `DeclineNext` (native No) | Dialog Cancel button | Click Cancel; assert nothing was sent |
| Status texts: "Verified …", "Section read", "Configuration report exported", "Export cancelled", "Written, unverified", "Not sent: fix the highlighted fields", "Synchronized", "offline / not synchronized", "connected and synchronized", "0 unread in this radio session", "History page exported" | Kept where they are user-facing facts; "Verified <section id>" becomes "Verified <panel title>"; the history target line keeps "connected and synchronized" / "offline / not synchronized" in the Messages thread header | Update strings per the WP's copy table (each WP publishes its old→new string table in its PR) |
| Delivery classes `.status-delivered/-unconfirmed/-failed` with exact backend label text | Kept (04 §5.26) | Unchanged |
| `progress[aria-label="Settings write progress"]` / `"Remote operation progress"` / `"Scan progress"` | `role=progressbar` with the same `aria-label`s | Unchanged |
| "UI not blocked" checks: `Console` tab enabled during a write; `Export reported settings (redacted)` enabled during a remote wait | Sidebar links always enabled; Maintenance export enabled during jobs | Assert a sidebar link and another page's button stay enabled |
| Workspace resets to Console after a radio switch (remount) | Per-radio last location restored | Tests navigate explicitly after switching |
| 0.7: `.obs-root`, `#panel-<id>`, `[role=tablist]` tabs "Map & nodes", "Topology", … | Host keeps them; desktop uses per-view mounts without the inner tablist | Desktop part of `observe_ui_smoke.py` navigates to Nodes & map tabs; desktop mounts have no inner tabpanels, so locators move to `[data-observe-view=<id>]` (added by WP-3) |
| Export files order (7 files, `smoke_enabled.go` L262-283; 0.7 adds 2) | Same exports, possibly different order | Keep order or update the harness list in the same commit |
| `alert`/`confirm` browser dialogs forbidden | Unchanged (in-app dialogs only) | Unchanged |

## 10. Decisions for the coordinator

| # | Decision | Recommendation |
|---|---|---|
| D1 | Replace native Win32 `Confirm` with in-app review/confirmation/typed-acknowledgement dialogs (changes native smoke prompt assertions) | **Yes.** Structured diffs and typed acknowledgement are required for 0.8; security is unchanged because the server still requires `confirm`, and the renderer authored the native prompt text anyway |
| D2 | Notifications reset to off at every launch (backend behaviour) — persist the user's choice and re-enable at start? | **Keep current behaviour** for 1.0 and say so in the UI; changing it is a privacy decision for the owner |
| D3 | Sidebar 208 px (mock suggested ~150 px) | **208 px**: labels such as "Configuration" plus badges and the radio switcher's two lines need it at 14 px |
| D4 | Activity in the Application group (mock showed it in Workspace) | **Application**: it spans all radios, with a radio filter |
| D5 | "Connect" on a saved connection reuses or creates the session named after it | **Yes** (03 §4.10) |
| D6 | Remote nodes is an Advanced page | **Yes**; reachable from node detail in Standard with the banner |
| D7 | Split the shared observe module into per-view mounts (regenerates the committed browser bundle) | **Yes**, keeping `mountObserve` identical for the host (§2.3) |
| D8 | axe-core for CI: vendor the test file (MPL-2.0) or fetch with a pinned checksum | Vendor under `test/vendor/` (tests only, not shipped) |
| D9 | Icons: vendor Lucide path data (ISC) vs hand-drawn set | **Vendor Lucide subset** with notice in `third_party/` |
| D10 | Start the shell (S4) only after the 0.7 desktop UI is merged to `main` | **Yes**; S0–S3 can proceed in parallel with 0.7 review |
| D11 | Default window size 1280×800 (was 1200×850) | **Yes** |
| D12 | No native menu bar on Windows | **Yes** (03 §7) |

## 11. Old code to delete at the end (S8)

| File | Contents removed | Replaced by |
|---|---|---|
| `src/main.tsx` | `App`, `RadioWorkspace`, `Console`, `MeshChat`, `CoreChat`, `HistoryView`, `tabs` | `app/App.tsx`, features |
| `src/settings.tsx` | `SettingsView`, `ReportPanel`, `MeshtasticSettings`, `CoreSettings`, `DevicePanel`, `ContactAdminPanel`, `ChannelSettings`, `BackupPanel`, `devicePrompts`, `restorePrompt` | `features/configuration/*`, `features/maintenance`, `features/nodes` (contacts), `config/impact.ts` |
| `src/meshtastic.tsx` | `MeshtasticAdmin`, `ChannelsPanel`, `SectionEditor`, `FieldRow`, `MtBackupPanel`, `WriteOutcome`, `typed`, `pskHint` | `config/SettingsPanel.tsx`, `features/configuration/meshtastic`, `features/maintenance` |
| `src/meshcore.tsx` | `CoreAdmin`, `TuningPanel`, `AutoAddPanel`, `CustomVarsPanel`, `RadioOptionsPanel`, `DiagnosticsPanel`, `AdvertPanel`, `ContactPanel`, `RemoteAdmin`, `RemoteValueInput`, `SelfTelemetryPanel`, `RemotePassword`, `gate`, `Disabled` | `features/configuration/meshcore`, `features/diagnostics`, `features/nodes`, `features/remote` |
| `src/ble.tsx` | `BleScan`, `BleProblemNote` | `features/radios` (scan picker), `ui/Banner` + `bridge/errors.ts` |
| `src/ui.tsx` | `Field`, `Check`, `Records`, `Item`, `Status`, `usePoll`, `useMounted`, `useLongOp`, `Run` | `ui/*`, `state/poller.ts`, `state/jobs.ts` |
| `src/api.ts` | whole file after helpers moved in S1 | `bridge/*`, `config/validate.ts` |
| `src/observe-tab.tsx` (0.7) | `ObserveTab`, `desktopHost` | `features/nodes` (desktop host adapter moves to `features/nodes/host.ts`) |
| `src/style.css` | all rules | `styles/*`, component CSS |
| `desktop/native.go` | `Confirm` (D1) | in-app dialogs |

Helpers that are **kept and moved**, not deleted: `validateField`, `boundsText`, `intRanges`, `isUnverified`,
`rebootPrompt` (as review impact text), `remoteError`, `strandRiskWarning`, `notRestorable`, `repeatOrderWarning`,
`advertWarning`, `contactRoles`, `remoteRoles`, `maxRemotePasswordBytes`, `utf8Bytes`, `deliveryClass`, `nodeID`,
`parseNode`, `sameTarget`, `targetText`, `bleProblem`, `nativeBLE`, `channelRoles`, `normalizeSpec`, `defaultSpec`
(the default spec changes to USB/Meshtastic for new sessions created by the Add-radio flow; the backend default
session spec is unchanged).

## 12. Risks

| Risk | Mitigation |
|---|---|
| Large test rewrite at S4 destabilises the native smoke | Split smoke files per area first (S4 start), migrate helpers, then areas; run the native smoke on every S4 commit |
| Error-string classification drifts from the server | One module, tests with exact server texts; backend error codes requested (§5.6) |
| Observe split changes the browser host by accident | `mountObserve` composition test comparing host DOM snapshots before/after; `observe_ui_smoke.py` host part |
| Review dialog adds a step users find slow | Single review for all dirty units on the page; `Ctrl+S`; no second confirmation |
| WebView2 differences from Chromium in Playwright | Native smoke remains the gate for WebView2 behaviour; theme and zoom verified manually per 06 §4.4 |

## 13. Coordinator decisions (2026-12-11)

D1, D3, D4, D5, D6, D7, D8, D9, D10, D11 and D12 are accepted as recommended. D2 (notifications reset to off at every launch) is an owner privacy decision; until the owner decides, current behaviour is kept and the UI states it. D10 is satisfied: the 0.7 desktop UI was merged to `main` at `bd0d2eb`. Implementation proceeds in the §6 order, one engineer on S0–S3, then S4, then S5 and the work packages in parallel.

Owner decisions 2026-12-13: (1) S4 is delivered in two parts: S4a (sidebar pages with the existing views mounted
as pages, the connection area moved to Radios, tests migrated to page navigation) and S4b (switcher popover,
breadcrumb, status bar jobs, command palette skeleton, central poller, last page per radio). (2) Settings rows
show their description and extended help in an info button (04 §5.25a) instead of inline text and "More".

S4b as delivered (0.6.24): the switcher shows the session ID as the radio's name until the backend reports device
names; the breadcrumb appears only on pages for the selected radio, and its radio part opens Radios; jobs have the
states running, succeeded and failed, and long reads count as jobs as well as writes; the palette has no Settings
group until S5 supplies the catalog; drafts and unsaved markers, sidebar collapse and the routes listed in §4.2 as
replaced by events are not part of S4b (profiles and unread are still polled, on the shared poller).

S5 is delivered in three parts. S5a (0.6.25): the info button (04 §5.25a) replaces "More" in `SettingsRow`; the
configuration engine as tested modules without UI wiring: `state/drafts.ts` (dirty, rebase, conflicts),
`config/units/meshtastic.ts` (plan and set bodies from the baseline), `config/review.ts` (review rows, impacts from the
plan's reboot fields and the catalog labels, conflicts), `config/apply.ts` (sequential apply, only a verified readback
is success) and `bridge/errors.ts` (`isStale`, `writeOutcome`, `errorField`); `config/catalog/meshtastic.ts` with its
completeness test against `config/catalog/meshtastic-sections.json`, which Go's `TestSectionsFixture` keeps equal to
`meshtastic.Sections()`. `ReviewDialog` gains conflicts with their acknowledgement and shows a secret's read state.
The server plan's `reason` is not shown (it names raw field paths); the restart text is built from `rebootFields`.
S5b (0.6.26): the Meshtastic Configuration page on this engine replaces `MeshtasticAdmin`: `config/MeshtasticConfiguration`
(tabs, footer, review and apply), `config/MtPanel` (one write unit: reads a section, rows from the catalog, edits as
drafts), `config/FieldControl` (editor chosen from the field metadata), `config/ChannelsTab` (slot list, slide-out),
`config/rows` (pure row helpers) and `config/catalog/layout` (tab, panel and title data); `state/sections` keeps the
last read of each section for the review, and `state/writes` the running write and its notices per radio (the page is
rebuilt on a radio switch). The reviewed draft is what is written; `afterApply` keeps edits made meanwhile unsent.
Stored secrets are never revealed (the old "reveal secrets on the next read" is gone); a key row says Set or Not set and "Change…" takes a new value for the write. The native smoke settings flows
drive the review dialog, and the native "REBOOTS the radio" confirmation is no longer required. S5c (0.6.27):
`config/search` (matching and ranking over the catalog) drives the page's search and the palette's Settings group;
`state/settingTarget` carries the palette's choice to the page, and `SettingsRow` gains `arrival` (scroll, 2 s highlight,
focus). `config/ModulesTab` is the module list; `notEditable` in `config/catalog/layout` is kept complete by a test.
Deviations: the search opens the tab of the best match rather than the first; Enter visits the Channels tab once, because
its rows are behind a slot; a panel with only advanced settings shows them without a disclosure; raw field paths are not
shown, as there is no experience level yet, so the "advanced page" banner (05 §1.3) waits for it as well.

S6 starts with WP-5 (0.6.28): MeshCore settings use the same page instead of pages of their own, so
`features/configuration/meshcore` was not created. `config/Configuration` (was `MeshtasticConfiguration`) and
`config/SettingsPanel` (was `MtPanel`) are protocol-neutral; what differs is behind `ConfigModel` (`config/model`):
layout, search, read, client checks, plan, review, apply, write order and the reading of error texts. MeshCore routes
are turned into the shared section shape (`config/section`) by `config/units/meshcore`, with `config/catalog/meshcore`
for the words. Points that are easy to miss:
- A companion checks the whole RF record and the name with every device write. A unit therefore sends its own expected
  values from the draft and takes the rest from a read made just before the write; otherwise the second unit of a
  review would be refused as stale.
- Requests to one companion wait for each other (`inTurn`), because it refuses overlapping ones as busy.
- `coreOutcome` treats an unrecognised error as unverified, like the audit log (`internal/radios/audit.go`).
- Custom variables and repeat options need one request per setting; `PartlyApplied` carries what was verified before a
  failure.
- There is no server plan, so band limits and the repeat frequencies are refused by the server during the write and
  shown on the panel (05 §1.7).
Deviations from 05 §1.7: deleting a channel is a switch in the slot's panel and part of the review; the clock is an
action with a native confirmation; the Security tab waits for the device PIN (0.8). The other MeshCore panels (contacts,
diagnostics, telemetry, adverts, remote administration, backup) stay below the page until their work packages.

S6 continues with WP-6, WP-7, the device-health part of WP-8 and the Contacts tab of WP-3 (0.6.30), which empties the
space below the Configuration page: `features/maintenance`, `features/remote`, `features/diagnostics`, `features/nodes`
and what they share directly in `features/` (`useReading`, `ReadingPanel`, `ActionStatus`, `format`). `settings.tsx`,
`meshcore.tsx` and `meshtastic.tsx` are deleted. Points that are easy to miss:
- Device health and Contacts read through `coreRequest`, so they wait their turn like the settings do. Remote requests
  do not: they can take minutes and must not hold up the rest of the page.
- A restore is followed by a new comparison. Only that comparison removes a "Written, unverified" notice.
- `style.css` still wraps every `form`; a form that stacks its fields must switch that off, or the browser reserves the
  height of the unwrapped fields.
Deviations: remote settings are read and changed one at a time, not as drafts with a review, because each is its own
request over the air; so `config/units/remote.ts` was not created. The native confirmations, including `STRAND RISK`,
stay until S8 replaces `Confirm`. Maintenance has no tab row while backup and the report are all it holds. The pages are
always in the sidebar and say what they need when the selected radio does not offer it. Open in S6: WP-1, WP-2, the rest
of WP-3, Activity, Settings and Help of WP-8, and WP-9.

S6 continues with WP-1 (0.6.31): `features/radios`. `connection.ts` holds the rules of the form and of D5,
`useRadioActions` everything the page does, one action at a time. Points that are easy to miss:
- The backend forgets the automatic reconnect of a radio at a disconnect; `useRadioActions` keeps it for the next connect.
- Added radios do not survive a restart, so "Save this connection" is on by default and saves under the radio's name.
- A radio stays in the list when its first connection fails, and the panel goes on with it.
Deviations from 03 §4.10: a connection is saved under the name of its radio instead of asking for another name, so D5
never has to ask for a session name either; the last error is a banner above the table with advice instead of a column;
a connected radio shows its connection as text instead of locked fields. "Open" leads to the radio's last page until
there is an Overview. The guided flow with steps stays in S7. Open in S6: WP-2, the rest of WP-3, Activity, Settings and
Help of WP-8, and WP-9.

S6 continues with WP-2 (0.6.32): `features/messages`. `conversations.ts` holds names, recipients, limits and what the
text field may do; `thread.ts` how polled and older pages become one thread. `history/conversations` is the route that
§5.6 asked for. Points that are easy to miss:
- `MessagesPage` stays while another page is open and keeps the unsent texts and the running send; `MessagesView` does all
  reading and exists only while the page is shown.
- MeshCore channels have no list route. `useNames` reads the slots one after another through `coreRequest`, and sends go
  through it as well, because a companion refuses overlapping requests.
- A record belongs to a target (identity, transport, address, network). The same radio over another connection is another
  target, so the filter hides messages people expect; the page counts them instead of only filtering.
Deviations from 03 §4.4 and 04 §5.26: delivery states are shown in words (`deliveryText`), not as the backend's labels;
messages above the last one seen count as read, not only those in sight; "All messages" has no text field, and a
recipient is chosen under "New message", which opens the conversation. A MeshCore public key cannot be typed in, because
the radio refuses anyone who is not a contact. Below 1024 px the list stays beside the thread.

S6 continues with WP-3 (0.6.33): the rest of `features/nodes`. Deviation from §2.3 and D7: the desktop does not mount the
views of the shared module. Each of them would have needed a second layout, other words and other controls, so
`features/nodes` has React views and shares what must not differ: `contract.ts`, `geo.ts`, `map.ts` (`MapView`) and
`draw.ts` (the two SVG drawings, which get their words from the caller). `mountObserve` serves the browser host only; its
checks are unchanged. Points that are easy to miss:
- `NodesPage` stays while another page is open and keeps the running action, because a traceroute can take a minute;
  `NodesView` does all reading and exists only while the page is shown.
- `observations.ts` holds the names, the order, the filter and all wording. A hop without a measured value must never read
  as a radio link.
- `observe.css` takes its colours from `--obs-*` variables that `nodes.css` sets; the browser host uses the fallbacks.
Deviations from 03 §4.5: no Refresh, the page reads by itself; search and filter exist on Nodes and Map only; the
Telemetry tab is called "Readings", and its list shows the newest 500; the details have no sparkline; for MeshCore only
repeaters that can be traced are offered; the earlier answers replace a separate traceroute result; a row opens by its
name. "Maps & data" is a tab here until the Settings page exists. The confirmations stay native until S8. Open in S6:
Activity, Settings and Help of WP-8, and WP-9.

S6 continues with WP-9 (0.6.34): `features/overview`. `overview.ts` holds what is mentioned, in which order, and where each
entry leads (`Destination`, carried out in `main.tsx`); the page itself changes nothing on the radio. Points that are easy
to miss:
- `useRadioActions` is created once in `main.tsx` and shared by Radios and the Overview, so one connection action at a time
  holds for both.
- "Everything looks fine" needs every reading to have succeeded; a failed one is listed instead.
- `openSetting(…, tabOnly)` opens only a tab, for the list of channels.
Deviations from 03 §4.3: the strip shows messages instead of the network fingerprint, which nobody can act on; the clock
and new contacts lead to their pages instead of being changed here; only MeshCore reports a model, because the state has
none for Meshtastic (§5.6); recent activity appears once there is some; the values read last are forgotten when another
radio is selected. Open in S6: Activity, Settings and Help of WP-8.

S6 ends with the rest of WP-8 (0.6.35): `features/activity`, `features/settings` and `features/help`. Points that are easy
to miss:
- `runJob` calls a failure "unverified" when nobody knows whether the radio acted (`maybeDone`, or the rule of the
  protocol for settings), so Activity never lists such a change as failed.
- `useNodeActions` without a radio serves the Settings; `SettingsPage` stays while another page is open, because importing a
  large map takes a while.
- The start page only counts at start-up; switching radios still opens each radio's last page.
Deviations from 03 §4.11–4.13: Settings has two tabs, General with the theme, and Maps & data, because there is no
experience level or collapsible sidebar yet; observations of one node are deleted from its details; Activity has no
context menu; the licence and the third-party notices are named, not shown in full. "Run setup again" comes with S7, the
audit log and the diagnostic report with 0.8.

S7 (0.6.37): `features/setup`. `setup.ts` holds when the setup opens by itself, its steps and what the last one reports.
Points that are easy to miss:
- `useReview` (`config/useReview.tsx`) is shared with the Configuration page; the setup passes `only`, so unsent changes of
  other sections stay untouched.
- A Meshtastic read belongs to one connection. After a restart by an earlier change of the same review, `renew` reads the
  next section again and refuses it when anything editable differs from what was reviewed.
- The tests start with onboarding dismissed, except those of the first start.
Deviations from 05 §2: four steps instead of eight, because finding the radio includes firmware, name and saving, and the
settings are one step; the connection is saved while connecting, under the name of the radio; the simulator and the raw
console are offered too; the region is always shown, not only when it is unset; there is no "Setup not finished" on the
Overview, which already warns about a missing region; going to another page ends the setup; "Skip setup" is offered up to
the step that finds the radio. The confirmation for setting the clock stays native until S8.

S8 (0.6.39): the files of §11 are gone. `main.tsx` only starts the app; `app/App.tsx` holds what belongs to all radios and
`app/RadioWorkspace.tsx` the pages of the selected one. `Confirm` is removed from `native.go` (D1).
Points that are easy to miss:
- An action asks through `useLongOp().start(what, task, question)` or `ask(question)` (`state/confirmation.ts`); one
  question at a time, shown by `app/Confirmation.tsx`. Shortcuts wait while a dialog is open.
- Two native questions stay: quitting with unfinished work (`SetCloseGuard`) and a start that failed. The page may be gone then.
- Problems that belong to no page are banners above the pages, with the original text under "Technical details". Each goes
  away when the same thing works again.
- `styles/base.css` holds the rules for plain elements that `style.css` had; `.mb-surface` is the bordered box.
Deviations: polling and long operations stay hooks (`state/usePoll.ts`, `state/useLongOp.ts`) instead of `state/poller.ts`;
`strandRiskWarning` is not kept, its facts are the consequences of the typed question, which asks for the first eight
characters of the node's key because the name is chosen by its owner and may be missing.

S9 (0.6.40): `test/desktop_matrix.py` checks every page and tab (§8.4, §8.6). `test/e2e/desktop.py` starts the UI in front of
a real host for it and for `observe_ui_smoke.py`. `PARITY.md` is ordered by page. The CI job `desktop-ui` runs the suites
of the components, the matrix and the map views.
Points that are easy to miss:
- The matrix finds pages in the sidebar and tabs on the pages. What opens above a page (dialogs, slide-outs) is listed in it.
- With forced colours axe computes the contrast from the colours of the style sheet, not from those of the system, so that
  one rule is off there. A check of its own looks for current entries that are not marked.
- `internal/maps/basemap.go` draws Protomaps maps by the meaning of their layers. The test map is no such map; instead a
  frontend test validates the style that `TestStyleFixture` writes.
Deviations: no golden pictures (§8.4). Fonts and rendering differ between computers, so they would fail without a defect;
the matrix measures instead, and `--screenshots` writes pictures of every view for a look by a person. The invariants of
§8.5 do not apply, because there is no experience level. The skip link focuses the content area, not its heading.
Open: the manual checks with NVDA and Narrator (06 §4.4), and the sidebar does not collapse at 200 % zoom.
