package diagnostics

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// Errors raised by this package.
var (
	// ErrPortOwned refuses a capture on a port a radio session (or another
	// capture) has reserved.
	ErrPortOwned = errors.New("serial port is in use by a radio session in MeshBridge; disconnect that radio first")
	// ErrConfirmRequired refuses a capture without explicit confirmation.
	ErrConfirmRequired = errors.New("opening the port may restart the radio; set confirm to capture")
	// ErrBluetoothAdapter is a Bluetooth adapter that is missing, off or blocked.
	//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
	ErrBluetoothAdapter = errors.New("Bluetooth adapter unavailable")
)

// Classification is a structured troubleshooting code for a connection
// failure. Detail is the redacted underlying error text.
type Classification struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Guidance string   `json:"guidance"`
	Detail   string   `json:"detail,omitempty"`
	Sources  []string `json:"sources"`
}

var (
	connPortInUse = define(Definition{Code: "CONN_PORT_IN_USE", Severity: Error, Title: "Serial port in use",
		Guidance: "Another program has the port open (a serial monitor, a flashing tool, another MeshBridge window or a vendor app). Close it and try again. On Windows, \"Access is denied\" for a COM port usually means this.",
		Sources:  []string{srcWinSystemErrors, srcLinuxErrno}})
	connPortReserved = define(Definition{Code: "CONN_PORT_RESERVED", Severity: Warning, Title: "Port reserved by another radio in MeshBridge",
		Guidance: "Another radio session in this MeshBridge instance owns the port (or a diagnostic capture is running). Disconnect that session first.",
		Sources:  []string{srcMBHub}})
	connAccessDenied = define(Definition{Code: "CONN_PORT_ACCESS_DENIED", Severity: Error, Title: "No permission to open the serial port",
		Guidance: "The operating system refused access to the device node. On Linux, your account usually needs to be in the group that owns it (often dialout or uucp); see the environment check.",
		Sources:  []string{srcLinuxErrno}})
	connNotFound = define(Definition{Code: "CONN_PORT_NOT_FOUND", Severity: Error, Title: "Serial port not found",
		Guidance: "The port does not exist now. Check the cable (some cables carry power only), refresh the port list, and check the environment report for a missing driver.",
		Sources:  []string{srcWinSystemErrors, srcLinuxErrno}})
	connGone = define(Definition{Code: "CONN_PORT_DISAPPEARED", Severity: Error, Title: "Serial device disconnected",
		Guidance: "The device went away while open: it was unplugged, reset hard enough to drop off USB, or lost power. Check the cable and power, then reconnect.",
		Sources:  []string{srcWinSystemErrors, srcLinuxErrno}})
	connTimeout = define(Definition{Code: "CONN_TIMEOUT", Severity: Warning, Title: "Connection attempt timed out",
		Guidance: "The operation did not finish in time; its outcome is unknown. Check that the device is powered and in range, then try once more.",
		Sources:  []string{srcMBTransport}})
	connNoResponse = define(Definition{Code: "CONN_NO_RESPONSE", Severity: Error, Title: "No response from the radio firmware",
		Guidance: "The port opened but the radio did not complete the protocol handshake. Check that the protocol selected (Meshtastic or MeshCore) matches the firmware on the radio, that the baud rate is 115200, and that the firmware has finished booting; a capture shows what the device prints.",
		Sources:  []string{srcMBSession}})
	connClosed = define(Definition{Code: "CONN_CLOSED", Severity: Warning, Title: "Connection closed",
		Guidance: "The link was closed during use. If this repeats, check the cable, power and whether the radio is rebooting (capture its log).",
		Sources:  []string{srcMBTransport}})
	connCancelled = define(Definition{Code: "CONN_CANCELLED", Severity: Information, Title: "Cancelled",
		Guidance: "The operation was cancelled before it finished.",
		Sources:  []string{srcMBTransport}})
	connUnclassified = define(Definition{Code: "CONN_UNCLASSIFIED", Severity: Warning, Title: "Unrecognised connection error",
		Guidance: "MeshBridge does not recognise this error. The detail shows the redacted error text.",
		Sources:  []string{srcMBTransport}})
	bleUnsupported = define(Definition{Code: "BLE_UNSUPPORTED_OS", Severity: Information, Title: "Native Bluetooth not supported on this operating system",
		Guidance: "MeshBridge's native Bluetooth path runs on Windows only. Use USB serial here.",
		Sources:  []string{srcMBTransport}})
	bleAdapter = define(Definition{Code: "BLE_ADAPTER_UNAVAILABLE", Severity: Error, Title: "Bluetooth adapter missing or off",
		Guidance: "Windows could not start a Bluetooth scan. Check that the computer has a Bluetooth adapter, that Bluetooth is switched on in Settings (and airplane mode is off), and that policy does not block it. The detail shows the Windows Bluetooth error when one was reported.",
		Sources:  []string{srcScanStop, srcWinBluetoothError}})
	blePairing = define(Definition{Code: "BLE_PAIRING_REQUIRED", Severity: Error, Title: "Bluetooth pairing or bonding problem",
		Guidance: "The radio requires an authenticated, encrypted link. Pair it in the Windows Bluetooth settings (entering the radio's PIN there), or remove and re-pair it if the radio was reset or re-flashed, then connect again.",
		Sources:  []string{srcMBTransport}})
	bleService = define(Definition{Code: "BLE_GATT_SERVICE_MISSING", Severity: Error, Title: "Radio GATT service not found",
		Guidance: "The device does not offer the Meshtastic or MeshCore service for the protocol selected. Check the protocol choice and that the device runs Bluetooth-enabled firmware; Windows may also show a stale cached device after a re-flash (remove and re-pair it).",
		Sources:  []string{srcMBTransport}})
	bleChar = define(Definition{Code: "BLE_GATT_CHARACTERISTIC_MISSING", Severity: Error, Title: "Radio GATT characteristic not found",
		Guidance: "The service exists but a required characteristic is missing, so this firmware's Bluetooth profile does not match the pinned contract. Note the firmware version.",
		Sources:  []string{srcMBTransport}})
	bleProfile = define(Definition{Code: "BLE_GATT_PROFILE_MISMATCH", Severity: Error, Title: "Radio GATT profile does not match",
		Guidance: "A characteristic lacks a required property (write, notify or read). The firmware's Bluetooth profile does not match the contract MeshBridge supports; note the firmware version.",
		Sources:  []string{srcMBTransport}})
	bleMTU = define(Definition{Code: "BLE_MTU", Severity: Error, Title: "Bluetooth MTU problem",
		Guidance: "The negotiated packet size is too small or could not be read. Reconnect; if it repeats, remove and re-pair the device.",
		Sources:  []string{srcMBTransport}})
	bleNotify = define(Definition{Code: "BLE_NOTIFY_FAILED", Severity: Error, Title: "Could not subscribe to radio notifications",
		Guidance: "Enabling notifications failed. This often follows a pairing problem; re-pair the radio in Windows and reconnect.",
		Sources:  []string{srcMBTransport}})
	bleTimeout = define(Definition{Code: "BLE_TIMEOUT", Severity: Warning, Title: "Bluetooth operation timed out",
		Guidance: "A Bluetooth operation did not complete; MeshBridge closed the link and did not retry, so the outcome is unknown. Move closer, check the radio is on, and reconnect.",
		Sources:  []string{srcMBTransport}})
	bleDisconnected = define(Definition{Code: "BLE_DISCONNECTED", Severity: Warning, Title: "Bluetooth link lost during use",
		Guidance: "Windows reported the Bluetooth link dropped. Range, interference, the radio rebooting or its battery are the usual causes.",
		Sources:  []string{srcMBTransport}})
	bleLink = define(Definition{Code: "BLE_LINK_PROTOCOL", Severity: Error, Title: "Bluetooth link closed after a protocol bound was exceeded",
		Guidance: "The radio sent more or larger data than the firmware contract allows, and MeshBridge closed the link rather than drop frames. Note the firmware version.",
		Sources:  []string{srcMBTransport}})
	bleScanBusy = define(Definition{Code: "BLE_SCAN_BUSY", Severity: Information, Title: "A Bluetooth scan is already running",
		Guidance: "Wait for the current scan to finish and try again.",
		Sources:  []string{srcMBTransport}})
)

func classification(code string, err string, r *Redactor) Classification {
	d := catalogue[code]
	return Classification{Code: d.Code, Severity: d.Severity, Title: d.Title, Guidance: d.Guidance, Detail: r.String(err), Sources: append([]string(nil), d.Sources...)}
}

// sentinels are checked with errors.Is, in order (more specific first).
var sentinels = []struct {
	err  error
	code string
}{
	{ErrPortOwned, connPortReserved},
	{transport.ErrSerialDisconnected, connGone},
	{ErrBluetoothAdapter, bleAdapter},
	{transport.ErrBLEUnsupported, bleUnsupported},
	{transport.ErrBLEPairingRequired, blePairing},
	{transport.ErrGATTServiceMissing, bleService},
	{transport.ErrGATTCharMissing, bleChar},
	{transport.ErrBLEProfileMismatch, bleProfile},
	{transport.ErrBLEPayloadTooLarge, bleMTU},
	{transport.ErrBLETimeout, bleTimeout},
	{transport.ErrBLEDisconnected, bleDisconnected},
	{transport.ErrBLEReceiveOverflow, bleLink},
	{transport.ErrBLEFrameTooLarge, bleLink},
	{transport.ErrBLEScanBusy, bleScanBusy},
	{context.DeadlineExceeded, connTimeout},
	{os.ErrDeadlineExceeded, connTimeout},
	{context.Canceled, connCancelled},
	{io.EOF, connClosed},
	{io.ErrClosedPipe, connClosed},
}

// Operation prefixes added by transport.gattErr ("Bluetooth %s: %w",
// internal/transport/gatt.go:196) for which no sentinel exists.
var gattOps = []struct {
	prefix, code string
}{
	{"Bluetooth notification subscribe:", bleNotify},
	{"Bluetooth MTU", bleMTU},
}

// Hub reservation message (internal/radios/hub.go:170); the hub defines no
// sentinel for it.
const hubReserved = "endpoint already reserved by radio"

// Classify maps a live transport or session error to a troubleshooting code,
// using errors.Is against the package sentinels and OS error numbers.
func Classify(err error, r *Redactor) Classification {
	if r == nil {
		r = NewRedactor(RedactOptions{})
	}
	if err == nil {
		return Classification{}
	}
	for _, s := range sentinels {
		if errors.Is(err, s.err) {
			return classification(s.code, err.Error(), r)
		}
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if code := errnoClass(errno); code != "" {
			return classification(code, err.Error(), r)
		}
	}
	if code := classifyText(err.Error()); code != "" {
		return classification(code, err.Error(), r)
	}
	return classification(connUnclassified, err.Error(), r)
}

// ClassifyMessage maps a recorded error message (the hub keeps a radio's
// last error as text) to a code. It compares against the Error() text of the
// same sentinels and OS error numbers that Classify uses, so no message
// text is duplicated here.
func ClassifyMessage(msg string, r *Redactor) Classification {
	if r == nil {
		r = NewRedactor(RedactOptions{})
	}
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return Classification{}
	}
	for _, s := range sentinels {
		if strings.Contains(msg, s.err.Error()) {
			return classification(s.code, msg, r)
		}
	}
	for _, e := range errnoTable {
		if strings.Contains(msg, e.errno.Error()) {
			return classification(e.code, msg, r)
		}
	}
	if code := classifyText(msg); code != "" {
		return classification(code, msg, r)
	}
	return classification(connUnclassified, msg, r)
}

func classifyText(msg string) string {
	if strings.Contains(msg, hubReserved) {
		return connPortReserved
	}
	for _, g := range gattOps {
		if strings.Contains(msg, g.prefix) {
			return g.code
		}
	}
	if strings.Contains(msg, syncTimeoutEvent) {
		return connNoResponse
	}
	return ""
}

// syncTimeoutEvent is the session event text for a Meshtastic radio that did
// not complete its configuration handshake (internal/session/session.go:217).
const syncTimeoutEvent = "Meshtastic sync timed out"

func errnoClass(e syscall.Errno) string {
	for _, x := range errnoTable {
		if x.errno == e {
			return x.code
		}
	}
	return ""
}

// ClassifyEvents inspects recent session system events (newest last) and
// returns a classification for the latest failure they describe.
func ClassifyEvents(events []string, r *Redactor) (Classification, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if strings.Contains(ev, syncTimeoutEvent) {
			return classification(connNoResponse, ev, nilSafe(r)), true
		}
		if rest, ok := strings.CutPrefix(ev, "Connection closed: "); ok {
			return ClassifyMessage(rest, r), true
		}
	}
	return Classification{}, false
}

func nilSafe(r *Redactor) *Redactor {
	if r == nil {
		return NewRedactor(RedactOptions{})
	}
	return r
}

var reBTError = regexp.MustCompile(`error code (\d{1,3})\)`)

// bluetoothErrorNames are Windows.Devices.Bluetooth.BluetoothError values.
var bluetoothErrorNames = map[int]string{
	0: "Success", 1: "RadioNotAvailable", 2: "ResourceInUse", 3: "DeviceNotConnected", 4: "OtherError",
	5: "DisabledByPolicy", 6: "NotSupported", 7: "DisabledByUser", 8: "ConsentRequired", 9: "TransportNotSupported",
}

// bluetoothError extracts the BluetoothError the WinRT watcher reported when
// it stopped (stopReason in internal/transport formats it as "error code %d").
func bluetoothError(msg string) (int, string) {
	m := reBTError.FindStringSubmatch(msg)
	if m == nil {
		return -1, ""
	}
	n, _ := strconv.Atoi(m[1])
	return n, bluetoothErrorNames[n]
}
