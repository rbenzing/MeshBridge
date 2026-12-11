//go:build windows

package transport

import (
	"fmt"
	"io"
	"unsafe"
)

// Win32 serial control. Function codes and flags from Microsoft Learn:
// EscapeCommFunction (winbase.h): SETRTS 3, CLRRTS 4, SETDTR 5, CLRDTR 6.
// PurgeComm (winbase.h): PURGE_TXCLEAR 0x0004, PURGE_RXCLEAR 0x0008.
var (
	escapeComm = kernel.NewProc("EscapeCommFunction")
	purgeComm  = kernel.NewProc("PurgeComm")
)

const (
	winSETRTS     = 3
	winCLRRTS     = 4
	winSETDTR     = 5
	winCLRDTR     = 6
	purgeTXClear  = 0x0004
	purgeRXClear  = 0x0008
	controlOpenAt = 115200
)

func openControl(address string, baud int) (ControlPort, error) {
	l, err := openSerial(Spec{Kind: "serial", Address: address, Baud: controlOpenAt})
	if err != nil {
		return nil, err
	}
	w := l.(*winLink)
	if baud != controlOpenAt {
		if err := w.SetBaud(baud); err != nil {
			w.Close()
			return nil, err
		}
	}
	return w, nil
}

func (l *winLink) escape(fn uintptr) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return io.ErrClosedPipe
	}
	if r, _, e := escapeComm.Call(uintptr(l.h), fn); r == 0 {
		return fmt.Errorf("EscapeCommFunction: %w", e)
	}
	return nil
}

// SetDTR implements ControlPort.
func (l *winLink) SetDTR(asserted bool) error {
	if asserted {
		return l.escape(winSETDTR)
	}
	return l.escape(winCLRDTR)
}

// SetRTS implements ControlPort.
func (l *winLink) SetRTS(asserted bool) error {
	if asserted {
		return l.escape(winSETRTS)
	}
	return l.escape(winCLRRTS)
}

// SetBaud implements ControlPort. Only the rate changes; the rest of the DCB
// (8N1, line control disabled) set by openSerial is kept.
func (l *winLink) SetBaud(baud int) error {
	if !ValidControlBaud(baud) {
		return fmt.Errorf("unsupported baud rate %d", baud)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return io.ErrClosedPipe
	}
	d := dcb{Length: uint32(unsafe.Sizeof(dcb{}))}
	if err := call(getState, l.h, unsafe.Pointer(&d)); err != nil {
		return err
	}
	d.Baud = uint32(baud)
	return call(setState, l.h, unsafe.Pointer(&d))
}

// Flush implements ControlPort.
func (l *winLink) Flush() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return io.ErrClosedPipe
	}
	if r, _, e := purgeComm.Call(uintptr(l.h), purgeTXClear|purgeRXClear); r == 0 {
		return fmt.Errorf("PurgeComm: %w", e)
	}
	return nil
}
