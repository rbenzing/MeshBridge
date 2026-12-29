# Bluetooth LE transports

MeshBridge has two independent BLE paths. Both hand the session layer the same payload semantics: each complete GATT value is one firmware payload, wrapped in (and unwrapped from) the session's stream framing inside the transport, so `internal/session` and the protocol packages are unchanged by the choice of path.

| Path | Transport kind | GATT owner | Where it runs | Status |
|---|---|---|---|---|
| Native (OS) central | `ble-native` | Go process via the OS Bluetooth stack | Windows (desktop and browser hosts) | Implemented, adapter-level tested; radio interoperability **not** hardware-validated (`ble-hardware` gate) |
| Browser lease | `ble` | Browser Web Bluetooth (`internal/webapp/ui/ble.js`) | Loopback browser host only | Unchanged; experimental |

Neither path sends USB/serial framing (`0x94 0xC3` header, `<`/`>` length prefix, or the serial wake preamble) to GATT, and neither retransmits a write whose outcome is uncertain.

## Library decision (native path)

**Selected:** `tinygo.org/x/bluetooth` **v0.17.0** (BSD-3-Clause, TinyGo Authors), pinned in `go.mod`/`go.sum`, verified with `go mod verify`. Its Windows backend is pure Go over WinRT (`github.com/saltosystems/winrt-go`, `github.com/go-ole/go-ole`) and needs no cgo. v0.17.0 declares `go 1.25.0`, so the root module's `go` directive was raised from 1.23.2 to 1.25.0 (every v0.15+ release requires ≥ 1.23.8; v0.17.0 is the current maintained release).

Windows capabilities checked in the v0.17.0 source (module cache, `gap_windows.go`, `gattc_windows.go`, `adapter_windows.go`):

| Need | v0.17.0 Windows support | How MeshBridge uses it |
|---|---|---|
| Scan | `Adapter.Scan` and `StopScan`, which can crash the process (below) | **Not used.** `ble_watcher_windows.go` runs an active `BluetoothLEAdvertisementWatcher` through `winrt-go`: bounded, cancellable, filtered on the advertised service UUID |
| Connect | `Adapter.Connect` (GattSession, `MaintainConnection`, timeout in `ConnectionParams`) | Run under the caller's context; a late completion is disconnected |
| Service/characteristic discovery | `DiscoverServices` / `DiscoverCharacteristics` (uncached), `ErrServiceNotFound` / `ErrCharacteristicNotFound` | Fail closed on any missing item |
| Properties | `DeviceCharacteristic.Properties()` (GattCharacteristicProperties bits) | Verified per profile before use |
| Notifications | `EnableNotifications` (CCCD notify/indicate) | FromNum (Meshtastic) / TX (MeshCore) |
| Write with / without response | `Write` / `WriteWithoutResponse` | With response when offered (always for Meshtastic ToRadio) |
| Read | `Read` (uncached, ATT error code on protocol errors) | Meshtastic FromRadio drain |
| MTU | `GetMTU` → `GattSession.MaxPduSize` | Re-read before every write |
| Disconnect events | `SetConnectHandler` (ConnectionStatusChanged) | Routed per device; surfaces as link error |
| Pairing | No pairing API on Windows; OS pairing only | Rely on the OS flow; ATT auth errors reported distinctly |

Library limitations handled in MeshBridge: blocking WinRT calls have no context (every call is bounded by a timeout or context, and the device is closed to release it); a single process-wide connection handler (routed by address and re-checked with `Connected()` so one device's close cannot fail another); `RoInitialize` is performed once on a dedicated, permanently locked OS thread so all goroutines run in the implicit MTA.

**Why the scan does not use the library (0.6.41):** `Adapter.Scan` frees its watcher when Windows ends the scan, and `StopScan` reads the same field without synchronisation. A stop at that moment calls into freed memory (`Exception 0xc0000005` in `BluetoothLEAdvertisementWatcher.Stop`), which no Go code can recover from. It stopped the release build of 0.6.40 on a runner without Bluetooth, and `TestLiveScanStopsAtAnyMoment` crashed the old code in 3 of 3 runs with the adapter switched off. In MeshBridge one goroutine owns the watcher: it stops it once and frees it only after Windows has answered. A caller waits at most 5 seconds for that. v0.17.0 is the latest version of the library, so there is no fixed one to move to.

**Alternatives considered** (repository activity checked via the GitHub API on 2026-12-10):
- `github.com/go-ble/ble` – Linux HCI and macOS backends, no Windows backend; last push 2024-03.
- `github.com/muka/go-bluetooth` – Linux BlueZ D-Bus only; repository archived.
- `github.com/paypal/gatt` – Linux/macOS, peripheral-oriented; last push 2022-08.
- Direct `winrt-go` bindings for everything – the same dependency tinygo uses, without its connect/GATT layer; more code to own for no gain. Since 0.6.41 they are used for the scan only.
- Web Bluetooth inside the Wails/WebView2 shell – keeps GATT in a webview with the browser-lease timing problems; not pursued (WebView2 device-chooser support not evaluated).

tinygo-org/bluetooth was last pushed 2026-12-08 (maintained).

Platform matrix:

| OS | Native BLE | Reason |
|---|---|---|
| Windows 10/11 | Implemented (`internal/transport/ble_windows.go`) | Adapter scan/cancel verified on Windows 11 x64; radio GATT sessions not yet verified |
| Linux | Not supported (`ErrBLEUnsupported`) | The v0.17.0 BlueZ backend exposes no characteristic properties, so the profile cannot be verified fail-closed; connecting also requires prior BlueZ discovery. Not built into the backend; `GOOS=linux go vet` covers the fallback |
| macOS | Not supported (`ErrBLEUnsupported`) | The v0.17.0 CoreBluetooth backend needs cgo (`cbgo`) and app Bluetooth entitlements, which the build does not provide. `GOOS=darwin go build ./...` covers the fallback |

## Firmware GATT contracts (pinned sources)

### Meshtastic

Source: https://github.com/meshtastic/firmware at tag `v2.7.26.54e0d8d`, commit `54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb` (latest stable release, published 2026-06-24).

| Item | Value | Source |
|---|---|---|
| Service | `6ba1b218-15a8-461f-9fa8-5dcae273eafd` | `src/BluetoothCommon.h:9` |
| ToRadio (write) | `f75c76d2-129e-4dad-a1dd-7866124401e7` | `src/BluetoothCommon.h:11` |
| FromRadio (read) | `2c55e69e-4993-11ed-b878-0242ac120002` | `src/BluetoothCommon.h:12` |
| FromNum (notify, read) | `ed9da18c-a800-4f66-a670-aa7547e34453` | `src/BluetoothCommon.h:13` |
| Log radio (notify; legacy `6c6fd238-…`) | `5a3d6e49-06e6-4423-9944-e9de8cdf9547` | `src/BluetoothCommon.h:14-15` – **not subscribed** (device debug log, not needed for the protocol, and may contain private data) |
| Max ToRadio/FromRadio payload | 512 bytes (`MAX_TO_FROM_RADIO_SIZE`) | `src/mesh/PhoneAPI.h:14`; nRF52 `toRadio.setMaxLen(512)` `src/platform/nrf52/NRF52Bluetooth.cpp:216` |
| Properties | ToRadio WRITE; FromRadio READ (no NOTIFY: "NOTIFY IS BROKEN"); FromNum NOTIFY\|READ; with a PIN all add `*_AUTHEN\|*_ENC` | `src/nimble/NimbleBluetooth.cpp:120-121, 878-896`; nRF52 `SECMODE_ENC_NO_MITM` `NRF52Bluetooth.cpp:190-191` |
| Drain semantics | Client reads FromRadio until a 0-byte value; FromNum notifies a counter when new data is queued | `NimbleBluetooth.cpp:123-127, 336-348`; `NRF52Bluetooth.cpp:48` |
| Read blocking | During config the firmware holds a FromRadio read up to ~20 s rather than return empty | `NimbleBluetooth.cpp:495-523` (`tries < 4000`) |
| Duplicate ToRadio | A write byte-identical to the previous one is dropped by the firmware | `NimbleBluetooth.cpp:433, 459` |
| Preferred MTU | 517 (ESP32-S3/C6 with 2M PHY) | `NimbleBluetooth.cpp:33` |

### MeshCore (companion radio, BLE build)

Source: https://github.com/meshcore-dev/MeshCore at tag `companion-v1.19.0`, commit `a2921870ce519bc05db29e1a8aa6d717ba19624c` (released 2026-12-03).

| Item | Value | Source |
|---|---|---|
| Service (Nordic UART) | `6e400001-b5a3-f393-e0a9-e50e24dcca9e` | `src/helpers/esp32/SerialBLEInterface.cpp:7` |
| RX (client writes) | `6e400002-b5a3-f393-e0a9-e50e24dcca9e` | `SerialBLEInterface.cpp:8` |
| TX (client subscribes) | `6e400003-b5a3-f393-e0a9-e50e24dcca9e` | `SerialBLEInterface.cpp:9` |
| Max frame | 176 bytes (`MAX_FRAME_SIZE`) | `src/helpers/BaseSerialInterface.h:5` |
| Frame semantics | One RX write = one companion frame (larger rejected); one TX notification = one frame; no `<`/`>` length prefix | ESP32 `SerialBLEInterface.cpp:118-125, 169, 196-201`; nRF52 `src/helpers/nrf52/SerialBLEInterface.cpp:314, 387` |
| Properties / security | TX READ\|NOTIFY, RX WRITE, both encrypted + MITM; static PIN, SC MITM bonding | ESP32 `SerialBLEInterface.cpp:32-33, 45-50`; nRF52 `bleuart.setPermission(SECMODE_ENC_WITH_MITM…)` `nrf52/SerialBLEInterface.cpp:184`, `setPIN` `:173` |
| MTU | ESP32 firmware sets its MTU to 176 → at most 173-byte values | `SerialBLEInterface.cpp:29` |

The protocol packages' existing bounds already match (`mt.MaxFrame = 512`, `mc.MaxFrame = 176`).

## Native backend behaviour (`internal/transport`)

- **Discovery** – `BLEScanner` (`ble_scan.go`): one scan at a time, 1–30 s, cancellable; keeps only devices advertising one of the two service UUIDs, at most 32 (`truncated` is set beyond that); returns address, sanitised name (≤ 64 runes), RSSI and inferred firmware. Adapter-off/unavailable ends the scan with an error instead of an empty success.
- **Connect** (`OpenNativeBLE`, `ble_native.go`): canonical address `AA:BB:CC:DD:EE:FF`; OS connect, uncached discovery of the profile's service and characteristics, property checks (Meshtastic ToRadio must support write-with-response; FromRadio must be readable; the notify characteristic must notify/indicate) – any gap fails closed with `ErrBLEProfileMismatch` and the device is released. Open is bounded by 20 s (`transport.OpenTimeout`).
- **Meshtastic** – FromNum notifications only wake the drain; the drain reads FromRadio until empty (≤ 32 reads per wake, then yields) after a notification, after every write, at open, and every 1 s as a fallback (parity with the browser path). Each read is bounded at 30 s (firmware may hold a read ~20 s).
- **MeshCore** – each TX notification is exactly one frame; empty notifications are ignored; RX is written with response when offered, otherwise without response.
- **Bounds** – write payload ≤ min(firmware frame bound, negotiated ATT MTU − 3), re-checked per write; larger writes fail with `ErrBLEPayloadTooLarge` (link stays open; no fragmentation, no long writes). Inbound values above the firmware bound close the link (`ErrBLEFrameTooLarge`). The receive queue holds 64 frames; overflow closes the link (`ErrBLEReceiveOverflow`) rather than dropping frames.
- **Writes** – serialised, at most one GATT write per session frame, bounded at 10 s. A failed or timed-out write closes the link (`ErrBLETimeout`: outcome unknown, not retried). Writes are transport submissions, not radio delivery acknowledgements.
- **Disconnect** – an OS link-loss event closes the link with `ErrBLEDisconnected`, which the session sees as its read error; frames already queued are delivered first.
- **Reconnect** – done only by the existing hub logic (`internal/radios`), now also allowed for `ble-native` with `auto`. A reconnect opens a fresh link and session; nothing written on the lost link is replayed.
- **Identity and isolation** – the link records its address and profile; the hub reserves `ble-native:<canonical address>` so two radio sessions cannot open one device. Each link owns its own queue, device handle and goroutines.
- **Pairing / PIN** – MeshBridge never handles PINs. Pair the radio in Windows Settings › Bluetooth & devices (enter the PIN shown on the radio there), then connect. ATT Insufficient Authentication/Authorization/Encryption/Key Size (0x05/0x08/0x0F/0x0C) is reported as `ErrBLEPairingRequired`. Limitation: the v0.17.0 Windows backend collapses some write and CCCD failures into a generic "write failed"/"enable notifications failed", which are reported as GATT errors, not as the pairing state.
- **Logging** – error texts contain no address, name or PIN. The session event log shows the connected endpoint as it does for serial ports; keep it out of public evidence.

## Bridge API (both hosts; desktop bridge routes allowlisted)

| Route | Method | Body | Response |
|---|---|---|---|
| `ble/scan/start` | POST | `{"seconds":1..30}` | scan status (below); 400 if a scan is running or the duration is out of range |
| `ble/scan` | GET | – | `{"running":bool,"cancelled":bool,"truncated":bool,"error"?:string,"results":[{"address","name","rssi","protocol"}]}` sorted by RSSI |
| `ble/scan/cancel` | POST | `{}` | final status after the OS scan stopped |
| `connect` | POST | `{"kind":"ble-native","address":"AA:BB:CC:DD:EE:FF","protocol":"meshtastic"\|"meshcore","auto":bool}` | normal radio connect; errors include the pairing/profile states above |

Profiles may store `ble-native` endpoints (browser `ble` leases still cannot be stored). The desktop bridge still rejects browser `ble` leases.

## Browser lease path (unchanged)

The loopback web UI uses Web Bluetooth on a compatible browser; the browser picker and pairing are user initiated. The lease is per connection and required for `ble/next`, `ble/push` and `ble/close`; all endpoints require the per-run bearer token. Keep the tab open (timer throttling can expire the 15 s lease). It shares only the framing helpers with the native path.

## Evidence and remaining hardware validation

Evidence for this change: `docs/evidence/0.6.21-ble/` (unit tests with a fake GATT backend for every failure mode, and the live adapter scan/cancel test `MESHBRIDGE_BLE_LIVE=1 go test -run TestLiveAdapterScanAndCancel ./internal/transport/`, which reports counts only). `TestLiveScanStopsAtAnyMoment` (0.6.41) needs no adapter and runs in CI on Windows.

The scan of 0.6.41 was checked with a real adapter on 2026-12-28: beside the scan of the library, on the same packets, it reported the same 7 devices with the same names and services, and in five searches of 10 s it found the same Meshtastic radios each time. `TestLiveScanStopsAtAnyMoment` stopped 400 searches with the adapter on.

Not yet validated (gate `ble-hardware`, needs physical radios): pairing/PIN on both firmwares, real GATT discovery and property sets, full Meshtastic config sync over the FromNum drain, MeshCore contact/message sync, payloads at the bounds (MeshCore ESP32 MTU 176 limits values to 173 bytes), firmware duplicate-ToRadio drop with repeated heartbeats, disconnect during write, radio reset, adapter off/on during a session, two radios at once, reconnect and isolation, and Windows' behaviour when an unpaired PIN radio is accessed.

References: Meshtastic client API https://meshtastic.org/docs/development/device/client-api/ ; MeshCore companion protocol https://github.com/meshcore-dev/MeshCore/blob/main/docs/companion_protocol.md ; Web Bluetooth https://developer.mozilla.org/en-US/docs/Web/API/Web_Bluetooth_API .
