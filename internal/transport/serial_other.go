//go:build !windows && !linux

package transport

import (
	"context"
	"errors"
)

func openSerial(s Spec) (Link, error) {
	return nil, errors.New("native serial not yet supported on this OS")
}
func discoverSerial(ctx context.Context) ([]Device, error) {
	return []Device{}, errors.New("serial discovery not yet supported on this OS")
}
