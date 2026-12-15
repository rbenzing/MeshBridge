package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// KindNativeBLE is the transport kind for the OS-native Bluetooth LE central.
// The older "ble" kind remains the browser-owned (Web Bluetooth lease) path.
const KindNativeBLE = "ble-native"

// IsBLE reports whether kind carries bare GATT payloads instead of a serial
// byte stream (no serial wake preamble, one firmware payload per GATT value).
func IsBLE(kind string) bool { return kind == "ble" || kind == KindNativeBLE }

// gattProfile is the firmware GATT contract. UUIDs and bounds are cited in
// docs/BLE.md from pinned upstream sources; do not edit without re-pinning.
type gattProfile struct {
	protocol string
	service  string
	write    string // client writes one complete payload
	notify   string // Meshtastic FromNum (wake-up only); MeshCore TX (one frame)
	read     string // Meshtastic FromRadio, read until empty; unused for MeshCore
	maxFrame int    // firmware payload bound in either direction
}

func (p gattProfile) pull() bool { return p.read != "" }
func (p gattProfile) characteristics() []string {
	if p.pull() {
		return []string{p.write, p.notify, p.read}
	}
	return []string{p.write, p.notify}
}

var gattProfiles = map[string]gattProfile{
	// meshtastic/firmware v2.7.26 src/BluetoothCommon.h:9-13; MAX_TO_FROM_RADIO_SIZE src/mesh/PhoneAPI.h:14.
	"meshtastic": {protocol: "meshtastic", service: "6ba1b218-15a8-461f-9fa8-5dcae273eafd", write: "f75c76d2-129e-4dad-a1dd-7866124401e7", notify: "ed9da18c-a800-4f66-a670-aa7547e34453", read: "2c55e69e-4993-11ed-b878-0242ac120002", maxFrame: mt.MaxFrame},
	// MeshCore companion-v1.19.0 src/helpers/esp32/SerialBLEInterface.cpp:7-9; MAX_FRAME_SIZE src/helpers/BaseSerialInterface.h:5.
	"meshcore": {protocol: "meshcore", service: "6e400001-b5a3-f393-e0a9-e50e24dcca9e", write: "6e400002-b5a3-f393-e0a9-e50e24dcca9e", notify: "6e400003-b5a3-f393-e0a9-e50e24dcca9e", maxFrame: mc.MaxFrame},
}

// profileForService maps an advertised service UUID to firmware.
func profileForService(uuid string) (gattProfile, bool) {
	for _, p := range gattProfiles {
		if strings.EqualFold(p.service, uuid) {
			return p, true
		}
	}
	return gattProfile{}, false
}

// unwrapEnvelope strips the session stream framing from one outgoing frame,
// returning the bare GATT payload. The session must write whole frames.
func unwrapEnvelope(protocol string, p []byte) ([]byte, error) {
	var payload []byte
	switch protocol {
	case "meshtastic":
		if len(p) < 4 || p[0] != 0x94 || p[1] != 0xc3 || int(binary.BigEndian.Uint16(p[2:4])) != len(p)-4 || len(p)-4 > mt.MaxFrame {
			return nil, errors.New("invalid Meshtastic BLE envelope")
		}
		payload = p[4:]
	case "meshcore":
		if len(p) < 4 || p[0] != '<' || int(binary.LittleEndian.Uint16(p[1:3])) != len(p)-3 || len(p)-3 > mc.MaxFrame {
			return nil, errors.New("invalid MeshCore BLE envelope")
		}
		payload = p[3:]
	default:
		return nil, errors.New("BLE requires supported mesh firmware")
	}
	if len(payload) == 0 {
		return nil, errors.New("empty BLE envelope")
	}
	return payload, nil
}

// wrapPayload converts one complete GATT payload into session stream framing.
func wrapPayload(protocol string, p []byte) ([]byte, error) {
	switch protocol {
	case "meshtastic":
		if len(p) == 0 {
			return nil, errors.New("empty BLE envelope")
		}
		return mt.Frame(p)
	case "meshcore":
		if len(p) == 0 || len(p) > mc.MaxFrame {
			return nil, errors.New("invalid MeshCore BLE envelope")
		}
		return append([]byte{'>', byte(len(p)), byte(len(p) >> 8)}, p...), nil
	}
	return nil, errors.New("BLE requires supported mesh firmware")
}

// errBLEAddress is the single refusal for a malformed Bluetooth device address.
//
//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
var errBLEAddress = errors.New("Bluetooth address must be six hex octets, e.g. 01:23:45:67:89:AB")

// NormalizeBLEAddress validates a Bluetooth device address (six hex octets
// separated by ':' or '-') and returns it in canonical upper-case form.
func NormalizeBLEAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ':' || r == '-' })
	if len(s) != 17 || len(parts) != 6 {
		return "", errBLEAddress
	}
	for i, x := range parts {
		if len(x) != 2 || strings.Trim(strings.ToUpper(x), "0123456789ABCDEF") != "" {
			return "", errBLEAddress
		}
		parts[i] = strings.ToUpper(x)
	}
	return strings.Join(parts, ":"), nil
}

// Native BLE failure states. They are distinct so the UI can tell the user
// what to do; none of them carries a device address, name or PIN.
var (
	ErrBLEUnsupported = errors.New("native Bluetooth is not supported on this operating system")
	//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
	ErrBLEPairingRequired = errors.New("Bluetooth pairing required or authentication failed; pair the radio in the operating system Bluetooth settings (enter the PIN there) and connect again")
	ErrBLEProfileMismatch = errors.New("radio does not expose the expected firmware GATT profile")
	//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
	ErrBLEDisconnected = errors.New("Bluetooth link lost")
	//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
	ErrBLEReceiveOverflow = errors.New("Bluetooth receive queue full; link closed rather than dropping frames")
	ErrBLEPayloadTooLarge = errors.New("payload exceeds the Bluetooth write bound")
	ErrBLEFrameTooLarge   = errors.New("radio sent a GATT value larger than the firmware frame bound; link closed")
	//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
	ErrBLETimeout          = errors.New("Bluetooth operation timed out; outcome unknown and not retried; link closed")
	ErrBLEScanBusy         = errors.New("a Bluetooth scan is already running")
	ErrGATTServiceMissing  = errors.New("GATT service not found")
	ErrGATTCharMissing     = errors.New("GATT characteristic not found")
	errBLEUnsupportedProto = errors.New("BLE requires Meshtastic or MeshCore firmware")
)

// GATTProperty is a characteristic property bit set.
type GATTProperty uint8

const (
	PropRead GATTProperty = 1 << iota
	PropWrite
	PropWriteNoResponse
	PropNotify
	PropIndicate
)

// BLEAdvertisement is one OS discovery report.
type BLEAdvertisement struct {
	Address  string   // canonical upper-case address
	Name     string   // advertised local name, may be empty
	RSSI     int      // dBm
	Services []string // lower-case 128-bit service UUIDs
}

// BLEBackend is the OS Bluetooth central. Implementations may block in OS
// calls; callers bound every call with a context or timeout.
type BLEBackend interface {
	// Scan reports advertisements until ctx is done, stops the OS scan and
	// returns nil; any other end of the scan is returned as an error.
	Scan(ctx context.Context, found func(BLEAdvertisement)) error
	// Connect opens a GATT connection. A connection that completes after ctx
	// ended must be closed by the backend.
	Connect(ctx context.Context, address string) (GATTDevice, error)
}

// GATTDevice is one connected peripheral.
type GATTDevice interface {
	// Characteristics discovers service and returns the requested
	// characteristics in order, or ErrGATTServiceMissing/ErrGATTCharMissing.
	Characteristics(service string, uuids []string) ([]GATTCharacteristic, error)
	// MTU returns the current ATT MTU.
	MTU() (int, error)
	// Disconnected is closed when the OS reports that the link dropped.
	Disconnected() <-chan struct{}
	Close() error
}

// GATTCharacteristic is one remote characteristic. Errors that the OS
// identifies as missing pairing or authentication wrap ErrBLEPairingRequired.
type GATTCharacteristic interface {
	Properties() GATTProperty
	Read(p []byte) (int, error)
	Write(p []byte, withResponse bool) error
	Subscribe(fn func([]byte)) error
}

// await runs a blocking backend call and abandons it when ctx ends.
func await(ctx context.Context, fn func() error) error {
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	select {
	case e := <-ch:
		return e
	case <-ctx.Done():
		return ctx.Err()
	}
}

//lint:ignore ST1005 Bluetooth is a proper noun and the UI error classifiers match this prefix
func gattErr(op string, e error) error { return fmt.Errorf("Bluetooth %s: %w", op, e) }

// readFrames serves a single reader from a queue of complete stream frames.
// Queued frames are delivered before the closed error is reported.
func readFrames(p []byte, pending *[]byte, in <-chan []byte, done <-chan struct{}, closed func() error) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(*pending) == 0 {
		select {
		case *pending = <-in:
		default:
			select {
			case <-done:
				return 0, closed()
			case *pending = <-in:
			}
		}
	}
	n := copy(p, *pending)
	*pending = (*pending)[n:]
	return n, nil
}
