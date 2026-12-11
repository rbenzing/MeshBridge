//go:build linux

package transport

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"golang.org/x/sys/unix"
)

// openPTY returns a pseudo-terminal pair. The slave side behaves like a tty
// for termios and flush ioctls but has no modem lines, which lets the
// control code run without serial hardware.
func openPTY(t *testing.T) (master, slave int) {
	t.Helper()
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal support: %v", err)
	}
	if err := unix.IoctlSetPointerInt(m, unix.TIOCSPTLCK, 0); err != nil {
		unix.Close(m)
		t.Skipf("unlockpt: %v", err)
	}
	n, err := unix.IoctlGetInt(m, unix.TIOCGPTN)
	if err != nil {
		unix.Close(m)
		t.Skipf("ptsname: %v", err)
	}
	s, err := unix.Open(fmt.Sprintf("/dev/pts/%d", n), unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		unix.Close(m)
		t.Skipf("open pts: %v", err)
	}
	t.Cleanup(func() { unix.Close(m) })
	return m, s
}

func TestLinuxControlBaudAndFlush(t *testing.T) {
	_, s := openPTY(t)
	l := &linuxLink{fd: s}
	defer l.Close()
	for _, b := range []int{460800, 921600, 115200} {
		if err := l.SetBaud(b); err != nil {
			t.Fatalf("SetBaud(%d): %v", b, err)
		}
		tio, err := unix.IoctlGetTermios(s, unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		if got := tio.Cflag & unix.CBAUD; got != controlSpeeds[b] {
			t.Fatalf("SetBaud(%d): cflag speed %#x, want %#x", b, got, controlSpeeds[b])
		}
	}
	if err := l.SetBaud(9600); err == nil {
		t.Fatal("unsupported baud accepted")
	}
	if err := l.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
}

func TestLinuxControlModemLinesReportErrors(t *testing.T) {
	_, s := openPTY(t)
	l := &linuxLink{fd: s}
	defer l.Close()
	// A pty has no modem-control operations; the kernel answers ENOTTY and the
	// error must reach the caller rather than being swallowed.
	if err := l.SetDTR(true); !errors.Is(err, unix.ENOTTY) {
		t.Fatalf("SetDTR on pty: got %v, want ENOTTY", err)
	}
	if err := l.SetRTS(false); !errors.Is(err, unix.ENOTTY) {
		t.Fatalf("SetRTS on pty: got %v, want ENOTTY", err)
	}
}

func TestLinuxControlClosed(t *testing.T) {
	_, s := openPTY(t)
	l := &linuxLink{fd: s}
	l.Close()
	for name, err := range map[string]error{"dtr": l.SetDTR(true), "rts": l.SetRTS(true), "baud": l.SetBaud(115200), "flush": l.Flush()} {
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("%s after close: %v", name, err)
		}
	}
}
