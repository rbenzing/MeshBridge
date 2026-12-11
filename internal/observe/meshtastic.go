package observe

import (
	"fmt"
	"math"
	"strings"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// MeshtasticNode formats a Meshtastic node number as its user ID.
func MeshtasticNode(n uint32) string { return fmt.Sprintf("!%08x", n) }

// ParseMeshtasticNode parses "!xxxxxxxx" (or bare hex) to a node number.
func ParseMeshtasticNode(s string) (uint32, bool) {
	s = strings.TrimPrefix(s, "!")
	var n uint32
	if len(s) != 8 {
		return 0, false
	}
	if _, e := fmt.Sscanf(s, "%08x", &n); e != nil || n == 0 || n == mt.Broadcast {
		return 0, false
	}
	return n, true
}

func unix(sec uint32) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(int64(sec), 0).UTC()
}

func f64(v float64) *float64 { return &v }

// FromMeshtastic converts one decoded FromRadio frame into observations.
// local is the radio's own node number; received is the local receive time.
func FromMeshtastic(u mt.Update, local uint32, received time.Time) Batch {
	b := Batch{Firmware: "meshtastic", Received: received}
	if ni := u.NodeInfo; ni != nil && ni.GetNum() != 0 {
		nodeDB(&b, ni, received)
	}
	if o := u.Observed; o != nil && o.From != 0 {
		packet(&b, o, local, received)
	}
	return b
}

// nodeDB records a NodeInfo from the radio's node database (sent during
// configuration sync). These are the radio's cached values: they carry the
// node's own timestamps and are recorded only when those are plausible.
func nodeDB(b *Batch, ni *pb.NodeInfo, received time.Time) {
	id := MeshtasticNode(ni.GetNum())
	heard := unix(ni.GetLastHeard())
	if !Plausible(heard, received) {
		heard = time.Time{}
	}
	o := NodeObs{Node: id, Heard: heard}
	if u := ni.GetUser(); u != nil {
		o.Name, o.ShortName, o.Role = u.GetLongName(), u.GetShortName(), u.GetRole().String()
	}
	if s := float64(ni.GetSnr()); s != 0 && finite(s) && !heard.IsZero() {
		o.SNR = f64(s)
	}
	if ni.HopsAway != nil && ni.GetHopsAway() <= 7 && !heard.IsZero() {
		h := int(ni.GetHopsAway())
		o.Hops = &h
	}
	b.Nodes = append(b.Nodes, o)
	if p := ni.GetPosition(); p != nil {
		position(b, id, p, heard, received, SourceSelfReport)
	}
	if dm := ni.GetDeviceMetrics(); dm != nil && !heard.IsZero() {
		samples(b, id, "device", dm.ProtoReflect(), heard)
	}
}

func packet(b *Batch, o *mt.Observed, local uint32, received time.Time) {
	id := MeshtasticNode(o.From)
	heard := received
	if t := unix(o.RxTime); Plausible(t, received) {
		heard = t
	}
	n := NodeObs{Node: id, Heard: heard}
	// Receive metrics describe packets heard over the air from another node.
	if o.From != local && o.RxRSSI != 0 && !o.ViaMQTT {
		if s := float64(o.RxSNR); finite(s) {
			n.SNR = f64(s)
			b.Samples = append(b.Samples, Sample{Node: id, Metric: "radio.rx_snr", Unit: "dB", T: heard, V: s, Source: SourceObserver})
		}
		r := float64(o.RxRSSI)
		n.RSSI = &r
		b.Samples = append(b.Samples, Sample{Node: id, Metric: "radio.rx_rssi", Unit: "dBm", T: heard, V: r, Source: SourceObserver})
	}
	if h, ok := o.Hops(); ok && o.From != local && !o.ViaMQTT {
		n.Hops = &h
		b.Samples = append(b.Samples, Sample{Node: id, Metric: "radio.hops", Unit: "hops", T: heard, V: float64(h), Source: SourceObserver})
	}
	if u := o.User; u != nil {
		n.Name, n.ShortName, n.Role = u.GetLongName(), u.GetShortName(), u.GetRole().String()
	}
	b.Nodes = append(b.Nodes, n)
	if o.Position != nil {
		position(b, id, o.Position, heard, received, SourceSelfReport)
	}
	if t := o.Telemetry; t != nil {
		at := heard
		if v := unix(t.GetTime()); Plausible(v, received) {
			at = v
		}
		switch v := t.Variant.(type) {
		case *pb.Telemetry_DeviceMetrics:
			samples(b, id, "device", v.DeviceMetrics.ProtoReflect(), at)
		case *pb.Telemetry_EnvironmentMetrics:
			samples(b, id, "environment", v.EnvironmentMetrics.ProtoReflect(), at)
		case *pb.Telemetry_PowerMetrics:
			samples(b, id, "power", v.PowerMetrics.ProtoReflect(), at)
		case *pb.Telemetry_AirQualityMetrics:
			samples(b, id, "air_quality", v.AirQualityMetrics.ProtoReflect(), at)
		case *pb.Telemetry_LocalStats:
			samples(b, id, "local_stats", v.LocalStats.ProtoReflect(), at)
		case *pb.Telemetry_HealthMetrics:
			samples(b, id, "health", v.HealthMetrics.ProtoReflect(), at)
		}
	}
	if ni := o.Neighbors; ni != nil {
		// Only the reporting node's own list: a relayed copy (node_id != from)
		// is ignored rather than attributed to the wrong node.
		if ni.GetNodeId() != o.From {
			b.Rejected = append(b.Rejected, "neighborinfo node_id does not match sender")
			return
		}
		for i, nb := range ni.GetNeighbors() {
			if i == 64 {
				break
			}
			if nb.GetNodeId() == 0 || nb.GetNodeId() == o.From || nb.GetNodeId() == mt.Broadcast {
				continue
			}
			l := Link{A: MeshtasticNode(nb.GetNodeId()), B: id, Kind: KindNeighbor, ObservedAt: heard, Source: SourceSelfReport, Confirmed: true}
			if s := float64(nb.GetSnr()); finite(s) {
				l.SNR = f64(s)
			}
			if t := unix(nb.GetLastRxTime()); Plausible(t, received) {
				l.ObservedAt = t
			}
			b.Links = append(b.Links, l)
		}
	}
}

// position validates a Meshtastic Position. The observation time is the
// position's own timestamp (GPS solution time, then fix time) when plausible,
// else fallback (the packet receive time, or zero for cached NodeDB values,
// in which case the position is not recorded: no time is invented).
func position(b *Batch, id string, p *pb.Position, fallback, received time.Time, source string) {
	if p.LatitudeI == nil || p.LongitudeI == nil {
		return // no position reported
	}
	v := Position{Lat: float64(p.GetLatitudeI()) / 1e7, Lon: float64(p.GetLongitudeI()) / 1e7, Source: source, ObservedAt: fallback}
	for _, t := range []uint32{p.GetTimestamp(), p.GetTime()} {
		if x := unix(t); Plausible(x, received) {
			v.ObservedAt = x
			break
		}
	}
	if p.Altitude != nil {
		v.Alt = f64(float64(p.GetAltitude()))
	} else if p.AltitudeHae != nil {
		v.Alt = f64(float64(p.GetAltitudeHae()))
	}
	// precision_bits 0 means not reported; 32 is full precision.
	if bits := p.GetPrecisionBits(); bits != 0 {
		v.PrecisionBits = &bits
	}
	if v.ObservedAt.IsZero() {
		b.Rejected = append(b.Rejected, "position without a plausible time")
		return
	}
	if e := ValidatePosition(v); e != nil {
		b.Rejected = append(b.Rejected, "position: "+e.Error())
		return
	}
	b.Positions = append(b.Positions, PositionObs{Node: id, Position: v})
}

// samples records every numeric field that is present in a telemetry
// message. Fields with explicit presence (proto3 optional) are recorded only
// when set; absent values are never zero-filled.
func samples(b *Batch, id, group string, m protoreflect.Message, at time.Time) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.IsList() || fd.IsMap() {
			return true
		}
		var x float64
		switch fd.Kind() {
		case protoreflect.FloatKind, protoreflect.DoubleKind:
			x = v.Float()
		case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
			x = float64(v.Uint())
		case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind, protoreflect.Sint64Kind, protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
			x = float64(v.Int())
		default:
			return true
		}
		name := string(fd.Name())
		if !finite(x) || (name == "battery_level" && x > 101) || math.Abs(x) > 1e12 {
			b.Rejected = append(b.Rejected, "implausible "+group+"."+name)
			return true
		}
		b.Samples = append(b.Samples, Sample{Node: id, Metric: group + "." + name, Unit: unitFor(name), T: at, V: x, Source: SourceSelfReport})
		return true
	})
}

// unitFor maps Meshtastic telemetry field names (telemetry.proto) to units.
func unitFor(name string) string {
	switch {
	case name == "battery_level", name == "channel_utilization", name == "air_util_tx", name == "relative_humidity",
		name == "soil_moisture", name == "co2_humidity", name == "spO2", name == "humidity":
		return "%"
	case strings.Contains(name, "voltage"):
		return "V"
	case strings.Contains(name, "current"):
		return "mA"
	case strings.Contains(name, "temperature"):
		return "°C"
	case strings.Contains(name, "pressure"):
		return "hPa"
	case strings.Contains(name, "lux"):
		return "lx"
	case strings.HasSuffix(name, "_seconds"):
		return "s"
	case strings.HasPrefix(name, "pm"):
		return "µg/m³"
	case strings.HasPrefix(name, "particles"):
		return "#/0.1L"
	case name == "co2":
		return "ppm"
	case strings.HasPrefix(name, "wind_speed"), strings.HasPrefix(name, "wind_gust"), strings.HasPrefix(name, "wind_lull"):
		return "m/s"
	case name == "wind_direction":
		return "°"
	case strings.HasPrefix(name, "rainfall"), name == "distance":
		return "mm"
	case name == "weight":
		return "kg"
	case name == "gas_resistance":
		return "MΩ"
	case name == "heart_bpm":
		return "bpm"
	case name == "radiation":
		return "µR/h"
	case strings.HasPrefix(name, "num_"):
		return "count"
	}
	return ""
}

// TracerouteHops converts a RouteDiscovery reply to forward and return paths.
// route/route_back hold intermediate nodes; snr_towards/snr_back hold SNR×4
// per hop, INT8_MIN (-128) when unknown (mesh.proto RouteDiscovery).
func TracerouteHops(local, target uint32, r *pb.RouteDiscovery) (route, back []Hop) {
	snr := func(list []int32, i int) *float64 {
		if i >= len(list) || list[i] == math.MinInt8 {
			return nil
		}
		return f64(float64(list[i]) / 4)
	}
	route = []Hop{{Node: MeshtasticNode(local)}}
	for i, n := range append(append([]uint32{}, r.GetRoute()...), target) {
		route = append(route, Hop{Node: MeshtasticNode(n), SNR: snr(r.GetSnrTowards(), i)})
	}
	back = []Hop{}
	if len(r.GetSnrBack()) > 0 || len(r.GetRouteBack()) > 0 {
		back = append(back, Hop{Node: MeshtasticNode(target)})
		for i, n := range append(append([]uint32{}, r.GetRouteBack()...), local) {
			back = append(back, Hop{Node: MeshtasticNode(n), SNR: snr(r.GetSnrBack(), i)})
		}
	}
	return route, back
}

// RouteLinks returns one traceroute link per consecutive hop pair; a hop is
// confirmed only when its SNR was reported.
func RouteLinks(path []Hop, at time.Time) []Link {
	var out []Link
	for i := 1; i < len(path); i++ {
		if path[i-1].Node == path[i].Node {
			continue
		}
		out = append(out, Link{A: path[i-1].Node, B: path[i].Node, Kind: KindTraceroute, SNR: path[i].SNR, ObservedAt: at, Source: SourceObserver, Confirmed: path[i].SNR != nil})
	}
	return out
}
