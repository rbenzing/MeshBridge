//go:build linux

package transport

import (
	"fmt"
	"io"

	"golang.org/x/sys/unix"
)

// Linux serial control through tty ioctls (tty_ioctl(4), ioctl_tty(2)):
// TIOCMBIS/TIOCMBIC set or clear modem bits, TCGETS/TCSETS read and write the
// termios (baud in the CBAUD bits of c_cflag plus c_ispeed/c_ospeed) and
// TCFLSH with TCIOFLUSH discards both queues. golang.org/x/sys/unix supplies
// the per-architecture values; the syscall package lacks B460800, B921600 and
// TCFLSH on amd64.

const controlOpenAt = 115200

var controlSpeeds = map[int]uint32{
	115200: unix.B115200,
	230400: unix.B230400,
	460800: unix.B460800,
	921600: unix.B921600,
}

func openControl(address string, baud int) (ControlPort, error) {
	l, err := openSerial(Spec{Kind: "serial", Address: address, Baud: controlOpenAt})
	if err != nil {
		return nil, err
	}
	p := l.(*linuxLink)
	if baud != controlOpenAt {
		if err := p.SetBaud(baud); err != nil {
			p.Close()
			return nil, err
		}
	}
	return p, nil
}

func (l *linuxLink) modem(req uint, bit int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return io.ErrClosedPipe
	}
	if err := unix.IoctlSetPointerInt(l.fd, req, bit); err != nil {
		return fmt.Errorf("modem line ioctl: %w", err)
	}
	return nil
}

// SetDTR implements ControlPort.
func (l *linuxLink) SetDTR(asserted bool) error {
	if asserted {
		return l.modem(unix.TIOCMBIS, unix.TIOCM_DTR)
	}
	return l.modem(unix.TIOCMBIC, unix.TIOCM_DTR)
}

// SetRTS implements ControlPort.
func (l *linuxLink) SetRTS(asserted bool) error {
	if asserted {
		return l.modem(unix.TIOCMBIS, unix.TIOCM_RTS)
	}
	return l.modem(unix.TIOCMBIC, unix.TIOCM_RTS)
}

// SetBaud implements ControlPort. Only the speed bits change.
func (l *linuxLink) SetBaud(baud int) error {
	speed, ok := controlSpeeds[baud]
	if !ok {
		return fmt.Errorf("unsupported baud rate %d", baud)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return io.ErrClosedPipe
	}
	t, err := unix.IoctlGetTermios(l.fd, unix.TCGETS)
	if err != nil {
		return fmt.Errorf("read termios: %w", err)
	}
	t.Cflag = t.Cflag&^unix.CBAUD | speed
	t.Ispeed = speed
	t.Ospeed = speed
	if err := unix.IoctlSetTermios(l.fd, unix.TCSETS, t); err != nil {
		return fmt.Errorf("write termios: %w", err)
	}
	return nil
}

// Flush implements ControlPort.
func (l *linuxLink) Flush() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return io.ErrClosedPipe
	}
	if err := unix.IoctlSetInt(l.fd, unix.TCFLSH, unix.TCIOFLUSH); err != nil {
		return fmt.Errorf("flush: %w", err)
	}
	return nil
}
