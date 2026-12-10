//go:build windows

package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

type dataBlob struct {
	size uint32
	data *byte
}

func validateKeyPermissions(os.FileInfo) error { return nil } // DPAPI protects content, not filesystem ACLs.
func syncKeyDirectory(string) error            { return nil } // file itself was flushed; Windows directory fsync is not portable.
func protectKey(b []byte) ([]byte, error)      { return dpapi(b, true) }
func unprotectKey(b []byte) ([]byte, error)    { return dpapi(b, false) }
func dpapi(b []byte, protect bool) ([]byte, error) {
	if len(b) == 0 || len(b) > 16384 {
		return nil, errors.New("invalid DPAPI input")
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	var buf [32768]uint16
	n, _, e := k.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return nil, fmt.Errorf("system directory: %v", e)
	}
	dll, e := syscall.LoadDLL(filepath.Join(syscall.UTF16ToString(buf[:n]), "crypt32.dll"))
	if e != nil {
		return nil, e
	}
	defer dll.Release()
	name := "CryptUnprotectData"
	if protect {
		name = "CryptProtectData"
	}
	p, e := dll.FindProc(name)
	if e != nil {
		return nil, e
	}
	in := dataBlob{uint32(len(b)), &b[0]}
	var out dataBlob
	// CRYPTPROTECT_UI_FORBIDDEN; user scope (not LOCAL_MACHINE).
	r, _, callErr := p.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(b)
	if out.data != nil {
		defer k.NewProc("LocalFree").Call(uintptr(unsafe.Pointer(out.data)))
	}
	if r == 0 {
		return nil, fmt.Errorf("%s: %v", name, callErr)
	}
	if out.data == nil || out.size == 0 || out.size > 16384 {
		return nil, errors.New("invalid DPAPI output")
	}
	raw := unsafe.Slice(out.data, int(out.size))
	result := append([]byte(nil), raw...)
	clear(raw)
	return result, nil
}
