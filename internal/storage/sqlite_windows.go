//go:build windows && (amd64 || arm64)

package storage

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"
)

type nativeDB struct {
	p     uintptr
	procs map[string]*syscall.Proc
	copy  *syscall.LazyProc
}

func openNative(path string) (native, error) {
	// Absolute System32 path prevents application-directory DLL substitution.
	k := syscall.NewLazyDLL("kernel32.dll")
	var buf [32768]uint16
	n, _, e := k.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return nil, fmt.Errorf("system directory: %v", e)
	}
	dll, e := syscall.LoadDLL(filepath.Join(syscall.UTF16ToString(buf[:n]), "winsqlite3.dll"))
	if e != nil {
		return nil, e
	}
	d := &nativeDB{procs: map[string]*syscall.Proc{}, copy: k.NewProc("RtlMoveMemory")}
	// SQLite is a process-lifetime system DLL; retain its reference while in use.
	// Release after close (and on initialization failure).
	if e = d.copy.Find(); e != nil {
		dll.Release()
		return nil, e
	}
	for _, name := range []string{"open_v2", "close", "busy_timeout", "exec", "prepare_v2", "step", "finalize", "bind_blob", "column_blob", "column_bytes", "bind_text", "bind_int64", "bind_null", "bind_parameter_count", "column_count", "column_type", "column_int64", "column_text"} {
		p, e := dll.FindProc("sqlite3_" + name)
		if e != nil {
			dll.Release()
			return nil, e
		}
		d.procs[name] = p
	}
	b, e := syscall.BytePtrFromString(path)
	if e != nil {
		dll.Release()
		return nil, e
	}
	// Pass pointer conversions in the syscall call itself so the Go runtime keeps them alive.
	r, _, _ := d.procs["open_v2"].Call(uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(&d.p)), 0x10002, 0)
	if r != 0 {
		if d.p != 0 {
			d.call("close", d.p)
		}
		dll.Release()
		return nil, codeError("open", int(r))
	}
	if r = d.call("busy_timeout", d.p, 3000); r != 0 {
		d.close()
		return nil, codeError("timeout", int(r))
	}
	return d, nil
}
func (d *nativeDB) call(name string, args ...uintptr) uintptr {
	r, _, _ := d.procs[name].Call(args...)
	return r
}
func (d *nativeDB) exec(q string) error {
	p, e := syscall.BytePtrFromString(q)
	if e != nil {
		return e
	}
	r, _, _ := d.procs["exec"].Call(d.p, uintptr(unsafe.Pointer(p)), 0, 0, 0)
	if r != 0 {
		return codeError("exec", int(r))
	}
	return nil
}
func (d *nativeDB) prepare(q string) (uintptr, error) {
	p, e := syscall.BytePtrFromString(q)
	if e != nil {
		return 0, e
	}
	var s uintptr
	r, _, _ := d.procs["prepare_v2"].Call(d.p, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&s)), 0)
	if r != 0 {
		return 0, codeError("prepare", int(r))
	}
	return s, nil
}
func (d *nativeDB) get() ([]byte, bool, error) {
	s, e := d.prepare(getSQL)
	if e != nil {
		return nil, false, e
	}
	defer d.call("finalize", s)
	r := d.call("step", s)
	if r == 101 {
		return nil, false, nil
	}
	if r != 100 {
		return nil, false, codeError("read", int(r))
	}
	p := d.call("column_blob", s, 0)
	n := d.call("column_bytes", s, 0)
	if p == 0 || n == 0 || n > MaxPayload {
		return nil, false, codeError("invalid snapshot", int(n))
	}
	b := make([]byte, int(n))
	d.copy.Call(uintptr(unsafe.Pointer(&b[0])), p, n)
	return b, true, nil
}
func (d *nativeDB) put(b []byte) error {
	s, e := d.prepare(putSQL)
	if e != nil {
		return e
	}
	defer d.call("finalize", s)
	r, _, _ := d.procs["bind_blob"].Call(s, 1, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), ^uintptr(0))
	if r != 0 {
		return codeError("bind", int(r))
	}
	if r = d.call("step", s); r != 101 {
		return codeError("write", int(r))
	}
	return nil
}
func (d *nativeDB) close() error {
	if r := d.call("close", d.p); r != 0 {
		return codeError("close", int(r))
	}
	_ = d.procs["close"].Dll.Release()
	return nil
}

func (d *nativeDB) run(q string, args ...any) ([]Row, error) {
	s, e := d.prepare(q)
	if e != nil {
		return nil, e
	}
	defer d.call("finalize", s)
	if int(d.call("bind_parameter_count", s)) != len(args) {
		return nil, errors.New("sqlite parameter count mismatch")
	}
	for i, a := range args {
		idx := uintptr(i + 1)
		var rc uintptr
		switch v := a.(type) {
		case nil:
			rc = d.call("bind_null", s, idx)
		case string:
			if len(v) > MaxPayload {
				return nil, errors.New("sqlite text too large")
			}
			b := append([]byte(v), 0)
			rc, _, _ = d.procs["bind_text"].Call(s, idx, uintptr(unsafe.Pointer(&b[0])), uintptr(len(v)), ^uintptr(0))
		case int64:
			rc = d.call("bind_int64", s, idx, uintptr(v))
		default:
			return nil, errors.New("sqlite unsupported parameter")
		}
		if rc != 0 {
			return nil, codeError("bind", int(rc))
		}
	}
	var out []Row
	var bounds queryBounds
	for {
		rc := d.call("step", s)
		if rc == 101 {
			return out, nil
		}
		if rc != 100 {
			return nil, codeError("step", int(rc))
		}
		if len(out) >= 10001 {
			return nil, errors.New("sqlite row limit")
		}
		n := int(d.call("column_count", s))
		r := make(Row, n)
		if e := bounds.add(n * 16); e != nil {
			return nil, e
		}
		for i := range r {
			idx := uintptr(i)
			typ := d.call("column_type", s, idx)
			switch typ {
			case 5:
			case 1:
				r[i] = int64(d.call("column_int64", s, idx))
			case 3, 4:
				var p uintptr
				if typ == 3 {
					p = d.call("column_text", s, idx)
				} else {
					p = d.call("column_blob", s, idx)
				}
				size := d.call("column_bytes", s, idx)
				if e := bounds.add(int(size)); e != nil {
					return nil, e
				}
				if size > 0 && p == 0 {
					return nil, errors.New("sqlite column read failed")
				}
				b := make([]byte, int(size))
				if size > 0 {
					d.copy.Call(uintptr(unsafe.Pointer(&b[0])), p, size)
				}
				if typ == 3 {
					r[i] = string(b)
				} else {
					r[i] = b
				}
			default:
				return nil, errors.New("sqlite unsupported column type")
			}
		}
		out = append(out, r)
	}
}
