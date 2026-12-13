//go:build windows

package transport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A USB serial device removed while open makes ReadFile/WriteFile fail with
// Win32 errors whose text means nothing to a user (seen on a CP2102 Heltec V3:
// 22 "The device does not recognize the command." and 995 "The I/O operation
// has been aborted ..."). The link reports them as ErrSerialDisconnected and
// keeps the Win32 error for errors.Is.
func TestLinkErrorReportsUnplugPlainly(t *testing.T) {
	for _, no := range []syscall.Errno{21, 22, 31, 995, 1167} {
		err := linkError(no)
		if !errors.Is(err, ErrSerialDisconnected) || !errors.Is(err, no) {
			t.Errorf("errno %d: %v does not wrap ErrSerialDisconnected and the errno", no, err)
		}
		if err.Error() != ErrSerialDisconnected.Error() || strings.Contains(err.Error(), no.Error()) {
			t.Errorf("errno %d: message %q, want only %q", no, err, ErrSerialDisconnected)
		}
	}
	wrapped := fmt.Errorf("read: %w", syscall.Errno(22))
	if !errors.Is(linkError(wrapped), ErrSerialDisconnected) {
		t.Error("a wrapped device-gone errno is not recognised")
	}
}

func TestLinkErrorKeepsOtherErrors(t *testing.T) {
	if linkError(nil) != nil {
		t.Error("nil error changed")
	}
	for _, err := range []error{syscall.Errno(5), syscall.Errno(121), errors.New("other")} {
		if got := linkError(err); got != err {
			t.Errorf("%v became %v", err, got)
		}
	}
}

func TestPortDeviceReadsNameAndUSBIDs(t *testing.T) {
	cases := []struct {
		name, instance string
		want           Device
		ok             bool
	}{
		{"Silicon Labs CP210x USB to UART Bridge (COM14)", `USB\VID_10C4&PID_EA60\0001`, Device{Address: "COM14", Name: "Silicon Labs CP210x USB to UART Bridge (COM14)", VID: "10C4", PID: "EA60"}, true},
		{"USB Serial Device (com7)", `usb\vid_239a&pid_8029&mi_00\7&1`, Device{Address: "COM7", Name: "USB Serial Device (com7)", VID: "239A", PID: "8029"}, true},
		{"Intel(R) Active Management Technology - SOL (COM3)", `PCI\VEN_8086&DEV_51E3\3&1`, Device{Address: "COM3", Name: "Intel(R) Active Management Technology - SOL (COM3)"}, true},
		{"ECP Printer Port (LPT1)", `ACPI\PNP0401\1`, Device{}, false},
		{"", `USB\VID_10C4&PID_EA60\0001`, Device{}, false},
	}
	for _, c := range cases {
		got, ok := portDevice(c.name, c.instance)
		if ok != c.ok || got != c.want {
			t.Errorf("portDevice(%q, %q) = %+v, %v; want %+v, %v", c.name, c.instance, got, ok, c.want, c.ok)
		}
	}
}

// Discovery asks Windows directly. It used to run PowerShell with a 4 s limit,
// which under load gave up and returned bare port names without USB IDs.
func TestDiscoverSerialIsFastAndConsistent(t *testing.T) {
	start := time.Now()
	devices, err := discoverSerial(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("discovery took %v", took)
	}
	seen := map[string]bool{}
	for _, d := range devices {
		if !comPattern.MatchString(d.Address) || seen[d.Address] {
			t.Fatalf("bad or duplicate address in %+v", devices)
		}
		seen[d.Address] = true
	}
	t.Logf("%d ports in %v", len(devices), time.Since(start))
}
