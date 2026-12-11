package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// Environment bounds.
const (
	MaxAdapters        = 32
	BluetoothProbeTime = 2 * time.Second
	// DeviceQueryTime bounds the OS device query. A cold PowerShell/CIM start
	// took more than 6 s on a CI runner (about 1.7 s on a warm desktop); 20 s
	// still finishes well inside the 35 s HTTP write deadline.
	DeviceQueryTime    = 20 * time.Second
	environmentTimeout = DeviceQueryTime + BluetoothProbeTime + 3*time.Second
)

// SerialAdapter is one USB serial device the OS reports. Fields that are not
// known on a platform are empty.
type SerialAdapter struct {
	Port        string `json:"port,omitempty"`
	Name        string `json:"name,omitempty"`
	VID         string `json:"vid,omitempty"`
	PID         string `json:"pid,omitempty"`
	Bridge      string `json:"bridge"`
	Driver      string `json:"driver,omitempty"`
	DriverBound bool   `json:"driverBound"`
	Status      string `json:"status,omitempty"`
	ProblemCode int    `json:"problemCode,omitempty"`
	Problem     string `json:"problem,omitempty"`
	InstanceID  string `json:"instanceId,omitempty"` // identifier: only when identifiers are included
	Mode        string `json:"mode,omitempty"`       // Linux device node permissions
	Group       string `json:"group,omitempty"`
	Accessible  *bool  `json:"accessible,omitempty"`
}

// BluetoothAdapter is a Bluetooth radio the OS reports (never a paired
// device: those carry names and addresses).
type BluetoothAdapter struct {
	Name        string `json:"name"`
	Status      string `json:"status,omitempty"`
	ProblemCode int    `json:"problemCode,omitempty"`
	Problem     string `json:"problem,omitempty"`
}

// BluetoothStatus combines the OS adapter list with the native BLE layer.
// State is one of: available, unavailable, unsupported, busy, not-checked.
type BluetoothStatus struct {
	State          string             `json:"state"`
	Adapters       []BluetoothAdapter `json:"adapters"`
	AdaptersListed bool               `json:"adaptersListed"`
	WindowsError   string             `json:"windowsError,omitempty"`
	LastScanError  string             `json:"lastScanError,omitempty"`
	Detail         string             `json:"detail,omitempty"`
}

// Environment is the read-only host check.
type Environment struct {
	OS             string          `json:"os"`
	Arch           string          `json:"arch"`
	SerialAdapters []SerialAdapter `json:"serialAdapters"`
	SerialListed   bool            `json:"serialListed"`
	Bluetooth      BluetoothStatus `json:"bluetooth"`
	Findings       []Finding       `json:"findings"`
	Truncated      bool            `json:"truncated"`
}

// EnvironmentOptions configure CollectEnvironment.
type EnvironmentOptions struct {
	// BluetoothProbe runs a short scan through the native BLE layer to learn
	// whether the adapter is on; discovered devices are discarded.
	BluetoothProbe bool
	Backend        transport.BLEBackend // nil: transport.DefaultBLEBackend()
	LastScanError  string               // from the app's BLE scanner, if any
	Redactor       *Redactor
}

var (
	envNoAdapters = define(Definition{Code: "ENV_NO_SERIAL_ADAPTERS", Severity: Information, Title: "No USB serial adapters found",
		Guidance: "The OS lists no USB serial device. Check the cable (some carry power only), try another USB port, and check that the radio is powered.",
		Sources:  []string{srcWinPnPEntity}})
	envDriverMissing = define(Definition{Code: "ENV_SERIAL_DRIVER_MISSING", Severity: Error, Title: "USB serial adapter has no driver",
		Guidance: "Windows sees the adapter but no driver is installed for it, so no COM port appears. Install the vendor driver for the bridge chip named here (Silicon Labs CP210x, WCH CH34x/CH9102 or FTDI); MeshBridge does not install drivers.",
		Sources:  []string{srcWinPnPEntity}})
	envDeviceProblem = define(Definition{Code: "ENV_SERIAL_DEVICE_PROBLEM", Severity: Error, Title: "USB serial adapter reports a problem",
		Guidance: "Windows reports the device in a problem state (the code and its meaning are shown). Unplugging and reconnecting, or reinstalling its driver from Device Manager, are the usual checks.",
		Sources:  []string{srcWinPnPEntity}})
	envDeviceDisabled = define(Definition{Code: "ENV_SERIAL_DEVICE_DISABLED", Severity: Warning, Title: "USB serial adapter disabled",
		Guidance: "The device is disabled in Device Manager. Enable it there to use it.",
		Sources:  []string{srcWinPnPEntity}})
	envPermission = define(Definition{Code: "ENV_SERIAL_PERMISSION", Severity: Error, Title: "No permission for the serial device",
		Guidance: "Your account cannot read and write this device node. It belongs to the group shown; an administrator can add your account to that group (for example: sudo usermod -aG <group> $USER), after which you sign in again. MeshBridge does not change system settings.",
		Sources:  []string{srcLinuxErrno}})
	envBTNoAdapter = define(Definition{Code: "ENV_BLUETOOTH_NO_ADAPTER", Severity: Warning, Title: "No Bluetooth adapter found",
		Guidance: "Windows lists no Bluetooth radio. Native Bluetooth connections need one; USB serial still works.",
		Sources:  []string{srcWinPnPEntity}})
	envBTProblem = define(Definition{Code: "ENV_BLUETOOTH_ADAPTER_PROBLEM", Severity: Error, Title: "Bluetooth adapter reports a problem",
		Guidance: "Windows reports the Bluetooth adapter in a problem state (the code and meaning are shown). Check Device Manager; a disabled adapter must be enabled there.",
		Sources:  []string{srcWinPnPEntity}})
	envBTUnsupported = define(Definition{Code: "ENV_BLUETOOTH_UNSUPPORTED", Severity: Information, Title: "Native Bluetooth not available on this OS",
		Guidance: "MeshBridge's native Bluetooth path runs on Windows only; use USB serial on this system.",
		Sources:  []string{srcMBTransport}})
)

// Bridge identifies a USB-UART bridge by USB vendor and product ID.
type bridgeID struct {
	vid, pid, name, source string
}

var bridges = []bridgeID{
	{"10C4", "EA60", "Silicon Labs CP210x", srcLinuxCP210x},
	{"10C4", "EA70", "Silicon Labs CP2105", srcLinuxCP210x},
	{"10C4", "EA71", "Silicon Labs CP2108", srcLinuxCP210x},
	{"1A86", "7523", "WCH CH340", srcLinuxCH341},
	{"1A86", "7522", "WCH CH340", srcLinuxCH341},
	{"1A86", "5523", "WCH CH341", srcLinuxCH341},
	{"1A86", "55D4", "WCH CH9102", srcWCHCH343},
	{"0403", "6001", "FTDI FT232R", srcLinuxFTDI},
	{"0403", "6010", "FTDI FT2232", srcLinuxFTDI},
	{"0403", "6014", "FTDI FT232H", srcLinuxFTDI},
	{"0403", "6015", "FTDI FT-X", srcLinuxFTDI},
	{"303A", "1001", "Espressif USB Serial/JTAG (native USB)", srcEsptoolUSBJTAGPID},
}

var bridgeVendors = map[string]string{"10C4": "Silicon Labs", "1A86": "WCH", "0403": "FTDI", "303A": "Espressif (native USB)"}

// Bridge names the USB-UART bridge for a VID/PID pair: a known chip, the
// vendor of a known bridge family, "USB CDC" for a device using the generic
// Windows/Linux CDC driver, or "unknown".
func Bridge(vid, pid, driver string) string {
	vid, pid = strings.ToUpper(vid), strings.ToUpper(pid)
	for _, b := range bridges {
		if b.vid == vid && b.pid == pid {
			return b.name
		}
	}
	if v, ok := bridgeVendors[vid]; ok {
		return v
	}
	switch strings.ToLower(driver) {
	case "usbser", "cdc_acm":
		return "USB CDC"
	}
	return "unknown"
}

func knownVendor(vid string) bool { _, ok := bridgeVendors[strings.ToUpper(vid)]; return ok }

// pnpProblems names Win32_PnPEntity ConfigManagerErrorCode values.
var pnpProblems = map[int]string{
	1: "This device is not configured correctly.", 3: "The driver for this device might be corrupted.",
	10: "This device cannot start.", 12: "This device cannot find enough free resources.",
	18: "Reinstall the drivers for this device.", 19: "Windows cannot start this device because its configuration information is incomplete or damaged.",
	21: "Windows is removing this device.", 22: "This device is disabled.",
	24: "This device is not present, is not working properly, or does not have all its drivers installed.",
	28: "The drivers for this device are not installed.", 31: "This device is not working properly because Windows cannot load the drivers required.",
	39: "Windows cannot load the device driver for this hardware.", 43: "Windows has stopped this device because it has reported problems.",
	45: "Currently, this hardware device is not connected to the computer.", 52: "Windows cannot verify the digital signature for the drivers required for this device.",
}

func pnpProblem(code int) string {
	if s, ok := pnpProblems[code]; ok {
		return s
	}
	return fmt.Sprintf("Device Manager problem code %d.", code)
}

type pnpEntity struct {
	Name                   string `json:"Name"`
	PNPDeviceID            string `json:"PNPDeviceID"`
	PNPClass               string `json:"PNPClass"`
	Status                 string `json:"Status"`
	ConfigManagerErrorCode *int   `json:"ConfigManagerErrorCode"`
	Service                string `json:"Service"`
}

var (
	reVIDPID = regexp.MustCompile(`(?i)VID_([0-9A-F]{4})[&+]PID_([0-9A-F]{4})`)
	reCOM    = regexp.MustCompile(`(?i)\((COM[1-9][0-9]{0,3})\)`)
)

// parsePnP turns the JSON from the Windows PnP query (an object or an array
// of Win32_PnPEntity objects) into serial and Bluetooth adapters. Paired
// Bluetooth devices (BTHENUM, BTHLE, BTHLEDEVICE) are never returned.
func parsePnP(raw []byte) (serial []SerialAdapter, bt []BluetoothAdapter, err error) {
	raw = []byte(strings.TrimSpace(string(raw)))
	var list []pnpEntity
	if len(raw) == 0 {
		return []SerialAdapter{}, []BluetoothAdapter{}, nil
	}
	if raw[0] == '{' {
		var one pnpEntity
		if err = json.Unmarshal(raw, &one); err != nil {
			return nil, nil, err
		}
		list = []pnpEntity{one}
	} else if err = json.Unmarshal(raw, &list); err != nil {
		return nil, nil, err
	}
	serial, bt = []SerialAdapter{}, []BluetoothAdapter{}
	for _, e := range list {
		problem := 0
		if e.ConfigManagerErrorCode != nil {
			problem = *e.ConfigManagerErrorCode
		}
		id := strings.ToUpper(e.PNPDeviceID)
		if strings.EqualFold(e.PNPClass, "Bluetooth") {
			if !(strings.HasPrefix(id, "USB\\") || strings.HasPrefix(id, "PCI\\") || strings.HasPrefix(id, "ACPI\\") || strings.HasPrefix(id, "SDIO\\") || strings.HasPrefix(id, "UART\\")) {
				continue
			}
			a := BluetoothAdapter{Name: cleanText(e.Name), Status: e.Status, ProblemCode: problem}
			if problem != 0 {
				a.Problem = pnpProblem(problem)
			}
			bt = append(bt, a)
			continue
		}
		m := reVIDPID.FindStringSubmatch(id)
		ports := strings.EqualFold(e.PNPClass, "Ports")
		if !ports && (m == nil || !knownVendor(m[1]) || problem == 0 || strings.EqualFold(e.Service, "usbccgp")) {
			// Keep COM ports, plus known bridge chips with a problem (for
			// example no driver), which have no Ports class yet.
			continue
		}
		if ports && m == nil && !strings.HasPrefix(id, "FTDIBUS\\") {
			continue // legacy on-board or virtual COM ports are not USB radios
		}
		a := SerialAdapter{Name: cleanText(e.Name), Driver: e.Service, Status: e.Status, ProblemCode: problem, InstanceID: e.PNPDeviceID}
		if p := reCOM.FindStringSubmatch(e.Name); p != nil {
			a.Port = strings.ToUpper(p[1])
		}
		if m != nil {
			a.VID, a.PID = m[1], m[2]
		}
		a.DriverBound = e.Service != "" && problem != 28
		a.Bridge = Bridge(a.VID, a.PID, e.Service)
		if problem != 0 {
			a.Problem = pnpProblem(problem)
		}
		serial = append(serial, a)
	}
	sort.Slice(serial, func(i, j int) bool { return serial[i].Port+serial[i].Name < serial[j].Port+serial[j].Name })
	return serial, bt, nil
}

func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > 128 {
		s = s[:128]
	}
	return strings.TrimSpace(s)
}

// serialFindings derives findings from the adapter list.
func serialFindings(adapters []SerialAdapter, listed bool, red *Redactor) []Finding {
	var out []Finding
	if listed && len(adapters) == 0 {
		f := catalogue[envNoAdapters].finding()
		f.Count = 1
		out = append(out, f)
	}
	for _, a := range adapters {
		code := ""
		switch {
		case a.Accessible != nil && !*a.Accessible:
			code = envPermission
		case a.ProblemCode == 28 || (a.ProblemCode != 0 && a.Driver == ""):
			code = envDriverMissing
		case a.ProblemCode == 22:
			code = envDeviceDisabled
		case a.ProblemCode != 0:
			code = envDeviceProblem
		}
		if code == "" {
			continue
		}
		f := catalogue[code].finding()
		f.Count = 1
		f.Detail = red.String(adapterLabel(a))
		out = append(out, f)
	}
	return out
}

func adapterLabel(a SerialAdapter) string {
	parts := []string{}
	for _, p := range []string{a.Port, a.Bridge, a.Name} {
		if p != "" && p != "unknown" {
			parts = append(parts, p)
		}
	}
	if a.VID != "" {
		parts = append(parts, "VID "+a.VID+" PID "+a.PID)
	}
	if a.Group != "" {
		parts = append(parts, "group "+a.Group+", mode "+a.Mode)
	}
	if a.Problem != "" {
		parts = append(parts, fmt.Sprintf("code %d: %s", a.ProblemCode, a.Problem))
	}
	return strings.Join(parts, "; ")
}

// ProbeBluetooth asks the native BLE layer to scan for d and reports whether
// the adapter accepted. Advertisements are discarded, nothing connects and
// no setting changes. A scan already running reports "busy".
func ProbeBluetooth(ctx context.Context, b transport.BLEBackend, d time.Duration) (state, windowsError string, err error) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	err = b.Scan(ctx, func(transport.BLEAdvertisement) {})
	switch {
	case err == nil:
		return "available", "", nil
	case errors.Is(err, transport.ErrBLEUnsupported):
		return "unsupported", "", err
	case errors.Is(err, transport.ErrBLEScanBusy):
		return "busy", "", err
	}
	if n, name := bluetoothError(err.Error()); n >= 0 {
		windowsError = fmt.Sprintf("%d (%s)", n, name)
	}
	return "unavailable", windowsError, fmt.Errorf("%w: %w", ErrBluetoothAdapter, err)
}

// CollectEnvironment runs the read-only host checks for this OS.
func CollectEnvironment(ctx context.Context, o EnvironmentOptions) Environment {
	red := nilSafe(o.Redactor)
	ctx, cancel := context.WithTimeout(ctx, environmentTimeout)
	defer cancel()
	env := Environment{OS: runtime.GOOS, Arch: runtime.GOARCH, SerialAdapters: []SerialAdapter{}, Findings: []Finding{}}
	env.Bluetooth = BluetoothStatus{State: "not-checked", Adapters: []BluetoothAdapter{}}
	serial, bt, btListed, err := platformDevices(ctx)
	if err != nil {
		f := classification(connUnclassified, "device list: "+err.Error(), red)
		env.Findings = append(env.Findings, Finding{Code: f.Code, Severity: f.Severity, Title: "Could not list devices", Guidance: f.Guidance, Detail: f.Detail, Count: 1, Sources: f.Sources})
	} else {
		env.SerialListed = true
	}
	if len(serial) > MaxAdapters {
		serial, env.Truncated = serial[:MaxAdapters], true
	}
	for i := range serial {
		if !red.IncludesIdentifiers() {
			serial[i].InstanceID = ""
		} else {
			serial[i].InstanceID = red.String(serial[i].InstanceID)
		}
		serial[i].Name = red.String(serial[i].Name)
	}
	env.SerialAdapters = serial
	env.Findings = append(env.Findings, serialFindings(serial, env.SerialListed, red)...)
	if len(bt) > MaxAdapters {
		bt, env.Truncated = bt[:MaxAdapters], true
	}
	env.Bluetooth.Adapters, env.Bluetooth.AdaptersListed = bt, btListed
	env.Bluetooth.LastScanError = red.String(o.LastScanError)
	if btListed {
		if len(bt) == 0 {
			env.Findings = append(env.Findings, counted(envBTNoAdapter, ""))
		}
		for _, a := range bt {
			if a.ProblemCode != 0 {
				env.Findings = append(env.Findings, counted(envBTProblem, red.String(fmt.Sprintf("%s; code %d: %s", a.Name, a.ProblemCode, a.Problem))))
			}
		}
	}
	if o.BluetoothProbe {
		b := o.Backend
		if b == nil {
			b = transport.DefaultBLEBackend()
		}
		state, winErr, perr := ProbeBluetooth(ctx, b, BluetoothProbeTime)
		env.Bluetooth.State, env.Bluetooth.WindowsError = state, winErr
		if perr != nil {
			c := Classify(perr, red)
			env.Bluetooth.Detail = c.Detail
			if state == "unsupported" {
				env.Findings = append(env.Findings, counted(envBTUnsupported, ""))
			} else if state == "unavailable" {
				env.Findings = append(env.Findings, Finding{Code: c.Code, Severity: c.Severity, Title: c.Title, Guidance: c.Guidance, Detail: c.Detail, Count: 1, Sources: c.Sources})
			}
		}
	} else if runtime.GOOS != "windows" {
		env.Bluetooth.State = "unsupported"
		env.Findings = append(env.Findings, counted(envBTUnsupported, ""))
	}
	sortFindings(env.Findings)
	return env
}

func counted(code, detail string) Finding {
	f := catalogue[code].finding()
	f.Count, f.Detail = 1, detail
	return f
}
