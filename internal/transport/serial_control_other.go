//go:build !windows && !linux

package transport

func openControl(address string, baud int) (ControlPort, error) {
	return nil, ErrControlUnsupported
}
