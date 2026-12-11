package firmware

import (
	"strings"
	"time"
)

// Reset sequences that move an ESP chip into the ROM download mode and back.
//
// Source: espressif/esp-pylib v1.2.1 (commit
// 53dda09223aeeb97d4db8cec615609386114215b), esp_pylib/serial_reset.py:
// lines 25-35 (DTR/RTS asserted = pin LOW; DEFAULT_RESET_DELAY 0.05 s),
// lines 111-123 (every RTS write re-applies the current DTR value, the
// Windows usbser.sys workaround), lines 296-329 (classic sequence: DTR off,
// RTS on [EN low]; wait 0.1 s; DTR on [IO0 low], RTS off [EN high]; wait
// reset delay; DTR off), lines 367-391 (USB-Serial-JTAG sequence), lines
// 394-442 (hard reset: RTS on for 0.1 s, then off). esp_pylib/constants.py
// lines 19-30 (Espressif VID 0x303A, USB-Serial-JTAG PID 0x1001; SiLabs
// CP2102C 10C4:EA64 has always-on hardware flow control).
// esptool v5.7.0 esptool/loader.py lines 823-855 (alternate the 0.05 s delay
// with 0.55 s; USB-Serial-JTAG when the port's PID is 0x1001), lines 116
// (seven connection attempts), lines 778-786 (up to five SYNCs per attempt,
// 50 ms apart, input flushed first).
//
// MeshBridge does not implement the flow-control variants (they need the
// HUPCL termios flag and different trailing writes); ports on CP2102C
// bridges must use the manual reset mode.

// ResetMode selects how the chip enters the ROM download mode.
type ResetMode string

const (
	// ResetAuto drives DTR/RTS: the classic auto-reset circuit sequence, or
	// the USB-Serial-JTAG sequence when the port is Espressif 303A:1001.
	ResetAuto ResetMode = "auto"
	// ResetManual changes no modem lines. The operator holds BOOT, presses
	// and releases RESET, then releases BOOT before starting the job, and
	// presses RESET after it ends.
	ResetManual ResetMode = "manual"
)

const (
	espressifVID         = "303A"
	usbSerialJTAGPID     = "1001"
	flowControlBridgeVID = "10C4"
	flowControlBridgePID = "EA64"
	resetDelayShort      = 50 * time.Millisecond
	resetDelayLong       = 550 * time.Millisecond
	resetEnterBoot       = 100 * time.Millisecond
	resetHold            = 100 * time.Millisecond
	usbJTAGSettle        = 100 * time.Millisecond
	syncTriesPerAttempt  = 5
	syncRetryGap         = 50 * time.Millisecond
)

// resetStyle is the concrete line sequence for a plan.
type resetStyle string

const (
	resetClassic resetStyle = "classic-dtr-rts"
	resetUSBJTAG resetStyle = "usb-serial-jtag"
	resetNone    resetStyle = "manual"
)

func isUSBSerialJTAG(p PortInfo) bool {
	return strings.EqualFold(p.USBVID, espressifVID) && strings.EqualFold(p.USBPID, usbSerialJTAGPID)
}

func isFlowControlBridge(p PortInfo) bool {
	return strings.EqualFold(p.USBVID, flowControlBridgeVID) && strings.EqualFold(p.USBPID, flowControlBridgePID)
}

// lines tracks the DTR state so RTS writes can re-apply it.
type lines struct {
	p   Port
	dtr bool
}

func (l *lines) setDTR(v bool) error {
	if err := l.p.SetDTR(v); err != nil {
		return err
	}
	l.dtr = v
	return nil
}

func (l *lines) setRTS(v bool) error {
	if err := l.p.SetRTS(v); err != nil {
		return err
	}
	return l.p.SetDTR(l.dtr)
}

func classicReset(l *lines, delay time.Duration) error {
	steps := []func() error{
		func() error { return l.setDTR(false) }, // IO0 high
		func() error { return l.setRTS(true) },  // EN low: chip in reset
		func() error { time.Sleep(resetEnterBoot); return nil },
		func() error { return l.setDTR(true) },  // IO0 low
		func() error { return l.setRTS(false) }, // EN high: chip leaves reset into download mode
		func() error { time.Sleep(delay); return nil },
		func() error { return l.setDTR(false) }, // IO0 high
	}
	return runSteps(steps)
}

func usbJTAGReset(l *lines) error {
	steps := []func() error{
		func() error { return l.setRTS(false) },
		func() error { return l.setDTR(false) },
		func() error { time.Sleep(usbJTAGSettle); return nil },
		func() error { return l.setDTR(true) },
		func() error { return l.setRTS(false) },
		func() error { time.Sleep(usbJTAGSettle); return nil },
		func() error { return l.setRTS(true) },
		func() error { return l.setDTR(false) },
		func() error { return l.setRTS(true) },
		func() error { time.Sleep(usbJTAGSettle); return nil },
		func() error { return l.setDTR(false) },
		func() error { return l.setRTS(false) },
	}
	return runSteps(steps)
}

func hardReset(l *lines) error {
	return runSteps([]func() error{
		func() error { return l.setRTS(true) },
		func() error { time.Sleep(resetHold); return nil },
		func() error { return l.setRTS(false) },
	})
}

func runSteps(steps []func() error) error {
	for _, s := range steps {
		if err := s(); err != nil {
			return err
		}
	}
	return nil
}
