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
| `radios/add`, `radios/remove` | yes | yes | NS (add x3, declined + accepted removal) |
| `profiles/save`, `profiles/delete` | yes | yes | save: NS, NS-Go after restart; delete: Code |
| `notifications` (GET/POST) | yes | yes (`notifications/set`) | Code; native notification display is owned by the notifications engineer |
| `history`, `history/queue`, `history/dispatch`, `history/read`, `history/delete` | yes | yes | queue/dispatch/read/search: NS, NS-Go; delete: Code; PW (queue/release) |
| `settings/report` | yes | yes | NS (exported file checked by NS-Go) |
| `settings/backup`, `settings/restore` (preview + apply) | yes | yes | NS, NS-Go (Meshtastic display + extended; MeshCore name + all channels) |
| `meshtastic/display`, `meshtastic/display/set` | yes | yes | NS, NS-Go |
| `meshtastic/config`, `meshtastic/config/set` (device/position/power) | yes | yes | NS (write device, read position/power), NS-Go |
| `meshcore/device`, `meshcore/device/set` (name/clock/position/policy/RF modem/RF power) | yes | yes | NS, NS-Go (name, position, power, policy); clock: NS; RF modem: Code |
| `meshcore/contacts`, `meshcore/contacts/set` (approve/dismiss/remove) | yes | yes | approve + declined remove: NS, NS-Go; dismiss/accepted remove: Code |
| `meshcore/channel`, `meshcore/channel/set` (read/write/delete) | yes | yes | read/write: NS, NS-Go; delete: Code |
| `ble/scan/start`, `ble/scan`, `ble/scan/cancel` (native OS discovery) | yes (native panel) | yes | NS and PW (both UIs): start, status, settled outcome; adapter off on this host → classified failure rendered and cancel disabled; NS-Go checks the final status. Running → cancel: Code + PW branch, not exercised here (radio off) |
| `connect` with `kind: ble-native` (profiles may store `ble-native`) | yes | yes | Profile save with `ble-native` + auto: NS, NS-Go; connect: Code (no radio attached) |
| `ble/next`, `ble/push`, `ble/close` (Web Bluetooth lease) | yes | n/a | Browser-owned GATT only; the bridge refuses `kind: ble` and the desktop uses native Bluetooth |

## Feature matrix

| Feature | Browser | Desktop | Verified |
|---|---|---|---|
| Version and connection status in header | yes | yes | NS |
| Multiple radio sessions, per-radio isolation of console/state/history | yes | yes | NS |
| Unread count per radio and total | yes | yes | NS (Mark page read → 0 unread) |
| Unread count in window title | `document.title` | native title via `SetUnreadTitle` | UT (format/validation); Code (title call) |
| Reconnect/last-error details | yes | yes | Code |
| Saved connection profiles (select/save/delete) | yes | yes (delete asks for native confirmation) | NS save; Code delete |
| Transports: simulator / TCP / USB-COM with baud, auto-reconnect | yes | yes | NS simulator; TCP/USB: Code (no hardware) |
| Serial port scan | yes | yes | Code |
| Bluetooth (native): transport option, firmware picker (no raw console), scan with progress/cancel, results with name/RSSI/firmware and address shown only as identifier, select → connect, auto-reconnect, save as profile | yes | yes | NS, PW; connecting to a real radio: not verified (none attached) |
| Native BLE error guidance: pairing required (pair and enter PIN in Windows Settings › Bluetooth), firmware profile mismatch, link lost, payload too large, adapter off, timeout, unsupported OS | yes | yes | Adapter off: NS, PW; others: Code (classification of core error text) |
| Web Bluetooth lease (browser-owned GATT) | yes | n/a | n/a (desktop uses native Bluetooth) |
| Raw terminal: send, hex input, append LF, hex view, clear | yes | yes | NS (send, hex view); Code (hex input, LF) |
| Console log export | browser download | native save dialog, new file only | NS (export, overwrite refused, cancel), NS-Go, UT |
| Meshtastic chat, nodes with SNR/position/battery/voltage/utilization | yes | yes | NS (echo, "Demo peer" node) |
| Meshtastic channel configuration (read only) with role names | yes | yes | NS ("Primary") |
| Meshtastic received configuration sections, OLED diagnostics | yes | yes | Code (rendered with state) |
| Meshtastic display read / edit / verify | yes | yes | NS, NS-Go |
| Meshtastic device/position/power read / edit / verify | yes | yes | NS, NS-Go |
| MeshCore companion chat (channel/direct), contacts list | yes | yes | NS (channel); Code (direct) |
| MeshCore device: read, rename, clock sync | yes | yes | NS, NS-Go |
| MeshCore advertised position | yes | yes | NS, NS-Go |
| MeshCore RF modem (freq/BW/SF/CR) and TX power | yes | yes | power: NS, NS-Go; modem: Code |
| MeshCore privacy/contact policy (manual approval, location, telemetry, extra ACKs, version gating) | yes | yes | manual approval: NS, NS-Go; others: Code |
| MeshCore contact approval admin (pending/saved, approve/dismiss/remove) | yes | yes | NS, NS-Go |
| MeshCore channel slot admin (read/write key/delete) | yes | yes | NS, NS-Go |
| Configuration report export (redacted) | download | native save dialog | NS, NS-Go |
| Encrypted settings backup export (selected slot / all channels / Meshtastic extended) | download | native save dialog | NS, NS-Go (extended, all channels); selected slot: Code |
| Backup restore import | `<input type=file>` | native open dialog; Go reads ≤64 KiB, exact `{"bundle"}` shape | NS, UT |
| Restore preview diff and per-section restore with confirmation | yes | yes | NS, NS-Go |
| History: search, conversation filter, current-identity filter, paging (Latest/Older) | yes | yes | search: NS; others: Code |
| Outbox: offline draft, explicit release with confirmation, cancel/delete | yes | yes | NS (declined + accepted release), PW; delete: Code |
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
