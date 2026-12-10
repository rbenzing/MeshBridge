//go:build windows

package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var getState = kernel.NewProc("GetCommState")
var setState = kernel.NewProc("SetCommState")
var setTimeouts = kernel.NewProc("SetCommTimeouts")
var queryDos = kernel.NewProc("QueryDosDeviceW")

type dcb struct {
	Length, Baud, Flags                                                        uint32
	Reserved, XonLim, XoffLim                                                  uint16
	ByteSize, Parity, StopBits, XonChar, XoffChar, ErrorChar, EofChar, EvtChar byte
	Reserved1                                                                  uint16
}
type commTimeouts struct{ ReadInterval, ReadMultiplier, ReadConstant, WriteMultiplier, WriteConstant uint32 }

var comPattern = regexp.MustCompile(`(?i)^COM[1-9][0-9]{0,3}$`)
var portPattern = regexp.MustCompile(`(?i)\((COM[1-9][0-9]{0,3})\)`)
var usbPattern = regexp.MustCompile(`(?i)VID_([0-9A-F]{4})&PID_([0-9A-F]{4})`)

func call(p *syscall.LazyProc, h syscall.Handle, ptr unsafe.Pointer) error {
	r, _, e := p.Call(uintptr(h), uintptr(ptr))
	if r == 0 {
		return fmt.Errorf("%s: %w", p.Name, e)
	}
	return nil
}
func openSerial(s Spec) (Link, error) {
	if !comPattern.MatchString(s.Address) {
		return nil, errors.New("expected COM port name")
	}
	p, e := syscall.UTF16PtrFromString(`\\.\` + strings.ToUpper(s.Address))
	if e != nil {
		return nil, e
	}
	h, e := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if e != nil {
		return nil, e
	}
	fail := func(e error) (Link, error) { syscall.CloseHandle(h); return nil, e }
	d := dcb{Length: uint32(unsafe.Sizeof(dcb{}))}
	if e = call(getState, h, unsafe.Pointer(&d)); e != nil {
		return fail(e)
	}
	d.Baud = uint32(s.Baud)
	d.Flags = 1
	d.ByteSize = 8
	d.Parity = 0
	d.StopBits = 0
	if e = call(setState, h, unsafe.Pointer(&d)); e != nil {
		return fail(e)
	}
	t := commTimeouts{ReadInterval: 0xffffffff, ReadConstant: 100, WriteConstant: 1500}
	if e = call(setTimeouts, h, unsafe.Pointer(&t)); e != nil {
		return fail(e)
	}
	return &winLink{h: h}, nil
}

type winLink struct {
	mu     sync.Mutex
	h      syscall.Handle
	closed bool
}

func (l *winLink) Read(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, io.ErrClosedPipe
	}
	var n uint32
	e := syscall.ReadFile(l.h, b, &n, nil)
	return int(n), e
}
func (l *winLink) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, io.ErrClosedPipe
	}
	var n uint32
	e := syscall.WriteFile(l.h, b, &n, nil)
	return int(n), e
}
func (l *winLink) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	return syscall.CloseHandle(l.h)
}
func discoverSerial(ctx context.Context) ([]Device, error) {
	out := []Device{}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	script := `Get-CimInstance Win32_PnPEntity -Filter "PNPClass='Ports'" | Select-Object Name,PNPDeviceID | ConvertTo-Json -Compress`
	raw, e := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if e == nil {
		var entries []struct{ Name, PNPDeviceID string }
		if len(raw) > 0 {
			if json.Unmarshal(raw, &entries) != nil {
				var one struct{ Name, PNPDeviceID string }
				if json.Unmarshal(raw, &one) == nil {
					entries = append(entries, one)
				}
			}
		}
		for _, entry := range entries {
			p := portPattern.FindStringSubmatch(entry.Name)
			if len(p) < 2 {
				continue
			}
			d := Device{Address: strings.ToUpper(p[1]), Name: entry.Name}
			if u := usbPattern.FindStringSubmatch(entry.PNPDeviceID); len(u) == 3 {
				d.VID = strings.ToUpper(u[1])
				d.PID = strings.ToUpper(u[2])
			}
			out = append(out, d)
		}
	}
	known := map[string]bool{}
	for _, d := range out {
		known[d.Address] = true
	}
	for i := 1; i <= 256; i++ {
		name := "COM" + strconv.Itoa(i)
		if known[name] {
			continue
		}
		p, _ := syscall.UTF16PtrFromString(name)
		buf := make([]uint16, 512)
		r, _, _ := queryDos.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if r != 0 {
			out = append(out, Device{Address: name, Name: name})
		}
	}
	return out, nil
}
