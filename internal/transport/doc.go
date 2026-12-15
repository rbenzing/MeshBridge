// Package transport opens the byte link to a radio.
//
// A Spec names where a radio is: its Kind, Address, Baud rate and Protocol.
// Open turns a Spec into a Link, which is only an io.ReadWriteCloser, so the
// layers above never see how the bytes travel. The kinds are:
//
//   - "serial": a USB or UART port, opened with OpenSerial.
//   - "tcp": a network socket to a radio or bridge.
//   - KindNativeBLE: Bluetooth Low Energy through the operating system's own
//     stack, framing bytes for the protocol named in Spec.Protocol.
//   - "simulator": an in-process radio for tests and demonstrations.
//
// OpenTimeout gives the time limit for one connection attempt; native
// Bluetooth gets longer because it includes service discovery.
//
// Discover lists the serial ports present, and BLEScanner finds nearby radios
// by Bluetooth. Serial ports can also be opened for control-line access (DTR
// and RTS) for firmware flashing; see serial_control.go.
//
// Platform differences live in files with _windows, _linux and _other
// suffixes, so the exported API is the same everywhere. The Bluetooth errors
// (ErrBLE*) are separate values so a UI can tell the user what to do; none of
// them carries a device address, name or PIN.
package transport
