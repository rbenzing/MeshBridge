// Package meshcore implements the USB companion protocol, targeting version 3.
package meshcore

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
)

const MaxFrame = 176 // Companion serial frame buffer size; see protocol notes.
const maxText = 133

var le = binary.LittleEndian

// Stream decoder accepts one direction only, tolerates fragmented reads and bounds allocations.
type Decoder struct {
	Marker byte
	state  byte
	n      int
	buf    []byte
}

func (d *Decoder) Feed(data []byte, emit func([]byte)) {
	for _, b := range data {
		switch d.state {
		case 0:
			if b == d.Marker {
				d.state = 1
			}
		case 1:
			d.n = int(b)
			d.state = 2
		case 2:
			d.n |= int(b) << 8
			if d.n < 1 || d.n > MaxFrame {
				d.state = 0
			} else {
				d.buf = make([]byte, 0, d.n)
				d.state = 3
			}
		case 3:
			d.buf = append(d.buf, b)
			if len(d.buf) == d.n {
				p := d.buf
				d.buf = nil
				d.state = 0
				emit(p)
			}
		}
	}
}
func frame(marker byte, p []byte) ([]byte, error) {
	if len(p) == 0 || len(p) > MaxFrame {
		return nil, errors.New("invalid MeshCore frame length")
	}
	return append([]byte{marker, byte(len(p)), byte(len(p) >> 8)}, p...), nil
}
func Frame(p []byte) ([]byte, error) { return frame('<', p) }
func str(p []byte) string {
	if i := strings.IndexByte(string(p), 0); i >= 0 {
		p = p[:i]
	}
	return strings.ToValidUTF8(string(p), "�")
}

// Device is RESP_CODE_DEVICE_INFO. Bytes 4..7 carry the BLE pairing PIN and are
// deliberately never decoded or retained.
type Device struct {
	Version      byte   `json:"version"`
	MaxChannels  byte   `json:"maxChannels"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	ClientRepeat *bool  `json:"clientRepeat,omitempty"` // byte 80, FIRMWARE_VER_CODE 9+
	PathHashMode *byte  `json:"pathHashMode,omitempty"` // byte 81, FIRMWARE_VER_CODE 10+
}
type Self struct {
	Position  AdvertPosition `json:"-"`
	Policy    DevicePolicy   `json:"policy"`
	Network   string         `json:"-"`
	Key       string         `json:"key"`
	Name      string         `json:"name"`
	Role      byte           `json:"role"`
	Power     int8           `json:"power"`
	MaxPower  byte           `json:"maxPower"`
	Frequency float64        `json:"frequency"`
	Bandwidth float64        `json:"bandwidth"`
	SF        byte           `json:"sf"`
	CR        byte           `json:"cr"`
}
type Contact struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Role       byte     `json:"role"`
	Flags      byte     `json:"flags"`
	PathLen    int8     `json:"pathLen"`
	LastAdvert uint32   `json:"lastAdvert"`
	Lat        *float64 `json:"lat,omitempty"`
	Lon        *float64 `json:"lon,omitempty"`
	// OutPath is the raw 64-byte out_path field (hex) and Modified the
	// lastmod time (local radio clock), for internal/observe only.
	OutPath  string `json:"-"`
	Modified uint32 `json:"-"`
}
type Message struct {
	Track     string   `json:"-"`
	ID        uint64   `json:"id"`
	Peer      string   `json:"peer,omitempty"`
	Channel   *byte    `json:"channel,omitempty"`
	Text      string   `json:"text"`
	Timestamp uint32   `json:"timestamp"`
	Outgoing  bool     `json:"outgoing"`
	Status    string   `json:"status"`
	SNR       *float64 `json:"snr,omitempty"`
	PathLen   byte     `json:"pathLen"`
	TextType  byte     `json:"textType"`
	AckTripMS uint32   `json:"ackTripMs,omitempty"`
	Ack       uint32   `json:"-"`
}

func device(p []byte) (Device, error) {
	if len(p) < 20 || p[0] != 13 || p[1] < 3 || p[3] == 0 {
		return Device{}, errors.New("unsupported device information (protocol v3+ required)")
	}
	d := Device{Version: p[1], MaxChannels: p[3]}
	if len(p) >= 60 {
		d.Model = str(p[20:60])
	}
	if len(p) >= 80 {
		d.Firmware = str(p[60:80])
	}
	if len(p) >= 81 && d.Version >= 9 {
		v := p[80] != 0
		d.ClientRepeat = &v
	}
	if len(p) >= 82 && d.Version >= 10 {
		v := p[81]
		d.PathHashMode = &v
	}
	return d, nil
}
func self(p []byte) (Self, error) {
	if len(p) < 58 || p[0] != 5 {
		return Self{}, errors.New("short self information")
	}
	return Self{Policy: DevicePolicy{MultiACK: p[44], Location: p[45], Telemetry: p[46], ManualContacts: p[47]}, Position: AdvertPosition{int32(le.Uint32(p[36:40])), int32(le.Uint32(p[40:44]))}, Key: hex.EncodeToString(p[4:36]), Name: str(p[58:]), Role: p[1], Power: int8(p[2]), MaxPower: p[3], Frequency: float64(le.Uint32(p[48:52])) / 1000, Bandwidth: float64(le.Uint32(p[52:56])) / 1000, SF: p[56], CR: p[57]}, nil
}
func contact(p []byte) (Contact, error) {
	if len(p) < 148 || p[0] != 3 {
		return Contact{}, errors.New("short contact")
	}
	c := Contact{Key: hex.EncodeToString(p[1:33]), Role: p[33], Flags: p[34], PathLen: int8(p[35]), Name: str(p[100:132]), LastAdvert: le.Uint32(p[132:136]),
		OutPath: hex.EncodeToString(p[36:100]), Modified: le.Uint32(p[144:148])}
	a, b := float64(int32(le.Uint32(p[136:140])))/1e6, float64(int32(le.Uint32(p[140:144])))/1e6
	if a >= -90 && a <= 90 && b >= -180 && b <= 180 && (a != 0 || b != 0) {
		c.Lat = &a
		c.Lon = &b
	}
	return c, nil
}
func message(p []byte) (Message, error) {
	m := Message{Status: "received"}
	if len(p) == 0 {
		return m, errors.New("empty message")
	}
	i := 1
	direct := p[0] == 7 || p[0] == 16
	if !direct && p[0] != 8 && p[0] != 17 {
		return m, errors.New("not a text message")
	}
	if p[0] == 16 || p[0] == 17 {
		if len(p) < 4 {
			return m, errors.New("short SNR")
		}
		v := float64(int8(p[1])) / 4
		m.SNR = &v
		i = 4
	}
	n := 1
	if direct {
		n = 6
	}
	if len(p) < i+n+6 {
		return m, errors.New("short message")
	}
	if direct {
		m.Peer = hex.EncodeToString(p[i : i+6])
	} else {
		v := p[i]
		m.Channel = &v
	}
	i += n
	m.PathLen = p[i]
	m.TextType = p[i+1]
	m.Timestamp = le.Uint32(p[i+2 : i+6])
	i += 6
	if direct && m.TextType == 2 {
		i += 4
	}
	if len(p) < i {
		return m, errors.New("short signed message")
	}
	m.Text = str(p[i:])
	return m, nil
}
func textCommand(peer string, channel *byte, text string, stamp uint32, name string, maxChannels byte) ([]byte, error) {
	limit := maxText
	if channel != nil && 160-len(name)-2 < limit {
		limit = 160 - len(name) - 2
	}
	if len(text) == 0 || len(text) > limit || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, errors.New("invalid or oversized UTF-8 message")
	}
	if channel != nil {
		if peer != "" || *channel >= maxChannels {
			return nil, errors.New("invalid channel")
		}
		return append(le.AppendUint32([]byte{3, 0, *channel}, stamp), text...), nil
	}
	key, e := hex.DecodeString(peer)
	if e != nil || len(key) != 32 {
		return nil, errors.New("full 32-byte contact key required")
	}
	p := le.AppendUint32([]byte{2, 0, 0}, stamp)
	p = append(p, key[:6]...)
	return append(p, text...), nil
}
