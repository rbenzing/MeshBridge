//go:build !((linux || darwin) && cgo) && !(windows && (amd64 || arm64))

package storage

import "errors"

func openNative(string) (native, error) {
	return nil, errors.New("SQLite requires Windows x64/arm64 or a cgo-enabled Linux/macOS build with libsqlite3")
}
