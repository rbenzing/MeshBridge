package meshtastic

import (
	"math"
	"slices"
	"time"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// Simulated observation traffic (synthetic; values are fixed, times are
// relative to the connection so retention keeps them). Sent once per
// connection, after configuration sync:
//   - Demo peer (direct, SNR 6.25 dB, RSSI -71 dBm): a full-precision position,
//     device telemetry and a NeighborInfo listing the local node and Chatty peer;
//   - Chatty peer (2 hops): environment telemetry, then two positions that must
//     be rejected: latitude 95° (out of range) and 0/0 (the unset value);
//   - Distant node (3 hops): two positions either side of the antimeridian
//     (179.95°E then 179.95°W), reduced precision (13 bits), plus
//     SimOptions.TrackPoints further positions for large-history tests.
//
// Traceroute replies (TRACEROUTE_APP with want_response):
//   - Demo peer: direct; Chatty peer: via Demo peer; Distant node: via Demo peer
//     and Chatty peer, with the last forward hop's SNR unknown (INT8_MIN);
//   - any other node: no reply (timeout).
//
// Name requests (NODEINFO_APP with want_response): Demo peer and Chatty peer
// answer with a public key, Distant node without one. As in firmware, only the
// first request is answered; later ones are acknowledged. Any other node is
// out of reach (MAX_RETRANSMIT).
const (
	SimDatelineLat = -16.5
	SimPeerLat     = 26.562
	SimPeerLon     = -81.862
)

func simI(v float64) *int32 { x := int32(math.Round(v * 1e7)); return &x }

func simPacket(from, to uint32, port pb.PortNum, m proto.Message, rx uint32, snr float32, rssi int32, hopStart, hopLimit uint32) *pb.FromRadio {
	return &pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: from, To: to, RxTime: rx, RxSnr: snr, RxRssi: rssi,
		HopStart: hopStart, HopLimit: hopLimit, Id: rx ^ from,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: mustMarshal(m)}}}}}
}

func (d *SimDevice) observations(send func(*pb.FromRadio)) {
	local := d.opts.NodeNum
	now := uint32(time.Now().Unix())
	full, reduced := uint32(32), uint32(13)
	alt := int32(5)
	send(simPacket(simPeer, Broadcast, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: simI(SimPeerLat), LongitudeI: simI(SimPeerLon), Altitude: &alt,
		Time: now - 30, PrecisionBits: full}, now-30, 6.25, -71, 3, 3))
	battery, voltage, chUtil, airUtil, uptime := uint32(87), float32(3.98), float32(12.5), float32(3.1), uint32(3600)
	send(simPacket(simPeer, Broadcast, pb.PortNum_TELEMETRY_APP, &pb.Telemetry{Time: now - 20, Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: &pb.DeviceMetrics{
		BatteryLevel: &battery, Voltage: &voltage, ChannelUtilization: &chUtil, AirUtilTx: &airUtil, UptimeSeconds: &uptime}}}, now-20, 6.25, -71, 3, 3))
	send(simPacket(simPeer, Broadcast, pb.PortNum_NEIGHBORINFO_APP, &pb.NeighborInfo{NodeId: simPeer, Neighbors: []*pb.Neighbor{
		{NodeId: local, Snr: 6.5, LastRxTime: now - 40}, {NodeId: SimChatty, Snr: 2.25, LastRxTime: now - 45}}}, now-15, 6.25, -71, 3, 3))
	temp, hum, press := float32(21.5), float32(40), float32(1013.2)
	send(simPacket(SimChatty, Broadcast, pb.PortNum_TELEMETRY_APP, &pb.Telemetry{Time: now - 10, Variant: &pb.Telemetry_EnvironmentMetrics{EnvironmentMetrics: &pb.EnvironmentMetrics{
		Temperature: &temp, RelativeHumidity: &hum, BarometricPressure: &press}}}, now-10, -3.5, -95, 3, 1))
	send(simPacket(SimChatty, Broadcast, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: simI(95), LongitudeI: simI(10), Time: now - 9}, now-9, -3.5, -95, 3, 1))
	zero := int32(0)
	send(simPacket(SimChatty, Broadcast, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: &zero, LongitudeI: &zero, Time: now - 8}, now-8, -3.5, -95, 3, 1))
	send(simPacket(SimDistant, Broadcast, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: simI(SimDatelineLat), LongitudeI: simI(179.95), Time: now - 90, PrecisionBits: reduced}, now-90, -9.75, -110, 3, 0))
	send(simPacket(SimDistant, Broadcast, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: simI(SimDatelineLat + 0.01), LongitudeI: simI(-179.95), Time: now - 60, PrecisionBits: reduced}, now-60, -9.75, -110, 3, 0))
	for i := 0; i < d.opts.TrackPoints; i++ {
		lon := 179.0 + float64(i)*0.001
		if lon > 180 {
			lon -= 360
		}
		t := now - 120 - uint32(d.opts.TrackPoints-i)
		send(simPacket(SimDistant, Broadcast, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: simI(SimDatelineLat - float64(i)*0.0001), LongitudeI: simI(lon), Time: t, PrecisionBits: reduced}, t, -9.75, -110, 3, 0))
	}
}

// userInfo is the destination's reaction to a name request that introduces the
// local node.
func (d *SimDevice) userInfo(pkt *pb.MeshPacket, send func(*pb.FromRadio)) {
	local, to := d.opts.NodeNum, pkt.GetTo()
	var from pb.User
	if proto.Unmarshal(pkt.GetDecoded().GetPayload(), &from) != nil || from.GetLongName() == "" {
		return
	}
	i := slices.IndexFunc(d.nodes, func(n *pb.NodeInfo) bool { return n.Num == to })
	switch {
	case i < 0 || to != simPeer && to != SimChatty && to != SimDistant:
		send(simRouting(local, local, pkt.GetId(), pkt.GetChannel(), pb.Routing_MAX_RETRANSMIT))
	case d.introduced[to]:
		send(simRouting(to, local, pkt.GetId(), pkt.GetChannel(), pb.Routing_NONE))
	default:
		if d.introduced == nil {
			d.introduced = map[uint32]bool{}
		}
		d.introduced[to] = true
		u := proto.Clone(d.nodes[i].User).(*pb.User)
		if to != SimDistant {
			u.PublicKey = SimPublicKey(to, 0)
		}
		reply := simPacket(to, local, pb.PortNum_NODEINFO_APP, u, uint32(time.Now().Unix()), 6, -80, 3, 3)
		reply.GetPacket().GetDecoded().RequestId = pkt.GetId()
		send(reply)
	}
}

// traceroute answers a TRACEROUTE_APP request as the destination's reply
// reaches the local node: route/route_back hold intermediate hops, SNRs are
// dB×4 (mesh.proto RouteDiscovery), INT8_MIN marks an unknown SNR.
func (d *SimDevice) traceroute(pkt *pb.MeshPacket, send func(*pb.FromRadio)) {
	var r *pb.RouteDiscovery
	switch pkt.GetTo() {
	case simPeer:
		r = &pb.RouteDiscovery{SnrTowards: []int32{25}, SnrBack: []int32{24}}
	case SimChatty:
		r = &pb.RouteDiscovery{Route: []uint32{simPeer}, SnrTowards: []int32{26, 10}, RouteBack: []uint32{simPeer}, SnrBack: []int32{12, 22}}
	case SimDistant:
		r = &pb.RouteDiscovery{Route: []uint32{simPeer, SimChatty}, SnrTowards: []int32{26, 9, math.MinInt8},
			RouteBack: []uint32{SimChatty, simPeer}, SnrBack: []int32{-20, 8, 24}}
	default:
		return
	}
	now := uint32(time.Now().Unix())
	send(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: pkt.GetTo(), To: d.opts.NodeNum, Id: pkt.GetId() + 1, RxTime: now, RxSnr: 6, RxRssi: -80,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TRACEROUTE_APP, RequestId: pkt.GetId(), Payload: mustMarshal(r)}}}}})
}
