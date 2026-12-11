package transport

import (
	"context"
	"errors"
	"strings"
)

// ControlPort is a serial port opened for exclusive low-level use, such as
// talking to a ROM bootloader. Beyond Link it controls the DTR and RTS modem
// lines, the baud rate and the driver buffers.
//
// Radio sessions never use ControlPort: OpenSerial and the links it returns
// behave exactly as before. A ControlPort is opened with DTR and RTS in the
// same state OpenSerial leaves them (deasserted on Windows, the kernel default
// on Linux) and nothing is written until the caller does so.
//
// Read returns within about 100 ms when no data arrives (Windows: the
// ReadConstant timeout set by openSerial; Linux: the descriptor is
// non-blocking and Read returns 0, nil). Callers poll with their own deadline.
type ControlPort interface {
	Link
	// SetDTR asserts (true) or deasserts (false) Data Terminal Ready.
	SetDTR(asserted bool) error
	// SetRTS asserts (true) or deasserts (false) Request To Send.
	SetRTS(asserted bool) error
	// SetBaud changes the line rate; the framing stays 8N1.
	SetBaud(baud int) error
	// Flush discards data buffered by the driver in both directions.
	Flush() error
}

// ErrControlUnsupported reports a platform without serial line control.
var ErrControlUnsupported = errors.New("serial line control is not supported on this OS")

// ValidControlBaud reports whether baud is accepted by OpenSerialControl and
// ControlPort.SetBaud. 115200 is the ESP ROM loader's initial rate; the
// higher rates are the ones commonly supported by USB-UART bridges.
func ValidControlBaud(baud int) bool {
	switch baud {
	case 115200, 230400, 460800, 921600:
		return true
	}
	return false
}

// OpenSerialControl opens address (a COM port on Windows, a /dev serial device
// on Linux) for exclusive line-level control at baud, 8N1. The caller owns the
// port and must Close it. Address validation is the same as OpenSerial's.
func OpenSerialControl(ctx context.Context, address string, baud int) (ControlPort, error) {
	if !ValidControlBaud(baud) {
		return nil, errors.New("unsupported baud rate")
	}
	if strings.TrimSpace(address) == "" {
		return nil, errors.New("select a serial port")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return openControl(address, baud)
}
