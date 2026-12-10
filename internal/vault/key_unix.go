//go:build !windows

package vault

import (
	"errors"
	"os"
)

func validateKeyPermissions(i os.FileInfo) error {
	if i.Mode().Perm()&0077 != 0 {
		return errors.New("key permissions must exclude group and other users")
	}
	return nil
}
func protectKey(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func unprotectKey(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }
func syncKeyDirectory(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
