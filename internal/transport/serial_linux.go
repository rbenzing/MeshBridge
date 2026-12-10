//go:build linux

package transport

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

func openSerial(s Spec) (Link, error) {
	p := filepath.Clean(s.Address)
	if !strings.HasPrefix(p, "/dev/ttyUSB") && !strings.HasPrefix(p, "/dev/ttyACM") && !strings.HasPrefix(p, "/dev/ttyS") && !strings.HasPrefix(p, "/dev/serial/by-id/") {
		return nil, errors.New("expected a serial device under /dev")
	}
	fd, e := syscall.Open(p, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	fail := func(e error) (Link, error) { syscall.Close(fd); return nil, e }
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCGETS, uintptr(unsafe.Pointer(&t)))
	if errno != 0 {
		return fail(errno)
	}
	speed := map[int]uint32{9600: syscall.B9600, 19200: syscall.B19200, 38400: syscall.B38400, 57600: syscall.B57600, 115200: syscall.B115200, 230400: syscall.B230400}[s.Baud]
	t.Iflag = 0
	t.Oflag = 0
	t.Lflag = 0
	t.Cflag = speed | syscall.CS8 | syscall.CREAD | syscall.CLOCAL
	t.Ispeed = speed
	t.Ospeed = speed
	t.Cc[syscall.VMIN] = 0
	t.Cc[syscall.VTIME] = 0
	_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCSETS, uintptr(unsafe.Pointer(&t)))
	if errno != 0 {
		return fail(errno)
	}
	return &linuxLink{fd: fd}, nil
}

type linuxLink struct {
	mu     sync.Mutex
	fd     int
	closed bool
}

func (l *linuxLink) Read(b []byte) (int, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	n, e := syscall.Read(l.fd, b)
	l.mu.Unlock()
	if e == syscall.EAGAIN || e == syscall.EINTR {
		return 0, nil
	}
	return n, e
}
func (l *linuxLink) Write(b []byte) (int, error) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return 0, io.ErrClosedPipe
		}
		n, e := syscall.Write(l.fd, b)
		l.mu.Unlock()
		if e != syscall.EAGAIN && e != syscall.EINTR {
			return n, e
		}
		if time.Now().After(deadline) {
			return 0, os.ErrDeadlineExceeded
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func (l *linuxLink) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	return syscall.Close(l.fd)
}
func discoverSerial(ctx context.Context) ([]Device, error) {
	out := []Device{}
	for _, pattern := range []string{"/dev/ttyUSB*", "/dev/ttyACM*", "/dev/ttyS*"} {
		paths, _ := filepath.Glob(pattern)
		for _, p := range paths {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			d := Device{Address: p, Name: filepath.Base(p)}
			sys, _ := filepath.EvalSymlinks("/sys/class/tty/" + filepath.Base(p) + "/device")
			for i := 0; i < 8 && sys != "" && sys != "/"; i++ {
				v, e := os.ReadFile(filepath.Join(sys, "idVendor"))
				q, f := os.ReadFile(filepath.Join(sys, "idProduct"))
				if e == nil && f == nil {
					d.VID = strings.ToUpper(strings.TrimSpace(string(v)))
					d.PID = strings.ToUpper(strings.TrimSpace(string(q)))
					if prod, e := os.ReadFile(filepath.Join(sys, "product")); e == nil {
						d.Name = strings.TrimSpace(string(prod))
					}
					break
				}
				sys = filepath.Dir(sys)
			}
			out = append(out, d)
		}
	}
	return out, nil
}
