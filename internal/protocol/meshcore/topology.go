package meshcore

import (
	"encoding/hex"
	"io"
	"strings"
)

// TopologyEvent carries observation data to internal/observe. It is emitted
// from the client goroutines; the callback must not block or call back into
// the client.
type TopologyEvent struct {
	Self    Self
	Version byte // FIRMWARE_VER_CODE, for path length decoding
	// Contacts is the complete saved-contact inventory after a sync.
	Contacts []Contact
	RxLog    *RxLog
	// Telemetry is a PUSH_CODE_TELEMETRY_RESPONSE (0x8B, MyMesh.cpp:726-736)
	// whose 6-byte sender prefix is this companion (self telemetry) or matched
	// exactly one saved contact.
	Telemetry *TelemetryPush
}

// RxLog is PUSH_CODE_LOG_RX_DATA (0x88): [0x88, int8 snr*4, int8 rssi, raw
// packet] (MyMesh.cpp:292-303 at the pin). Advert is the advertiser's public
// key when the raw packet is an ADVERT (payload type 4, src/Packet.h:23) heard
// with zero path hashes, i.e. directly from its originator: only then do SNR
// and RSSI describe that node's signal. Every other packet's last hop is an
// unidentified relay or a 1-byte hash, so it is not attributed to a node.
type RxLog struct {
	SNR    float64
	RSSI   int
	Advert string
}

type TelemetryPush struct {
	Key  string
	Data Telemetry
}

// StartObservedWithTopology is StartObservedWithNetwork plus a topology
// callback (nil disables it).
func StartObservedWithTopology(l io.ReadWriteCloser, key [32]byte, observe func(Self, Message) error, topology func(TopologyEvent)) *Client {
	return start(l, key, observe, topology)
}

// parseRxLog decodes a LOG_RX_DATA push. The raw packet layout is
// src/Packet.cpp:61-80 (Packet::readFrom): header, optional 4 transport-code
// bytes (route types 0 and 3), path_len (hash size in bits 6-7, count in bits
// 0-5, Packet.h:79-81), path, payload. An ADVERT payload starts with the
// 32-byte public key.
func parseRxLog(p []byte) (RxLog, bool) {
	if len(p) < 4 || p[0] != 0x88 {
		return RxLog{}, false
	}
	r := RxLog{SNR: float64(int8(p[1])) / 4, RSSI: int(int8(p[2]))}
	raw := p[3:]
	header := raw[0]
	i := 1
	if rt := header & 0x03; rt == 0 || rt == 3 {
		i += 4
	}
	if len(raw) <= i {
		return r, true
	}
	pathLen := raw[i]
	i++
	size, count := int(pathLen>>6)+1, int(pathLen&63)
	if size == 4 || size*count > 64 {
		return r, true
	}
	i += size * count
	if (header>>2)&0x0F == 4 && count == 0 && len(raw) >= i+32 {
		r.Advert = hex.EncodeToString(raw[i : i+32])
	}
	return r, true
}

func (c *Client) emitTopology(p []byte) {
	if c.topology == nil || len(p) == 0 {
		return
	}
	s := c.Snapshot()
	ev := TopologyEvent{Self: s.Self, Version: s.Device.Version}
	switch p[0] {
	case 0x88:
		r, ok := parseRxLog(p)
		if !ok {
			return
		}
		ev.RxLog = &r
	case pushTelemetryResponse:
		if len(p) < 8 {
			return
		}
		prefix := hex.EncodeToString(p[2:8])
		key := ""
		if strings.HasPrefix(s.Self.Key, prefix) {
			// Companion self telemetry (CMD_SEND_TELEMETRY_REQ without a key,
			// MyMesh.cpp:1691-1710) carries the companion's own prefix.
			ev.Telemetry = &TelemetryPush{Key: s.Self.Key, Data: decodeTelemetry(p[8:])}
			break
		}
		for _, v := range s.Contacts {
			if strings.HasPrefix(v.Key, prefix) {
				if key != "" {
					return // ambiguous prefix: never guess the sender
				}
				key = v.Key
			}
		}
		if key == "" {
			return
		}
		ev.Telemetry = &TelemetryPush{Key: key, Data: decodeTelemetry(p[8:])}
	default:
		return
	}
	c.topology(ev)
}

func (c *Client) emitContacts(contacts []Contact) {
	if c.topology == nil {
		return
	}
	s := c.Snapshot()
	c.topology(TopologyEvent{Self: s.Self, Version: s.Device.Version, Contacts: append([]Contact(nil), contacts...)})
}
