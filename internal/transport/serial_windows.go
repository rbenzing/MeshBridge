//go:build windows

package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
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
	return int(n), linkError(e)
}
func (l *winLink) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, io.ErrClosedPipe
	}
	var n uint32
	e := syscall.WriteFile(l.h, b, &n, nil)
	return int(n), linkError(e)
}

// goneErrnos are the Win32 errors ReadFile/WriteFile return once a USB serial
// device is removed while open (a CP2102 gives 22 ERROR_BAD_COMMAND or 995
// ERROR_OPERATION_ABORTED; 21, 31 and 1167 mean the same).
var goneErrnos = []syscall.Errno{21, 22, 31, 995, 1167}

// serialGone shows users ErrSerialDisconnected instead of the Win32 text,
// and keeps the Win32 error for errors.Is.
type serialGone struct{ cause error }

func (e serialGone) Error() string   { return ErrSerialDisconnected.Error() }
func (e serialGone) Unwrap() []error { return []error{ErrSerialDisconnected, e.cause} }

func linkError(e error) error {
	var no syscall.Errno
	if errors.As(e, &no) && slices.Contains(goneErrnos, no) {
		return serialGone{e}
	}
	return e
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

// The Ports device class (GUID_DEVCLASS_PORTS) and the SetupAPI calls that list its present devices.
var (
	setupapi        = syscall.NewLazyDLL("setupapi.dll")
	getClassDevs    = setupapi.NewProc("SetupDiGetClassDevsW")
	enumDeviceInfo  = setupapi.NewProc("SetupDiEnumDeviceInfo")
	getRegProperty  = setupapi.NewProc("SetupDiGetDeviceRegistryPropertyW")
	getInstanceID   = setupapi.NewProc("SetupDiGetDeviceInstanceIdW")
	destroyInfoList = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	portsClass      = struct {
		a    uint32
		b, c uint16
		d    [8]byte
	}{0x4D36E978, 0xE325, 0x11CE, [8]byte{0xBF, 0xC1, 0x08, 0x00, 0x2B, 0xE1, 0x03, 0x18}}
)

type devInfoData struct {
	Size     uint32
	Class    [16]byte
	DevInst  uint32
	Reserved uintptr
}

const (
	digcfPresent      = 0x2
	spdrpFriendlyName = 0x0C
)

// discoverSerial lists COM ports with their USB vendor and product IDs from SetupAPI, then adds any
// other COM device name the system knows (QueryDosDevice) without IDs.
func discoverSerial(ctx context.Context) ([]Device, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	out := setupPorts()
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

// setupPorts reads the present devices of the Ports class. A failure leaves discovery to QueryDosDevice.
func setupPorts() []Device {
	h, _, _ := getClassDevs.Call(uintptr(unsafe.Pointer(&portsClass)), 0, 0, digcfPresent)
	if h == 0 || h == ^uintptr(0) {
		return nil
	}
	defer destroyInfoList.Call(h)
	out := []Device{}
	for i := 0; ; i++ {
		info := devInfoData{Size: uint32(unsafe.Sizeof(devInfoData{}))}
		if r, _, _ := enumDeviceInfo.Call(h, uintptr(i), uintptr(unsafe.Pointer(&info))); r == 0 {
			return out
		}
		name := make([]uint16, 256)
		getRegProperty.Call(h, uintptr(unsafe.Pointer(&info)), spdrpFriendlyName, 0, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), 0)
		id := make([]uint16, 512)
		getInstanceID.Call(h, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&id[0])), uintptr(len(id)), 0)
		if d, ok := portDevice(syscall.UTF16ToString(name), syscall.UTF16ToString(id)); ok {
			out = append(out, d)
		}
	}
}

// portDevice reads the COM name from a friendly name such as "... (COM14)" and the USB IDs from a
// device instance ID such as USB\VID_10C4&PID_EA60\0001.
func portDevice(name, instance string) (Device, bool) {
	p := portPattern.FindStringSubmatch(name)
	if len(p) < 2 {
		return Device{}, false
	}
	d := Device{Address: strings.ToUpper(p[1]), Name: name}
	if u := usbPattern.FindStringSubmatch(instance); len(u) == 3 {
		d.VID = strings.ToUpper(u[1])
		d.PID = strings.ToUpper(u[2])
	}
	return d, true
}
