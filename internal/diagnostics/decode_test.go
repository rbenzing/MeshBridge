package diagnostics

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// Fixtures are built from the cited upstream formats (see sources.go and
// docs/DIAGNOSTICS.md); none is a recording from a physical device.

// esptool v4.8.1 boot-mode-selection.rst:243-244 (banner and reset line) and
// :315-317 (SPI flash header lines).
const romPowerOn = "ets Jun  8 2016 00:22:57\r\n\r\nrst:0x1 (POWERON_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\r\n" +
	"configsip: 0, SPIWP:0xee\r\nclk_drv:0x00,q_drv:0x00,d_drv:0x00,cs0_drv:0x00,hd_drv:0x00,wp_drv:0x00\r\nmode:DIO, clock div:1\r\n"

// panic.c:261-265 header with an Xtensa reason (panic_arch.c:367-377),
// fatal-errors.rst:136-144 register dump and backtrace, panic.c:317-320 ELF
// line, panic.c:383 reboot, then the ROM reset line of the restart.
const elfHash = "6a5e1d2f0b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d"
const xtensaPanic = "Guru Meditation Error: Core  0 panic'ed (LoadProhibited). Exception was unhandled.\r\n" +
	"\r\nCore  0 register dump:\r\n" +
	"PC      : 0x400e14ed  PS      : 0x00060030  A0      : 0x800d0805  A1      : 0x3ffb5030\r\n" +
	"A2      : 0x00000000  A3      : 0x00000001  A4      : 0x00000001  A5      : 0x3ffb50dc\r\n" +
	"EXCVADDR: 0x00000000  LBEG    : 0x4000c46c  LEND    : 0x4000c477  LCOUNT  : 0xffffffff\r\n" +
	"\r\n\r\nBacktrace: 0x400e14ed:0x3ffb5030 0x400d0802:0x3ffb5050\r\n" +
	"\r\nELF file SHA256: " + elfHash + "\r\n\r\nRebooting...\r\n" +
	"ets Jun  8 2016 00:22:57\r\n\r\nrst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\r\n"

// fatal-errors.rst:416-420: heap corruption followed by a newlib assertion and abort.
const heapAbort = "CORRUPT HEAP: Bad tail at 0x3ffe270a. Expected 0xbaad5678 got 0xbaac5678\n" +
	"assertion \"head != NULL\" failed: file \"/Users/user/esp/esp-idf/components/heap/multi_heap_poisoning.c\", line 201, function: multi_heap_free\n" +
	"abort() was called at PC 0x400dca43 on core 0\n"

// Meshtastic log prefix (RedirectablePrint.cpp:98-170) with ANSI colour.
func mtLine(level, msg string) string {
	return "\x1b[31m" + level + " \x1b[0m| 12:34:56 7 [Main] " + msg + "\r\n"
}

func codes(r Result) map[string]Finding {
	out := map[string]Finding{}
	for _, f := range r.Findings {
		out[f.Code] = f
	}
	return out
}

func TestDecodeFindingCodes(t *testing.T) {
	cases := []struct {
		name, in, code string
		sev            Severity
		detail         string
	}{
		{"power on", romPowerOn, "ESP_RESET_POWER_ON", Information, "POWERON_RESET"},
		{"software", "rst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_SOFTWARE", Information, "SW_CPU_RESET"},
		{"s3 software", "rst:0x3 (RTC_SW_SYS_RESET),boot:0x8 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_SOFTWARE", Information, ""},
		{"watchdog", "rst:0x7 (TG0WDT_SYS_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_WATCHDOG", Warning, "TG0WDT_SYS_RESET"},
		{"rtc watchdog", "rst:0x10 (RTCWDT_RTC_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_WATCHDOG", Warning, ""},
		{"brownout reset", "rst:0xf (RTCWDT_BROWN_OUT_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_BROWNOUT", Error, ""},
		{"deep sleep", "rst:0x5 (DEEPSLEEP_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_DEEP_SLEEP", Information, ""},
		{"glitch", "rst:0x17 (POWER_GLITCH_RESET),boot:0x8 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_GLITCH", Warning, ""},
		{"usb", "rst:0x15 (USB_UART_CHIP_RESET),boot:0x8 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_USB", Information, ""},
		{"other", "rst:0xe (EXT_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", "ESP_RESET_OTHER", Information, "EXT_CPU_RESET"},
		{"download", "rst:0x1 (POWERON_RESET),boot:0x3 (DOWNLOAD_BOOT(UART0/UART1/SDIO_REI_REO_V2))\n", "ESP_BOOT_DOWNLOAD_MODE", Warning, "DOWNLOAD_BOOT(UART0/UART1/SDIO_REI_REO_V2)"},
		{"unsupported mode", "rst:0x1 (POWERON_RESET),boot:0x1b (SPI_FLASH_BOOT)\n", "ESP_BOOT_UNSUPPORTED_MODE", Warning, "SPI_FLASH_BOOT"},
		{"flash read", "flash read err, 1000\n", "ESP_ROM_FLASH_READ_ERROR", Critical, ""},
		{"image magic", "E (52) esp_image: image at 0x10000 has invalid magic byte (nothing flashed here?)\n", "ESP_BOOT_IMAGE_INVALID", Critical, ""},
		{"checksum", "E (78) esp_image: Checksum failed. Calculated 0x5d read 0x2a\n", "ESP_BOOT_IMAGE_CHECKSUM", Error, ""},
		{"hash", "E (80) esp_image: Image hash failed - image is corrupt\n", "ESP_BOOT_IMAGE_HASH", Error, ""},
		{"no app", "E (91) boot: No bootable app partitions in the partition table\n", "ESP_BOOT_NO_APP", Critical, ""},
		{"partition", "E (40) boot: Failed to verify partition table\n", "ESP_BOOT_PARTITION_TABLE", Critical, ""},
		{"partition magic", "E (38) flash_parts: partition 0 invalid magic number 0xffff\n", "ESP_BOOT_PARTITION_TABLE", Critical, ""},
		{"otadata", "E (61) boot: ota data partition invalid, falling back to factory\n", "ESP_BOOT_OTADATA_INVALID", Warning, ""},
		{"chip id", "E (32) boot_comm: mismatch chip ID, expected 9, found 0\n", "ESP_BOOT_CHIP_MISMATCH", Critical, "image chip ID 9, board chip ID 0"},
		{"chip rev", "E (33) boot_comm: Image requires chip rev >= v3.0, but chip is v1.0\n", "ESP_BOOT_CHIP_REVISION", Critical, ""},
		{"panic", xtensaPanic, "ESP_PANIC", Critical, "LoadProhibited"},
		{"riscv panic", "Guru Meditation Error: Core  0 panic'ed (Load access fault). Exception was unhandled.\n", "ESP_PANIC", Critical, "Load access fault"},
		{"int wdt", "Guru Meditation Error: Core  1 panic'ed (Interrupt wdt timeout on CPU1). \n", "ESP_INTERRUPT_WATCHDOG", Critical, "Interrupt wdt timeout on CPU1"},
		{"backtrace", xtensaPanic, "ESP_BACKTRACE", Information, "2 addresses"},
		{"abort", "abort() was called at PC 0x42067cd5 on core 0\n", "ESP_ABORT", Critical, ""},
		{"assert", "assert failed: xQueueGenericSend queue.c:821 (pxQueue)\n", "ESP_ASSERT", Critical, ""},
		{"newlib assert", heapAbort, "ESP_ASSERT", Critical, ""},
		{"brownout", "\r\nBrownout detector was triggered\r\n\r\n", "ESP_BROWNOUT", Error, ""},
		{"task wdt", "E (15123) task_wdt: Task watchdog got triggered. The following tasks did not reset the watchdog in time:\n", "ESP_TASK_WATCHDOG", Error, ""},
		{"canary", "Debug exception reason: Stack canary watchpoint triggered (loopTask) \n", "ESP_STACK_OVERFLOW", Critical, ""},
		{"overflow hook", "***ERROR*** A stack overflow in task loopTask has been detected.\n", "ESP_STACK_OVERFLOW", Critical, ""},
		{"smash", "Stack smashing protect failure!\n\nabort() was called at PC 0x400d2138 on core 0\n", "ESP_STACK_SMASHING", Critical, ""},
		{"heap", heapAbort, "ESP_HEAP_CORRUPTION", Critical, ""},
		{"mt probe miss", mtLine("WARN ", "No SX1262 radio with TCXO, Vref 1.800000V"), "MT_RADIO_PROBE_MISS", Information, "SX1262"},
		{"mt probe ok", mtLine("INFO ", "SX1262 init success"), "MT_RADIO_INIT_OK", Information, "SX1262"},
		{"mt sx126x", mtLine("INFO ", "SX126x init result -2"), "MT_RADIO_INIT_FAILED", Error, "status -2 (RADIOLIB_ERR_CHIP_NOT_FOUND)"},
		{"mt busytx", mtLine("ERROR", "Hardware Failure! busyTx for more than 60s"), "MT_RADIO_TX_STUCK", Error, ""},
		{"mt region", mtLine("WARN ", "lora rx disabled: Region unset"), "MT_REGION_UNSET", Warning, ""},
		{"mt region tx", mtLine("WARN ", "send - lora tx disabled: Region unset"), "MT_REGION_UNSET", Warning, ""},
		{"mt 2.4", mtLine("WARN ", "LoRa chip does not support 2.4GHz. Revert to unset"), "MT_REGION_CHIP_MISMATCH", Warning, ""},
		{"mt display", mtLine("DEBUG", "Error: SSD1306 not detected!"), "MT_DISPLAY_NOT_DETECTED", Warning, ""},
		{"mt save", mtLine("ERROR", "Failed to save to disk, retrying"), "MT_FLASH_SAVE_FAILED", Warning, ""},
		{"mt critical", mtLine("ERROR", "NOTE! Record critical error 3 at src/main.cpp:1036"), "MT_CRITICAL_NO_RADIO", Critical, ""},
		{"mt critical address", mtLine("ERROR", "NOTE! Record critical error 9, address=0x0"), "MT_CRITICAL_BROWNOUT", Error, ""},
		{"mt critical unknown", mtLine("ERROR", "NOTE! Record critical error 99 at src/x.cpp:1"), "MT_CRITICAL_UNKNOWN", Warning, "code 99"},
		{"mc radio", "ERROR: radio init failed: -707\r\n", "MC_RADIO_INIT_FAILED", Critical, "status -707 (RADIOLIB_ERR_SPI_CMD_FAILED)"},
		{"mc radio other", "ERROR: radio init failed: -12\r\n", "MC_RADIO_INIT_FAILED", Critical, "status -12"},
		{"nothing", "hello world\n", "NOTHING_RECOGNISED", Information, ""},
		{"empty", " \r\n ", "NO_DATA", Information, ""},
	}
	covered := map[string]bool{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Decode([]byte(c.in), DecodeOptions{})
			f, ok := codes(r)[c.code]
			if !ok {
				t.Fatalf("missing %s in %+v", c.code, r.Findings)
			}
			if f.Severity != c.sev || f.Guidance == "" || f.Title == "" || len(f.Sources) == 0 || f.Count < 1 {
				t.Fatalf("bad finding %+v", f)
			}
			if c.detail != "" && f.Detail != c.detail {
				t.Fatalf("detail %q, want %q", f.Detail, c.detail)
			}
			if r.Severity.rank() < f.Severity.rank() {
				t.Fatalf("result severity %s below finding %s", r.Severity, f.Severity)
			}
		})
		covered[c.code] = true
	}
	// Every Meshtastic critical code decodes to its own finding.
	for v, name := range meshpb.CriticalErrorCode_name {
		r := Decode([]byte(mtLine("ERROR", "NOTE! Record critical error "+strconv.Itoa(int(v))+" at src/a.cpp:1")), DecodeOptions{})
		if _, ok := codes(r)["MT_CRITICAL_"+name]; !ok {
			t.Fatalf("critical %d (%s) not decoded: %+v", v, name, r.Findings)
		}
		covered["MT_CRITICAL_"+name] = true
	}
	covered["SERIAL_UNREADABLE"], covered["SERIAL_MESHTASTIC_API"], covered["BOOT_LOOP"] = true, true, true // TestDecodeGarbage, TestBootLoop
	for _, d := range Catalogue() {
		if strings.HasPrefix(d.Code, "CONN_") || strings.HasPrefix(d.Code, "BLE_") || strings.HasPrefix(d.Code, "ENV_") {
			continue // classification and environment codes: classify_test.go, environment_test.go
		}
		if !covered[d.Code] {
			t.Errorf("decoder code %s has no table test", d.Code)
		}
	}
}

func TestDecodePanicReport(t *testing.T) {
	r := Decode([]byte(romPowerOn+xtensaPanic), DecodeOptions{})
	if len(r.Panics) != 1 {
		t.Fatalf("panics %+v", r.Panics)
	}
	p := r.Panics[0]
	if p.Kind != "exception" || p.Reason != "LoadProhibited" || p.Core == nil || *p.Core != 0 || !p.RegisterDump || p.Symbolised {
		t.Fatalf("panic %+v", p)
	}
	if strings.Join(p.Backtrace, " ") != "0x400e14ed 0x400d0802" || p.ELFSHA256 != elfHash {
		t.Fatalf("backtrace %v elf %q", p.Backtrace, p.ELFSHA256)
	}
	if len(r.Resets) != 2 || r.Resets[1].Reason != "SW_CPU_RESET" || r.Resets[1].Code != 12 || r.Resets[1].BootCode != 0x13 {
		t.Fatalf("resets %+v", r.Resets)
	}
	bt := codes(r)["ESP_BACKTRACE"]
	if !strings.Contains(bt.Guidance, "ELF") || !strings.Contains(bt.Guidance, "does not symbolise") {
		t.Fatal("backtrace guidance must state symbolisation needs the ELF:", bt.Guidance)
	}
	// Findings are ordered most serious first.
	if r.Findings[0].Severity != Critical {
		t.Fatalf("order %+v", r.Findings)
	}
}

func TestDecodeCorruptedBacktraceAndAbortChain(t *testing.T) {
	in := "abort() was called at PC 0x400d2138 on core 0\n\nBacktrace: 0x4008e6c0:0x3ffc1780 0x4008e8b7:0x3ffc17a0 |<-CORRUPTED\n"
	r := Decode([]byte(in), DecodeOptions{})
	if len(r.Panics) != 1 || r.Panics[0].Kind != "abort" || !r.Panics[0].BacktraceCorrupted || len(r.Panics[0].Backtrace) != 2 {
		t.Fatalf("%+v", r.Panics)
	}
	// An assertion followed by abort() is one crash report, not two.
	r = Decode([]byte(heapAbort), DecodeOptions{})
	if len(r.Panics) != 1 || r.Panics[0].Kind != "assert" {
		t.Fatalf("%+v", r.Panics)
	}
	// The assertion's build path is redacted to its file name.
	if e := codes(r)["ESP_ASSERT"].Evidence; strings.Contains(e, "/Users/user") || !strings.Contains(e, "multi_heap_poisoning.c") {
		t.Fatal(e)
	}
}

func TestBootLoop(t *testing.T) {
	crash := "Guru Meditation Error: Core  0 panic'ed (IllegalInstruction). Exception was unhandled.\r\nRebooting...\r\n" +
		"rst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\r\n"
	two := romPowerOn + crash + crash
	if _, ok := codes(Decode([]byte(two), DecodeOptions{}))["BOOT_LOOP"]; ok {
		t.Fatal("two restarts are not a loop")
	}
	three := two + crash
	r := Decode([]byte(three), DecodeOptions{Window: 8 * time.Second})
	f, ok := codes(r)["BOOT_LOOP"]
	if !ok || f.Detail != "3 restarts in 8.0 s" || r.WindowSeconds != 8 {
		t.Fatalf("%+v window %v", f, r.WindowSeconds)
	}
	if len(r.Panics) != 3 || codes(r)["ESP_PANIC"].Count != 3 {
		t.Fatalf("panics %d count %d", len(r.Panics), codes(r)["ESP_PANIC"].Count)
	}
	// Brownouts without ROM lines (console on USB CDC) still count.
	brown := strings.Repeat("Brownout detector was triggered\r\n", 3)
	if _, ok := codes(Decode([]byte(brown), DecodeOptions{}))["BOOT_LOOP"]; !ok {
		t.Fatal("brownout loop not detected")
	}
}

func TestDecodeGarbageAndFrames(t *testing.T) {
	garbage := bytes.Repeat([]byte{0xfe, 0x01, 0x80, 'a', 0x00, 0xff, 0x9c, 0x13}, 64)
	r := Decode(garbage, DecodeOptions{})
	if _, ok := codes(r)["SERIAL_UNREADABLE"]; !ok || r.UnreadablePercent < 50 {
		t.Fatalf("%d%% %+v", r.UnreadablePercent, r.Findings)
	}
	// Meshtastic API frames (StreamAPI.h: 0x94 0xC3 + length) are recognised, not called garbage.
	frame := []byte{0x94, 0xc3, 0x00, 0x04, 0x08, 0x01, 0x10, 0x02}
	r = Decode(bytes.Repeat(frame, 8), DecodeOptions{})
	c := codes(r)
	if _, ok := c["SERIAL_MESHTASTIC_API"]; !ok {
		t.Fatalf("%+v", r.Findings)
	}
	if _, ok := c["SERIAL_UNREADABLE"]; ok {
		t.Fatal("frames reported as unreadable")
	}
	// A short burst of noise (for example a reset glitch) is not judged.
	if _, ok := codes(Decode([]byte{0xff, 0x00, 0xfe}, DecodeOptions{}))["SERIAL_UNREADABLE"]; ok {
		t.Fatal("short noise judged")
	}
}

func TestDecodePartialAndControlInput(t *testing.T) {
	// Lone CR line endings, a NUL, an unterminated final line, invalid UTF-8
	// and ANSI colour sequences must not hide a message.
	in := "noise\x00\x01\rrst:0xf (RTCWDT_BROWN_OUT_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\r\xff\xfe" +
		"\x1b[0;31mE (52) esp_image: image at 0x10000 has invalid magic byte (nothing flashed here?)\x1b[0m"
	r := Decode([]byte(in), DecodeOptions{})
	c := codes(r)
	if _, ok := c["ESP_RESET_BROWNOUT"]; !ok {
		t.Fatalf("%+v", r.Findings)
	}
	if f, ok := c["ESP_BOOT_IMAGE_INVALID"]; !ok || strings.Contains(f.Evidence, "\x1b") {
		t.Fatalf("%+v", f)
	}
	// A line split mid-message (partial capture) is not matched as a whole.
	if _, ok := codes(Decode([]byte("Guru Meditation Err"), DecodeOptions{}))["ESP_PANIC"]; ok {
		t.Fatal("partial line matched")
	}
	// Truncated reset line (no boot mode) is ignored rather than misread.
	if r := Decode([]byte("rst:0xc (SW_CPU_RESET),bo"), DecodeOptions{}); len(r.Resets) != 0 {
		t.Fatalf("%+v", r.Resets)
	}
}

func TestDecodeBounds(t *testing.T) {
	head := "flash read err, 1000\n"
	tail := "Brownout detector was triggered\n"
	pad := strings.Repeat("x", 100) + "\n"
	big := head + strings.Repeat(pad, MaxInputBytes/len(pad)+10) + tail
	r := Decode([]byte(big), DecodeOptions{})
	c := codes(r)
	if !r.Truncated || r.Bytes != len(big) {
		t.Fatalf("truncated %v bytes %d", r.Truncated, r.Bytes)
	}
	if _, ok := c["ESP_ROM_FLASH_READ_ERROR"]; ok {
		t.Fatal("head beyond the bound was decoded")
	}
	if _, ok := c["ESP_BROWNOUT"]; !ok {
		t.Fatal("tail not decoded")
	}
	long := "Brownout detector was triggered " + strings.Repeat("y", 5000) + "\n"
	r = Decode([]byte(long), DecodeOptions{})
	if e := codes(r)["ESP_BROWNOUT"].Evidence; len(e) > MaxLineBytes {
		t.Fatalf("evidence %d bytes", len(e))
	}
	var many strings.Builder
	for i := 0; i < MaxPanics*3; i++ {
		many.WriteString("Guru Meditation Error: Core  0 panic'ed (IllegalInstruction). Exception was unhandled.\n")
		many.WriteString("Backtrace:" + strings.Repeat(" 0x400e14ed:0x3ffb5030", MaxBacktrace*2) + "\n")
	}
	many.WriteString(strings.Repeat("rst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n", MaxResets*2))
	r = Decode([]byte(many.String()), DecodeOptions{})
	if len(r.Panics) != MaxPanics || len(r.Resets) != MaxResets || len(r.Findings) > MaxFindings {
		t.Fatalf("panics %d resets %d findings %d", len(r.Panics), len(r.Resets), len(r.Findings))
	}
	for _, p := range r.Panics {
		if len(p.Backtrace) > MaxBacktrace {
			t.Fatalf("backtrace %d", len(p.Backtrace))
		}
	}
}

func TestDecodeEvidenceRedacted(t *testing.T) {
	line := mtLine("ERROR", "NOTE! Record critical error 3 at /home/alice/fw/src/main.cpp:1036 from=0x1234abcd peer 01:23:45:67:89:AB")
	r := Decode([]byte(line), DecodeOptions{})
	e := codes(r)["MT_CRITICAL_NO_RADIO"].Evidence
	for _, secret := range []string{"alice", "1234abcd", "01:23:45:67:89:AB"} {
		if strings.Contains(e, secret) {
			t.Fatalf("%q survived in %q", secret, e)
		}
	}
	if !strings.Contains(e, "main.cpp") {
		t.Fatal(e)
	}
}

func TestSeverityMax(t *testing.T) {
	if Information.Max(Critical) != Critical || Critical.Max(Warning) != Critical || Severity("").Max(Information) != Information {
		t.Fatal("severity order")
	}
}

func TestCatalogueComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range Catalogue() {
		if seen[d.Code] || d.Title == "" || d.Guidance == "" || len(d.Sources) == 0 || d.Severity.rank() < 0 {
			t.Fatalf("bad definition %+v", d)
		}
		seen[d.Code] = true
		for _, word := range []string{"fixed", "repaired automatically", "will fix", "resolves"} {
			if strings.Contains(strings.ToLower(d.Guidance), word) {
				t.Fatalf("%s guidance claims a repair: %q", d.Code, d.Guidance)
			}
		}
	}
	if _, ok := Lookup("ESP_PANIC"); !ok {
		t.Fatal("lookup")
	}
}
