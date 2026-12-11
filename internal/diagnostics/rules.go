package diagnostics

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// Finding codes decoded from device output. Guidance describes what the line
// shows and what the operator can check; it never claims a repair.
var (
	codeResetPowerOn = define(Definition{Code: "ESP_RESET_POWER_ON", Severity: Information, Title: "Power-on reset",
		Guidance: "The chip started from power-on or from a reset on its enable (EN) pin. On boards whose USB adapter drives EN from the RTS line (the esptool auto-reset circuit), opening the port can cause this. It is the normal first boot line.",
		Sources:  []string{srcEsptoolBootLine, srcEsptoolAutoReset, srcIDFResetESP32, srcIDFResetESP32S3, srcIDFResetESP32C3}})
	codeResetSoftware = define(Definition{Code: "ESP_RESET_SOFTWARE", Severity: Information, Title: "Software reset",
		Guidance: "Firmware asked the chip to restart. This follows a deliberate reboot (for example after a settings change) and also follows a crash, because the panic handler restarts the chip; check for a panic or abort just before this line.",
		Sources:  []string{srcEsptoolBootLine, srcIDFResetESP32, srcIDFResetESP32S3, srcIDFPanicReboot}})
	codeResetWatchdog = define(Definition{Code: "ESP_RESET_WATCHDOG", Severity: Warning, Title: "Watchdog reset",
		Guidance: "A hardware watchdog restarted the chip because firmware stopped responding. Look for a task or interrupt watchdog message before this line and note the firmware version; repeated watchdog resets are a firmware or hardware fault to report to the firmware maintainers.",
		Sources:  []string{srcEsptoolBootLine, srcIDFResetESP32, srcIDFResetESP32S3, srcIDFResetESP32C3}})
	codeResetBrownout = define(Definition{Code: "ESP_RESET_BROWNOUT", Severity: Error, Title: "Brownout reset",
		Guidance: "The ROM reports the supply voltage dropped below the brownout threshold. Check the USB cable and port (or hub) power, the battery if fitted, and any connected peripherals that draw current.",
		Sources:  []string{srcEsptoolBootLine, srcIDFResetESP32, srcIDFResetESP32S3, srcIDFDocFatal}})
	codeResetDeepSleep = define(Definition{Code: "ESP_RESET_DEEP_SLEEP", Severity: Information, Title: "Wake from deep sleep",
		Guidance: "The chip woke from deep sleep. This is expected for power-saving configurations.",
		Sources:  []string{srcEsptoolBootLine, srcIDFResetESP32, srcIDFResetESP32S3}})
	codeResetGlitch = define(Definition{Code: "ESP_RESET_GLITCH", Severity: Warning, Title: "Power glitch reset",
		Guidance: "The chip's glitch detector reset it after a disturbance on the supply. Check the power source and cable.",
		Sources:  []string{srcEsptoolBootLine, srcIDFResetESP32S3, srcIDFResetESP32C3}})
	codeResetUSB = define(Definition{Code: "ESP_RESET_USB", Severity: Information, Title: "Reset requested over USB",
		Guidance: "The chip's built-in USB serial peripheral reset it. A host program setting the USB serial control lines in a reset sequence (as esptool does) causes this.",
		Sources:  []string{srcEsptoolBootLine, srcEsptoolAutoReset, srcIDFResetESP32S3, srcIDFResetESP32C3}})
	codeResetOther = define(Definition{Code: "ESP_RESET_OTHER", Severity: Information, Title: "Other reset reason",
		Guidance: "The ROM reported a reset reason that does not indicate a fault by itself. The reason name is shown in the detail.",
		Sources:  []string{srcEsptoolBootLine, srcIDFResetESP32, srcIDFResetESP32S3, srcIDFResetESP32C3}})
	codeBootDownload = define(Definition{Code: "ESP_BOOT_DOWNLOAD_MODE", Severity: Warning, Title: "Started in firmware download mode",
		Guidance: "The strapping pins selected download (flashing) mode, so the firmware will not run. This happens when the BOOT button or GPIO0 is held low at reset. Release the button and reset or power-cycle the board.",
		Sources:  []string{srcEsptoolBootLine}})
	codeBootUnsupported = define(Definition{Code: "ESP_BOOT_UNSUPPORTED_MODE", Severity: Warning, Title: "Unsupported boot mode selected",
		Guidance: "The strapping pins selected a boot mode other than normal SPI flash boot or download mode. Check what is connected to the strapping pins listed in the esptool documentation.",
		Sources:  []string{srcEsptoolBootLine}})
	codeFlashReadErr = define(Definition{Code: "ESP_ROM_FLASH_READ_ERROR", Severity: Critical, Title: "ROM could not read the bootloader from flash",
		Guidance: "The ROM failed to read a valid second-stage bootloader. The esptool documentation lists the causes: nothing flashed at the bootloader offset (for example after a full erase), a flash connection or power problem, or a flash-encryption mismatch. Reflashing a complete image for this board is the usual check.",
		Sources:  []string{srcEsptoolFlashRead}})
	codeImageMagic = define(Definition{Code: "ESP_BOOT_IMAGE_INVALID", Severity: Critical, Title: "No valid application image",
		Guidance: "The bootloader found no valid application at the address shown (\"nothing flashed here?\"). The application partition is empty or was written at the wrong offset; reflash the complete firmware for this board.",
		Sources:  []string{srcIDFImageMagic}})
	codeImageChecksum = define(Definition{Code: "ESP_BOOT_IMAGE_CHECKSUM", Severity: Error, Title: "Application image checksum failed",
		Guidance: "The image in flash does not match its checksum. An interrupted or corrupted flash write causes this; reflash the firmware.",
		Sources:  []string{srcIDFImageChecksum}})
	codeImageHash = define(Definition{Code: "ESP_BOOT_IMAGE_HASH", Severity: Error, Title: "Application image hash failed",
		Guidance: "The bootloader reports the image is corrupt (SHA-256 mismatch). Reflash the firmware.",
		Sources:  []string{srcIDFImageHash}})
	codeNoApp = define(Definition{Code: "ESP_BOOT_NO_APP", Severity: Critical, Title: "No bootable application partition",
		Guidance: "The bootloader found no bootable application in the partition table. Reflash the complete firmware (bootloader, partition table and application) for this board.",
		Sources:  []string{srcIDFNoApp}})
	codePartition = define(Definition{Code: "ESP_BOOT_PARTITION_TABLE", Severity: Critical, Title: "Partition table invalid",
		Guidance: "The bootloader could not verify the partition table. Reflash the complete firmware image for this board.",
		Sources:  []string{srcIDFPartitionTable}})
	codeOTAData = define(Definition{Code: "ESP_BOOT_OTADATA_INVALID", Severity: Warning, Title: "OTA data partition invalid",
		Guidance: "The bootloader could not read which application slot to boot and fell back to another partition. If the board then runs older firmware, check the firmware version.",
		Sources:  []string{srcIDFOTAData}})
	codeChipID = define(Definition{Code: "ESP_BOOT_CHIP_MISMATCH", Severity: Critical, Title: "Firmware built for a different chip",
		Guidance: "The bootloader line shows the image was built for a different ESP32 chip type than this board has. The firmware file does not match the board; select the firmware for this board's exact model.",
		Sources:  []string{srcIDFChipID}})
	codeChipRev = define(Definition{Code: "ESP_BOOT_CHIP_REVISION", Severity: Critical, Title: "Firmware requires another chip revision",
		Guidance: "The bootloader line shows the image requires a different silicon revision than this chip. Use a firmware build that supports this chip revision.",
		Sources:  []string{srcIDFChipRevision}})
	codePanic = define(Definition{Code: "ESP_PANIC", Severity: Critical, Title: "Firmware crashed (CPU exception)",
		Guidance: "The firmware hit an unhandled CPU exception and the panic handler printed a crash report. Note the firmware version and keep the whole report (reason, registers and backtrace) for the firmware maintainers.",
		Sources:  []string{srcIDFPanicHeader, srcIDFXtensaReasons, srcIDFRiscvReasons}})
	codeIntWDT = define(Definition{Code: "ESP_INTERRUPT_WATCHDOG", Severity: Critical, Title: "Interrupt watchdog timeout",
		Guidance: "An interrupt handler or critical section ran too long and the interrupt watchdog triggered a panic. This is a firmware fault; keep the crash report for the firmware maintainers.",
		Sources:  []string{srcIDFPanicHeader, srcIDFXtensaReasons, srcIDFRiscvReasons}})
	codeBacktrace = define(Definition{Code: "ESP_BACKTRACE", Severity: Information, Title: "Crash backtrace captured",
		Guidance: "The addresses can only be turned into function names with the exact ELF file of the firmware build that crashed (matching the ELF SHA-256 if shown). MeshBridge does not have firmware ELF files and does not symbolise; give the backtrace and firmware version to the firmware maintainers.",
		Sources:  []string{srcIDFBacktrace, srcIDFPanicELF}})
	codeAbort = define(Definition{Code: "ESP_ABORT", Severity: Critical, Title: "Firmware called abort()",
		Guidance: "The firmware stopped itself with abort(). Lines just before it usually say why (an assertion, heap corruption or watchdog). Keep the report and firmware version for the firmware maintainers.",
		Sources:  []string{srcIDFAbort}})
	codeAssert = define(Definition{Code: "ESP_ASSERT", Severity: Critical, Title: "Assertion failed",
		Guidance: "A firmware consistency check failed and the firmware stopped. The line names the source file and check; report it with the firmware version.",
		Sources:  []string{srcIDFAssert, srcIDFDocFatal}})
	codeBrownout = define(Definition{Code: "ESP_BROWNOUT", Severity: Error, Title: "Brownout detector triggered",
		Guidance: "The supply voltage dropped below the safe level and the chip reset. Check the USB cable and port (or hub) power, the battery if fitted, and any peripherals drawing current.",
		Sources:  []string{srcIDFBrownout, srcIDFDocFatal}})
	codeTaskWDT = define(Definition{Code: "ESP_TASK_WATCHDOG", Severity: Error, Title: "Task watchdog triggered",
		Guidance: "A firmware task did not reset the task watchdog in time; the following lines name the task. Depending on configuration the firmware then aborts. Report it with the firmware version.",
		Sources:  []string{srcIDFTaskWDT, srcIDFLogFormat}})
	codeStackOverflow = define(Definition{Code: "ESP_STACK_OVERFLOW", Severity: Critical, Title: "Task stack overflow",
		Guidance: "A firmware task overflowed its stack (the task name is in the line). This is a firmware fault; report it with the firmware version.",
		Sources:  []string{srcIDFStackCanary, srcIDFStackOverflow}})
	codeStackSmash = define(Definition{Code: "ESP_STACK_SMASHING", Severity: Critical, Title: "Stack smashing detected",
		Guidance: "The firmware's stack protector detected corrupted stack memory and aborted. This is a firmware fault; report it with the firmware version.",
		Sources:  []string{srcIDFDocStackSmash}})
	codeHeap = define(Definition{Code: "ESP_HEAP_CORRUPTION", Severity: Critical, Title: "Heap corruption detected",
		Guidance: "The heap checks found corrupted memory. This is a firmware fault; report it with the firmware version.",
		Sources:  []string{srcIDFHeap, srcIDFDocFatal}})
	codeBootLoop = define(Definition{Code: "BOOT_LOOP", Severity: Error, Title: "Repeated restarts (boot loop)",
		Guidance: "The device restarted three or more times in this log. Look at the findings before each restart (crash, brownout, watchdog) for the cause; a board that cannot finish booting cannot accept a connection.",
		Sources:  []string{srcEsptoolBootLine, srcIDFPanicReboot}})

	codeMTRadioProbe = define(Definition{Code: "MT_RADIO_PROBE_MISS", Severity: Information, Title: "Radio type not found during probe",
		Guidance: "Meshtastic tries each radio type its build supports in turn; a miss is normal when another type is found afterwards (look for an \"init success\" line). If no radio is found, a NO_RADIO critical error follows.",
		Sources:  []string{srcMTRadioProbe}})
	codeMTRadioOK = define(Definition{Code: "MT_RADIO_INIT_OK", Severity: Information, Title: "Radio initialised",
		Guidance: "Meshtastic found and initialised the LoRa radio named in the line.",
		Sources:  []string{srcMTRadioProbe}})
	codeMTRadioInit = define(Definition{Code: "MT_RADIO_INIT_FAILED", Severity: Error, Title: "LoRa radio initialisation failed",
		Guidance: "The radio driver returned the status shown. RadioLib documents CHIP_NOT_FOUND as a wrong chip type or wiring (for example firmware built for a different board) and SPI_CMD_FAILED as a TCXO/XTAL setting that does not match the hardware. Check that the firmware variant matches the board.",
		Sources:  []string{srcMTSX126xResult, srcRadioLibCodes}})
	codeMTBusyTx = define(Definition{Code: "MT_RADIO_TX_STUCK", Severity: Error, Title: "Radio transmit did not complete",
		Guidance: "Meshtastic reports the radio stayed busy transmitting for more than 60 seconds (recorded as TRANSMIT_FAILED). Note the firmware version and board; the antenna and radio module connection are hardware checks.",
		Sources:  []string{srcMTBusyTx, srcMTCriticalEnum}})
	codeMTRegionUnset = define(Definition{Code: "MT_REGION_UNSET", Severity: Warning, Title: "LoRa region not set",
		Guidance: "Meshtastic keeps the radio's transmit and receive disabled until the LoRa region is configured. Set the region for your country in the radio settings.",
		Sources:  []string{srcMTRegionUnset}})
	codeMTRegion24 = define(Definition{Code: "MT_REGION_CHIP_MISMATCH", Severity: Warning, Title: "Region needs a 2.4 GHz radio",
		Guidance: "The configured region is the 2.4 GHz band but this board's LoRa chip does not support it, so the firmware reset the region to unset. Choose a region the radio supports.",
		Sources:  []string{srcMTRegion24}})
	codeMTDisplay = define(Definition{Code: "MT_DISPLAY_NOT_DETECTED", Severity: Warning, Title: "Display not detected",
		Guidance: "This build expected an SPI SSD1306 display and could not initialise it. Check whether the board has that display; a firmware variant for a different board shows this.",
		Sources:  []string{srcMTSSD1306}})
	codeMTSaveFailed = define(Definition{Code: "MT_FLASH_SAVE_FAILED", Severity: Warning, Title: "Saving settings to flash failed",
		Guidance: "Meshtastic could not write its settings to flash and retried. Repeated failures may mean the flash file system is full or damaged; look for a FLASH_CORRUPTION critical error.",
		Sources:  []string{srcMTSaveFailed}})

	codeMCRadioInit = define(Definition{Code: "MC_RADIO_INIT_FAILED", Severity: Critical, Title: "MeshCore radio initialisation failed",
		Guidance: "MeshCore could not start the LoRa radio and halts after this line, so the companion will not answer. RadioLib documents CHIP_NOT_FOUND as a wrong chip type or wiring (for example firmware built for a different board) and SPI_CMD_FAILED as a TCXO setting that does not match the hardware. Check that the firmware variant matches the board.",
		Sources:  []string{srcMCRadioInit, srcMCHalt, srcRadioLibCodes}})

	codeMeshtasticAPI = define(Definition{Code: "SERIAL_MESHTASTIC_API", Severity: Information, Title: "Meshtastic serial API traffic",
		Guidance: "The port carries binary Meshtastic API frames (0x94 0xC3 framing) rather than a text log. The firmware is running its serial API; this is not a fault.",
		Sources:  []string{srcMTStreamFraming}})
	codeUnreadable = define(Definition{Code: "SERIAL_UNREADABLE", Severity: Warning, Title: "Output is mostly unreadable",
		Guidance: "Much of the data is not text. A baud rate that differs from the device's causes this: ESP32-family ROM boot logs and the Meshtastic and MeshCore consoles use 115200 baud (ESP8266 uses 74880, which MeshBridge cannot open). Binary protocol traffic also looks like this.",
		Sources:  []string{srcEsptoolBaud}})
	codeNothing = define(Definition{Code: "NOTHING_RECOGNISED", Severity: Information, Title: "No known messages found",
		Guidance: "None of the boot, crash or startup messages MeshBridge knows were found. The device may not print a log on this port (MeshCore companion builds use it for binary frames), the log may start after the interesting part, or the device may not have restarted during the capture.",
		Sources:  []string{srcEsptoolBootLine}})
	codeEmpty = define(Definition{Code: "NO_DATA", Severity: Information, Title: "No data",
		Guidance: "There was nothing to decode. For a capture, the device sent no bytes during the capture window: check the port, baud rate and cable (some cables carry power only).",
		Sources:  []string{srcEsptoolBaud}})
)

// mtCritical maps CriticalErrorCode values to severity and guidance. Names
// and meanings come from the pinned protobuf (mesh.proto:1956-2028).
var mtCritical = map[meshpb.CriticalErrorCode]struct {
	sev      Severity
	guidance string
}{
	meshpb.CriticalErrorCode_NONE:              {Information, "No error was recorded."},
	meshpb.CriticalErrorCode_TX_WATCHDOG:       {Error, "The firmware detected a software problem while sending a LoRa packet. Report it with the firmware version."},
	meshpb.CriticalErrorCode_SLEEP_ENTER_WAIT:  {Warning, "The firmware detected a software problem when entering sleep. Report it with the firmware version."},
	meshpb.CriticalErrorCode_NO_RADIO:          {Critical, "No LoRa radio hardware could be found, so the node cannot transmit or receive. Check that the firmware variant matches the board and that the radio module is fitted."},
	meshpb.CriticalErrorCode_UNSPECIFIED:       {Warning, "An unspecified critical error was recorded; the file and line in the message locate it in the firmware source."},
	meshpb.CriticalErrorCode_UBLOX_UNIT_FAILED: {Warning, "Configuring the u-blox GPS failed. Check the GPS module and its connection."},
	meshpb.CriticalErrorCode_NO_AXP192:         {Error, "The board was expected to have a power-management chip and it is missing or not responding. Check that the firmware variant matches the board."},
	meshpb.CriticalErrorCode_INVALID_RADIO_SETTING: {Error,
		"The channel settings asked the radio for a setting this chip does not support; radio behaviour is undefined. Review the LoRa settings (region, preset, bandwidth, spreading factor)."},
	meshpb.CriticalErrorCode_TRANSMIT_FAILED: {Error, "Data was sent to the radio chip but it did not signal completion. The antenna and radio module connection are hardware checks; report it with the firmware version."},
	meshpb.CriticalErrorCode_BROWNOUT:        {Error, "The main CPU voltage dropped below the minimum. Check the power source, cable and battery."},
	meshpb.CriticalErrorCode_SX1262_FAILURE:  {Error, "The SX1262 radio self-test failed."},
	meshpb.CriticalErrorCode_RADIO_SPI_BUG:   {Error, "A failure was detected while sending packets to the radio; the firmware maintainers ask for it to be reported."},
	meshpb.CriticalErrorCode_FLASH_CORRUPTION_RECOVERABLE: {Warning,
		"Flash file system corruption was detected and repaired. The firmware maintainers ask for it to be reported."},
	meshpb.CriticalErrorCode_FLASH_CORRUPTION_UNRECOVERABLE: {Critical,
		"Flash file system corruption was detected and could not be repaired; the node will probably lose its configuration (including the region) at the next reboot."},
}

var mtCriticalCodes = func() map[int32]string {
	out := map[int32]string{}
	for v, c := range mtCritical {
		name := meshpb.CriticalErrorCode_name[int32(v)]
		if name == "" {
			panic("diagnostics: CriticalErrorCode without a name")
		}
		out[int32(v)] = define(Definition{Code: "MT_CRITICAL_" + name, Severity: c.sev,
			Title:    fmt.Sprintf("Meshtastic critical error %d (%s)", v, name),
			Guidance: c.guidance, Sources: []string{srcMTCriticalRecord, srcMTCriticalEnum}})
	}
	return out
}()

var codeMTCriticalUnknown = define(Definition{Code: "MT_CRITICAL_UNKNOWN", Severity: Warning, Title: "Meshtastic critical error with an unknown code",
	Guidance: "The firmware recorded a critical error code that the pinned protobuf schema (v2.7.26) does not define. The firmware may be newer than MeshBridge's schema.",
	Sources:  []string{srcMTCriticalRecord, srcMTCriticalEnum}})

// radioLibStatus names the RadioLib status codes the cited init paths use.
var radioLibStatus = map[int]string{
	-2: "RADIOLIB_ERR_CHIP_NOT_FOUND", -705: "RADIOLIB_ERR_SPI_CMD_TIMEOUT", -706: "RADIOLIB_ERR_SPI_CMD_INVALID", -707: "RADIOLIB_ERR_SPI_CMD_FAILED",
}

func radioLibName(s string) string {
	n, err := strconv.Atoi(s)
	if err != nil {
		return ""
	}
	if name, ok := radioLibStatus[n]; ok {
		return name
	}
	return ""
}

// resetCategory maps a ROM reset reason name (RESET_REASON in rtc.h of each
// chip; the ROM prints the name in parentheses) to a finding code.
func resetCategory(name string) string {
	switch name {
	case "POWERON_RESET":
		return codeResetPowerOn
	case "SW_RESET", "SW_CPU_RESET", "RTC_SW_SYS_RESET", "RTC_SW_CPU_RESET":
		return codeResetSoftware
	case "OWDT_RESET", "TG0WDT_SYS_RESET", "TG1WDT_SYS_RESET", "RTCWDT_SYS_RESET", "TGWDT_CPU_RESET", "TG0WDT_CPU_RESET",
		"TG1WDT_CPU_RESET", "RTCWDT_CPU_RESET", "RTCWDT_RTC_RESET", "SUPER_WDT_RESET":
		return codeResetWatchdog
	case "RTCWDT_BROWN_OUT_RESET":
		return codeResetBrownout
	case "DEEPSLEEP_RESET":
		return codeResetDeepSleep
	case "GLITCH_RTC_RESET", "POWER_GLITCH_RESET":
		return codeResetGlitch
	case "USB_UART_CHIP_RESET", "USB_JTAG_CHIP_RESET":
		return codeResetUSB
	}
	return codeResetOther
}

// rule matches one message format. apply may add detail or suppress the
// finding; it also records structured facts on the decoder state.
type rule struct {
	code  string
	re    *regexp.Regexp
	apply func(st *state, m []string, line int) (detail string, keep bool)
}

var (
	reReset     = regexp.MustCompile(`rst:0x([0-9a-fA-F]{1,2}) \(([A-Z0-9_]+)\),boot:0x([0-9a-fA-F]{1,2}) \(([^()]*(?:\([^()]*\))?[^()]*)\)`)
	reGuru      = regexp.MustCompile(`Guru Meditation Error: Core +(\d+) panic'ed \(([^)]{1,80})\)`)
	reRegDump   = regexp.MustCompile(`^Core +\d+ register dump:`)
	reBacktrace = regexp.MustCompile(`Backtrace: ?((?:\s*0x[0-9a-fA-F]{8}:0x[0-9a-fA-F]{8})*)(\s*\|<-CORRUPTED)?`)
	rePair      = regexp.MustCompile(`0x([0-9a-fA-F]{8}):0x[0-9a-fA-F]{8}`)
	reELF       = regexp.MustCompile(`ELF file SHA256: ?([0-9a-fA-F]{8,64})`)
)

var rules = []rule{
	{codeFlashReadErr, regexp.MustCompile(`flash read err, ?[0-9a-fA-F]+`), nil},
	{codeImageMagic, regexp.MustCompile(`image at 0x[0-9a-fA-F]+ has invalid magic byte`), nil},
	{codeImageChecksum, regexp.MustCompile(`Checksum failed\. Calculated 0x[0-9a-fA-F]+ read 0x[0-9a-fA-F]+`), nil},
	{codeImageHash, regexp.MustCompile(`Image hash failed - image is corrupt`), nil},
	{codeNoApp, regexp.MustCompile(`No bootable app partitions in the partition table`), nil},
	{codePartition, regexp.MustCompile(`Failed to verify partition table|partition \d+ invalid magic number 0x[0-9a-fA-F]+`), nil},
	{codeOTAData, regexp.MustCompile(`ota data partition invalid`), nil},
	{codeChipID, regexp.MustCompile(`mismatch chip ID, expected (\d+), found (\d+)`), func(_ *state, m []string, _ int) (string, bool) {
		return fmt.Sprintf("image chip ID %s, board chip ID %s", m[1], m[2]), true
	}},
	{codeChipRev, regexp.MustCompile(`Image requires chip rev [<>]= v\d+\.\d+, but chip is v\d+\.\d+`), nil},
	{codePanic, reGuru, func(st *state, m []string, line int) (string, bool) {
		core, _ := strconv.Atoi(m[1])
		st.openPanic(Panic{Kind: "exception", Reason: m[2], Core: &core, Line: line})
		if strings.HasPrefix(m[2], "Interrupt wdt timeout") {
			st.add(codeIntWDT, line, st.text, m[2])
			return "", false
		}
		return m[2], true
	}},
	{codeAbort, regexp.MustCompile(`abort\(\) was called at PC 0x[0-9a-fA-F]{1,8} on core \d`), func(st *state, m []string, line int) (string, bool) {
		if p := st.current(); p != nil && p.Kind != "abort" && line-p.Line <= 3 {
			// An assert or stack-overflow report calls abort; keep one record.
			return "", true
		}
		st.openPanic(Panic{Kind: "abort", Line: line})
		return "", true
	}},
	{codeAssert, regexp.MustCompile(`assert failed: \S+ \S+:\d+ \(.*\)|assertion ".*" failed: file ".*", line \d+`), func(st *state, _ []string, line int) (string, bool) {
		st.openPanic(Panic{Kind: "assert", Line: line})
		return "", true
	}},
	{codeBrownout, regexp.MustCompile(`Brownout detector was triggered`), func(st *state, _ []string, _ int) (string, bool) {
		st.restarts++
		return "", true
	}},
	{codeTaskWDT, regexp.MustCompile(`task_wdt: Task watchdog got triggered`), nil},
	{codeStackOverflow, regexp.MustCompile(`Stack canary watchpoint triggered \(([^)]{0,40})\)|\*\*\*ERROR\*\*\* A stack overflow in task (\S{0,40}) has been detected`), func(st *state, m []string, line int) (string, bool) {
		if p := st.current(); p == nil || line-p.Line > 3 {
			st.openPanic(Panic{Kind: "stack-overflow", Line: line})
		}
		return "", true
	}},
	{codeStackSmash, regexp.MustCompile(`Stack smashing protect failure!`), func(st *state, _ []string, line int) (string, bool) {
		st.openPanic(Panic{Kind: "stack-smashing", Line: line})
		return "", true
	}},
	{codeHeap, regexp.MustCompile(`CORRUPT HEAP: `), nil},

	{"", regexp.MustCompile(`NOTE! Record critical error (-?\d{1,10})(?: at \S+:\d+|, address=0x[0-9a-fA-F]+)`), func(st *state, m []string, line int) (string, bool) {
		v, err := strconv.ParseInt(m[1], 10, 32)
		code, ok := mtCriticalCodes[int32(v)]
		if err != nil || !ok {
			st.add(codeMTCriticalUnknown, line, st.text, "code "+m[1])
			return "", false
		}
		st.add(code, line, st.text, "")
		return "", false
	}},
	{codeMTRadioProbe, regexp.MustCompile(`No (RF95|SX1262|SX1268|LLCC68|LR1110|LR1120|LR1121|SX1280|STM32WL)( radio| radio with (?:TCXO|XTAL)[^\r\n]*)$`), func(_ *state, m []string, _ int) (string, bool) {
		return m[1], true
	}},
	{codeMTRadioOK, regexp.MustCompile(`(RF95|SX1262|SX1268|LLCC68|LR1110|LR1120|LR1121|SX1280|STM32WL) init success`), func(_ *state, m []string, _ int) (string, bool) {
		return m[1], true
	}},
	{codeMTRadioInit, regexp.MustCompile(`SX126x init result (-?\d{1,6})`), func(_ *state, m []string, _ int) (string, bool) {
		name := radioLibName(m[1])
		if m[1] == "0" {
			return "", false
		}
		if name == "" {
			return "status " + m[1], true
		}
		return "status " + m[1] + " (" + name + ")", true
	}},
	{codeMTBusyTx, regexp.MustCompile(`Hardware Failure! busyTx for more than 60s`), nil},
	{codeMTRegionUnset, regexp.MustCompile(`lora rx disabled: Region unset|lora tx disabled: Region unset`), nil},
	{codeMTRegion24, regexp.MustCompile(`LoRa chip does not support 2\.4GHz`), nil},
	{codeMTDisplay, regexp.MustCompile(`Error: SSD1306 not detected!`), nil},
	{codeMTSaveFailed, regexp.MustCompile(`Failed to save to disk, retrying`), nil},
	{codeMCRadioInit, regexp.MustCompile(`ERROR: radio init failed: ?(-?\d{1,6})`), func(_ *state, m []string, _ int) (string, bool) {
		if name := radioLibName(m[1]); name != "" {
			return "status " + m[1] + " (" + name + ")", true
		}
		return "status " + m[1], true
	}},
}
