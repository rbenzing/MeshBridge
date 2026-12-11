// Package meshtastic implements the Meshtastic PhoneAPI stream protocol using
// Go bindings generated from the pinned upstream schema (package meshpb, see
// third_party/meshtastic-protobufs/PROVENANCE and docs/MESHTASTIC-PROTOBUFS.md).
// It adds the stream framing, bounded validation, request/ACK correlation data
// and secret redaction that the generated types do not provide.
package meshtastic

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// MaxFrame is the firmware maximum ToRadio/FromRadio size (MAX_TO_FROM_RADIO_SIZE = 512
// in firmware v2.7.26 src/mesh/PhoneAPI.h).
const MaxFrame = 512
const Broadcast = uint32(0xffffffff)

// Deterministic output keeps request bytes and revision inputs stable.
var marshalOpts = proto.MarshalOptions{Deterministic: true}

func marshal(m proto.Message) ([]byte, error) { return marshalOpts.Marshal(m) }

// mustMarshal is used only for messages built entirely from validated values;
// marshalling such a message cannot fail.
func mustMarshal(m proto.Message) []byte {
	b, e := marshal(m)
	if e != nil {
		panic(fmt.Sprintf("meshtastic: marshal %T: %v", m, e))
	}
	return b
}

type Decoder struct {
	state byte
	n     int
	buf   []byte
}

// Feed consumes stream bytes and emits complete frame payloads. Bytes outside a
// frame (for example firmware debug text) are skipped; a header announcing more
// than MaxFrame bytes is discarded and the decoder resynchronises.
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

func toRadioPacket(pkt *pb.MeshPacket) ([]byte, error) {
	b, e := marshal(&pb.ToRadio{PayloadVariant: &pb.ToRadio_Packet{Packet: pkt}})
	if e == nil && len(b) > MaxFrame {
		e = errors.New("request exceeds the firmware frame limit")
	}
	return b, e
}

// ConfigRequest returns an unframed ToRadio.want_config_id.
func ConfigRequest(id uint32) []byte {
	return mustMarshal(&pb.ToRadio{PayloadVariant: &pb.ToRadio_WantConfigId{WantConfigId: id}})
}

// DisconnectRequest returns an unframed ToRadio.disconnect (mesh.proto:2490-2494,
// "Tell API server we are disconnecting now"). Firmware v2.7.26 answers it with
// PhoneAPI::close (src/mesh/PhoneAPI.cpp:190-192, 112-135): the API client
// stops draining the shared to-phone queue at once. Without it a serial client
// counts as connected for 15 minutes after its last message
// (src/SerialConsole.cpp:27, 118-121) and can take replies meant for another
// client (Bluetooth, Wi-Fi).
func DisconnectRequest() []byte {
	return mustMarshal(&pb.ToRadio{PayloadVariant: &pb.ToRadio_Disconnect{Disconnect: true}})
}

// Heartbeat returns an unframed ToRadio.heartbeat.
func Heartbeat() []byte {
	return mustMarshal(&pb.ToRadio{PayloadVariant: &pb.ToRadio_Heartbeat{Heartbeat: &pb.Heartbeat{}}})
}

// TextRequest returns an unframed ToRadio text packet. Direct messages request
// a firmware ACK; broadcasts do not.
func TextRequest(to, id uint32, channel uint8, text string) ([]byte, error) {
	if to == 0 || id == 0 || channel > 7 || len(text) == 0 || len(text) > 200 || !utf8.ValidString(text) {
		return nil, errors.New("invalid destination, channel or text (1–200 UTF-8 bytes)")
	}
	return toRadioPacket(&pb.MeshPacket{
		To:      to,
		Channel: uint32(channel),
		Id:      id,
		WantAck: to != Broadcast,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{
			Portnum: pb.PortNum_TEXT_MESSAGE_APP,
			Payload: []byte(text),
		}},
	})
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

func finite(f float32) bool { return !math.IsNaN(float64(f)) && !math.IsInf(float64(f), 0) }

// metrics keeps only plausible device metrics; other telemetry variants are not exported.
func metrics(t *pb.Telemetry) *Metrics {
	dm := t.GetDeviceMetrics()
	if dm == nil {
		return nil
	}
	m := &Metrics{Time: t.GetTime(), Uptime: dm.UptimeSeconds}
	if dm.BatteryLevel != nil && *dm.BatteryLevel <= 101 {
		m.Battery = dm.BatteryLevel
	}
	if v := dm.Voltage; v != nil && finite(*v) && *v >= 0 {
		m.Voltage = v
	}
	for _, p := range []struct{ src, dst **float32 }{{&dm.ChannelUtilization, &m.ChannelUtil}, {&dm.AirUtilTx, &m.AirUtil}} {
		if v := *p.src; v != nil && finite(*v) && *v >= 0 && *v <= 100 {
			*p.dst = v
		}
	}
	return m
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
	// RebootCount (MyNodeInfo.reboot_count) lets a client tell that the radio
	// restarted; Firmware and HardwareModel come from DeviceMetadata.
	RebootCount   uint32
	Firmware      string
	HardwareModel string
	// Observation data for internal/observe (never used for chat or settings).
	Observed *Observed    `json:"-"`
	NodeInfo *pb.NodeInfo `json:"-"`
}

func applyUser(u *pb.User, n *Node) {
	n.Name = u.GetLongName()
	n.Short = u.GetShortName()
}
func applyPosition(p *pb.Position, n *Node) {
	if p.LatitudeI == nil || p.LongitudeI == nil {
		return
	}
	lat, lon := float64(*p.LatitudeI)/1e7, float64(*p.LongitudeI)/1e7
	if math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
		n.Lat, n.Lon = &lat, &lon
	}
}

var (
	fromRadioDesc = (&pb.FromRadio{}).ProtoReflect().Descriptor()
	adminDesc     = (&pb.AdminMessage{}).ProtoReflect().Descriptor()
)

// Decode interprets one FromRadio payload. Settings variants (config, module
// config, channel) are additionally checked with validateStrict because their
// bytes feed network proofs and may be edited and written back.
func Decode(p []byte) (Update, error) {
	if len(p) > MaxFrame {
		return Update{}, errors.New("protobuf too large")
	}
	var fr pb.FromRadio
	if e := proto.Unmarshal(p, &fr); e != nil {
		return Update{}, e
	}
	switch v := fr.PayloadVariant.(type) {
	case *pb.FromRadio_MyInfo:
		return Update{Type: "local", Local: v.MyInfo.GetMyNodeNum(), RebootCount: v.MyInfo.GetRebootCount()}, nil
	case *pb.FromRadio_NodeInfo:
		ni := v.NodeInfo
		n := Node{ID: ni.GetNum()}
		if ni.User != nil {
			applyUser(ni.User, &n)
		}
		if ni.Position != nil {
			applyPosition(ni.Position, &n)
		}
		if s := ni.GetSnr(); s != 0 && finite(s) {
			n.SNR = &s
		}
		return Update{Type: "node", Node: &n, NodeInfo: ni}, nil
	case *pb.FromRadio_ConfigCompleteId:
		return Update{Type: "complete", Nonce: v.ConfigCompleteId}, nil
	case *pb.FromRadio_Rebooted:
		if v.Rebooted {
			return Update{Type: "reboot"}, nil
		}
	case *pb.FromRadio_Channel:
		if e := validateStrict(p, fromRadioDesc); e != nil {
			return Update{}, e
		}
		c, e := channelInfo(v.Channel)
		return Update{Type: "config-10", ChannelInfo: c, NetworkMaterial: rawField(p, 10)}, e
	case *pb.FromRadio_Config:
		if e := validateStrict(p, fromRadioDesc); e != nil {
			return Update{}, e
		}
		u := Update{Type: "config-5", ConfigSection: configSection("radio", v.Config)}
		if u.ConfigSection != nil && u.ConfigSection.Field == 6 {
			u.NetworkMaterial = rawField(p, 5)
		}
		if d := v.Config.GetDisplay(); d != nil {
			u.DisplayInfo = displayInfo(d)
		}
		return u, nil
	case *pb.FromRadio_ModuleConfig:
		if e := validateStrict(p, fromRadioDesc); e != nil {
			return Update{}, e
		}
		return Update{Type: "config-9", ConfigSection: configSection("module", v.ModuleConfig)}, nil
	case *pb.FromRadio_Metadata:
		md := v.Metadata
		return Update{Type: "config-13", Firmware: md.GetFirmwareVersion(), HardwareModel: md.GetHwModel().String()}, nil
	case *pb.FromRadio_Packet:
		u, e := decodePacket(v.Packet)
		if e == nil {
			u.Observed = observePacket(v.Packet)
		}
		return u, e
	}
	return Update{Type: "other"}, nil
}

func decodePacket(pkt *pb.MeshPacket) (Update, error) {
	n := Node{ID: pkt.GetFrom()}
	if s := pkt.GetRxSnr(); s != 0 && finite(s) {
		n.SNR = &s
	}
	d := pkt.GetDecoded()
	payload := d.GetPayload()
	switch d.GetPortnum() {
	case pb.PortNum_TEXT_MESSAGE_APP:
		if !utf8.Valid(payload) || len(payload) == 0 || pkt.GetChannel() > 7 || n.ID == 0 {
			return Update{}, errors.New("invalid text packet")
		}
		return Update{Type: "text", Node: &n, Message: &Message{From: n.ID, To: pkt.GetTo(), ID: pkt.GetId(), Channel: uint8(pkt.GetChannel()), Text: string(payload), Status: "received"}}, nil
	case pb.PortNum_POSITION_APP:
		var pos pb.Position
		if e := proto.Unmarshal(payload, &pos); e != nil {
			return Update{}, e
		}
		applyPosition(&pos, &n)
		return Update{Type: "node", Node: &n}, nil
	case pb.PortNum_NODEINFO_APP:
		var u pb.User
		if e := proto.Unmarshal(payload, &u); e != nil {
			return Update{}, e
		}
		applyUser(&u, &n)
		return Update{Type: "node", Node: &n}, nil
	case pb.PortNum_TELEMETRY_APP:
		var t pb.Telemetry
		if e := proto.Unmarshal(payload, &t); e != nil {
			return Update{}, e
		}
		n.Metrics = metrics(&t)
		return Update{Type: "telemetry", Node: &n}, nil
	case pb.PortNum_ADMIN_APP:
		a, e := decodeAdmin(payload, n.ID, pkt.GetTo(), d.GetRequestId())
		return Update{Type: "admin-display", AdminDisplay: a}, e
	case pb.PortNum_ROUTING_APP:
		var r pb.Routing
		if e := proto.Unmarshal(payload, &r); e != nil {
			return Update{}, e
		}
		// Routing is a oneof. A route request/reply or missing variant is not an ACK.
		reason, ok := r.Variant.(*pb.Routing_ErrorReason)
		if !ok {
			return Update{Type: "packet", Node: &n}, nil
		}
		if d.GetRequestId() == 0 || n.ID == 0 || pkt.GetTo() == 0 || pkt.GetChannel() > 7 {
			return Update{}, errors.New("invalid routing identity")
		}
		return Update{Type: "routing", RequestID: d.GetRequestId(), RoutingCode: uint64(reason.ErrorReason), RoutingFrom: n.ID, RoutingTo: pkt.GetTo(), RoutingChannel: pkt.GetChannel()}, nil
	}
	return Update{Type: "packet", Node: &n}, nil
}

// oneofNumber reports the set member of the message's only oneof, or the field
// number of an unknown length-delimited member (a variant newer than the pinned
// schema), so capability inventory still sees it.
func oneofNumber(m protoreflect.Message) protowire.Number {
	o := m.Descriptor().Oneofs().Get(0)
	if fd := m.WhichOneof(o); fd != nil {
		return fd.Number()
	}
	var num protowire.Number
	b := m.GetUnknown()
	for len(b) > 0 {
		n, typ, l := protowire.ConsumeTag(b)
		if l < 0 {
			return 0
		}
		b = b[l:]
		l = protowire.ConsumeFieldValue(n, typ, b)
		if l < 0 {
			return 0
		}
		if typ == protowire.BytesType && n <= 64 {
			num = n
		}
		b = b[l:]
	}
	return num
}
