package firmware

import (
	"errors"
	"fmt"
	"math/bits"
)

// Chip constants for the two ESP families MeshBridge flashes.
//
// Sources, esptool v5.7.0 (commit 9873d4ea12a887fdbe9e769b43c5a121401ba3c4):
//   - esptool/loader.py line 376 (CHIP_DETECT_MAGIC_REG_ADDR 0x40001000),
//     lines 913-963 (chip ID from GET_SECURITY_INFO first, magic register
//     fallback), lines 1274-1286 (security flag bits: SECURE_BOOT_EN bit 0,
//     SECURE_DOWNLOAD_ENABLE bit 2), lines 1961-2074 (SPI user-command
//     sequence for RDID 0x9F).
//   - esptool/cmds.py lines 70-106 (JEDEC capacity byte to size, Adesto
//     vendor 0x1F uses the low 5 bits of byte 1), lines 686-699 (flash ID
//     decoding), lines 2027-2030 (IDs 0xFFFFFF, 0x000000, 0xFFFF3F mean no
//     flash answered), lines 2055-2104 (SPI attach value; ESP32 ROM attaches
//     with the eFuse SPI pad configuration), lines 2244-2254 (sizes above 16 MB
//     need 32-bit addressing the ROM does not provide).
//   - esptool/targets/esp32.py lines 17-18 (IMAGE_CHIP_ID 0), 26-28 (magic
//     0x00F01D83), 36-41 and 67 (SPI register offsets), 42-55 (eFuse
//     registers: FLASH_CRYPT_CNT bits 20-26 of EFUSE_BLK0_RDATA0 at
//     0x3FF5A000; ABS_DONE_0/1 bits 4/5 at 0x3FF5A018), 106
//     (BOOTLOADER_FLASH_OFFSET 0x1000), 185-198 (flash encryption enabled when
//     an odd number of FLASH_CRYPT_CNT bits are set; secure boot from
//     ABS_DONE), 307-319 (SPI pad eFuses).
//   - esptool/targets/esp32s3.py lines 16-17 (IMAGE_CHIP_ID 9), 34-40 (SPI
//     register offsets), 44 (BOOTLOADER_FLASH_OFFSET 0x0), 85-100 (RTC
//     watchdog registers and RTC_CNTL_OPTION1_REG), 313-335 (watchdogs are
//     disabled after connecting over USB-Serial-JTAG), 347-358 (force-download
//     bit is cleared before a hard reset).

type espChip struct {
	family           string
	imageChipID      uint16
	bootloaderOffset uint32
	spiBase          uint32
	usrOffs          uint32
	usr1Offs         uint32
	usr2Offs         uint32
	mosiDlenOffs     uint32
	misoDlenOffs     uint32
	w0Offs           uint32
}

var (
	chipESP32 = espChip{family: ChipESP32, imageChipID: 0, bootloaderOffset: 0x1000,
		spiBase: 0x3FF42000, usrOffs: 0x1C, usr1Offs: 0x20, usr2Offs: 0x24, mosiDlenOffs: 0x28, misoDlenOffs: 0x2C, w0Offs: 0x80}
	chipESP32S3 = espChip{family: ChipESP32S3, imageChipID: 9, bootloaderOffset: 0x0,
		spiBase: 0x60002000, usrOffs: 0x18, usr1Offs: 0x1C, usr2Offs: 0x20, mosiDlenOffs: 0x24, misoDlenOffs: 0x28, w0Offs: 0x58}
)

func espChipFor(family string) (espChip, bool) {
	switch family {
	case ChipESP32:
		return chipESP32, true
	case ChipESP32S3:
		return chipESP32S3, true
	}
	return espChip{}, false
}

const (
	chipDetectMagicReg = 0x40001000
	esp32Magic         = 0x00F01D83
	esp32S3ChipID      = 9

	esp32EfuseBase        = 0x3FF5A000
	esp32EfuseCryptCnt    = esp32EfuseBase        // EFUSE_BLK0_RDATA0
	esp32EfuseCryptMask   = 0x7F << 20            // FLASH_CRYPT_CNT
	esp32EfuseAbsDone     = esp32EfuseBase + 0x18 // EFUSE_BLK0_RDATA6
	esp32AbsDoneMask      = 1<<4 | 1<<5           // ABS_DONE_0 | ABS_DONE_1
	esp32EfuseRData3      = esp32EfuseBase + 0x0C
	esp32EfuseRData5      = esp32EfuseBase + 0x14
	secFlagSecureBoot     = 1 << 0
	secFlagSecureDownload = 1 << 2

	s3RTCCntlBase       = 0x60008000
	s3WDTConfig0        = s3RTCCntlBase + 0x0098
	s3WDTWProtect       = s3RTCCntlBase + 0x00B0
	s3WDTWKey           = 0x50D83AA1
	s3SWDConf           = s3RTCCntlBase + 0x00B4
	s3SWDWProtect       = s3RTCCntlBase + 0x00B8
	s3SWDWKey           = 0x8F1D312A
	s3SWDAutoFeed       = 1 << 31
	s3RTCOption1        = 0x6000812C
	s3ForceDownloadMask = 0x1

	spiCmdUSR     = 1 << 18
	spiUsrCommand = 1 << 31
	spiUsrMISO    = 1 << 28
	spiFlashRDID  = 0x9F
)

// BootloaderReport is what the ROM loader itself reported. It deliberately
// omits the MAC address and other per-device identifiers.
type BootloaderReport struct {
	Chip            string `json:"chip"`
	FlashBytes      int64  `json:"flashBytes"`
	FlashVendor     string `json:"flashVendor,omitempty"` // JEDEC manufacturer byte, hex
	SecureBoot      bool   `json:"secureBoot"`
	FlashEncryption bool   `json:"flashEncryption"`
	SecureDownload  bool   `json:"secureDownload"`
	BootPartition   string `json:"bootPartition,omitempty"`
}

// detectChip identifies the chip the ROM belongs to and its security state.
func detectChip(c *romClient) (espChip, BootloaderReport, error) {
	var rep BootloaderReport
	si, err := c.getSecurityInfo()
	if err == nil {
		if si.ChipID != esp32S3ChipID {
			return espChip{}, rep, refuse(CodeChipUnsupported, "the ROM reports chip ID %d; MeshBridge supports ESP32 (magic register) and ESP32-S3 (chip ID 9) only", si.ChipID)
		}
		rep.Chip = ChipESP32S3
		rep.SecureBoot = si.Flags&secFlagSecureBoot != 0
		rep.SecureDownload = si.Flags&secFlagSecureDownload != 0
		rep.FlashEncryption = bits.OnesCount8(si.FlashCryptCnt)%2 == 1
		return chipESP32S3, rep, nil
	}
	// Like esptool (cmds.py lines 163-205), any failure other than a lost link
	// falls back to the magic register: the ESP32 ROM does not implement
	// GET_SECURITY_INFO.
	if errors.Is(err, errLinkLost) {
		return espChip{}, rep, err
	}
	magic, err := c.readReg(chipDetectMagicReg)
	if err != nil {
		if errors.Is(err, errUnsupported) {
			return espChip{}, rep, refuse(CodeSecureDownload, "the ROM refused to read the chip-detect register (secure download mode or an unsupported chip)")
		}
		return espChip{}, rep, err
	}
	if magic != esp32Magic {
		return espChip{}, rep, refuse(CodeChipUnsupported, "chip-detect magic %#08x is not ESP32's (%#08x)", magic, esp32Magic)
	}
	rep.Chip = ChipESP32
	crypt, err := c.readReg(esp32EfuseCryptCnt)
	if err != nil {
		return espChip{}, rep, err
	}
	rep.FlashEncryption = bits.OnesCount32(crypt&esp32EfuseCryptMask)%2 == 1
	abs, err := c.readReg(esp32EfuseAbsDone)
	if err != nil {
		return espChip{}, rep, err
	}
	// esptool also requires chip revision >= 3.0 for ABS_DONE_1; MeshBridge
	// refuses whenever either bit is set rather than decoding the revision.
	rep.SecureBoot = abs&esp32AbsDoneMask != 0
	return chipESP32, rep, nil
}

// spiAttachValue returns the SPI_ATTACH argument: 0 for the default pins, or
// the ESP32 eFuse pad configuration packed as HD<<24|CS<<18|D<<12|Q<<6|CLK.
func spiAttachValue(c *romClient, chip espChip) (uint32, error) {
	if chip.family != ChipESP32 {
		return 0, nil
	}
	r5, err := c.readReg(esp32EfuseRData5)
	if err != nil {
		return 0, err
	}
	r3, err := c.readReg(esp32EfuseRData3)
	if err != nil {
		return 0, err
	}
	clk, q, d, cs := r5&0x1F, (r5>>5)&0x1F, (r5>>10)&0x1F, (r5>>15)&0x1F
	hd := (r3 >> 4) & 0x1F
	return hd<<24 | cs<<18 | d<<12 | q<<6 | clk, nil
}

// disableS3Watchdogs mirrors esptool for ESP32-S3 over USB-Serial-JTAG, where
// the RTC watchdog and super watchdog are not reset and could restart the
// chip mid-flash.
func disableS3Watchdogs(c *romClient) error {
	steps := [][3]uint32{
		{s3WDTWProtect, s3WDTWKey, 0xFFFFFFFF},
		{s3WDTConfig0, 0, 0xFFFFFFFF},
		{s3WDTWProtect, 0, 0xFFFFFFFF},
		{s3SWDWProtect, s3SWDWKey, 0xFFFFFFFF},
	}
	for _, s := range steps {
		if err := c.writeReg(s[0], s[1], s[2]); err != nil {
			return err
		}
	}
	conf, err := c.readReg(s3SWDConf)
	if err != nil {
		return err
	}
	if err := c.writeReg(s3SWDConf, conf|s3SWDAutoFeed, 0xFFFFFFFF); err != nil {
		return err
	}
	return c.writeReg(s3SWDWProtect, 0, 0xFFFFFFFF)
}

// readFlashID runs the SPI flash RDID command through the SPI peripheral's
// user-command registers, as esptool's run_spiflash_command does.
func readFlashID(c *romClient, chip espChip) (uint32, error) {
	base := chip.spiBase
	usr, usr2 := base+chip.usrOffs, base+chip.usr2Offs
	oldUsr, err := c.readReg(usr)
	if err != nil {
		return 0, err
	}
	oldUsr2, err := c.readReg(usr2)
	if err != nil {
		return 0, err
	}
	steps := [][2]uint32{
		{base + chip.misoDlenOffs, 24 - 1},
		{usr, spiUsrCommand | spiUsrMISO},
		{usr2, 7<<28 | spiFlashRDID},
		{base + chip.w0Offs, 0},
		{base, spiCmdUSR},
	}
	for _, s := range steps {
		if err := c.writeReg(s[0], s[1], 0xFFFFFFFF); err != nil {
			return 0, err
		}
	}
	done := false
	for i := 0; i < 10; i++ {
		v, err := c.readReg(base)
		if err != nil {
			return 0, err
		}
		if v&spiCmdUSR == 0 {
			done = true
			break
		}
	}
	if !done {
		return 0, fmt.Errorf("SPI flash ID command did not complete")
	}
	id, err := c.readReg(base + chip.w0Offs)
	if err != nil {
		return 0, err
	}
	if err := c.writeReg(usr, oldUsr, 0xFFFFFFFF); err != nil {
		return 0, err
	}
	if err := c.writeReg(usr2, oldUsr2, 0xFFFFFFFF); err != nil {
		return 0, err
	}
	return id & 0xFFFFFF, nil
}

// flashSizeFromID decodes the JEDEC capacity byte, or returns 0 if unknown.
func flashSizeFromID(id uint32) int64 {
	switch id {
	case 0xFFFFFF, 0x000000, 0xFFFF3F:
		return 0
	}
	vendor := id & 0xFF
	if vendor == 0x1F { // Adesto
		switch (id >> 8) & 0x1F {
		case 0x04:
			return 512 << 10
		case 0x05, 0x06, 0x07, 0x08, 0x09:
			return int64(1<<20) << ((id>>8)&0x1F - 0x05)
		}
		return 0
	}
	switch code := id >> 16; {
	case code >= 0x12 && code <= 0x1C:
		return int64(256<<10) << (code - 0x12)
	case code >= 0x20 && code <= 0x22:
		return int64(64<<20) << (code - 0x20)
	case code >= 0x32 && code <= 0x3A:
		return int64(256<<10) << (code - 0x32)
	}
	return 0
}
