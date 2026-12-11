# Firmware manager (radio-administration, 0.8)

Package `internal/firmware` validates an operator-supplied firmware release against the exact connected board and writes it. It never downloads firmware, never runs automatically and never guesses a target. Serial line control lives in `internal/transport/serial_control*.go`.

> **Status: code complete against simulators; real-hardware flashing is unverified.** Every job in the test suite runs against `internal/firmware/firmwaresim` (a ROM-loader simulator and a fake UF2 volume). No radio has been flashed by MeshBridge. Hardware tests on dedicated spare boards, with the operator present, are still required before the `radio-administration` gate can pass.

## 1. Research note

All facts below are pinned. "file:line" refers to the pinned commit. Upstream sources were read on 2026-12-11.

| Source | Pin |
|---|---|
| esptool | tag v5.7.0, commit `9873d4ea12a887fdbe9e769b43c5a121401ba3c4` |
| esp-pylib (esptool's reset sequences) | tag v1.2.1, commit `53dda09223aeeb97d4db8cec615609386114215b` |
| ESP-IDF | tag v4.4.7, commit `0ae6ac430a6b9bce7f2e3ac7e2de3a8654d6b442` (the IDF of arduino-esp32 2.0.17) |
| arduino-esp32 | tag 2.0.17, commit `5e19e086c43d0fa5e5a596497ff8f11a0a43f6c2` |
| platform-espressif32 | tag v6.11.0, commit `74f1c108826a41dd999bf0bb1df61cd0f3998c33` |
| Meshtastic firmware | tag v2.7.26.54e0d8d, commit `54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb` |
| Meshtastic protobufs | tag v2.7.26, commit `da60cee584c6dc1efbb4a3809b98666505179b85` (vendored in `third_party/meshtastic-protobufs`) |
| MeshCore | tag companion-v1.19.0, commit `a2921870ce519bc05db29e1a8aa6d717ba19624c` (see `third_party/meshcore/PROVENANCE`) |
| microsoft/uf2 | commit `70fdee51cf15a487526e88ada2d52346596f80af` |
| Adafruit_nRF52_Bootloader | tag 0.11.0, commit `c67f0bcf0fa8e841426335b1bbde91cda6ca1f50` |
| Adafruit_nRF52_Arduino | tag 1.7.0, commit `ba4ad90d7e90c2ad5d4c98c10539f1f77fafa6ab` |
| pico-bootrom-rp2040 | tag b2, commit `ef22cd8ede5bc007f81d7f2416b48db90f313434` |

### 1.1 Meshtastic v2.7.26 release artifacts

- The GitHub release `v2.7.26.54e0d8d` (published 2026-06-24, not a prerelease) has one ZIP per architecture (`firmware-esp32s3-2.7.26.54e0d8d.zip`, `firmware-nrf52840-…zip`, `firmware-rp2040-…zip`, …), `debug-elfs-*.zip`, and a release index `firmware-2.7.26.54e0d8d.json` that lists `{board, platform}` pairs only (observed from the GitHub release API).
- ESP32 targets: `bin/build-esp32.sh` lines 23-41 copy `firmware-<env>-<ver>.factory.bin` (full image), `firmware-<env>-<ver>.bin` (update image), `littlefs-<env>-<ver>.bin` (file system), `device-install.*`, `device-update.*` and `firmware-<env>-<ver>.mt.json`. The factory image is esptool `merge_bin` of the extra images plus the application at 0x10000 (`extra_scripts/esp32_extra.py` lines 22-68). The extra images are the bootloader at 0x1000 on ESP32/ESP32-S2 or 0x0 otherwise, the partition table at 0x8000 and `boot_app0.bin` (OTA data) at 0xE000 (arduino-esp32 2.0.17 `tools/platformio-build.py` lines 209-215). Gaps are filled with 0xFF, so the factory image also overwrites NVS (0x9000-0xE000).
- Heltec V3 (`heltec-v3`): `variants/esp32s3/heltec_v3/platformio.ini` sets `custom_meshtastic_hw_model = 43` and `board_build.partitions = default_8MB.csv`. That table (arduino-esp32 2.0.17 `tools/partitions/default_8MB.csv` lines 2-7) is nvs 0x9000/0x5000, otadata 0xE000/0x2000, app0 (ota_0) 0x10000/0x330000, app1 (ota_1) 0x340000/0x330000, spiffs 0x670000/0x180000, coredump 0x7F0000/0x10000.
- `.mt.json` (`bin/platformio-custom.py` lines 48-198): `version`, `build_epoch`, `platformioTarget`, `mcu`, `repo`, `files[]` with `name`, `md5`, `bytes` and `part_name` ("app0" for the update image, "spiffs" for LittleFS), `part[]` (partition table with hex-string offsets, `extra_scripts/esp32_pre.py` lines 25-70), `hwModel`, `hwModelSlug`, `architecture`, `partitionScheme`, `requiresDfu` and display metadata. The heltec-v3 file in the release (vendored as `internal/firmware/testdata/firmware-heltec-v3-2.7.26.54e0d8d.mt.json`, see `testdata/PROVENANCE`) also lists `mt-esp32s3-ota.bin` with `part_name` "app1" (the unified OTA loader).
- Upstream installation: `bin/device-update.sh` writes the update image at 0x10000 (line 9 and line 94); `bin/device-install.sh` runs `erase-flash`, writes the factory image at 0x0, the OTA loader at the ota_1 offset and LittleFS (lines 118-160; it reads the spiffs offset from `.mt.json` but writes at its default `OFFSET` 0x300000, line 11 and 159).
- nRF52840 targets: per-board `.uf2` (family 0xADA52840, `extra_scripts/nrf52_extra.py` line 20), `.hex`, `-ota.zip` (BLE DFU) and `.mt.json` with `requiresDfu: true` (`bin/platformio-custom.py` lines 186-188). The `rak4631` UF2 in the release has 2966 blocks, flags 0x2000, payload 256, addresses 0x26000-0xDF600 (observed).
- Integrity: upstream publishes **MD5 only**, inside `.mt.json`. There are no SHA-256 files and no signatures. GitHub's release API shows a SHA-256 `digest` per asset; that is computed by GitHub at upload, not published by the project.
- Where settings live: ESP32 uses LittleFS on the `spiffs` partition (`src/FSCommon.h` lines 34-38); config, channels and the node database are protobuf files in it (`src/mesh/NodeDB.cpp` lines 1241-1414). NVS holds SSL keys, persistent variables and BLE pairings (`src/mesh/NodeDB.cpp` lines 542-543). nRF52 uses InternalFS (`src/FSCommon.h` lines 43-47), RP2040 LittleFS (lines 25-29).

### 1.2 MeshCore companion-v1.19.0 release artifacts

- The release (361 assets) names files `<env>-v1.19.0-a292187` plus an extension (`build.sh` line 147). For ESP32 environments `build.sh` lines 158-162 copy `firmware.bin` (the application, written at 0x10000) and `firmware-merged.bin` (named `-merged.bin`: bootloader, partition table, boot_app0 and application from offset 0, `merge-bin.py` lines 14-38). For nRF52 environments lines 165-170 copy a `.uf2` (family 0xADA52840, `create-uf2.py` lines 13-21) and a DFU `.zip`; for RP2040 lines 178-181 copy `.bin` and `.uf2`.
- Example: `Heltec_v3_companion_radio_usb-v1.19.0-a292187.bin` (666224 bytes) and `…-merged.bin` (731760 bytes = 0x10000 + 666224).
- Heltec V3 MeshCore builds use board `esp32-s3-devkitc-1` (`variants/heltec_v3/platformio.ini` line 3), whose PlatformIO definition selects `default_8MB.csv` (platform-espressif32 v6.11.0 `boards/esp32-s3-devkitc-1.json` line 5); MeshCore pins `platformio/espressif32@6.11.0` (`platformio.ini` line 59), which uses arduino-esp32 2.0.17 (`platform.json` lines 81-86). So the layout matches Meshtastic's heltec-v3 table above.
- There is no upstream manifest, no checksum file and no signature. The GitHub release API `digest` is GitHub-computed.
- Where data lives: the ESP32 companion stores its data store in SPIFFS (`examples/companion_radio/main.cpp` lines 109-111), i.e. the `spiffs` partition; nRF52 uses InternalFS (lines 92-103) and RP2040 LittleFS (lines 106-108).
- Upstream tool: the MeshCore Flasher at https://meshcore.io/flasher (`README.md` lines 52-58).

### 1.3 ESP ROM serial loader (ESP32 and ESP32-S3)

- Framing: SLIP (`serial-protocol.rst` lines 28-30). Request `0x00, op, u16 size, u32 checksum, data`; response `0x01, op, u16 size, u32 value, data` (lines 42-77). The ROM's data ends with four status bytes, the first two meaningful (lines 100-114); error codes lines 119-167. Read until the response opcode matches (line 177).
- Opcodes (`esptool/loader.py` lines 290-337): FLASH_BEGIN 0x02, FLASH_DATA 0x03, FLASH_END 0x04, SYNC 0x08, WRITE_REG 0x09, READ_REG 0x0A, SPI_SET_PARAMS 0x0B, SPI_ATTACH 0x0D, READ_FLASH_SLOW 0x0E (ROM only), CHANGE_BAUDRATE 0x0F, FLASH_DEFL_* 0x10-0x12, SPI_FLASH_MD5 0x13, GET_SECURITY_INFO 0x14 (ESP32-S2 and later). ERASE_FLASH 0xD0 and ERASE_REGION 0xD1 are stub-only.
- SYNC payload `07 07 12 20` + 32 × 0x55 (`serial-protocol.rst` table, `loader.py` lines 708-722); the ROM answers with a non-zero value, a stub with 0. The ROM always starts at 115200 baud (`serial-protocol.rst` line 368).
- Checksum: 0xEF XORed with each byte of the data block, only for `*_DATA` (lines 325-346).
- FLASH_BEGIN `<erase size, blocks, block size, offset>`, plus a fifth "encrypted" word for every ROM except ESP32 (`loader.py` lines 1166-1199); the ROM erases on FLASH_BEGIN (`serial-protocol.rst` lines 421-428). ROM block size 0x400 (`loader.py` line 345); the last block is padded with 0xFF. After writing, esptool does not send FLASH_END to the ROM (it would leave the loader, `cmds.py` lines 1895-1913); it verifies with SPI_FLASH_MD5, which the ROM answers with 32 ASCII hex digits (`serial-protocol.rst` lines 451-457, `loader.py` lines 1609-1626, `cmds.py` lines 1933-1957).
- Timeouts: command 3 s, sync 0.1 s, erase 40 s/MB, MD5 8 s/MB, never below 3 s (`loader.py` lines 93-107 and 134-139).
- Compression: the ESP32 and S3 ROMs accept FLASH_DEFL_*, but esptool only compresses by default when its stub is running (`cmds.py` lines 1382-1386). MeshBridge never uploads the stub (no binary blobs) and sends uncompressed ROM writes, the esptool default for `--no-stub`. Trade-off: 1 KiB blocks at 115200 baud are roughly 10 KB/s, so a 2 MB application takes 3-4 minutes; plans may select 230400, 460800 or 921600 baud through CHANGE_BAUDRATE (second word 0 for the ROM, `loader.py` lines 1629-1639).
- Chip detection: GET_SECURITY_INFO first, else READ_REG of 0x40001000 (`loader.py` lines 913-963, `cmds.py` lines 163-216). ESP32: magic 0x00F01D83, image chip ID 0, bootloader at 0x1000 (`targets/esp32.py` lines 17-28, 106). ESP32-S3: chip ID 9, bootloader at 0x0 (`targets/esp32s3.py` lines 16-17, 44). Security info layout: u32 flags, u8 flash_crypt_cnt, 7 key purposes, u32 chip ID, u32 API version; flags bit 0 SECURE_BOOT_EN, bit 2 SECURE_DOWNLOAD_ENABLE (`loader.py` lines 1252-1325). ESP32 security from eFuses: FLASH_CRYPT_CNT bits 20-26 at 0x3FF5A000 (odd popcount = encryption on) and ABS_DONE_0/1 bits 4/5 at 0x3FF5A018 (`targets/esp32.py` lines 42-55, 185-198).
- Flash attach and size: SPI_ATTACH takes 8 bytes for the ROM (`loader.py` lines 1812-1826); ESP32 attaches using its eFuse SPI pad configuration (`cmds.py` lines 2088-2104, `targets/esp32.py` lines 307-319), the S3 with 0. The JEDEC ID comes from the SPI user-command registers (`loader.py` lines 1941-2074; register offsets `targets/esp32.py` lines 36-41, 67 and `targets/esp32s3.py` lines 34-40); capacity codes in `cmds.py` lines 70-106 and 686-699; IDs 0xFFFFFF, 0x000000, 0xFFFF3F mean no flash answered (`cmds.py` lines 2027-2030). SPI_SET_PARAMS values `0, size, 64 KiB, 4 KiB, 256, 0xFFFF` (`loader.py` lines 1910-1939). Above 16 MB the ROM lacks 32-bit addressing (`cmds.py` lines 2244-2254).
- READ_FLASH_SLOW: `<offset, length ≤ 64>`, 64 data bytes returned (`targets/esp32.py` lines 398-416).
- Reset sequences (esp-pylib `serial_reset.py`): asserted DTR/RTS drive the pin low (lines 25-35); each RTS write re-applies DTR (lines 111-123); classic: DTR off, RTS on, 0.1 s, DTR on, RTS off, delay, DTR off (lines 296-329), with delays alternating 0.05 s and 0.55 s (`loader.py` lines 823-855); USB-Serial-JTAG sequence lines 367-391, used when the port is 303A:1001 (`constants.py` lines 19-22, `loader.py` line 838); hard reset: RTS on 0.1 s, then off (lines 394-442). Up to seven connection attempts with five SYNCs each (`loader.py` lines 116, 778-786). On ESP32-S3 over USB-Serial-JTAG esptool disables the RTC and super watchdogs after connecting (`targets/esp32s3.py` lines 313-335) and clears the force-download bit before resetting (lines 347-358).
- ESP32-C3 and C6: not supported. Their ROMs report chip IDs through GET_SECURITY_INFO and MeshBridge refuses any chip other than ESP32 and ESP32-S3 with `chip-unsupported`.

### 1.4 ESP image header

`firmware-image-format.rst` lines 63-75 (8-byte header: 0xE9, segment count, SPI mode, flash size in the high nibble of byte 3), lines 101-119 (16-byte extended header; chip ID at bytes 4-5, hash-appended flag at byte 15), lines 124-141 (segments, padding, 0xEF-seeded XOR checksum, optional SHA-256). Flash size codes: 0-4 = 1-16 MB, plus 5-7 = 32-128 MB on the S3 (lines 71 and 1, and `targets/esp32.py` lines 88-97). At most 16 segments (`bin_image.py` lines 258-263). esptool rewrites header bytes 2-3 when writing a bootloader at its offset (`firmware-image-format.rst` lines 83-85); MeshBridge never modifies images.

### 1.5 Partition table and OTA data

ESP-IDF v4.4.7: binary table at 0x8000, at most 0xC00 bytes of 32-byte entries `<magic AA 50, type, subtype, offset, size, name[16], flags>`, an MD5 entry `EB EB` + 14 × 0xFF + MD5, and an all-0xFF terminator (`components/partition_table/gen_esp32part.py` lines 24-38, 57-74, 283-309, 319, 442-455). OTA data: two 32-byte `esp_ota_select_entry_t {ota_seq, seq_label[20], ota_state, crc}` at the start of the two otadata sectors (`components/bootloader_support/include/esp_flash_partitions.h` lines 48-65). An entry is valid when `ota_seq` is not 0xFFFFFFFF, the state is not INVALID (3) or ABORTED (4) and `crc = crc32_le(0xFFFFFFFF, ota_seq)` (`bootloader_common_loader.c` lines 40-63); the larger valid `ota_seq` wins (lines 102-124); with no valid entry the bootloader boots `factory` or else `ota_0`; otherwise slot `(ota_seq - 1) % app_count` (`bootloader_utility.c` lines 327-415). The CRC matches Go's `crc32.Update(0xFFFFFFFF, IEEE, …)`, checked against arduino-esp32 2.0.17 `boot_app0.bin` (ota_seq 1, crc 0x4743989A) in `parse_test.go`.

### 1.6 UF2 and bootloader volumes (nRF52840, RP2040)

- UF2 (microsoft/uf2 `README.md` lines 32-47): 512-byte blocks, magics 0x0A324655 / 0x9E5D5157 / 0x0AB16F30, flags, target address, payload size (≤ 476), block number and count, family ID at offset 28. Flags lines 69-78; family semantics lines 82-95 (a bootloader ignores blocks of other families); 4-byte alignment line 145. Families (`utils/uf2families.json`): nRF52840 0xADA52840 (line 188), RP2040 0xE48BFF56 (line 268). RP2350 families (0xE48BFF57-5A) are not supported.
- `INFO_UF2.TXT` identifies a UF2 bootloader; its `Board-ID:` line is machine-readable (`README.md` lines 186-211). Adafruit's nRF52 bootloader writes `UF2 Bootloader <ver>`, `Model:`, `Board-ID:`, `Date:` (`src/usb/uf2/ghostfat.c` lines 127-131); a double reset within 500 ms enters it on nRF52840 (`README.md` line 47). The RP2040 boot ROM reports `UF2 Bootloader v3.0`, `Model: Raspberry Pi RP2`, `Board-ID: RPI-RP2` (`bootrom/info_uf2.txt` lines 1-3) for every RP2040 board.
- Application region example: Adafruit nRF52840 S140 v6 linker script places the application at 0x26000-0xED000 (Adafruit_nRF52_Arduino 1.7.0 `cores/nRF5/linker/nrf52840_s140_v6.ld` line 8); InternalFS lives above it.

### 1.7 What each method preserves or destroys

| Method | Writes | Preserves | Destroys |
|---|---|---|---|
| ESP update (MeshBridge `update`, upstream `device-update`) | application partition app0 at 0x10000 | bootloader, partition table, NVS, OTA data, app1, file system (Meshtastic config/channels/node DB/keys; MeshCore data store) | the previous application |
| ESP full install (MeshBridge `full-install`) | factory image from 0x0 (bootloader, partition table, NVS gap filled with 0xFF, OTA data, app0), plus the OTA loader and file system images if the manifest has them | regions no file covers keep old bytes (for Meshtastic heltec-v3 only `coredump`) | NVS (Wi-Fi, BLE bonds, SSL keys); with a file-system image: all Meshtastic settings, channels, keys and node DB |
| Upstream `device-install` | `erase-flash`, then the same files | nothing | the entire flash |
| UF2 copy | only the blocks in the file (MeshBridge requires them inside the declared application region) | bootloader, SoftDevice, InternalFS/LittleFS outside the image | the previous application |

## 2. Manifest format

A manifest is UTF-8 JSON, at most 64 KiB, one object, no unknown or duplicate keys, no trailing data, nesting at most 16 levels. Numbers are decimal integers.

```json
{
  "format": "meshbridge.firmware-manifest/1",
  "project": "meshtastic",
  "version": "2.7.26.54e0d8d",
  "target": {
    "board": "heltec-v3",
    "chip": "esp32s3",
    "minFlashBytes": 8388608,
    "identity": {"hardwareModel": 43, "platformioEnv": "heltec-v3"},
    "partitions": [
      {"name": "nvs", "type": "data", "subtype": "nvs", "offset": 36864, "size": 20480},
      {"name": "otadata", "type": "data", "subtype": "ota", "offset": 57344, "size": 8192},
      {"name": "app0", "type": "app", "subtype": "ota_0", "offset": 65536, "size": 3342336},
      {"name": "app1", "type": "app", "subtype": "ota_1", "offset": 3407872, "size": 3342336},
      {"name": "spiffs", "type": "data", "subtype": "spiffs", "offset": 6750208, "size": 1572864},
      {"name": "coredump", "type": "data", "subtype": "coredump", "offset": 8323072, "size": 65536}
    ]
  },
  "files": [
    {"name": "firmware-heltec-v3-2.7.26.54e0d8d.bin", "role": "app", "offset": 65536, "size": 2109248, "sha256": "<64 lowercase hex>"},
    {"name": "firmware-heltec-v3-2.7.26.54e0d8d.factory.bin", "role": "factory", "offset": 0, "size": 2174784, "sha256": "<64 lowercase hex>"}
  ],
  "source": {"url": "https://github.com/meshtastic/firmware/releases/tag/v2.7.26.54e0d8d", "release": "v2.7.26.54e0d8d"}
}
```

A MeshCore Heltec V3 manifest uses `"project": "meshcore"`, `"identity": {"model": "Heltec V3"}` (the manufacturer string the companion reports, `variants/heltec_v3/HeltecV3Board.h` line 69), the same partition table, the `.bin` as `app` at 65536 and the `-merged.bin` as `factory` at 0. Its `sha256` values must come from files the operator has; MeshCore publishes none.

### Manifest rules

- `format` is exact; `project` is `meshtastic` or `meshcore`; `version` 1-64 of `[0-9A-Za-z._+-]`; `target.board` 1-64 of `[0-9A-Za-z._-]`.
- `target.chip` is `esp32`, `esp32s3`, `nrf52840` or `rp2040`; any other value is `chip-unsupported`.
- Identity: Meshtastic needs `hardwareModel` > 0 and `platformioEnv`, and forbids `model`; MeshCore needs `model` (1-40 printable characters) and forbids the others.
- Files: 1-8, plain unique names (no separators), one file per role, `sha256` 64 lowercase hex, positive size. Every file's SHA-256 is checked when it is loaded and again when the job starts.
- ESP targets: `minFlashBytes` a power of two, 1-128 MiB; 1-95 partitions with unique names, known type/subtype, app partitions 64 KiB aligned, data 4 KiB aligned, after 0x9000, non-overlapping, inside `minFlashBytes`; file offsets 4 KiB aligned. Roles: `app` and `ota-loader` start at an application partition and fit it; `filesystem` starts at a spiffs/fat partition and fits it; `factory` is at offset 0. An `app` or `factory` file is required; `filesystem` and `ota-loader` require a `factory`.
- UF2 targets: no `minFlashBytes`/`partitions`; `uf2.familyId` equal to the chip's family, `uf2.boardId` (the expected INFO_UF2 `Board-ID`), `appStart < appEnd`; exactly one `uf2-app` file at offset 0 with a size that is a multiple of 512 (≤ 32 MiB).
- `source.url` must be `https://` (≤ 512 characters) and `source.release` non-empty. They are provenance text; nothing is fetched.

### Signatures

Optional detached Ed25519 signature (RFC 8032) over `"meshbridge.firmware-manifest/1\n"` followed by `Manifest.Canonical()` (compact JSON in field order, empty optional fields omitted, no HTML escaping). Signature file: `{"format":"meshbridge.firmware-signature/1","algorithm":"ed25519","keyId":"<32 hex>","signature":"<base64>"}`. Trusted key file: `{"format":"meshbridge.firmware-key/1","name":"<label>","publicKey":"<base64 of 32 bytes>"}`; the key ID is the first 16 bytes of SHA-256 of the public key. Without a signature the plan says `integrity-checked-only`: the hashes prove the files match the manifest, not who produced it. A present but bad signature, or one from an unknown key, is refused (never downgraded). `SignManifest` exists for operator tooling; MeshBridge never holds private keys. Persisting imported keys is the integrator's job (see §6).

### Importing Meshtastic `.mt.json`

`ImportMeshtastic` maps: `version` → `version`; `platformioTarget` → `target.board` and `identity.platformioEnv`; `hwModel` → `identity.hardwareModel` (required); `mcu` → `chip`; `part` (hex strings, no flags) → `partitions`; `partitionScheme` (e.g. "8MB") → `minFlashBytes` (otherwise the next power of two above the table). Files: `*.factory.bin` → `factory` at 0; the `firmware-<env>-<ver>.bin` with `part_name` naming an `ota_0` partition → `app`; other `part_name` app partitions → `ota-loader`; data partitions → `filesystem`; `.elf`, `.hex`, `.zip` are skipped. For UF2 chips the `.uf2` becomes `uf2-app`; `Board-ID` and the application region are not in `.mt.json` and must be supplied from the board's bootloader documentation. Each flashed file's size and MD5 are checked against `.mt.json`, then MeshBridge records the SHA-256 it computes; `source.upstreamIntegrity` states that the upstream link is MD5-based. Unknown upstream fields are ignored; duplicate keys, wrong types and more than 64 KiB are refused. MeshCore has no manifest to import.

## 3. Target validation

Three sources must agree. There is no override flag.

1. **Running firmware** (`DeviceIdentity`, captured by the hub before the radio leaves normal mode, at most 15 minutes old at plan time and again at `Start`): same project (cross-project installs are refused), firmware version present; Meshtastic `hw_model` (DeviceMetadata field 9, `mesh.proto` line 2626) equal to `hardwareModel` and `pio_env` (MyNodeInfo field 13, line 2105) present and equal to `platformioEnv`; MeshCore manufacturer name (RESP_CODE_DEVICE_INFO bytes 20-59, `MyMesh.cpp` lines 1049-1062) equal to `model`.
2. **Bootloader**: ESP chip family equal to the target; secure boot, flash encryption or secure download mode refuse; a flasher stub answering SYNC refuses; detected flash ≥ `minFlashBytes`, ≤ 16 MiB and recognised. For `update`: the device's partition table (read with READ_FLASH_SLOW) must equal the manifest's, and the boot partition derived from its OTA data must be the partition the update writes (otherwise the new application would not run). UF2: INFO_UF2.TXT must start with `UF2 Bootloader` and its `Board-ID` must equal `uf2.boardId`.
3. **Artifacts**: ESP images must parse (magic, segments, checksum, appended SHA-256), carry the target's chip ID (0 or 9) and a flash-size code no larger than `minFlashBytes`. A factory image must contain a valid bootloader at the chip's bootloader offset, a partition table at 0x8000 equal to the manifest's, and a valid application in its first application partition. UF2 files must use only family-ID blocks of the target family, be numbered consistently, not overlap and lie inside the application region.

Refusal codes are listed in `internal/firmware/refusal.go` and `manager.go`.

**Limits of the identity check.** The ESP ROM cannot identify a board; the board binding rests on the running firmware's report. MeshCore builds for one board (USB/BLE/repeater) share a model name. An RP2040 boot ROM reports `RPI-RP2` for every board. A device that cannot run its firmware cannot be identified, so MeshBridge refuses it; recover it with the upstream tools (§5).

## 4. Plan kinds and jobs

- `update` (default): writes only the `app` file into its application partition. `DataLoss` says none expected. Tests assert every erase and write stays inside app0.
- `full-install` (ESP only, `Destructive: true`): writes `factory`, then `ota-loader` and `filesystem` when present. `DataLoss` names the overwritten partitions and states that MeshBridge does not erase the whole chip.

Job phases: `starting` → `entering-bootloader` → `syncing` → `detecting-chip` → `attaching-flash` → `validating-device` (update) → `writing` → `verifying` → `resetting`; UF2: `checking-volume` → `copying` → `observing-volume`. Every device interaction has a timeout (§1.3). A failed block is never retried. Terminal states: `succeeded` (ESP: every region verified by MD5 read-back, reset issued or requested from the operator), `copied-unverified` (UF2), `failed`, `cancelled`, `refused`. `DeviceState` describes what the device probably holds; `Recovery` lists steps.

Cancellation: before the first erase the job stops at the next command boundary, resets the device back to its firmware and nothing has been written. Once a region's erase has begun the job completes that region (stopping inside it would leave it half-erased), verifies what it wrote and stops; for a one-region update this means the update finishes. Verification and reset are never cancelled. A UF2 copy stops between 32 KiB chunks and the status says the application is probably partly overwritten.

If the ROM loader never answers, automatic-reset jobs pulse the reset line so the device restarts into its previous firmware. After a refusal or cancellation before writing, the device is reset the same way (manual mode leaves the reset to the operator). After a failure during writing MeshBridge does not reset the device (it would boot an incomplete image); it stays in ROM download mode if powered.

## 5. Recovery

The ESP32/ESP32-S3 ROM loader is in mask ROM; no MeshBridge or esptool write can damage it.

1. Enter download mode by hand: hold BOOT (GPIO0), press and release RESET (EN), release BOOT.
2. Re-run the MeshBridge job with reset mode `manual`.
3. Meshtastic: the Web Flasher (https://flasher.meshtastic.org, referenced from `.github/workflows/first_time_contributor.yml` line 25) or the release archive's `device-update.sh`/`.bat` (application at 0x10000) or `device-install.sh`/`.bat` (erase and full install).
4. MeshCore: the MeshCore Flasher (https://meshcore.io/flasher), or esptool with `-merged.bin` at 0x0 / `.bin` at 0x10000.
5. esptool: `esptool --chip esp32s3 --port <port> --before no-reset write-flash <offset> <file>`.
6. UF2 boards: double-press RESET (nRF52840 Adafruit bootloader) or hold BOOTSEL while connecting (RP2040) and copy the complete UF2 again.

MeshBridge makes no claim to repair display (OLED) faults, crash loops or core-dump errors; flashing replaces firmware, it does not diagnose hardware.

## 6. Go API contract (for the integrator)

```go
// Manifests and artifacts
func ParseManifest(r io.Reader) (*Manifest, error)
func (m *Manifest) Validate() error
func (m *Manifest) Canonical() ([]byte, error)
func ImportMeshtastic(in MeshtasticImport) (*Manifest, error)
func LoadArtifacts(m *Manifest, fsys fs.FS) (*Artifacts, error)          // e.g. os.DirFS(folder)
func NewArtifacts(m *Manifest, files map[string][]byte) (*Artifacts, error)
func ParseTrustedKey(r io.Reader) (TrustedKey, error)
func MarshalTrustedKey(name string, pub ed25519.PublicKey) ([]byte, error)
func Authenticate(m *Manifest, sig []byte, keys []TrustedKey) (Authentication, error)
func SignManifest(m *Manifest, priv ed25519.PrivateKey) ([]byte, error)

// Planning (pure, no I/O)
type DeviceIdentity struct {
    Project, PlatformIOEnv, Model, FirmwareVersion, FirmwareBuild string
    HardwareModel, ProtocolVersion int
    CapturedAt time.Time
}
type PortInfo struct{ Address, USBVID, USBPID, Volume string }
type PlanRequest struct {
    Manifest *Manifest; Authentication Authentication; Artifacts *Artifacts
    Kind Kind; Identity DeviceIdentity; Port PortInfo
    Reset ResetMode; Baud int; Now time.Time; MaxIdentityAge time.Duration
}
func NewPlan(req PlanRequest) (Plan, error)
func (p Plan) Digest() string // "sha256:<hex>" of the plan's canonical JSON

// Jobs
type Port interface { Read, Write, SetDTR, SetRTS, SetBaud, Flush, Close }  // transport.ControlPort satisfies it
type Volume interface { ReadInfo() ([]byte, error); Create(string) (VolumeFile, error); InfoPresent() (bool, error) }
type DirVolume struct{ Root string }
type Endpoint struct{ Port Port; Volume Volume }
type Recorder interface{ RecordFirmwareJob(Outcome) error }
func NewManager(opts Options) *Manager
func (m *Manager) Start(plan Plan, approvedDigest string, art *Artifacts, ep Endpoint) (string, error)
func (m *Manager) Status(id string) (Status, bool)
func (m *Manager) Jobs() []Status
func (m *Manager) Cancel(id string) error
func (m *Manager) Wait(ctx context.Context, id string) (Status, error)
func (m *Manager) Close()

// Serial control (internal/transport)
func OpenSerialControl(ctx context.Context, address string, baud int) (ControlPort, error)
```

Integration sequence:

1. Hub, radio in normal mode: fill `DeviceIdentity` from the session (Meshtastic `DeviceMetadata.hw_model`, `DeviceMetadata.firmware_version`, `MyNodeInfo.pio_env`; MeshCore device-info model, firmware version, build date, version code) with `CapturedAt = now`. Never put node numbers, `device_id`, MAC addresses or keys in it.
2. Operator selects the release folder and manifest (or `.mt.json`): `ParseManifest`/`ImportMeshtastic`, `Authenticate` with the stored trusted keys, `LoadArtifacts(m, os.DirFS(folder))`.
3. `NewPlan` with the hub's port (address and USB VID/PID from `transport.Device`) or the UF2 volume root. Show the plan: `Overwrites`, `Preserves`, `DataLoss`, `NotVerified`, `Authentication`, `Writes`.
4. Approval: bind the single-use approval to `plan.Digest()`; require the typed acknowledgement for `plan.Destructive`.
5. Disconnect the radio session, keep the endpoint reserved in the hub, open `transport.OpenSerialControl(ctx, address, 115200)` (ESP) or use `firmware.DirVolume{Root: volume}` (UF2), and call `Manager.Start(plan, approvedDigest, artifacts, endpoint)`. Start re-checks the digest, the artifact hashes and identity age, and refuses a second job on the same port (`port-busy`). On success the manager owns the port and closes it at the end; on a `Start` error the caller still owns it.
6. Poll `Status(id)` (phase, bytes written, total, message, device state). `Cancel(id)` is always accepted and honoured at the next safe point. The `Recorder` receives one `Outcome` per job; a recorder error appears in `Status.RecordError`.
7. After a terminal state release the hub reservation and reconnect the radio session to confirm the reported firmware version.

The manager does not persist trusted keys, job history or approvals; the integrator's stores own those.

## 7. Explicit limits

- No real-hardware flashing has been performed. Reset timing, USB-UART bridge behaviour, CP2102 line control on Windows and actual ROM responses are verified only against the simulator, whose circuit model is a test fixture.
- Supported: ESP32 and ESP32-S3 over the ROM loader (classic DTR/RTS or USB-Serial-JTAG reset, or manual), up to 16 MiB of flash; nRF52840 and RP2040 UF2 application images. Refused: ESP32-S2/C3/C6/H2/P4 and others, RP2350, STM32, flash above 16 MiB, secure boot, flash encryption, secure download mode, CP2102C flow-control bridges in automatic reset mode (use manual), bootloader/SoftDevice UF2 updates, chip erase.
- esptool's XMC flash start-up fix and flash-chip soft reset (`cmds.py` lines 2110-2198) are not performed; ESP32 chip revision limits in the image header are not compared with the chip.
- UF2: MeshBridge cannot read the device flash; success means "copied and the volume detached".
- Linux serial control is unit-tested on a pseudo-terminal (baud, flush; modem-line ioctls are confirmed to report ENOTTY); Windows serial control is only compiled and validated for argument checks without hardware.
