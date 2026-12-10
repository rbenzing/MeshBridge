// Package meshtastic implements a bounded subset of the public PhoneAPI wire format.
package meshtastic

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

const MaxFrame = 512
const Broadcast = uint32(0xffffffff)

type Decoder struct {
	state byte
	n     int
	buf   []byte
}

func (d *Decoder) Feed(b []byte, emit func([]byte)) {
	for _, c := range b {
		switch d.state {
		case 0:
			if c == 0x94 {
				d.state = 1
			}
		case 1:
			if c == 0xc3 {
				d.state = 2
			} else if c != 0x94 {
				d.state = 0
			}
		case 2:
			d.n = int(c) << 8
			d.state = 3
		case 3:
			d.n |= int(c)
			if d.n > MaxFrame {
				d.state = 0
			} else if d.n == 0 {
				d.state = 0
				emit(nil)
			} else {
				d.buf = make([]byte, 0, d.n)
				d.state = 4
			}
		case 4:
			d.buf = append(d.buf, c)
			if len(d.buf) == d.n {
				p := d.buf
				d.buf = nil
				d.state = 0
				emit(p)
			}
		}
	}
}
func Frame(p []byte) ([]byte, error) {
	if len(p) > MaxFrame {
		return nil, errors.New("frame too large")
	}
	return append([]byte{0x94, 0xc3, byte(len(p) >> 8), byte(len(p))}, p...), nil
}

type field struct {
	num  uint64
	wire uint64
	v    uint64
	b    []byte
}

func parse(p []byte) ([]field, error) {
	if len(p) > MaxFrame {
		return nil, errors.New("protobuf too large")
	}
	var out []field
	for len(p) > 0 {
		k, n := binary.Uvarint(p)
		if n <= 0 || k>>3 == 0 || k>>3 > 536870911 {
			return nil, errors.New("invalid protobuf key")
		}
		p = p[n:]
		f := field{num: k >> 3, wire: k & 7}
		switch f.wire {
		case 0:
			v, n := binary.Uvarint(p)
			if n <= 0 {
				return nil, errors.New("invalid varint")
			}
			f.v = v
			p = p[n:]
		case 1:
			if len(p) < 8 {
				return nil, errors.New("short fixed64")
			}
			f.v = binary.LittleEndian.Uint64(p)
			p = p[8:]
		case 2:
			v, n := binary.Uvarint(p)
			if n <= 0 || v > uint64(len(p)-n) {
				return nil, errors.New("invalid length")
			}
			p = p[n:]
			f.b = p[:int(v)]
			p = p[int(v):]
		case 5:
			if len(p) < 4 {
				return nil, errors.New("short fixed32")
			}
			f.v = uint64(binary.LittleEndian.Uint32(p))
			p = p[4:]
		default:
			return nil, errors.New("unsupported wire type")
		}
		out = append(out, f)
	}
	return out, nil
}
func get(fs []field, n, w uint64) (field, bool) {
	for i := len(fs) - 1; i >= 0; i-- {
		if fs[i].num == n && fs[i].wire == w {
			return fs[i], true
		}
	}
	return field{}, false
}
func v(fs []field, n, w uint64) uint64 { f, _ := get(fs, n, w); return f.v }
func b(fs []field, n uint64) []byte    { f, _ := get(fs, n, 2); return f.b }
func varf(p []byte, n, v uint64) []byte {
	p = binary.AppendUvarint(p, n<<3)
	return binary.AppendUvarint(p, v)
}
func fix(p []byte, n uint64, v uint32) []byte {
	p = binary.AppendUvarint(p, n<<3|5)
	return binary.LittleEndian.AppendUint32(p, v)
}
func bytesf(p []byte, n uint64, v []byte) []byte {
	p = binary.AppendUvarint(p, n<<3|2)
	p = binary.AppendUvarint(p, uint64(len(v)))
	return append(p, v...)
}
func ConfigRequest(id uint32) []byte { return varf(nil, 3, uint64(id)) }
func Heartbeat() []byte              { return bytesf(nil, 7, nil) }
func TextRequest(to, id uint32, channel uint8, text string) ([]byte, error) {
	if to == 0 || id == 0 || channel > 7 || len(text) == 0 || len(text) > 200 || !utf8.ValidString(text) {
		return nil, errors.New("invalid destination, channel or text (1–200 UTF-8 bytes)")
	}
	d := bytesf(varf(nil, 1, 1), 2, []byte(text))
	p := fix(nil, 2, to)
	p = varf(p, 3, uint64(channel))
	p = bytesf(p, 4, d)
	p = fix(p, 6, id)
	if to != Broadcast {
		p = varf(p, 10, 1)
	}
	return bytesf(nil, 1, p), nil
}

type Node struct {
	ID      uint32   `json:"id"`
	Name    string   `json:"name"`
	Short   string   `json:"short"`
	Lat     *float64 `json:"lat,omitempty"`
	Lon     *float64 `json:"lon,omitempty"`
	SNR     *float32 `json:"snr,omitempty"`
	Metrics *Metrics `json:"metrics,omitempty"`
}
type Metrics struct {
	Time        uint32   `json:"time"`
	Battery     *uint32  `json:"battery,omitempty"`
	Voltage     *float32 `json:"voltage,omitempty"`
	ChannelUtil *float32 `json:"channelUtil,omitempty"`
	AirUtil     *float32 `json:"airUtil,omitempty"`
	Uptime      *uint32  `json:"uptime,omitempty"`
}

func metrics(p []byte) (*Metrics, error) {
	f, e := parse(p)
	if e != nil {
		return nil, e
	}
	data := b(f, 2)
	if data == nil {
		return nil, nil
	}
	g, e := parse(data)
	if e != nil {
		return nil, e
	}
	m := &Metrics{Time: uint32(v(f, 1, 5))}
	if x, ok := get(g, 1, 0); ok && x.v <= 101 {
		n := uint32(x.v)
		m.Battery = &n
	}
	if x, ok := get(g, 5, 0); ok && x.v <= math.MaxUint32 {
		n := uint32(x.v)
		m.Uptime = &n
	}
	for i, target := range []**float32{&m.Voltage, &m.ChannelUtil, &m.AirUtil} {
		if x, ok := get(g, uint64(i+2), 5); ok {
			n := math.Float32frombits(uint32(x.v))
			if !math.IsNaN(float64(n)) && !math.IsInf(float64(n), 0) && n >= 0 && (i == 0 || n <= 100) {
				*target = &n
			}
		}
	}
	return m, nil
}

type Message struct {
	Track    string `json:"-"`
	From     uint32 `json:"from"`
	To       uint32 `json:"to"`
	ID       uint32 `json:"id"`
	Channel  uint8  `json:"channel"`
	Text     string `json:"text"`
	Outgoing bool   `json:"outgoing"`
	Status   string `json:"status"`
}
type Update struct {
	AdminDisplay    *AdminDisplayReply `json:"-"`
	DisplayInfo     *DisplayInfo
	ChannelInfo     *ChannelInfo
	NetworkMaterial []byte `json:"-"`
	ConfigSection   *ConfigSection
	Type            string
	Local           uint32
	Nonce           uint32
	Node            *Node
	Message         *Message
	RequestID       uint32
	RoutingCode     uint64
	RoutingFrom     uint32
	RoutingTo       uint32
	RoutingChannel  uint32
}

func user(p []byte, n *Node) error {
	f, e := parse(p)
	if e != nil {
		return e
	}
	n.Name = string(b(f, 2))
	n.Short = string(b(f, 3))
	return nil
}
func position(p []byte, n *Node) error {
	f, e := parse(p)
	if e != nil {
		return e
	}
	a, ok := get(f, 1, 5)
	z, ok2 := get(f, 2, 5)
	if ok && ok2 {
		lat, lon := float64(int32(a.v))/1e7, float64(int32(z.v))/1e7
		if math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
			n.Lat = &lat
			n.Lon = &lon
		}
	}
	return nil
}
func Decode(p []byte) (Update, error) {
	f, e := parse(p)
	if e != nil {
		return Update{}, e
	}
	for i := len(f) - 1; i >= 0; i-- {
		x := f[i]
		switch x.num {
		case 3:
			if x.wire != 2 {
				continue
			}
			g, e := parse(x.b)
			return Update{Type: "local", Local: uint32(v(g, 1, 0))}, e
		case 4:
			if x.wire != 2 {
				continue
			}
			g, e := parse(x.b)
			if e != nil {
				return Update{}, e
			}
			n := Node{ID: uint32(v(g, 1, 0))}
			if q := b(g, 2); q != nil {
				if e = user(q, &n); e != nil {
					return Update{}, e
				}
			}
			if q := b(g, 3); q != nil {
				if e = position(q, &n); e != nil {
					return Update{}, e
				}
			}
			if sn, ok := get(g, 4, 5); ok {
				val := math.Float32frombits(uint32(sn.v))
				if !math.IsNaN(float64(val)) && !math.IsInf(float64(val), 0) {
					n.SNR = &val
				}
			}
			return Update{Type: "node", Node: &n}, nil
		case 7:
			if x.wire == 0 {
				return Update{Type: "complete", Nonce: uint32(x.v)}, nil
			}
		case 8:
			if x.wire == 0 && x.v != 0 {
				return Update{Type: "reboot"}, nil
			}
		case 10:
			if x.wire == 2 {
				c, e := channelInfo(x.b)
				return Update{Type: "config-10", ChannelInfo: c, NetworkMaterial: x.b}, e
			}
		case 5, 9:
			if x.wire == 2 {
				kind := "radio"
				if x.num == 9 {
					kind = "module"
				}
				c, e := configSection(kind, x.b)
				u := Update{Type: fmt.Sprintf("config-%d", x.num), ConfigSection: c}
				if c != nil && kind == "radio" && c.Field == 6 {
					u.NetworkMaterial = x.b
				}
				if e == nil && c != nil && kind == "radio" && c.Field == 5 {
					u.DisplayInfo, e = displayInfo(x.b)
				}
				return u, e
			}
		case 13:
			if x.wire == 2 {
				return Update{Type: "config-13"}, nil
			}
		case 2:
			if x.wire != 2 {
				continue
			}
			g, e := parse(x.b)
			if e != nil {
				return Update{}, e
			}
			d, e := parse(b(g, 4))
			if e != nil {
				return Update{}, e
			}
			n := Node{ID: uint32(v(g, 1, 5))}
			if sn, ok := get(g, 8, 5); ok {
				val := math.Float32frombits(uint32(sn.v))
				if !math.IsNaN(float64(val)) && !math.IsInf(float64(val), 0) {
					n.SNR = &val
				}
			}
			payload := b(d, 2)
			switch v(d, 1, 0) {
			case 1:
				if !utf8.Valid(payload) || len(payload) == 0 || v(g, 3, 0) > 7 || n.ID == 0 {
					return Update{}, errors.New("invalid text packet")
				}
				return Update{Type: "text", Node: &n, Message: &Message{From: n.ID, To: uint32(v(g, 2, 5)), ID: uint32(v(g, 6, 5)), Channel: uint8(v(g, 3, 0)), Text: string(payload), Status: "received"}}, nil
			case 3:
				if e = position(payload, &n); e != nil {
					return Update{}, e
				}
				return Update{Type: "node", Node: &n}, nil
			case 4:
				if e = user(payload, &n); e != nil {
					return Update{}, e
				}
				return Update{Type: "node", Node: &n}, nil
			case 67:
				n.Metrics, e = metrics(payload)
				if e != nil {
					return Update{}, e
				}
				return Update{Type: "telemetry", Node: &n}, nil
			case 6:
				a, e := decodeAdminDisplay(payload, n.ID, uint32(v(g, 2, 5)), uint32(v(d, 6, 5)))
				return Update{Type: "admin-display", AdminDisplay: a}, e
			case 5:
				r, e := parse(payload)
				if e != nil {
					return Update{}, e
				}
				// Routing is a oneof. A route request/reply or missing variant is not an ACK.
				for j := len(r) - 1; j >= 0; j-- {
					a := r[j]
					if (a.num == 1 || a.num == 2) && a.wire == 2 {
						break
					}
					if a.num == 3 && a.wire == 0 {
						if v(d, 6, 5) == 0 || n.ID == 0 || v(g, 2, 5) == 0 || v(g, 3, 0) > 7 {
							return Update{}, errors.New("invalid routing identity")
						}
						return Update{Type: "routing", RequestID: uint32(v(d, 6, 5)), RoutingCode: a.v, RoutingFrom: n.ID, RoutingTo: uint32(v(g, 2, 5)), RoutingChannel: uint32(v(g, 3, 0))}, nil
					}
				}
				return Update{Type: "packet", Node: &n}, nil
			default:
				return Update{Type: "packet", Node: &n}, nil
			}
		}
	}
	return Update{Type: "other"}, nil
}
