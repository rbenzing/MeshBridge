package transport

import (
	"context"
	"errors"
	"strings"
)

// ErrSerialDisconnected reports that an open serial device went away: its USB
// cable was unplugged or it lost power. Platform links wrap the OS error in it.
var ErrSerialDisconnected = errors.New("serial device disconnected: the USB cable was unplugged or the radio lost power")

func OpenSerial(ctx context.Context, s Spec) (Link, error) {
	if s.Baud == 0 {
		s.Baud = 115200
	}
	switch s.Baud {
	case 9600, 19200, 38400, 57600, 115200, 230400:
	default:
		return nil, errors.New("unsupported baud rate")
	}
	if strings.TrimSpace(s.Address) == "" {
		return nil, errors.New("select a serial port")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return openSerial(s)
}
func Discover(ctx context.Context) ([]Device, error) { return discoverSerial(ctx) }
