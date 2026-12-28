# Hardware diagnostics

Milestone 0.8 (radio administration), hardware diagnostics work package. Package `internal/diagnostics`, hub glue in `internal/radios/diagnostics.go`, routes in `internal/webapp/diagnostics_routes.go`.

MeshBridge decodes serial boot and crash logs, classifies connection failures, checks the host's USB serial and Bluetooth environment read-only, and builds a redacted diagnostic report. This document is the API contract for the desktop team, which builds the screens.

**Status: code complete, hardware verification pending.** Every decoder is tested against fixtures built from the cited upstream formats. None of it has been checked against output from a physical radio (`cp2102-hardware`, `ble-hardware` and related gates remain open).

## What MeshBridge does not do

- **No symbolisation.** A crash backtrace is a list of program-counter addresses. Turning them into function names needs the exact ELF file of the firmware build that crashed (the `elfSha256` the panic handler prints identifies the build). MeshBridge has no firmware ELF files and does not try. Every result has `symbolised: false`, and the guidance says so.
- **No repair claims.** Guidance describes what the log line shows and what the operator can check. A firmware/board mismatch is suggested only by findings whose own line shows it: `ESP_BOOT_CHIP_MISMATCH`, `ESP_BOOT_CHIP_REVISION`, the RadioLib status in `MT_RADIO_INIT_FAILED`/`MC_RADIO_INIT_FAILED`, `MT_CRITICAL_NO_RADIO`, `MT_CRITICAL_NO_AXP192` and `MT_DISPLAY_NOT_DETECTED`.
- **No writes to a radio.** The capture route opens a port and only reads. Nothing here sends a byte to a radio, installs drivers or changes system settings.
- **Nothing is stored.** Results are returned to the caller. Device inventory and firmware history belong to the audit store.
- **Not covered:**
  - nRF52 fault output. Meshtastic v2.7.26 sends its nRF52 HardFault report to SEGGER RTT, not to the serial port (`src/platform/nrf52/hardfault.cpp:8-10`), so a serial capture cannot contain it.
  - The Adafruit nRF52 bootloader.
  - ESP8266.
  - Identifying the chip from the `ESP-ROM:` banner. No pinned upstream document for that banner format was found, so MeshBridge does not decode it.

## Decoded formats and citations

Line numbers refer to the pinned versions below.

| Source | Version | Why this version |
|---|---|---|
| ESP-IDF | `v4.4.7` (38eeba213a) | IDF inside Arduino-ESP32 2.0.17 (`tools/sdk/versions.txt`). PlatformIO `espressif32` 6.11.0 and 6.13.0 ship it (`platform.json:85` `~3.20017.0`). Meshtastic v2.7.26 (`variants/esp32/esp32-common.ini:8`) and MeshCore companion-v1.19.0 (`platformio.ini:59`) build on those platforms. |
| esptool | `v4.8.1` | Documents the ROM boot log, boot modes, the baud rate and DTR/RTS auto-reset. |
| Meshtastic firmware | `v2.7.26.54e0d8d` (54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb) | Pinned firmware contract (docs/BLE.md). |
| Meshtastic protobufs | `v2.7.26` (da60cee) | Vendored in `third_party/meshtastic-protobufs`. `CriticalErrorCode` names come from the generated `meshpb` package. |
| MeshCore | `companion-v1.19.0` (a2921870ce519bc05db29e1a8aa6d717ba19624c) | Pinned firmware contract. |
| RadioLib | `7.8.1` (MeshCore `platformio.ini:22`), `7.6.0` (Meshtastic `platformio.ini:124`) | Status codes. The lines used are identical in both. |
| Linux | `v6.12` | tty DTR/RTS behaviour and USB serial driver ID tables. |
| github.com/saltosystems/winrt-go | `v0.0.0-20261015065339-8ef619c103a3` (go.mod) | How the WinRT scan watcher reports a stop error. |

### ESP32-family ROM and second-stage bootloader

| Code | Matches | Source |
|---|---|---|
| `ESP_RESET_*` (one per category below) | `rst:0xNN (REASON),boot:0xNN (MODE)` | esptool `boot-mode-selection.rst:239-276`. Reason names: IDF `components/esp_rom/include/{esp32,esp32s3,esp32c3}/rom/rtc.h` (`RESET_REASON`, esp32 :86-100, esp32s3 :73-91, esp32c3 :79-97). |
| `ESP_BOOT_DOWNLOAD_MODE` / `ESP_BOOT_UNSUPPORTED_MODE` | the boot mode on the same line: `DOWNLOAD…`, or anything other than `SPI_FAST_FLASH_BOOT` | esptool `boot-mode-selection.rst:270-276` |
| `ESP_ROM_FLASH_READ_ERROR` | `flash read err, 1000` | esptool `boot-mode-selection.rst:290-305` |
| `ESP_BOOT_IMAGE_INVALID` | `image at 0x… has invalid magic byte` | IDF `bootloader_support/src/esp_image_format.c:331` |
| `ESP_BOOT_IMAGE_CHECKSUM` | `Checksum failed. Calculated 0x… read 0x…` | `esp_image_format.c:876` |
| `ESP_BOOT_IMAGE_HASH` | `Image hash failed - image is corrupt` | `esp_image_format.c:976` |
| `ESP_BOOT_NO_APP` | `No bootable app partitions in the partition table` | `bootloader_utility.c:531` |
| `ESP_BOOT_PARTITION_TABLE` | `Failed to verify partition table`, `partition N invalid magic number 0x…` | `bootloader_utility.c:144`, `flash_partitions.c:76` |
| `ESP_BOOT_OTADATA_INVALID` | `ota data partition invalid` | `bootloader_utility.c:409,412` |
| `ESP_BOOT_CHIP_MISMATCH` | `mismatch chip ID, expected N, found N` | `bootloader_common_loader.c:71` |
| `ESP_BOOT_CHIP_REVISION` | `Image requires chip rev >=/<= vX.Y, but chip is vX.Y` | `bootloader_common_loader.c:81,90` |

Reset reasons are grouped into these codes:

| Code | Reasons |
|---|---|
| `ESP_RESET_POWER_ON` | `POWERON_RESET` |
| `ESP_RESET_SOFTWARE` | `SW_RESET`, `SW_CPU_RESET`, `RTC_SW_SYS_RESET`, `RTC_SW_CPU_RESET` |
| `ESP_RESET_WATCHDOG` | `OWDT_RESET`, `TG0WDT_SYS_RESET`, `TG1WDT_SYS_RESET`, `RTCWDT_SYS_RESET`, `TGWDT_CPU_RESET`, `TG0WDT_CPU_RESET`, `TG1WDT_CPU_RESET`, `RTCWDT_CPU_RESET`, `RTCWDT_RTC_RESET`, `SUPER_WDT_RESET` |
| `ESP_RESET_BROWNOUT` | `RTCWDT_BROWN_OUT_RESET` |
| `ESP_RESET_DEEP_SLEEP` | `DEEPSLEEP_RESET` |
| `ESP_RESET_GLITCH` | `GLITCH_RTC_RESET`, `POWER_GLITCH_RESET` |
| `ESP_RESET_USB` | `USB_UART_CHIP_RESET`, `USB_JTAG_CHIP_RESET` |
| `ESP_RESET_OTHER` | anything else (shown in `detail`) |

The ROM prints the reason name, so MeshBridge decodes the name rather than the per-chip number.

### Panics, aborts, asserts, brownout, watchdogs (ESP-IDF v4.4.7)

| Code | Matches | Source |
|---|---|---|
| `ESP_PANIC` | `Guru Meditation Error: Core N panic'ed (REASON)` | `esp_system/panic.c:261-265`. Reasons: `port/arch/xtensa/panic_arch.c:367-377,409-418`, `port/arch/riscv/panic_arch.c:255-264,313-329`. |
| `ESP_INTERRUPT_WATCHDOG` | panic reason `Interrupt wdt timeout on CPU0/1` | same |
| `ESP_BACKTRACE` | `Backtrace: 0xPC:0xSP …` (and `\|<-CORRUPTED`) | `port/arch/xtensa/debug_helpers.c:47-52,76,96,99`. Example: `docs/en/api-guides/fatal-errors.rst:130-145`. |
| (panic field `registerDump`) | `Core N register dump:` | xtensa `panic_arch.c:49-51`, riscv `panic_arch.c:229-231` |
| (panic field `elfSha256`) | `ELF file SHA256: …` | `panic.c:317-320` |
| `ESP_ABORT` | `abort() was called at PC 0x… on core N` | `newlib/abort.c:24-46` |
| `ESP_ASSERT` | `assert failed: func file:line (expr)`, and the newlib form `assertion "…" failed: file "…", line N` | `newlib/assert.c:21,72`, `fatal-errors.rst:416-420` |
| `ESP_BROWNOUT` | `Brownout detector was triggered` | `port/brownout.c:67`, `fatal-errors.rst:400-410` |
| `ESP_TASK_WATCHDOG` | `task_wdt: Task watchdog got triggered` (`E (ms) tag:` log prefix) | `task_wdt.c:34,155`, `log/include/esp_log.h:293` |
| `ESP_STACK_OVERFLOW` | `Stack canary watchpoint triggered (task)`, `***ERROR*** A stack overflow in task X has been detected` | xtensa `panic_arch.c:150`, `freertos/port/xtensa/port.c:397-398`, `riscv/port.c:347-348` |
| `ESP_STACK_SMASHING` | `Stack smashing protect failure!` | `fatal-errors.rst:425-433` |
| `ESP_HEAP_CORRUPTION` | `CORRUPT HEAP: …` | `heap/multi_heap_poisoning.c:100,116,154,177,413` |
| `BOOT_LOOP` | three or more restarts in the input: ROM reset lines (not counting a first `POWERON_RESET`), or `Rebooting...` (`panic.c:383`) and brownout lines when there are more of those | derived |

Each crash report (`panics[]`) collects the register dump flag, up to 32 backtrace addresses and the ELF hash from the lines after its header, until the next reset line.

### Meshtastic v2.7.26

Log line format: `LEVEL | hh:mm:ss uptime [thread] message`, with ANSI colour (`src/RedirectablePrint.cpp:98-170`, levels in `src/DebugConfiguration.h:31-36`). The decoder strips the colour codes and matches the message.

| Code | Matches | Source |
|---|---|---|
| `MT_CRITICAL_<NAME>` (one per `CriticalErrorCode`, 0–13) | `NOTE! Record critical error N at file:line` or `…, address=0x…` | `src/mesh/NodeDB.cpp:2268-2273`; codes `meshtastic/mesh.proto:1956-2028` |
| `MT_CRITICAL_UNKNOWN` | the same line with a code the pinned schema lacks | same |
| `MT_RADIO_PROBE_MISS` / `MT_RADIO_INIT_OK` | `No <chip> radio…` / `<chip> init success` | `src/mesh/RadioInterface.cpp:289-470` |
| `MT_RADIO_INIT_FAILED` | `SX126x init result N` with N ≠ 0 (RadioLib name added for -2, -705, -706, -707) | `src/mesh/SX126xInterface.cpp:103-105`; RadioLib `TypeDef.h:123,425-440` |
| `MT_RADIO_TX_STUCK` | `Hardware Failure! busyTx for more than 60s` | `src/mesh/RadioLibInterface.cpp:107-108` |
| `MT_REGION_UNSET` | `lora rx disabled: Region unset`, `send - lora tx disabled: Region unset` | `RadioLibInterface.cpp:163,549` |
| `MT_REGION_CHIP_MISMATCH` | `LoRa chip does not support 2.4GHz. Revert to unset` | `RadioInterface.cpp:478` |
| `MT_DISPLAY_NOT_DETECTED` | `Error: SSD1306 not detected!` (SPI SSD1306 builds only; DEBUG level) | `src/graphics/Screen.cpp:443` |
| `MT_FLASH_SAVE_FAILED` | `Failed to save to disk, retrying` | `NodeDB.cpp:1628` |
| `SERIAL_MESHTASTIC_API` | two or more `0x94 0xC3` frame markers (binary API, not a log) | `src/mesh/StreamAPI.h:19-28` |

`MT_CRITICAL_NO_RADIO` is recorded when no radio interface was created (`src/main.cpp:1035-1036`).

### MeshCore companion-v1.19.0

| Code | Matches | Source |
|---|---|---|
| `MC_RADIO_INIT_FAILED` | `ERROR: radio init failed: N` (RadioLib name added for known codes) | `src/helpers/radiolib/CustomSX1262.h:63-66`, `CustomSX1268.h:53-56`, `CustomLLCC68.h:53-56`, `CustomSX1276.h:44-47`, `CustomLR2021.h:54-57`. The firmware then halts with no further output: `examples/companion_radio/main.cpp:121-123,160`. |

MeshCore companion builds use the USB serial port for binary companion frames. Apart from the line above, and `DEBUG:` lines in builds with `MESH_DEBUG` (`src/MeshCore.h:27-28`, not decoded), there is no text log to decode.

### Generic

| Code | When |
|---|---|
| `SERIAL_UNREADABLE` | 32 bytes or more, at least 25% of them not text (and no Meshtastic frames). The usual cause is a baud mismatch: ESP32-family boot logs use 115200 (esptool `troubleshooting.rst:101-105`). |
| `NOTHING_RECOGNISED` | input decoded, no known message |
| `NO_DATA` | empty input or capture |

## Connection failure classification

`diagnostics.Classify(err)` uses `errors.Is` and `errors.As` against these, in order:

- The transport sentinels (`internal/transport/gatt.go:118-131`): `ErrBLEUnsupported`, `ErrBLEPairingRequired`, `ErrGATTServiceMissing`, `ErrGATTCharMissing`, `ErrBLEProfileMismatch`, `ErrBLEPayloadTooLarge`, `ErrBLETimeout`, `ErrBLEDisconnected`, `ErrBLEReceiveOverflow`, `ErrBLEFrameTooLarge`, `ErrBLEScanBusy`.
- `context.DeadlineExceeded`, `os.ErrDeadlineExceeded`, `context.Canceled`, `io.EOF`, `io.ErrClosedPipe`.
- This package's sentinels: `ErrPortOwned`, `ErrConfirmRequired`, `ErrBluetoothAdapter`.
- The OS error number (`syscall.Errno`):

| OS | Error | Code |
|---|---|---|
| Windows | 2 FILE_NOT_FOUND, 3 PATH_NOT_FOUND | `CONN_PORT_NOT_FOUND` |
| Windows | 5 ACCESS_DENIED (another program has the COM port open), 32 SHARING_VIOLATION | `CONN_PORT_IN_USE` |
| Windows | 21, 22, 31, 995, 1167 (device removed or not ready) | `CONN_PORT_DISAPPEARED` |
| Windows | 121 SEM_TIMEOUT | `CONN_TIMEOUT` |
| Linux | `EBUSY` | `CONN_PORT_IN_USE` |
| Linux | `EACCES`, `EPERM` | `CONN_PORT_ACCESS_DENIED` |
| Linux | `ENOENT` | `CONN_PORT_NOT_FOUND` |
| Linux | `ENODEV`, `ENXIO`, `EIO` | `CONN_PORT_DISAPPEARED` |
| Linux | `ETIMEDOUT` | `CONN_TIMEOUT` |

Three failures have no sentinel, so they are matched by text. Each is documented at the point it is defined:

- The hub's `endpoint already reserved by radio` (`internal/radios/hub.go:170`) gives `CONN_PORT_RESERVED`.
- The `Bluetooth notification subscribe:` and `Bluetooth MTU` prefixes that `gattErr` adds (`internal/transport/gatt.go:196`) give `BLE_NOTIFY_FAILED` and `BLE_MTU`.
- The session event `Meshtastic sync timed out` (`internal/session/session.go:270`) gives `CONN_NO_RESPONSE`, meaning no response or wrong protocol/firmware. It comes 40 s after connecting without an answer, or after 6 minutes when the radio's log says that it is in power-saving light sleep (`The radio is in power-saving sleep; asking again until it wakes`).

The hub keeps a radio's last error only as text. `ClassifyMessage` compares that text against the `Error()` text of the same sentinels and errno values, so no message text is copied into this package. On a localised Windows, errno messages are localised the same way on both sides.

The Bluetooth adapter state comes from a short scan through the existing native BLE layer (`transport.BLEBackend.Scan`). If the WinRT watcher stops with an error, the Windows `BluetoothError` number in its message (`stopReason` in `internal/transport/ble_watcher_windows.go`, `error code N`) is decoded: 1 RadioNotAvailable, 5 DisabledByPolicy, 7 DisabledByUser, and so on.

## Capture and board resets

`POST /api/diagnostics/capture` is refused with `ErrPortOwned` when a radio session in this hub owns the port. The check uses the hub's endpoint reservation, and on Linux it also resolves symbolic links, so `/dev/serial/by-id/…` and `/dev/ttyUSBn` count as the same port. Otherwise the capture reserves the port for its duration (a concurrent connect is refused), opens it through the existing `transport.Open`, and reads only: the link is handed to the capture as an `io.Reader`. It stops after 1–15 s or 1–65536 bytes, then the decoded result is returned. The open is bounded at 8 s, so the route stays within the bridge's 30 s and the server's 35 s and is not a long route.

**Opening a port can restart the radio**, so `confirm: true` is required. What the existing serial open does:

- **Windows** (`internal/transport/serial_windows.go:54-74`): `CreateFile`, then `SetCommState` with `DCB.Flags = 1`, which sets only `fBinary`. That makes `fDtrControl = DTR_CONTROL_DISABLE` and `fRtsControl = RTS_CONTROL_DISABLE` (Microsoft DCB documentation), so both lines are de-asserted once the open completes. The line state between `CreateFile` and `SetCommState` depends on the driver and the previously stored settings.
- **Linux** (`internal/transport/serial_linux.go:23-45`): `open(O_NONBLOCK)` raises DTR and RTS, because a non-blocking open with a non-zero baud calls `tty_port_raise_dtr_rts` (Linux v6.12 `drivers/tty/tty_port.c:524-527`). The new termios has no `HUPCL`, so closing the port does not lower them (`tty_port.c:360-376`).
- **Effect on boards** (esptool v4.8.1 `boot-mode-selection.rst:123-149`, `esptool/reset.py:92-104`): on ESP32 boards with the two-transistor auto-reset circuit (RTS to EN, DTR to GPIO0), EN goes low only while RTS is asserted and DTR is not. Asserting or releasing both together does not reset the chip, but the driver may apply the two lines one after the other, which can produce a reset pulse. Boards using the chip's own USB Serial/JTAG (USB ID 303A:1001) reset on a specific DTR/RTS sequence (`reset.py:124-142`).

These effects have **not been verified on hardware**. The capture result always carries notes saying it is read-only and that a reset line at the start may have been caused by the capture itself.

Supported capture baud rates are those of the existing serial open: 9600, 19200, 38400, 57600, 115200 and 230400 (default 115200). 74880 (ESP8266, and ESP32-family ROMs with a 26 MHz crystal) is not supported. Pasted text from another tool can be decoded instead.

## Environment check (read-only)

- **Windows:** the present devices from SetupAPI and their state from the Configuration Manager, the same source as `transport.Discover`. Nothing is opened and no other program is started. (Through 0.6.28 this was a PowerShell CIM query, which took over 20 s on a cold CI runner.) It covers COM ports, Bluetooth-class devices and USB devices, so a bridge chip without a driver is seen even though it has no Ports class yet. Reported per adapter: VID/PID, bridge chip, driver service, whether a driver is bound, and the Device Manager problem code with its meaning (Microsoft `Win32_PnPEntity.ConfigManagerErrorCode`). Paired Bluetooth devices (`BTHENUM`, `BTHLE`) are never listed. Their entries carry names and addresses.
- **Linux:** `transport.Discover` (`/dev/ttyUSB*`, `/dev/ttyACM*`; `/dev/ttyS*` only with a USB ID). For each node: the bound driver (`/sys/class/tty/<n>/device/driver`), group, mode, and whether this process may read and write it (`access(2)`; nothing is opened). If not, `ENV_SERIAL_PERMISSION` names the group and the command an administrator could run.
- **Bluetooth:** the adapter list on Windows, plus the last error of the app's BLE scanner. Only when `bluetoothProbe` is true, a 2 s scan through the native BLE layer, with advertisements discarded. A scan already running reports `busy`. Native BLE is Windows-only (docs/BLE.md), so other systems report `unsupported`.

Recognised USB-UART bridges:

| USB ID | Bridge | Source |
|---|---|---|
| 10C4:EA60 / EA70 / EA71 | Silicon Labs CP210x / CP2105 / CP2108 | Linux v6.12 `drivers/usb/serial/cp210x.c:170,173,174` |
| 1A86:7523, 7522 / 5523 | WCH CH340 / CH341 | Linux v6.12 `drivers/usb/serial/ch341.c:84-88` |
| 1A86:55D4 | WCH CH9102 | WCHSoftGroup/ch343ser_linux@b5515b9 `driver/ch343.c:2451-2452` |
| 0403:6001 / 6010 / 6014 / 6015 | FTDI FT232R / FT2232 / FT232H / FT-X | Linux v6.12 `drivers/usb/serial/ftdi_sio_ids.h:17-27` |
| 303A:1001 | Espressif USB Serial/JTAG (native USB) | esptool v4.8.1 `esptool/loader.py:297`; VID from espressif/usb-pids@926b9bd `allocated-pids.txt:1` |
| other VID from these vendors | vendor name | |
| any device on `usbser` / `cdc_acm` | `USB CDC` | |

## Privacy and redaction

Every finding's `evidence` and `detail`, every classification `detail`, radio addresses, adapter names and the scanner error pass through one `Redactor`, which repeats its passes until the text no longer changes.

| Class | Removed by default | Kept with `includeIdentifiers: true` |
|---|---|---|
| MAC addresses (`xx:xx:…`, `xx-xx-…`) | yes, `<mac>` | yes |
| Mesh node IDs (`!xxxxxxxx`; `from=`/`fr=`/`to=`/`id=`/`node…=` values) | yes, `<node>` | yes |
| Public keys (64 hex characters, 32-byte base64) | yes, `<key>` | yes |
| Device and radio names (`Meshtastic_xxxx`, `MeshCore-…`, `long_name=`, `short_name=`, `owner=`, `name=`…, names the hub knows) | yes, `<name>`; radio IDs other than `default` become `radio-N` | yes |
| USB serial numbers (instance IDs, `/dev/serial/by-id/…`) | yes, `<serial>`; Windows `instanceId` omitted | yes |
| Coordinates (`lat=`/`lon=`/`alt=`…, `lat, lon` pairs) | yes | **no**, always removed |
| Wi-Fi details (SSID, PSK, password keys; `WiFi access point X`; IPv4 addresses; TCP radio hosts) | yes | **no**, always removed |
| OS user name, host name (exact words) | yes | **no**, always removed |
| Paths (`C:\Users\<name>`, other drive paths, `/home/…`, `/Users/…`, `/root/…`, UNC) | yes; the file name is kept | **no**, always removed |

Kept, because they are needed and identify no person or device: ESP-IDF register values, backtrace addresses, the `ELF file SHA256` build hash, reset lines, COM port names, `/dev/ttyUSBn`, VID/PID and firmware versions. Tests check every class above (`redact_test.go`), include both modes, and confirm idempotency. `FuzzRedact` checks idempotency and that no MAC address survives on arbitrary input.

Evidence committed with this work contains no real identifiers. All fixtures are synthetic.

## HTTP contract

All routes are under `/api/`. The usual rules apply: `Authorization: Bearer <token>`, Host and Origin checks, the `radio` query parameter (ignored by these routes), and JSON bodies with `Content-Type: application/json`, at most 16384 bytes, unknown fields rejected and no trailing JSON (`decode` in `internal/webapp/server.go`). Errors are HTTP 400 `{"error":"…"}`. A missing or wrong token gives 401, and a wrong method 405. The desktop bridge allows exactly these paths and methods (`internal/application/bridge.go`). None is a long route.

### `GET /api/diagnostics/codes`

Returns the catalogue: `[{"code","severity","title","guidance","sources":[…]}]`, sorted by code. Use it for help text. Codes are stable.

### `POST /api/diagnostics/decode`

Request:

```json
{"text": "rst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\r\n…", "includeIdentifiers": false}
```

`text` is required. Through HTTP and the bridge it is bounded by the 16 KiB body limit (decode a longer file in parts, most recent part first). The decoder itself accepts up to 256 KiB and keeps the most recent part.

Response (`diagnostics.Result`):

```json
{
  "bytes": 1234, "lines": 40, "truncated": false, "unreadablePercent": 0,
  "windowSeconds": 8.0,
  "severity": "critical",
  "resets": [{"line": 3, "code": 12, "reason": "SW_CPU_RESET", "bootCode": 19, "bootMode": "SPI_FAST_FLASH_BOOT"}],
  "panics": [{"line": 1, "kind": "exception", "reason": "LoadProhibited", "core": 0, "registerDump": true,
              "backtrace": ["0x400e14ed", "0x400d0802"], "backtraceCorrupted": false,
              "elfSha256": "6a5e…", "symbolised": false}],
  "findings": [{"code": "ESP_PANIC", "severity": "critical", "title": "Firmware crashed (CPU exception)",
                "guidance": "…", "detail": "LoadProhibited", "evidence": "Guru Meditation Error: …",
                "line": 1, "count": 1, "sources": ["ESP-IDF v4.4.7 components/esp_system/panic.c:261-265 …"]}]
}
```

- `windowSeconds` is present for captures only.
- `kind` is one of `exception`, `abort`, `assert`, `stack-overflow` or `stack-smashing`.
- `findings` are ordered most serious first, one per code (`count` is the number of occurrences and `evidence` is the first, redacted).
- Bounds: 64 findings, 64 resets, 8 crash reports, 32 backtrace addresses each, 512 bytes per evidence line. `truncated` is true when input or findings were cut.
- `severity` is the highest finding severity: `information` < `warning` < `error` < `critical`.

### `POST /api/diagnostics/capture`

Request:

```json
{"port": "COM5", "baud": 115200, "seconds": 8, "maxBytes": 32768, "confirm": true, "includeIdentifiers": false}
```

| Field | Rule |
|---|---|
| `port` | required, at most 128 bytes |
| `confirm` | must be `true` |
| `baud` | 0 means 115200; otherwise one of 9600, 19200, 38400, 57600, 115200, 230400 |
| `seconds` | 0 means 8; otherwise 1–15 |
| `maxBytes` | 0 means 32768; otherwise 1–65536 |

Errors (400):

- `opening the port may restart the radio; set confirm to capture`
- `serial port is in use by a radio session in MeshBridge; disconnect that radio first (radio <id>)`
- `… (a capture is already running on this port)`
- validation messages for the other fields

Response (`diagnostics.CaptureResult`):

```json
{
  "port": "COM5", "baud": 115200, "opened": true, "ended": "time", "millis": 8003, "bytes": 2210,
  "decoded": { /* Result as above, with windowSeconds */ },
  "notes": ["Capture is read-only: MeshBridge never writes to the port.", "Opening a serial port can restart ESP32 boards …"]
}
```

- `ended` is one of `time`, `size`, `closed`, `cancelled` or `error`.
- If the port cannot be opened, the response is 200 with `"opened": false`, no `decoded`, and `"connection"` holding a classification (below). For example, `CONN_PORT_NOT_FOUND` or `CONN_PORT_IN_USE` when another program has the port.
- A read error during capture also sets `connection`.

### `POST /api/diagnostics/environment`

Request: `{"bluetoothProbe": false, "includeIdentifiers": false}`. Both fields are optional.

Response (`diagnostics.Environment`):

```json
{
  "os": "windows", "arch": "amd64", "serialListed": true, "truncated": false,
  "serialAdapters": [{"port": "COM5", "name": "Silicon Labs CP210x USB to UART Bridge (COM5)", "vid": "10C4", "pid": "EA60",
                      "bridge": "Silicon Labs CP210x", "driver": "silabser", "driverBound": true, "status": "OK"}],
  "bluetooth": {"state": "available", "adaptersListed": true, "adapters": [{"name": "Intel(R) Wireless Bluetooth(R)", "status": "OK"}]},
  "findings": [ /* Finding objects, ENV_* and BLE_ADAPTER_UNAVAILABLE */ ]
}
```

- Adapter fields that apply to only one platform: `problemCode` and `problem` (Windows), `mode`, `group` and `accessible` (Linux), and `instanceId` (only with `includeIdentifiers`).
- `bluetooth.state` is one of `available`, `unavailable`, `unsupported`, `busy` or `not-checked`. Without a probe on Windows it is `not-checked`.
- Optional Bluetooth fields: `windowsError` (for example `"1 (RadioNotAvailable)"`), `lastScanError` and `detail`.
- At most 32 adapters of each kind are returned.

### `POST /api/diagnostics/report`

Request: `{"text": "", "bluetoothProbe": false, "includeIdentifiers": false}`. All fields are optional. `text` is pasted log output to include, decoded.

Response (`diagnostics.Report`, at most 256 KiB):

```json
{
  "format": "meshbridge-diagnostic-report-v1",
  "generatedAt": "2026-12-11T19:59:06Z",
  "application": {"version": "0.6.21", "os": "windows", "arch": "amd64", "go": "go1.27.5"},
  "redaction": {"includeIdentifiers": false, "removed": ["MAC addresses", "mesh node identifiers", "…"]},
  "severity": "error",
  "radios": [{"id": "default", "kind": "serial", "protocol": "meshtastic", "address": "COM5", "connected": true, "ready": true,
              "retrying": false, "busy": false, "firmware": "2.7.26.54e0d8d", "model": "HELTEC_V3",
              "connection": { /* Classification, present when the radio failed */ }}],
  "environment": { /* Environment */ },
  "log": { /* Result, when text was given */ },
  "truncated": false,
  "text": "MeshBridge diagnostic report …"
}
```

- `firmware` and `model` come from the session's reported configuration (Meshtastic `DeviceMetadata`, MeshCore device info) and are present only for a connected, synchronised radio.
- `busy` means an administration operation held the radio, so its last error was not read.
- `connection` classifies, in order of preference, the latest failure event of a radio that is not ready, or else its last recorded error.
- `text` is a plain-text rendering of the same redacted data, for pasting into an issue.

### Classification object

Returned in `capture.connection` and `report.radios[].connection`:

```json
{"code": "BLE_PAIRING_REQUIRED", "severity": "error", "title": "Bluetooth pairing or bonding problem",
 "guidance": "…", "detail": "<redacted error text>", "sources": ["…"]}
```

## Finding and classification codes

`GET /api/diagnostics/codes` is the authoritative list; guidance text is in the catalogue (`internal/diagnostics/rules.go`, `classify.go`, `environment.go`).

| Code | Severity | Title |
|---|---|---|
| `BLE_ADAPTER_UNAVAILABLE` | error | Bluetooth adapter missing or off |
| `BLE_DISCONNECTED` | warning | Bluetooth link lost during use |
| `BLE_GATT_CHARACTERISTIC_MISSING` | error | Radio GATT characteristic not found |
| `BLE_GATT_PROFILE_MISMATCH` | error | Radio GATT profile does not match |
| `BLE_GATT_SERVICE_MISSING` | error | Radio GATT service not found |
| `BLE_LINK_PROTOCOL` | error | Bluetooth link closed after a protocol bound was exceeded |
| `BLE_MTU` | error | Bluetooth MTU problem |
| `BLE_NOTIFY_FAILED` | error | Could not subscribe to radio notifications |
| `BLE_PAIRING_REQUIRED` | error | Bluetooth pairing or bonding problem |
| `BLE_SCAN_BUSY` | information | A Bluetooth scan is already running |
| `BLE_TIMEOUT` | warning | Bluetooth operation timed out |
| `BLE_UNSUPPORTED_OS` | information | Native Bluetooth not supported on this operating system |
| `BOOT_LOOP` | error | Repeated restarts (boot loop) |
| `CONN_CANCELLED` | information | Cancelled |
| `CONN_CLOSED` | warning | Connection closed |
| `CONN_NO_RESPONSE` | error | No response from the radio firmware |
| `CONN_PORT_ACCESS_DENIED` | error | No permission to open the serial port |
| `CONN_PORT_DISAPPEARED` | error | Serial device disconnected |
| `CONN_PORT_IN_USE` | error | Serial port in use |
| `CONN_PORT_NOT_FOUND` | error | Serial port not found |
| `CONN_PORT_RESERVED` | warning | Port reserved by another radio in MeshBridge |
| `CONN_TIMEOUT` | warning | Connection attempt timed out |
| `CONN_UNCLASSIFIED` | warning | Unrecognised connection error |
| `ENV_BLUETOOTH_ADAPTER_PROBLEM` | error | Bluetooth adapter reports a problem |
| `ENV_BLUETOOTH_NO_ADAPTER` | warning | No Bluetooth adapter found |
| `ENV_BLUETOOTH_UNSUPPORTED` | information | Native Bluetooth not available on this OS |
| `ENV_NO_SERIAL_ADAPTERS` | information | No USB serial adapters found |
| `ENV_SERIAL_DEVICE_DISABLED` | warning | USB serial adapter disabled |
| `ENV_SERIAL_DEVICE_PROBLEM` | error | USB serial adapter reports a problem |
| `ENV_SERIAL_DRIVER_MISSING` | error | USB serial adapter has no driver |
| `ENV_SERIAL_PERMISSION` | error | No permission for the serial device |
| `ESP_ABORT` | critical | Firmware called abort() |
| `ESP_ASSERT` | critical | Assertion failed |
| `ESP_BACKTRACE` | information | Crash backtrace captured |
| `ESP_BOOT_CHIP_MISMATCH` | critical | Firmware built for a different chip |
| `ESP_BOOT_CHIP_REVISION` | critical | Firmware requires another chip revision |
| `ESP_BOOT_DOWNLOAD_MODE` | warning | Started in firmware download mode |
| `ESP_BOOT_IMAGE_CHECKSUM` | error | Application image checksum failed |
| `ESP_BOOT_IMAGE_HASH` | error | Application image hash failed |
| `ESP_BOOT_IMAGE_INVALID` | critical | No valid application image |
| `ESP_BOOT_NO_APP` | critical | No bootable application partition |
| `ESP_BOOT_OTADATA_INVALID` | warning | OTA data partition invalid |
| `ESP_BOOT_PARTITION_TABLE` | critical | Partition table invalid |
| `ESP_BOOT_UNSUPPORTED_MODE` | warning | Unsupported boot mode selected |
| `ESP_BROWNOUT` | error | Brownout detector triggered |
| `ESP_HEAP_CORRUPTION` | critical | Heap corruption detected |
| `ESP_INTERRUPT_WATCHDOG` | critical | Interrupt watchdog timeout |
| `ESP_PANIC` | critical | Firmware crashed (CPU exception) |
| `ESP_RESET_BROWNOUT` | error | Brownout reset |
| `ESP_RESET_DEEP_SLEEP` | information | Wake from deep sleep |
| `ESP_RESET_GLITCH` | warning | Power glitch reset |
| `ESP_RESET_OTHER` | information | Other reset reason |
| `ESP_RESET_POWER_ON` | information | Power-on reset |
| `ESP_RESET_SOFTWARE` | information | Software reset |
| `ESP_RESET_USB` | information | Reset requested over USB |
| `ESP_RESET_WATCHDOG` | warning | Watchdog reset |
| `ESP_ROM_FLASH_READ_ERROR` | critical | ROM could not read the bootloader from flash |
| `ESP_STACK_OVERFLOW` | critical | Task stack overflow |
| `ESP_STACK_SMASHING` | critical | Stack smashing detected |
| `ESP_TASK_WATCHDOG` | error | Task watchdog triggered |
| `MC_RADIO_INIT_FAILED` | critical | MeshCore radio initialisation failed |
| `MT_CRITICAL_BROWNOUT` | error | Meshtastic critical error 9 (BROWNOUT) |
| `MT_CRITICAL_FLASH_CORRUPTION_RECOVERABLE` | warning | Meshtastic critical error 12 (FLASH_CORRUPTION_RECOVERABLE) |
| `MT_CRITICAL_FLASH_CORRUPTION_UNRECOVERABLE` | critical | Meshtastic critical error 13 (FLASH_CORRUPTION_UNRECOVERABLE) |
| `MT_CRITICAL_INVALID_RADIO_SETTING` | error | Meshtastic critical error 7 (INVALID_RADIO_SETTING) |
| `MT_CRITICAL_NONE` | information | Meshtastic critical error 0 (NONE) |
| `MT_CRITICAL_NO_AXP192` | error | Meshtastic critical error 6 (NO_AXP192) |
| `MT_CRITICAL_NO_RADIO` | critical | Meshtastic critical error 3 (NO_RADIO) |
| `MT_CRITICAL_RADIO_SPI_BUG` | error | Meshtastic critical error 11 (RADIO_SPI_BUG) |
| `MT_CRITICAL_SLEEP_ENTER_WAIT` | warning | Meshtastic critical error 2 (SLEEP_ENTER_WAIT) |
| `MT_CRITICAL_SX1262_FAILURE` | error | Meshtastic critical error 10 (SX1262_FAILURE) |
| `MT_CRITICAL_TRANSMIT_FAILED` | error | Meshtastic critical error 8 (TRANSMIT_FAILED) |
| `MT_CRITICAL_TX_WATCHDOG` | error | Meshtastic critical error 1 (TX_WATCHDOG) |
| `MT_CRITICAL_UBLOX_UNIT_FAILED` | warning | Meshtastic critical error 5 (UBLOX_UNIT_FAILED) |
| `MT_CRITICAL_UNKNOWN` | warning | Meshtastic critical error with an unknown code |
| `MT_CRITICAL_UNSPECIFIED` | warning | Meshtastic critical error 4 (UNSPECIFIED) |
| `MT_DISPLAY_NOT_DETECTED` | warning | Display not detected |
| `MT_FLASH_SAVE_FAILED` | warning | Saving settings to flash failed |
| `MT_RADIO_INIT_FAILED` | error | LoRa radio initialisation failed |
| `MT_RADIO_INIT_OK` | information | Radio initialised |
| `MT_RADIO_PROBE_MISS` | information | Radio type not found during probe |
| `MT_RADIO_TX_STUCK` | error | Radio transmit did not complete |
| `MT_REGION_CHIP_MISMATCH` | warning | Region needs a 2.4 GHz radio |
| `MT_REGION_UNSET` | warning | LoRa region not set |
| `NOTHING_RECOGNISED` | information | No known messages found |
| `NO_DATA` | information | No data |
| `SERIAL_MESHTASTIC_API` | information | Meshtastic serial API traffic |
| `SERIAL_UNREADABLE` | warning | Output is mostly unreadable |

## Source URLs

- ESP-IDF v4.4.7: `https://github.com/espressif/esp-idf/tree/v4.4.7` (files above under `components/` and `docs/en/api-guides/fatal-errors.rst`)
- Arduino-ESP32 2.0.17: `https://github.com/espressif/arduino-esp32/blob/2.0.17/tools/sdk/versions.txt`
- PlatformIO espressif32: `https://github.com/platformio/platform-espressif32/blob/v6.13.0/platform.json`
- esptool v4.8.1: `https://github.com/espressif/esptool/tree/v4.8.1` (`docs/en/advanced-topics/boot-mode-selection.rst`, `docs/en/troubleshooting.rst`, `esptool/reset.py`, `esptool/loader.py`)
- Meshtastic firmware: `https://github.com/meshtastic/firmware/tree/54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb`
- Meshtastic protobufs: vendored, `third_party/meshtastic-protobufs/PROVENANCE`
- MeshCore: `https://github.com/meshcore-dev/MeshCore/tree/a2921870ce519bc05db29e1a8aa6d717ba19624c`
- RadioLib: `https://github.com/jgromes/RadioLib/blob/7.8.1/src/TypeDef.h`, `…/7.6.0/src/TypeDef.h`
- Linux v6.12: `https://github.com/torvalds/linux/tree/v6.12` (`drivers/tty/tty_port.c`, `drivers/usb/serial/{cp210x.c,ch341.c,ftdi_sio_ids.h}`)
- WCH CH343 driver: `https://github.com/WCHSoftGroup/ch343ser_linux/blob/b5515b91110f30b8c1a7423674c2dc88f1069a29/driver/ch343.c`
- Espressif USB IDs: `https://github.com/espressif/usb-pids/blob/926b9bdc372b06855ec820acd7ac71f5e1b1f77b/allocated-pids.txt`
- winrt-go: module cache, `windows/devices/bluetooth/bluetootherror.go`
- Microsoft: `https://learn.microsoft.com/windows/win32/api/winbase/ns-winbase-dcb`, `https://learn.microsoft.com/windows/win32/debug/system-error-codes`, `https://learn.microsoft.com/windows/win32/cimwin32prov/win32-pnpentity`, `https://learn.microsoft.com/uwp/api/windows.devices.bluetooth.bluetootherror`

## Tests

- `internal/diagnostics`:
  - `decode_test.go`: a table test for every decoder code, panic, abort/assert chain, boot loop, garbage, Meshtastic frames, partial lines, control bytes, and the input and output bounds.
  - `redact_test.go`: every class, both modes, literals, idempotency.
  - `classify_test.go`: real transport errors from `OpenNativeBLE` with a fake backend, real `OpenSerial` of a missing port, every errno entry, message and event classification.
  - `capture_test.go`, `environment_test.go`: CIM fixture, bridge table, Linux permission finding, Bluetooth probe states, and the real read-only OS query.
  - `report_test.go`: redaction by default, opt-in, size bound.
- `internal/radios/diagnostics_test.go`: capture decodes and never writes, ownership refusal, reservation during capture, validation, open failure, cancel, report redaction, busy radio.
- `internal/webapp/diagnostics_routes_test.go`: auth, bounds, unknown fields, method, decode, capture of a missing port, environment and report.
- Fuzz targets: `FuzzDecode`, `FuzzRedact`, `FuzzClassifyMessage`, `FuzzParsePnP`.
