# MeshBridge native desktop (Wails v2 / React / WebView2)

This separate Go module shares the production Go application, radio drivers and relational SQLite stores with
the command-line/browser host. It does not start a localhost HTTP listener: Wails binds one object, `Desktop`,
whose methods are the whole renderer-to-native surface:

| Binding | Purpose |
|---|---|
| `Request(route, radio, body)` | Allowlisted in-process API (`internal/application/bridge.go`); no arbitrary routes, URLs or paths |
| `Export(kind, contents)` | Native save dialog; writes only a **new** file (`O_EXCL`), never overwrites; cancel returns `false` |
| `OpenBackup()` | Native open dialog for encrypted settings backups; Go reads at most 64 KiB and accepts only `{"bundle": "<string>"}`; the renderer never sees a path |
| `SetUnreadTitle(total)` | Shows the unread total in the native window title |
| `ImportMapPackage()` | Native open dialog for an offline map package; Go validates and copies it into the map store |
| `GetPreferences()` / `SetPreferences(json)` | Desktop preferences (theme, experience level, onboarding state, last location); strict schema version 1, at most 16 KiB, unknown keys refused; `SetPreferences` also applies a changed theme to the native title bar |
| `SetCloseGuard(message)` | Reason shown before quitting (at most 512 bytes; `""` clears it); a guarded quit asks "Quit MeshBridge?" with default No |

**Preferences and window state** are stored in `desktop-preferences.json` beside the profile database
(`%APPDATA%\MeshBridge\` by default), written atomically (temporary file + rename). The file holds no secrets, radio
identities or message content. The window size, position and maximised state in it are Go-owned: recorded when the
window closes (not while minimised), restored at launch when at least 100×100 px of the saved rectangle is on a
monitor, otherwise the window is centred; default 1280×800, minimum 800×600. WebView zoom stays enabled. The page
theme is set before first paint (`theme-boot.js`, from the last applied preference or the system setting).

UI-provided and device-supplied strings are rendered as React text, never HTML. Do not run the desktop and the
browser host against the same databases at the same time.

Feature-by-feature parity with the browser host, and how each row is verified: [`PARITY.md`](PARITY.md).

**Questions before an action** (`frontend/src/state/confirmation.ts`, `app/Confirmation.tsx`): whatever transmits, deletes or
changes a radio asks first, in a dialog of the app that names the radio and the facts; Cancel has the focus. A remote
setting that can cut a node off needs the start of its key typed. Only two questions are Windows' own, because they
are asked when the page may be gone: quitting while something is unfinished, and a start that failed.

**Overview** (`frontend/src/features/overview/`): the state of the selected radio, what needs a look, the key settings and
the latest messages. It only reads; `overview.ts` decides what is mentioned and where each entry leads. It is the page the
app opens on, and offers the saved connections before the first connection.

**Guided setup** (`frontend/src/features/setup/`): the way to a first radio, another radio ("Add radio") or the first
settings of a connected one, in four steps. It opens by itself only on a first start without saved connections
(`startKind` in `setup.ts`) and never blocks the app. Its settings use the panels and the review of the Configuration page.

**Activity, Settings and Help** (`frontend/src/features/activity/`, `settings/`, `help/`): every action of this session with
its result, kept in memory only; the theme, the start page, notifications, offline maps and the limits for stored
observations; first steps, shortcuts and the version. They belong to the application, not to a radio.

**Nodes & map** (0.7, code complete, verification pending; `frontend/src/features/nodes/`): the table of heard nodes
with their details, offline maps (MapLibre GL JS over locally installed map packages, several drawn as one, never an online map) beside a list
that does the same, topology (direct links versus known routes) as a graph or a list, Meshtastic traceroute / MeshCore
trace (saved repeaters with a stored path), a request for a Meshtastic node's name and key, readings as a chart or a list, and exports with a location opt-in. Offline
maps and the limits for stored observations are in the Settings. Rules, geometry, the map and the drawings are shared with the browser host in
`frontend/src/observe/`. Map packages are imported through a native open dialog and served offline by the asset handler at `/maps/`. Verified
with simulators and a license-clean PMTiles fixture in the native WebView2 smoke and in `test/observe_ui_smoke.py`
(no hardware); see `PARITY.md` and the dependency audit in `DEPENDENCIES.md`.

**Messages** (`frontend/src/features/messages/`): conversations with unread counts beside the selected thread, and one text
field that sends or, without a connection, saves to the outbox. Releasing and deleting a message ask
first.

**Meshtastic settings** (Configuration page of a Meshtastic radio): a section browser over every section the radio
reports, with typed editors from the field metadata; read-only, unsupported and secret fields are shown
distinctly. Secrets are redacted unless a read explicitly reveals them (hide again on demand) and are edited only
with a per-write opt-in. Each write sends the read values of the changed fields as `expected` plus the revision; the
server plans it first, and a write that reboots the radio has to be acknowledged in the review, which names the
reboot fields, reason and Bluetooth drop (firmware source references stay in the docs and code, never in the UI). Rebooting writes show progress, keep the UI usable and
are verified after the automatic reconnect; "written, unverified" is shown as a distinct warning. Channels (8 slots)
and owner names have their own panels. The full encrypted backup (secrets opt-in) is on the Maintenance page. Rebooting writes need automatic
reconnect; a simulator keeps its settings across reconnects under its name in Address, or else the name of the radio.
When one review restarts the radio more than once, each later section is read again and written only if it still holds
what was reviewed (`renewed` in `config/units/meshtastic.ts`).

**MeshCore settings** (Configuration page of a synchronized MeshCore radio): the same page with panels for tuning,
automatic contact add, custom sensor variables and radio options (client repeat, path hash mode), gated on what the
radio supports. Every write sends the radio identity, the value previously read as `expected` and `confirm`.

**Maintenance** (`frontend/src/features/maintenance/`): encrypted backup, comparison and restore of one part at a time
for both firmwares, and the redacted configuration report. It lists what a backup never restores and keeps the order
that client repeat and RF need.

**Nodes & map › Contacts** (`features/nodes/`, MeshCore only): approve, dismiss and remove contacts, contact detail with
reset-path/share and advert-card export (native save dialog), and advert transmission (zero-hop/flood; adverts include
the location unless location sharing is off). Transmissions and removals ask first.

**Diagnostics** (`features/diagnostics/`): Device health (battery, signal, traffic and sensors, read only) and Console.

**Remote nodes** (`features/remote/`): administration of saved repeaters, room servers and sensors: capabilities with
the reason when something is not available, login (password at most 15 UTF-8 bytes, cleared on submit, never stored or
shown), sessions, status, telemetry (undecoded records counted), allowlisted settings get/set (set requires a prior
get), passwords, logout. Remote requests can take up to 160 s; they show progress, leave the rest of the UI usable, and
a timeout is reported as "did not answer", never as success.

**Radios** (`features/radios/`): the radios in the list and the saved connections (`profiles`). One side panel holds the
connection form for a radio in the list and a saved connection; a new radio is added through the guided setup, which uses
the same fields. The rules of the form are in `connection.ts`. "Connect"
on a saved connection uses the radio with its name again, or adds it. Errors of a connection are put in words by
`connectionProblem` in `bridge/errors.ts`; a text it does not know is shown under "Technical details".

**Bluetooth**: the desktop uses the Go-native OS Bluetooth central (`ble-native`, `internal/transport`). The connection
form searches for 10 s with progress and a stop button and shows name, signal and firmware of each radio (the address
is shown only as an identifier). Failures are explained distinctly: pairing required (pair
the radio and enter its PIN in Windows Settings › Bluetooth & devices), firmware profile mismatch, link lost,
payload too large, adapter off/unavailable, timeout. The browser-only Web Bluetooth lease (`kind: ble`) is not
available in the desktop; the bridge refuses it. The browser **Web Notification API** is replaced by the native
notifications switch in the Settings, whose OS display is owned by the notifications work package.

## Dependencies (pinned and locked)

- Go module: `github.com/wailsapp/wails/v2 v2.14.0`, locked in `go.sum`. The Wails CLI version is read from
  `go.mod` by the build script.
- Go version: `go 1.27.5` in `desktop/go.mod` (the root module keeps `go 1.25.0` with `toolchain go1.27.5`).
  Go 1.27.4 and earlier have standard-library vulnerabilities reachable from MeshBridge (GO-2026-6859,
  GO-2026-7038, GO-2026-7052); an older installed Go downloads and uses 1.27.5 automatically, or refuses to
  build under `GOTOOLCHAIN=local`.
- Indirect `golang.org/x` modules (via Wails) raised for GO-2026-6866 and GO-2026-6860 in `x/net/html` and the
  other `x/net`/`x/text` advisories: `x/net v0.65.0`, `x/text v0.45.0`, `x/sys v0.51.0`, `x/crypto v0.61.0`,
  `x/term v0.49.0`.
- Audit: `govulncheck -tags desktop,production ./...` in `desktop/` (Wails' build tags; without them the
  Wails asset server is not analysed), plus `govulncheck -mode=binary build/bin/MeshBridge-desktop.exe`.
  Evidence: `docs/evidence/0.6.22-govulncheck/`.
- Frontend: React 18.3.1, TypeScript 5.7.3, esbuild 0.25.12, locked in `frontend/package-lock.json`. esbuild's
  install script is explicitly denied (`allowScripts` in `package.json`); the platform binary package is used.
- Why not Wails v2.11.0: with Go 1.27.5 the v2.11.0, v2.12.0 and v2.13.0 CLIs abort during `wails build` with
  `internal error: package "context" without types was imported` (their `golang.org/x/tools` go/packages loader,
  v0.30.0/v0.44.0, cannot type-load this toolchain's standard library). v2.14.0 (x/tools v0.47.0) is the nearest
  release that builds. Evidence: `evidence/0.6.21-windows/wails-cli-compat-probe.log`.

## Build on Windows 11 x64

Prerequisites: Go 1.27.5 or newer, or any Go from 1.21 that can download it (see above), Node 24 (used by CI; 26.15 works too), Microsoft Edge
WebView2 runtime, and network access to the Go/npm registries. From PowerShell in the repository root:

```powershell
.\desktop\build-windows.ps1            # resolves deps, typechecks/bundles, go vet/test, builds the exe
.\desktop\build-windows.ps1 -Locked    # npm ci + GOFLAGS=-mod=readonly; fails if go.mod/go.sum/package.json/package-lock.json change
```

Output: `desktop/build/bin/MeshBridge-desktop.exe`. Every build also scans the production executable for strings
that exist only in the smoke harness and fails if any is present.

### Icon

`icon/icon.svg` is the icon and `icon/icon-small.svg` its bolder version for 32 px and below, which the sidebar also uses.
After changing one, run `python desktop/icon/generate.py` (needs Playwright with Chromium) and commit the results,
`build/appicon.png` and `build/windows/icon.ico`; Wails puts the latter into the program.

## Release

1. Merge the version bump and wait until the workflows on `main` are green.
2. Tag that commit `v<version>` and push the tag. The `Release` workflow checks that the tag names the application
   version, runs the tests, the locked build, the native smoke and the restart test, and creates a **draft**
   pre-release with the zip and `SHA256SUMS.txt`. A `.0` version also needs its milestone gates to pass.
3. Read the draft's notes and publish it on GitHub.

`desktop/package-release.ps1` packs a finished build the same way on your own computer. The zip holds the program, the
licence and `THIRD-PARTY-NOTICES.txt`, which `scripts/third-party-notices.mjs` collects from the Go modules, npm
packages and vendored files; it fails when one has no licence text. The program is not signed and there is no installer.

## Tests

```powershell
.\desktop\build-windows.ps1 -Locked -NativeSmoke   # + native WebView2 smoke (below)
.\desktop\test-production-restart.ps1 -Cycles 3     # production exe: isolated APPDATA, close via window, reopen
.\desktop\test-native-dialogs.ps1                   # production exe driven by UI Automation through real Win32 dialogs
python test\desktop_frontend_smoke.py <meshbridge-console.exe> desktop\frontend\dist   # Playwright, test binding shim
python test\desktop_matrix.py <meshbridge-console.exe> desktop\frontend\dist   # every page, size and theme; --part, --screenshots
```

- **Native smoke** (`-NativeSmoke`) builds a separate executable with the `meshbridge_native_smoke` tag. It opens
  a real WebView2 window with the production React bundle and runs `native_smoke.js` through the real Wails
  binding and Go core against isolated simulator radios: raw terminal (send, hex view), console/history/report/
  backup exports (including refused overwrite and cancelled dialog), saved connections, Meshtastic messages with three delivery outcomes, display and
  device/position/power configuration, Meshtastic extended backup and restore, history search/read/export,
  offline outbox with declined and accepted release, MeshCore chat, rename/clock/position/power/policy, contact
  approval, channel slot write, all-channel backup and restore, native Bluetooth search (start, status,
  settled outcome; no device required) and a `ble-native` saved connection, and radio removal with declined and accepted
  confirmation. MeshCore local administration (tuning incl. a stale-value refusal, auto-add, custom
  variable, path hash mode, client-repeat refusal, diagnostics, advert, contact operations and advert-card
  exports, tuning backup/restore) and remote administration against simulated remote nodes connected through a
  tag-gated adapter (`smoke_remote.go`): disabled reasons, over-long and bad passwords, admin login, status,
  telemetry, settings get/set with a stale-value refusal, a legacy node, and a silent node that times out.
  Logout and local admin over that adapter (blocked by a core defect until def9efe) are driven too. Meshtastic
  settings: direct channel writes (no reboot prompt), a secret write with opt-in, reveal/hide secrets, a stale-value
  refusal, rebooting position and owner writes verified after reconnect, a "written, unverified" write while the
  named simulator is held down by the tag-gated `smoke_hold.go`, and a full backup preview and per-section restore. Only the Windows dialogs (files, quitting) are scripted, the questions in the app are answered with their buttons; the Go harness then independently re-reads radio state,
  the exported files and the prompts shown, and reopens both databases after a normal window shutdown. The smoke
  script and harness are absent from the production build (tag-gated; marker scan with positive control).
- **Production restart** proves each reopen: a database that fails to open shows a "MeshBridge could not start"
  error dialog and the process exits 1, so exit code 0 on every cycle means the databases opened; a final negative
  control makes the profile database unopenable and requires that dialog and exit code 1.
- **Native dialogs E2E** drives the production executable through Windows UI Automation: real save dialog
  (new file, refused overwrite after the OS replace prompt, cancel) and
  real open dialog (valid backup loaded, malformed backup rejected). Needs an interactive desktop session.
- `test/e2e_browser_chat.py` (QA browser E2E, axe-core) covers the browser host chat paths and accessibility. It
  and the Playwright smoke tests always run axe-core 4.14.1 from the test-only copy in `test/vendor/` (MPL-2.0,
  pinned by sha256; `AXE_CORE` may name another copy of the same file). It is never part of a shipped bundle.
- `npm test` in `frontend/` runs the `node --test` unit tests of the pure modules (`src/**/*.test.ts`).
- `npm run format` in `frontend/` formats the React app, the browser host UI (`internal/webapp/ui`) and
  `native_smoke.js` with Prettier; the build fails if a file is not formatted. Generated and vendored files are listed
  in `.prettierignore`.
- `npm run gallery` in `frontend/` builds the development-only component gallery (`src/gallery/`) into
  `frontend/dist-gallery/`, which the Wails build never embeds. It renders every design-system component of
  `src/ui/` (docs/ux/04-design-system.md §5) in every state with fixed data.
- `python test/desktop_components.py desktop/frontend/dist-gallery [--screenshots DIR]` drives the gallery in
  Chromium: keyboard behaviour and ARIA patterns per component, axe-core in the dark and light themes at 1280×800
  and 1024×700 (including open menus, dialogs, palette and slide-out), reduced motion, and screenshots.
- `go test ./...` in `desktop/` covers the native bindings (`native_test.go`) with injected dialogs.

## Verification status

Verified on Windows 11 x64 with Go 1.27.5, Node 24.22.1, npm 11.19.1 and WebView2 158 — see
`evidence/0.6.21-windows/SUMMARY.txt` for commands, exit codes and hashes. Not verified: physical radios
(USB/TCP/native Bluetooth against real firmware), the native Bluetooth scan running → cancel path on a powered
adapter (the host's Bluetooth radio was off, so the smoke tests exercised the classified adapter-off path),
native OS notification display, other operating systems, code signing/installer packaging, and a manual
screen-reader/keyboard audit. The milestone gate status is decided by the coordinator from the evidence; this
README does not claim a gate has passed.
