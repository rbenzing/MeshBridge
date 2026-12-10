//go:build (linux || darwin) && cgo

package storage

/*
#cgo linux LDFLAGS: -lsqlite3
#cgo darwin LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>
static int bind_text_copy(sqlite3_stmt *s, int i, const char *p, int n) {
 return sqlite3_bind_text(s, i, p, n, SQLITE_TRANSIENT);
}
static int bind_copy(sqlite3_stmt *s, const void *p, int n) {
 return sqlite3_bind_blob(s, 1, p, n, SQLITE_TRANSIENT);
}
*/
import "C"
import (
	"errors"
	"unsafe"
)

type nativeDB struct{ p *C.sqlite3 }

func openNative(path string) (native, error) {
	c := C.CString(path)
	defer C.free(unsafe.Pointer(c))
	var p *C.sqlite3
	rc := C.sqlite3_open_v2(c, &p, C.SQLITE_OPEN_READWRITE|C.SQLITE_OPEN_FULLMUTEX, nil)
	if rc != C.SQLITE_OK {
		if p != nil {
			C.sqlite3_close(p)
		}
		return nil, codeError("open", int(rc))
	}
	if rc = C.sqlite3_busy_timeout(p, 3000); rc != C.SQLITE_OK {
		C.sqlite3_close(p)
		return nil, codeError("timeout", int(rc))
	}
	return &nativeDB{p}, nil
}
func (d *nativeDB) exec(q string) error {
	c := C.CString(q)
	defer C.free(unsafe.Pointer(c))
	if rc := C.sqlite3_exec(d.p, c, nil, nil, nil); rc != C.SQLITE_OK {
		return codeError("exec", int(rc))
	}
	return nil
}
func (d *nativeDB) prepare(q string) (*C.sqlite3_stmt, error) {
	c := C.CString(q)
	defer C.free(unsafe.Pointer(c))
	var s *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(d.p, c, -1, &s, nil); rc != C.SQLITE_OK {
		return nil, codeError("prepare", int(rc))
	}
	return s, nil
}
func (d *nativeDB) get() ([]byte, bool, error) {
	s, e := d.prepare(getSQL)
	if e != nil {
		return nil, false, e
	}
	defer C.sqlite3_finalize(s)
	rc := C.sqlite3_step(s)
	if rc == C.SQLITE_DONE {
		return nil, false, nil
	}
	if rc != C.SQLITE_ROW {
		return nil, false, codeError("read", int(rc))
	}
	p := C.sqlite3_column_blob(s, 0)
	n := C.sqlite3_column_bytes(s, 0)
	if p == nil || n <= 0 || n > MaxPayload {
		return nil, false, codeError("invalid snapshot", int(n))
	}
	return C.GoBytes(p, n), true, nil
}
func (d *nativeDB) put(b []byte) error {
	s, e := d.prepare(putSQL)
	if e != nil {
		return e
	}
	defer C.sqlite3_finalize(s)
	if rc := C.bind_copy(s, unsafe.Pointer(&b[0]), C.int(len(b))); rc != C.SQLITE_OK {
		return codeError("bind", int(rc))
	}
	if rc := C.sqlite3_step(s); rc != C.SQLITE_DONE {
		return codeError("write", int(rc))
	}
	return nil
}
func (d *nativeDB) close() error {
	if rc := C.sqlite3_close(d.p); rc != C.SQLITE_OK {
		return codeError("close", int(rc))
	}
	return nil
}

func (d *nativeDB) run(q string, args ...any) ([]Row, error) {
	s, e := d.prepare(q)
	if e != nil {
		return nil, e
	}
	defer C.sqlite3_finalize(s)
	if int(C.sqlite3_bind_parameter_count(s)) != len(args) {
		return nil, errors.New("sqlite parameter count mismatch")
	}
	for i, a := range args {
		idx := C.int(i + 1)
		var rc C.int
		switch v := a.(type) {
		case nil:
			rc = C.sqlite3_bind_null(s, idx)
		case string:
			if len(v) > MaxPayload {
				return nil, errors.New("sqlite text too large")
			}
			p := C.CString(v)
			rc = C.bind_text_copy(s, idx, p, C.int(len(v)))
			C.free(unsafe.Pointer(p))
		case int64:
			rc = C.sqlite3_bind_int64(s, idx, C.sqlite3_int64(v))
		default:
			return nil, errors.New("sqlite unsupported parameter")
		}
		if rc != C.SQLITE_OK {
			return nil, codeError("bind", int(rc))
		}
	}
	var out []Row
	var bounds queryBounds
	for {
		rc := C.sqlite3_step(s)
		if rc == C.SQLITE_DONE {
			return out, nil
		}
		if rc != C.SQLITE_ROW {
			return nil, codeError("step", int(rc))
		}
		if len(out) >= 10001 {
			return nil, errors.New("sqlite row limit")
		}
		n := int(C.sqlite3_column_count(s))
		r := make(Row, n)
		if e := bounds.add(n * 16); e != nil {
			return nil, e
		}
		for i := range r {
			idx := C.int(i)
			switch C.sqlite3_column_type(s, idx) {
			case C.SQLITE_NULL:
			case C.SQLITE_INTEGER:
				r[i] = int64(C.sqlite3_column_int64(s, idx))
			case C.SQLITE_TEXT, C.SQLITE_BLOB:
				typ := C.sqlite3_column_type(s, idx)
				var p unsafe.Pointer
				if typ == C.SQLITE_TEXT {
					p = unsafe.Pointer(C.sqlite3_column_text(s, idx))
				} else {
					p = C.sqlite3_column_blob(s, idx)
				}
				size := C.sqlite3_column_bytes(s, idx)
				if e := bounds.add(int(size)); e != nil {
					return nil, e
				}
				if size > 0 && p == nil {
					return nil, errors.New("sqlite column read failed")
				}
				b := C.GoBytes(p, size)
				if typ == C.SQLITE_TEXT {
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
