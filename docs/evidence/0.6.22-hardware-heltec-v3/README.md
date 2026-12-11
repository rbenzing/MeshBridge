# Hardware evidence: Heltec V3, Meshtastic 2.7.26 (2026-12-11)

Operator-attended session on the development PC. Coordinator-run; **not yet independently reviewed**, so no gate status changed.

## Environment
- Board: Heltec V3 (`HELTEC_V3` as reported by the firmware), USB bridge Silicon Labs CP2102 (USB `10C4:EA60`), Windows 11 Pro 10.0.26300, Silicon Labs CP210x Universal Windows Driver installed by the operator.
- Firmware reported: `2.7.26.54e0d8d` — the exact pinned build in docs/MESHTASTIC-PROTOBUFS.md. Region US, preset LONG_FAST, role CLIENT, Bluetooth enabled with random-PIN pairing.
- MeshBridge console built from `main` at `bd0d2eb` with Go 1.27.5 (`GOTOOLCHAIN=local`); driven through its HTTP API by the scripts in this folder (Python 3.14 with the standard library only), each run in an isolated, empty APPDATA directory.
- Identifiers (node number, Bluetooth address and name, keys, PINs, positions, channel keys) were kept out of this folder; raw logs stayed in local scratch space.

## Results
| # | Check | Script | Result |
|---|---|---|---|
| 1 | Driver missing: device present with `CM_PROB_FAILED_INSTALL`, no COM port | PnP query | observed |
| 2 | After driver install: enumerates as a CP210x COM port, status OK | PnP query | PASS |
| 3 | Read-only identify over USB serial: want_config, 35 config records, firmware/model read, typed reads of config.lora/device/bluetooth/power/security, no unknown fields | `identify.py` | PASS |
| 4 | Reconnect after the operator unplugged and replugged the radio | `hwtest.py` | PASS (35 records) |
| 5 | Direct (non-rebooting) write: display `auto_screen_carousel_secs` 0→30→0, server plan `direct`, each step verified by readback | `hwtest.py` | PASS |
| 6 | Channel write: private AES-256 SECONDARY test channel in the first DISABLED slot, verified by readback | `hwtest.py` | PASS |
| 7 | One broadcast text on the test channel: accepted, reported `submitted to transport` (no other node on the channel, so no delivery confirmation is possible) | `hwtest.py` | PASS |
| 8 | Test slot restored to DISABLED with its original name and key, verified by readback | `hwtest.py` | PASS |
| 9 | Bluetooth pairing in Windows Settings with the PIN shown on the radio (operator) | manual | PASS |
| 10 | Native BLE scan finds exactly this radio (selected by node-id suffix, others ignored), `ble-native` connect, 35 config records in 7.7–10.8 s, link stable 20 s idle, disconnect 0.0–0.1 s | `bletest.py` | PASS |
| 11 | Typed admin reads over BLE (two sections) | `bletest.py` | FAIL in the first runs, PASS 8/8 after the cause below expired |

## Defect found: Meshtastic API client never sends ToRadio.disconnect
Symptom: over BLE, `GET meshtastic/section` returned "local admin response timed out" within 15 minutes of an earlier MeshBridge USB session, while the same read over USB worked.

Cause, confirmed from the radio's own debug log (captured read-only on the serial port with DTR/RTS held low, `capture.ps1`) and the pinned firmware source:
- The radio answered every BLE admin request within about 1 s, but the reply was taken by the firmware's serial API client: `[SerialConsole] phone downloaded packet ... requestId=...`.
- The firmware shares one to-phone queue between API clients and treats a serial client as connected for 15 minutes after its last contact (firmware 54e0d8d `src/SerialConsole.cpp:27`, `:119-121`).
- A client ends that state explicitly with `ToRadio.disconnect` (`src/mesh/PhoneAPI.cpp:190-192` → `PhoneAPI::close`, `:112`). MeshBridge's `Manager.Disconnect` closes the port without sending it.
- Rerun after the 15-minute window: both BLE admin reads PASS.

Fix assigned to the Meshtastic engineer (0.8 ticket): send `ToRadio.disconnect` once, best-effort and bounded, on every deliberate Meshtastic session end; simulator models PhoneAPI close; admin timeout message mentions that another client may be attached.

### Fix verified on hardware
`main` at `b21d080` (Meshtastic 0.8 merge, which sends `ToRadio.disconnect` on every deliberate session end): a USB serial session (connect, five typed section reads, disconnect; ended 15:22:11 local) followed **immediately** by `bletest.py`: native scan, `ble-native` connect, 35 config records in 11.7 s, **both typed admin reads over BLE PASS**, link stable, disconnect 0.4 s. 8/8. Before the fix the same sequence failed for up to 15 minutes.

## Other observations
- Force-terminating the console leaves its `*.lock` directories; the next start refuses ("another instance or stale lock") until they are removed by hand. To be fixed (stale-lock detection).
- In one run with the serial log capture open at the same time, the final `POST /api/disconnect` lost its HTTP connection while the process stayed alive. Not reproduced in two clean runs (disconnect 0.0–0.1 s). Recorded as unexplained.
- Firmware log lines "Unknown module config type 14/15/16" during config download are firmware-side and do not affect MeshBridge (all 35 records parsed, `unknownFields: false`).

## Not covered yet
MeshCore hardware (no MeshCore radio attached), two-radio over-the-air delivery, long-duration stability, reboot-requiring writes on hardware, and remote administration.
