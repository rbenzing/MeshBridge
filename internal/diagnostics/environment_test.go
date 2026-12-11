package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// pnpFixture has the shape of the Windows CIM query output (Win32_PnPEntity
// fields). Instance IDs and names are synthetic.
const pnpFixture = `[
 {"Name":"Silicon Labs CP210x USB to UART Bridge (COM5)","PNPDeviceID":"USB\\VID_10C4&PID_EA60\\0001","PNPClass":"Ports","Status":"OK","ConfigManagerErrorCode":0,"Service":"silabser"},
 {"Name":"USB-SERIAL CH340","PNPDeviceID":"USB\\VID_1A86&PID_7523\\5&2A3B4C5D&0&2","PNPClass":null,"Status":"Error","ConfigManagerErrorCode":28,"Service":null},
 {"Name":"USB Serial Port (COM12)","PNPDeviceID":"FTDIBUS\\VID_0403+PID_6001+A50285BIA\\0000","PNPClass":"Ports","Status":"OK","ConfigManagerErrorCode":0,"Service":"FTDIBUS"},
 {"Name":"USB Serial Device (COM7)","PNPDeviceID":"USB\\VID_303A&PID_1001&MI_00\\6&1A2B3C4D&0&0000","PNPClass":"Ports","Status":"OK","ConfigManagerErrorCode":0,"Service":"usbser"},
 {"Name":"USB-Enhanced-SERIAL CH9102 (COM9)","PNPDeviceID":"USB\\VID_1A86&PID_55D4\\5&ABC&0&1","PNPClass":"Ports","Status":"Error","ConfigManagerErrorCode":22,"Service":"CH343SER_A64"},
 {"Name":"USB Serial Device (COM14)","PNPDeviceID":"USB\\VID_239A&PID_8029&MI_00\\7&1&0&0000","PNPClass":"Ports","Status":"Error","ConfigManagerErrorCode":10,"Service":"usbser"},
 {"Name":"Communications Port (COM1)","PNPDeviceID":"ACPI\\PNP0501\\0","PNPClass":"Ports","Status":"OK","ConfigManagerErrorCode":0,"Service":"Serial"},
 {"Name":"USB Composite Device","PNPDeviceID":"USB\\VID_303A&PID_1001\\F4:12:FA:00:11:22","PNPClass":"USB","Status":"OK","ConfigManagerErrorCode":0,"Service":"usbccgp"},
 {"Name":"USB Root Hub","PNPDeviceID":"USB\\ROOT_HUB30\\4&1","PNPClass":"USB","Status":"OK","ConfigManagerErrorCode":0,"Service":"USBHUB3"},
 {"Name":"Intel(R) Wireless Bluetooth(R)","PNPDeviceID":"USB\\VID_8087&PID_0026\\5&1","PNPClass":"Bluetooth","Status":"OK","ConfigManagerErrorCode":0,"Service":"BTHUSB"},
 {"Name":"Generic Bluetooth Radio","PNPDeviceID":"USB\\VID_0A12&PID_0001\\6&2","PNPClass":"Bluetooth","Status":"Error","ConfigManagerErrorCode":22,"Service":"BTHUSB"},
 {"Name":"Alice's Meshtastic_a1b2","PNPDeviceID":"BTHLE\\DEV_0123456789AB\\7&1","PNPClass":"Bluetooth","Status":"OK","ConfigManagerErrorCode":0,"Service":"BthLEEnum"},
 {"Name":"Microsoft Bluetooth Enumerator","PNPDeviceID":"BTH\\MS_BTHBRB\\7&2","PNPClass":"Bluetooth","Status":"OK","ConfigManagerErrorCode":0,"Service":"BthEnum"}
]`

func TestParsePnP(t *testing.T) {
	serial, bt, err := parsePnP([]byte(pnpFixture))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]SerialAdapter{}
	for _, a := range serial {
		byName[a.Name] = a
	}
	want := map[string]struct{ port, bridge, vid string }{
		"Silicon Labs CP210x USB to UART Bridge (COM5)": {"COM5", "Silicon Labs CP210x", "10C4"},
		"USB-SERIAL CH340":                  {"", "WCH CH340", "1A86"},
		"USB Serial Port (COM12)":           {"COM12", "FTDI FT232R", "0403"},
		"USB Serial Device (COM7)":          {"COM7", "Espressif USB Serial/JTAG (native USB)", "303A"},
		"USB-Enhanced-SERIAL CH9102 (COM9)": {"COM9", "WCH CH9102", "1A86"},
		"USB Serial Device (COM14)":         {"COM14", "USB CDC", "239A"},
	}
	if len(serial) != len(want) {
		t.Fatalf("got %d adapters: %+v", len(serial), serial)
	}
	for name, w := range want {
		a, ok := byName[name]
		if !ok || a.Port != w.port || a.Bridge != w.bridge || a.VID != w.vid {
			t.Fatalf("%s: %+v", name, a)
		}
	}
	if a := byName["USB-SERIAL CH340"]; a.DriverBound || a.ProblemCode != 28 || !strings.Contains(a.Problem, "drivers") {
		t.Fatalf("%+v", a)
	}
	if a := byName["Silicon Labs CP210x USB to UART Bridge (COM5)"]; !a.DriverBound || a.Driver != "silabser" {
		t.Fatalf("%+v", a)
	}
	if len(bt) != 2 || bt[0].Name != "Intel(R) Wireless Bluetooth(R)" || bt[1].ProblemCode != 22 {
		t.Fatalf("bluetooth %+v", bt)
	}
	for _, a := range bt {
		if strings.Contains(a.Name, "Meshtastic") {
			t.Fatal("paired device listed")
		}
	}
	f := serialFindings(serial, true, NewRedactor(RedactOptions{}))
	got := map[string]int{}
	for _, x := range f {
		got[x.Code]++
	}
	if got["ENV_SERIAL_DRIVER_MISSING"] != 1 || got["ENV_SERIAL_DEVICE_DISABLED"] != 1 || got["ENV_SERIAL_DEVICE_PROBLEM"] != 1 || len(f) != 3 {
		t.Fatalf("%v", got)
	}

	one, _, err := parsePnP([]byte(`{"Name":"Silicon Labs CP210x USB to UART Bridge (COM3)","PNPDeviceID":"USB\\VID_10C4&PID_EA60\\0001","PNPClass":"Ports","Status":"OK","ConfigManagerErrorCode":0,"Service":"silabser"}`))
	if err != nil || len(one) != 1 || one[0].Port != "COM3" {
		t.Fatal(one, err)
	}
	none, nbt, err := parsePnP(nil)
	if err != nil || len(none) != 0 || len(nbt) != 0 {
		t.Fatal(err)
	}
	if f := serialFindings(none, true, NewRedactor(RedactOptions{})); len(f) != 1 || f[0].Code != "ENV_NO_SERIAL_ADAPTERS" {
		t.Fatal(f)
	}
	if _, _, err := parsePnP([]byte("not json")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestBridgeNames(t *testing.T) {
	for _, c := range []struct{ vid, pid, driver, want string }{
		{"10c4", "ea60", "", "Silicon Labs CP210x"},
		{"1A86", "55D4", "", "WCH CH9102"},
		{"0403", "6015", "", "FTDI FT-X"},
		{"1A86", "FFFF", "", "WCH"},
		{"1915", "520F", "cdc_acm", "USB CDC"},
		{"", "", "", "unknown"},
	} {
		if got := Bridge(c.vid, c.pid, c.driver); got != c.want {
			t.Errorf("%v -> %s", c, got)
		}
	}
}

func TestPermissionFinding(t *testing.T) {
	no, yes := false, true
	f := serialFindings([]SerialAdapter{
		{Port: "/dev/ttyUSB0", VID: "10C4", PID: "EA60", Bridge: "Silicon Labs CP210x", Driver: "cp210x", Mode: "-rw-rw----", Group: "dialout", Accessible: &no},
		{Port: "/dev/ttyACM0", Accessible: &yes},
	}, true, NewRedactor(RedactOptions{}))
	if len(f) != 1 || f[0].Code != "ENV_SERIAL_PERMISSION" || !strings.Contains(f[0].Detail, "group dialout") {
		t.Fatalf("%+v", f)
	}
}

func TestProbeBluetooth(t *testing.T) {
	ctx := context.Background()
	state, _, err := ProbeBluetooth(ctx, &fakeBLE{}, 30*time.Millisecond)
	if state != "available" || err != nil {
		t.Fatal(state, err)
	}
	off := &fakeBLE{scan: func(context.Context) error {
		return fmt.Errorf("Bluetooth scan ended by the operating system (adapter off or unavailable): %w", errors.New("failed to stop scanning (error code 1)"))
	}}
	state, winErr, err := ProbeBluetooth(ctx, off, time.Second)
	if state != "unavailable" || winErr != "1 (RadioNotAvailable)" || Classify(err, nil).Code != "BLE_ADAPTER_UNAVAILABLE" {
		t.Fatal(state, winErr, err)
	}
	busy := &fakeBLE{scan: func(context.Context) error { return transport.ErrBLEScanBusy }}
	if state, _, _ := ProbeBluetooth(ctx, busy, time.Second); state != "busy" {
		t.Fatal(state)
	}
	unsup := &fakeBLE{scan: func(context.Context) error { return transport.ErrBLEUnsupported }}
	if state, _, _ := ProbeBluetooth(ctx, unsup, time.Second); state != "unsupported" {
		t.Fatal(state)
	}
}

// CollectEnvironment runs the real read-only OS query (PowerShell CIM on
// Windows, /dev and sysfs on Linux) with a fake Bluetooth backend.
func TestCollectEnvironment(t *testing.T) {
	off := &fakeBLE{scan: func(context.Context) error { return errors.New("failed to stop scanning (error code 7)") }}
	env := CollectEnvironment(context.Background(), EnvironmentOptions{BluetoothProbe: true, Backend: off, LastScanError: "scan failed near 01:23:45:67:89:AB"})
	if env.OS != runtime.GOOS || env.Bluetooth.State != "unavailable" || env.Bluetooth.WindowsError != "7 (DisabledByUser)" {
		t.Fatalf("%+v", env.Bluetooth)
	}
	if strings.Contains(env.Bluetooth.LastScanError, "89:AB") {
		t.Fatal("scan error not redacted")
	}
	found := false
	for _, f := range env.Findings {
		found = found || f.Code == "BLE_ADAPTER_UNAVAILABLE"
	}
	if !found {
		t.Fatalf("%+v", env.Findings)
	}
	for _, a := range env.SerialAdapters {
		if a.InstanceID != "" {
			t.Fatal("instance ID without opt-in")
		}
	}
	if runtime.GOOS == "windows" && !env.SerialListed {
		t.Fatalf("PnP query failed: %+v", env.Findings)
	}
	none := CollectEnvironment(context.Background(), EnvironmentOptions{})
	if runtime.GOOS == "windows" && none.Bluetooth.State != "not-checked" {
		t.Fatal(none.Bluetooth.State)
	}
	if runtime.GOOS != "windows" && none.Bluetooth.State != "unsupported" {
		t.Fatal(none.Bluetooth.State)
	}
}
