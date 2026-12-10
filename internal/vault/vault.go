// Package vault manages local, OS-protected encryption keys.
package vault

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// LoadKey returns a caller-owned key. Callers must clear it after deriving their keys.
func LoadKey(path string, allowCreate bool) ([]byte, error) {
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 16384 {
			return nil, errors.New("invalid history key file")
		}
		if err = validateKeyPermissions(info); err != nil {
			return nil, err
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		key, e := unprotectKey(b)
		if e != nil {
			return nil, e
		}
		defer clear(key)
		return append([]byte(nil), key...), nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	if !allowCreate {
		return nil, errors.New("encrypted store key missing; restore the original key")
	}
	key := make([]byte, 32)
	defer clear(key)
	if _, err = rand.Read(key); err != nil {
		return nil, err
	}
	wrapped, err := protectKey(key)
	if err != nil {
		return nil, err
	}
	defer clear(wrapped)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(path)
		}
	}()
	_, err = f.Write(wrapped)
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err == nil {
		err = ce
	}
	if err != nil {
		return nil, err
	}
	if err = syncKeyDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	ok = true
	return append([]byte(nil), key...), nil
}

// ProtectKey wraps a key for the current OS account where supported.
func ProtectKey(b []byte) ([]byte, error) { return protectKey(b) }
