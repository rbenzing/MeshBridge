package observe

import (
	"bytes"
	"encoding/hex"
	"math"
	"strings"
	"testing"
	"time"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

const local = 0x12345678

var now = time.Now().UTC().Truncate(time.Second)

func decode(t *testing.T, fr *pb.FromRadio) mt.Update {
	t.Helper()
	b, e := proto.Marshal(fr)
	if e != nil {
		t.Fatal(e)
	}
	u, e := mt.Decode(b)
	if e != nil {
		t.Fatal(e)
	}
	return u
}

func frame(from uint32, port pb.PortNum, m proto.Message, mutate func(*pb.MeshPacket)) *pb.FromRadio {
	b, _ := proto.Marshal(m)
	p := &pb.MeshPacket{From: from, To: mt.Broadcast, Id: 9, RxTime: uint32(now.Unix()) - 5, RxSnr: 5.5, RxRssi: -90, HopStart: 3, HopLimit: 1,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: b}}}
	if mutate != nil {
		mutate(p)
	}
	return &pb.FromRadio{PayloadVariant: &pb.FromRadio_Packet{Packet: p}}
}

func i32(v float64) *int32 { x := int32(math.Round(v * 1e7)); return &x }

func TestMeshtasticPosition(t *testing.T) {
	fix := uint32(now.Unix()) - 60
	alt := int32(120)
	b := FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: i32(-33.865), LongitudeI: i32(151.209), Altitude: &alt, Time: fix, PrecisionBits: 13}, nil)), local, now)
	if len(b.Positions) != 1 || len(b.Rejected) != 0 {
		t.Fatal(b)
	}
	p := b.Positions[0]
	if p.Node != "!0a0b0c0d" || math.Abs(p.Lat+33.865) > 1e-7 || *p.Alt != 120 || *p.PrecisionBits != 13 || p.Source != SourceSelfReport || p.ObservedAt.Unix() != int64(fix) {
		t.Fatal("position fields:", p)
	}
	n := b.Nodes[0]
	if *n.SNR != 5.5 || *n.RSSI != -90 || *n.Hops != 2 || n.Heard.Unix() != now.Unix()-5 {
		t.Fatal("receive metadata:", n)
	}
	if len(b.Samples) != 3 || b.Samples[0].Metric != "radio.rx_snr" || b.Samples[2].Metric != "radio.hops" || b.Samples[0].Source != SourceObserver {
		t.Fatal(b.Samples)
	}
	// Device clock in 1970 or the future: the packet receive time is used instead.
	b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: i32(1), LongitudeI: i32(1), Time: 1000}, nil)), local, now)
	if b.Positions[0].ObservedAt.Unix() != now.Unix()-5 {
		t.Fatal("implausible fix time used:", b.Positions[0].ObservedAt)
	}
	b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: i32(1), LongitudeI: i32(1), Time: uint32(now.Unix()) + 3600},
		func(p *pb.MeshPacket) { p.RxTime = 0 })), local, now)
	if !b.Positions[0].ObservedAt.Equal(now) {
		t.Fatal("future fix time used:", b.Positions[0].ObservedAt)
	}
	// Rejections: out of range, the 0/0 unset value, no coordinates at all.
	zero := int32(0)
	for _, p := range []*pb.Position{{LatitudeI: i32(95), LongitudeI: i32(1)}, {LatitudeI: i32(1), LongitudeI: i32(-180.5)}, {LatitudeI: &zero, LongitudeI: &zero}} {
		b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_POSITION_APP, p, nil)), local, now)
		if len(b.Positions) != 0 || len(b.Rejected) != 1 {
			t.Fatal("accepted", p, b.Rejected)
		}
	}
	if b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_POSITION_APP, &pb.Position{}, nil)), local, now); len(b.Positions)+len(b.Rejected) != 0 {
		t.Fatal("no position must be neither stored nor estimated")
	}
	// Our own packets and MQTT-bridged packets carry no RF measurement.
	b = FromMeshtastic(decode(t, frame(local, pb.PortNum_POSITION_APP, &pb.Position{LatitudeI: i32(1), LongitudeI: i32(1)}, nil)), local, now)
	if len(b.Samples) != 0 || b.Nodes[0].SNR != nil || b.Nodes[0].Hops != nil {
		t.Fatal("local packet measured:", b)
	}
	b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_TEXT_MESSAGE_APP, &pb.Position{}, func(p *pb.MeshPacket) {
		p.ViaMqtt = true
		p.GetDecoded().Payload = []byte("hi")
	})), local, now)
	if len(b.Samples) != 0 || b.Nodes[0].SNR != nil {
		t.Fatal("MQTT packet measured:", b)
	}
}

func TestMeshtasticTelemetry(t *testing.T) {
	v, temp := float32(3.7), float32(-4.5)
	b := FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_TELEMETRY_APP, &pb.Telemetry{Time: uint32(now.Unix()) - 30,
		Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: &pb.DeviceMetrics{Voltage: &v}}}, func(p *pb.MeshPacket) { p.RxRssi = 0 })), local, now)
	if len(b.Samples) != 2 || b.Samples[0].Metric != "radio.hops" || b.Samples[1].Metric != "device.voltage" || b.Samples[1].Unit != "V" || b.Samples[1].T.Unix() != now.Unix()-30 {
		t.Fatal("only reported fields; battery must be absent:", b.Samples)
	}
	b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_TELEMETRY_APP, &pb.Telemetry{Variant: &pb.Telemetry_EnvironmentMetrics{EnvironmentMetrics: &pb.EnvironmentMetrics{Temperature: &temp}}},
		func(p *pb.MeshPacket) { p.RxRssi = 0; p.HopStart = 0 })), local, now)
	if len(b.Samples) != 1 || b.Samples[0].Metric != "environment.temperature" || b.Samples[0].V != float64(temp) || b.Samples[0].Unit != "°C" {
		t.Fatal(b.Samples)
	}
	nan, bad := float32(math.NaN()), uint32(250)
	b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_TELEMETRY_APP, &pb.Telemetry{Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: &pb.DeviceMetrics{Voltage: &nan, BatteryLevel: &bad}}},
		func(p *pb.MeshPacket) { p.RxRssi = 0; p.HopStart = 0 })), local, now)
	if len(b.Samples) != 0 || len(b.Rejected) != 2 {
		t.Fatal("NaN or impossible battery stored:", b)
	}
}

func TestMeshtasticNeighborsAndNodeDB(t *testing.T) {
	b := FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_NEIGHBORINFO_APP, &pb.NeighborInfo{NodeId: 0x0a0b0c0d, Neighbors: []*pb.Neighbor{
		{NodeId: local, Snr: 6.5, LastRxTime: uint32(now.Unix()) - 100}, {NodeId: 0x0a0b0c0d}, {NodeId: 0}}}, nil)), local, now)
	if len(b.Links) != 1 || b.Links[0].A != MeshtasticNode(local) || b.Links[0].B != "!0a0b0c0d" || !b.Links[0].Confirmed || *b.Links[0].SNR != 6.5 ||
		b.Links[0].Kind != KindNeighbor || b.Links[0].ObservedAt.Unix() != now.Unix()-100 {
		t.Fatal(b.Links)
	}
	b = FromMeshtastic(decode(t, frame(0x0a0b0c0d, pb.PortNum_NEIGHBORINFO_APP, &pb.NeighborInfo{NodeId: 0x01020304, Neighbors: []*pb.Neighbor{{NodeId: local}}}, nil)), local, now)
	if len(b.Links) != 0 || len(b.Rejected) != 1 {
		t.Fatal("relayed neighbor list attributed:", b)
	}
	// NodeDB entries: cached values are used only with a plausible last_heard.
	heard := uint32(now.Unix()) - 600
	hops := uint32(2)
	u := decode(t, &pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: 0x0a0b0c0d, LastHeard: heard, Snr: 3, HopsAway: &hops,
		User:     &pb.User{LongName: "Ridge", ShortName: "RDG", Role: pb.Config_DeviceConfig_ROUTER},
		Position: &pb.Position{LatitudeI: i32(10), LongitudeI: i32(20)}}}})
	b = FromMeshtastic(u, local, now)
	n := b.Nodes[0]
	if n.Name != "Ridge" || n.Role != "ROUTER" || *n.Hops != 2 || *n.SNR != 3 || n.Heard.Unix() != int64(heard) || len(b.Positions) != 1 || b.Positions[0].ObservedAt.Unix() != int64(heard) {
		t.Fatal(b)
	}
	u = decode(t, &pb.FromRadio{PayloadVariant: &pb.FromRadio_NodeInfo{NodeInfo: &pb.NodeInfo{Num: 0x0a0b0c0d, Snr: 3,
		Position: &pb.Position{LatitudeI: i32(10), LongitudeI: i32(20)}, DeviceMetrics: &pb.DeviceMetrics{Voltage: proto.Float32(4)}}}})
	b = FromMeshtastic(u, local, now)
	if len(b.Positions) != 0 || len(b.Samples) != 0 || b.Nodes[0].SNR != nil || !b.Nodes[0].Heard.IsZero() {
		t.Fatal("cached values without a time must not be dated now:", b)
	}
}

func TestTracerouteHops(t *testing.T) {
	r := &pb.RouteDiscovery{Route: []uint32{0xa, 0xb}, SnrTowards: []int32{24, -10, math.MinInt8}, RouteBack: []uint32{0xb}, SnrBack: []int32{8, 20}}
	route, back := TracerouteHops(local, 0xc, r)
	want := []string{MeshtasticNode(local), "!0000000a", "!0000000b", "!0000000c"}
	if len(route) != 4 || route[0].SNR != nil || *route[1].SNR != 6 || *route[2].SNR != -2.5 || route[3].SNR != nil {
		t.Fatal(route)
	}
	for i, h := range route {
		if h.Node != want[i] {
			t.Fatal(route)
		}
	}
	if len(back) != 3 || back[0].Node != "!0000000c" || back[2].Node != MeshtasticNode(local) || *back[2].SNR != 5 {
		t.Fatal(back)
	}
	links := RouteLinks(route, now)
	if len(links) != 3 || !links[0].Confirmed || links[2].Confirmed || links[2].Kind != KindTraceroute {
		t.Fatal("unknown SNR hop must be unconfirmed:", links)
	}
	if _, back = TracerouteHops(local, 0xc, &pb.RouteDiscovery{SnrTowards: []int32{4}}); len(back) != 0 {
		t.Fatal("absent return path invented:", back)
	}
}

func key(b byte) string { return hex.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

func TestMeshCoreContactsAndPaths(t *testing.T) {
	lat, lon, bad := 45.5, -179.99, 95.0
	advert := uint32(now.Unix()) - 300
	path := hex.EncodeToString(append([]byte{0x44, 0x5a}, make([]byte, 62)...))
	self := mc.Self{Key: key(0x11), Network: "net"}
	contacts := []mc.Contact{
		{Key: key(0x22), Name: "Peer", Role: 1, PathLen: -1, LastAdvert: advert, Lat: &lat, Lon: &lon, OutPath: path},
		{Key: key(0x44), Name: "Repeater", Role: 2, PathLen: 0, OutPath: path},
		{Key: key(0x66), Name: "Sensor", Role: 4, PathLen: 2, OutPath: path, Lat: &bad, Lon: &lon, LastAdvert: advert},
		{Key: key(0x77), Name: "Clockless", Role: 1, PathLen: -1, Lat: &lat, Lon: &lon},
	}
	b := FromMeshCore(mc.TopologyEvent{Self: self, Version: 14, Contacts: contacts}, now)
	if b.Network != "net" || len(b.Nodes) != 4 || b.Nodes[0].Role != "chat" || b.Nodes[1].Role != "repeater" || b.Nodes[0].Heard.Unix() != int64(advert) || !b.Nodes[1].Heard.IsZero() {
		t.Fatal(b.Nodes)
	}
	if len(b.Positions) != 1 || b.Positions[0].Source != SourceAdvert || b.Positions[0].Lon != -179.99 || len(b.Rejected) != 2 {
		t.Fatal("advert position, out-of-range and timeless positions:", b.Positions, b.Rejected)
	}
	// Repeater: direct path; Sensor: self → 44.. (unique match: Repeater) → hash 5a → Sensor.
	want := [][2]string{{key(0x11), key(0x44)}, {key(0x11), key(0x44)}, {key(0x44), "hash:5a"}, {"hash:5a", key(0x66)}}
	if len(b.Links) != 4 {
		t.Fatal(b.Links)
	}
	for i, l := range b.Links {
		if l.A != want[i][0] || l.B != want[i][1] || l.Kind != KindRoutePath || l.Confirmed || l.Source != SourceAdvert {
			t.Fatal(i, l)
		}
	}
	// Firmware code 10+: path_len bits 6-7 give 2-byte hashes.
	if hops, ok := pathHops(0x41, path, 14); !ok || len(hops) != 1 || hops[0] != "445a" {
		t.Fatal(hops)
	}
	if _, ok := pathHops(0xC1, path, 14); ok {
		t.Fatal("reserved 4-byte hash size accepted")
	}
	if _, ok := pathHops(65, path, 9); ok {
		t.Fatal("path longer than 64 bytes accepted")
	}
}

func TestMeshCoreLongHashesAndTrace(t *testing.T) {
	// path_len 0x81: one 3-byte hash; the int8 field is negative but the path is known.
	c := mc.Contact{Key: key(0x66), Role: 2, PathLen: int8(-0x80 + 1), OutPath: "444444" + strings.Repeat("00", 61)}
	b := FromMeshCore(mc.TopologyEvent{Self: mc.Self{Key: key(0x11)}, Version: 14, Contacts: []mc.Contact{c, {Key: key(0x44), Role: 2, PathLen: -1}}}, now)
	if len(b.Links) != 2 || b.Links[0].B != key(0x44) || b.Links[1].A != key(0x44) || b.Links[1].B != key(0x66) {
		t.Fatal(b.Links, b.Rejected)
	}
	r := mc.TraceResult{Target: key(0x66), Path: []string{"44", "66", "99"}, TargetIndex: 1, SNR: []float64{6, 4.5, 3}, Final: 7.25}
	route, back := MeshCoreTraceHops(key(0x11), r, []mc.Contact{{Key: key(0x44)}})
	if len(route) != 3 || route[1].Node != key(0x44) || *route[1].SNR != 6 || route[2].Node != key(0x66) ||
		len(back) != 3 || back[1].Node != "hash:99" || *back[1].SNR != 3 || back[2].Node != key(0x11) || *back[2].SNR != 7.25 {
		t.Fatal(route, back)
	}
}

func TestMeshCoreRxLogAndTelemetry(t *testing.T) {
	snr, rssi := 7.25, -68
	b := FromMeshCore(mc.TopologyEvent{Self: mc.Self{Key: key(0x11)}, RxLog: &mc.RxLog{SNR: snr, RSSI: rssi, Advert: key(0x22)}}, now)
	if len(b.Nodes) != 1 || *b.Nodes[0].SNR != 7.25 || *b.Nodes[0].RSSI != -68 || *b.Nodes[0].Hops != 0 || len(b.Samples) != 2 || b.Samples[1].Unit != "dBm" {
		t.Fatal(b)
	}
	if b = FromMeshCore(mc.TopologyEvent{Self: mc.Self{Key: key(0x11)}, RxLog: &mc.RxLog{SNR: 1, RSSI: -100}}, now); !b.empty() {
		t.Fatal("unattributed packet recorded:", b)
	}
	tel := mc.Telemetry{Records: []mc.TelemetryRecord{
		{Channel: 1, Type: 116, Name: "voltage", Values: []float64{4.02}},
		{Channel: 2, Type: 136, Name: "gps", Values: []float64{1, 2, 3}},
		{Channel: 3, Type: 113, Name: "accelerometer", Values: []float64{0.1, 0.2, 0.9}},
	}}
	b = FromMeshCore(mc.TopologyEvent{Telemetry: &mc.TelemetryPush{Key: key(0x44), Data: tel}}, now)
	if len(b.Samples) != 4 || b.Samples[0].Metric != "lpp.1.voltage" || b.Samples[0].Unit != "V" || b.Samples[3].Metric != "lpp.3.accelerometer.z" || len(b.Positions) != 0 {
		t.Fatal("GPS must never become telemetry or a position:", b.Samples)
	}
}
