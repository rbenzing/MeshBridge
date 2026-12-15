//go:build windows

package notify

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// NOTIFYICONDATAW, Vista+ layout; pointer alignment follows the Go architecture.
type notifyIconData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	Title               [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}
type winMessage struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}
type windowsSink struct {
	data        notifyIconData
	shell, user *syscall.LazyDLL
	added       bool
}

func utf16(s string) *uint16      { p, _ := syscall.UTF16PtrFromString(s); return p }
func fill(dst []uint16, s string) { clear(dst); v, _ := syscall.UTF16FromString(s); copy(dst, v) }
func OpenPlatform() (Sink, error) {
	u := syscall.NewLazyDLL("user32.dll")
	sh := syscall.NewLazyDLL("shell32.dll")
	if e := u.Load(); e != nil {
		return nil, e
	}
	if e := sh.Load(); e != nil {
		return nil, e
	}
	hwnd, _, e := u.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(utf16("STATIC"))), uintptr(unsafe.Pointer(utf16("MeshBridge Notifications"))), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("create notification window: %v", e)
	}
	s := &windowsSink{user: u, shell: sh}
	s.data.Window = hwnd
	s.data.Size = uint32(unsafe.Sizeof(s.data))
	s.data.ID = 1
	s.data.Flags = 2 | 4
	s.data.Icon, _, _ = u.NewProc("LoadIconW").Call(0, 32512)
	fill(s.data.Tip[:], "MeshBridge notifications")
	if s.data.Icon == 0 || !s.call(0) {
		s.Close()
		return nil, errors.New("notification area unavailable on Windows")
	}
	s.added = true
	return s, nil
}
func (s *windowsSink) call(op uintptr) bool {
	r, _, _ := s.shell.NewProc("Shell_NotifyIconW").Call(op, uintptr(unsafe.Pointer(&s.data)))
	return r != 0
}
func (s *windowsSink) Show(n uint64) error {
	if !s.added {
		return errors.New("notification area unavailable")
	}
	s.data.Flags = 16
	fill(s.data.Title[:], "MeshBridge")
	fill(s.data.Info[:], fmt.Sprintf("%d new mesh message(s). Open MeshBridge to view.", n))
	s.data.InfoFlags = 1 | 16
	s.data.Version = 10000
	if !s.call(1) {
		return errors.New("notification submission failed on Windows")
	}
	return nil
}
func (s *windowsSink) Pump() {
	var m winMessage
	for i := 0; i < 64; i++ {
		r, _, _ := s.user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
		if r == 0 {
			return
		}
		s.user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		s.user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
}
func (s *windowsSink) Close() {
	if s.added {
		s.call(2)
		s.added = false
	}
	if s.data.Window != 0 {
		s.user.NewProc("DestroyWindow").Call(s.data.Window)
		s.data.Window = 0
	}
}
