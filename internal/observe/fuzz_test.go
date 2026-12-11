package observe

import (
	"encoding/hex"
	"testing"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// FuzzFromMeshtastic feeds arbitrary FromRadio payloads through the decoder
// and the translator: no panic, and every position that survives is valid.
func FuzzFromMeshtastic(f *testing.F) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	lat, lon := int32(-165000000), int32(1799500000)
	for _, m := range []proto.Message{
		&pb.Position{LatitudeI: &lat, LongitudeI: &lon, Time: 1764547200, PrecisionBits: 13},
		&pb.Telemetry{Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: &pb.DeviceMetrics{BatteryLevel: proto.Uint32(80)}}},
		&pb.NeighborInfo{NodeId: 5, Neighbors: []*pb.Neighbor{{NodeId: 6, Snr: 3}}},
		&pb.RouteDiscovery{Route: []uint32{7}, SnrTowards: []int32{4, -128}},
		&pb.User{LongName: "x", ShortName: "y"},
	} {
		port := map[string]pb.PortNum{"meshtastic.Position": pb.PortNum_POSITION_APP, "meshtastic.Telemetry": pb.PortNum_TELEMETRY_APP,
			"meshtastic.NeighborInfo": pb.PortNum_NEIGHBORINFO_APP, "meshtastic.RouteDiscovery": pb.PortNum_TRACEROUTE_APP, "meshtastic.User": pb.PortNum_NODEINFO_APP}[string(m.ProtoReflect().Descriptor().FullName())]
		payload, _ := proto.Marshal(m)
		b, _ := proto.Marshal(&pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: &pb.MeshPacket{From: 5, RxTime: 1764547200, RxRssi: -80, HopStart: 3, HopLimit: 2,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: payload}}}}})
		f.Add(b)
	}
	ni, _ := proto.Marshal(&pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: 9, LastHeard: 1764547200, Position: &pb.Position{LatitudeI: &lat, LongitudeI: &lon}}}})
	f.Add(ni)
	f.Fuzz(func(t *testing.T, data []byte) {
		u, e := mt.Decode(data)
		if e != nil {
			return
		}
		b := FromMeshtastic(u, 1, at)
		for _, p := range b.Positions {
			if ValidatePosition(p.Position) != nil || p.ObservedAt.After(at.Add(maxClockSkew)) {
				t.Fatalf("invalid position emitted: %+v", p)
			}
		}
		for _, x := range b.Samples {
			if !finite(x.V) || x.Metric == "" {
				t.Fatalf("invalid sample emitted: %+v", x)
			}
		}
		for _, l := range b.Links {
			if l.A == l.B || (l.SNR != nil && !finite(*l.SNR)) {
				t.Fatalf("invalid link emitted: %+v", l)
			}
		}
		if u.Observed != nil && u.Observed.Route != nil {
			route, back := TracerouteHops(1, 2, u.Observed.Route)
			if len(route) < 2 || (len(back) != 0 && len(back) < 2) {
				t.Fatal("bad traceroute shape")
			}
		}
	})
}

// FuzzPathHops checks MeshCore out_path decoding bounds.
func FuzzPathHops(f *testing.F) {
	f.Add(byte(2), hex.EncodeToString(make([]byte, 64)), byte(14))
	f.Add(byte(0x41), "ab", byte(9))
	f.Fuzz(func(t *testing.T, n byte, path string, version byte) {
		hops, ok := pathHops(n, path, version)
		if !ok {
			return
		}
		total := 0
		for _, h := range hops {
			if len(h) == 0 || len(h) > 6 {
				t.Fatalf("hop %q", h)
			}
			total += len(h) / 2
		}
		if total > 64 {
			t.Fatal("path exceeds 64 bytes")
		}
	})
}
