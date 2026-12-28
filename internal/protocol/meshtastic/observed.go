package meshtastic

import (
	"errors"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// Observed is the receive metadata and decoded observation payload of one
// MeshPacket, for the observation histories (internal/observe). Payload
// pointers are set only for their port and only when the payload decodes.
// Nothing here is used for chat, delivery state or settings.
type Observed struct {
	From, To, ID uint32
	Channel      uint32
	RequestID    uint32 // Data.request_id: a reply's original packet id
	RxTime       uint32 // seconds since 1970 as stamped by the receiving radio, 0 if unknown
	RxSNR        float32
	RxRSSI       int32 // 0 when the packet was not received over the air
	HopStart     uint32
	HopLimit     uint32
	ViaMQTT      bool
	Encrypted    bool // not decoded by the radio (no channel key)

	Position  *pb.Position
	User      *pb.User
	Telemetry *pb.Telemetry
	Neighbors *pb.NeighborInfo
	Route     *pb.RouteDiscovery
}

// Hops returns hop_start - hop_limit when the sender reported hop_start.
func (o *Observed) Hops() (int, bool) {
	if o.HopStart == 0 || o.HopLimit > o.HopStart || o.HopStart > 7 {
		return 0, false
	}
	return int(o.HopStart - o.HopLimit), true
}

func observePacket(pkt *pb.MeshPacket) *Observed {
	o := &Observed{From: pkt.GetFrom(), To: pkt.GetTo(), ID: pkt.GetId(), Channel: pkt.GetChannel(), RxTime: pkt.GetRxTime(),
		RxSNR: pkt.GetRxSnr(), RxRSSI: pkt.GetRxRssi(), HopStart: pkt.GetHopStart(), HopLimit: pkt.GetHopLimit(), ViaMQTT: pkt.GetViaMqtt()}
	d := pkt.GetDecoded()
	if d == nil {
		o.Encrypted = len(pkt.GetEncrypted()) > 0
		return o
	}
	o.RequestID = d.GetRequestId()
	var m proto.Message
	switch d.GetPortnum() {
	case pb.PortNum_POSITION_APP:
		o.Position = new(pb.Position)
		m = o.Position
	case pb.PortNum_NODEINFO_APP:
		o.User = new(pb.User)
		m = o.User
	case pb.PortNum_TELEMETRY_APP:
		o.Telemetry = new(pb.Telemetry)
		m = o.Telemetry
	case pb.PortNum_NEIGHBORINFO_APP:
		o.Neighbors = new(pb.NeighborInfo)
		m = o.Neighbors
	case pb.PortNum_TRACEROUTE_APP:
		o.Route = new(pb.RouteDiscovery)
		m = o.Route
	default:
		return o
	}
	if proto.Unmarshal(d.GetPayload(), m) != nil {
		o.Position, o.User, o.Telemetry, o.Neighbors, o.Route = nil, nil, nil, nil, nil
	}
	return o
}

// TracerouteRequest returns an unframed ToRadio TRACEROUTE_APP request
// (an empty RouteDiscovery with want_response, as the official clients send).
func TracerouteRequest(to, id uint32, channel uint8) ([]byte, error) {
	if to == 0 || to == Broadcast || id == 0 || channel > 7 {
		return nil, errInvalidTraceroute
	}
	return toRadioPacket(&pb.MeshPacket{
		To:      to,
		Channel: uint32(channel),
		Id:      id,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{
			Portnum:      pb.PortNum_TRACEROUTE_APP,
			Payload:      mustMarshal(&pb.RouteDiscovery{}),
			WantResponse: true,
		}},
	})
}

var errInvalidTraceroute = errors.New("invalid traceroute destination or channel")

// DecodeOwner decodes the payload of the "owner" section.
func DecodeOwner(p []byte) (*pb.User, error) {
	u := new(pb.User)
	return u, proto.Unmarshal(p, u)
}

// UserInfoRequest returns an unframed ToRadio NODEINFO_APP request: it tells
// node to who this radio is and asks for the same (want_response), and to
// confirm the request if it does not answer (want_ack). Like firmware, it
// leaves the public key out for licensed operators, who must not encrypt. Only
// the fields named here are sent, so never the deprecated hardware address.
func UserInfoRequest(to, id uint32, own *pb.User) ([]byte, error) {
	if to == 0 || to == Broadcast || id == 0 || own.GetLongName() == "" {
		return nil, errors.New("invalid name request")
	}
	u := &pb.User{
		Id:             own.GetId(),
		LongName:       own.GetLongName(),
		ShortName:      own.GetShortName(),
		HwModel:        own.GetHwModel(),
		IsLicensed:     own.GetIsLicensed(),
		Role:           own.GetRole(),
		IsUnmessagable: own.IsUnmessagable,
	}
	if !u.IsLicensed {
		u.PublicKey = own.GetPublicKey()
	}
	payload, e := marshal(u)
	if e != nil {
		return nil, e
	}
	return toRadioPacket(&pb.MeshPacket{
		To:      to,
		Id:      id,
		WantAck: true,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{
			Portnum:      pb.PortNum_NODEINFO_APP,
			Payload:      payload,
			WantResponse: true,
		}},
	})
}
