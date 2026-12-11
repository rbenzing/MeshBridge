//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"
)

// Win32 monitor enumeration. runtime.ScreenGetAll reports monitor sizes only, not where the monitors are, so the
// saved window rectangle is checked against the work areas from EnumDisplayMonitors / GetMonitorInfoW.
var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")

	monitorsMu sync.Mutex
	monitors   []rect
	// One callback for the process lifetime (Windows limits how many Go callbacks can be created).
	monitorCallback = syscall.NewCallback(func(monitor, _, _, _ uintptr) uintptr {
		info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			w := info.work
			monitors = append(monitors, rect{int(w.left), int(w.top), int(w.right), int(w.bottom)})
		}
		return 1
	})
)

type win32Rect struct{ left, top, right, bottom int32 }

type monitorInfo struct {
	size    uint32
	monitor win32Rect
	work    win32Rect
	flags   uint32
}

func monitorWorkAreas() []rect {
	monitorsMu.Lock()
	defer monitorsMu.Unlock()
	monitors = nil
	if ok, _, _ := procEnumDisplayMonitors.Call(0, 0, monitorCallback, 0); ok == 0 {
		return nil
	}
	return append([]rect(nil), monitors...)
}
