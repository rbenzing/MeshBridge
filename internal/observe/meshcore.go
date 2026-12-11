package observe

import (
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
)

// MeshCore advert types (src/helpers/AdvertDataHelpers.h:7-11 at the pin).
func meshCoreRole(r byte) string {
	switch r {
	case 1:
		return "chat"
	case 2:
		return "repeater"
	case 3:
		return "room"
	case 4:
		return "sensor"
	}
	return "unknown"
}

// FromMeshCore converts one MeshCore topology event into observations.
func FromMeshCore(ev mc.TopologyEvent, received time.Time) Batch {
	b := Batch{Firmware: "meshcore", Received: received, Network: ev.Self.Network}
	self := ev.Self.Key
	if ev.Contacts != nil {
		for _, c := range ev.Contacts {
			contact(&b, c, ev, received)
		}
	}
	if r := ev.RxLog; r != nil && r.Advert != "" && r.Advert != self {
		snr, rssi, hops := r.SNR, float64(r.RSSI), 0
		b.Nodes = append(b.Nodes, NodeObs{Node: r.Advert, Heard: received, SNR: &snr, RSSI: &rssi, Hops: &hops})
		b.Samples = append(b.Samples,
			Sample{Node: r.Advert, Metric: "radio.rx_snr", Unit: "dB", T: received, V: snr, Source: SourceObserver},
			Sample{Node: r.Advert, Metric: "radio.rx_rssi", Unit: "dBm", T: received, V: rssi, Source: SourceObserver})
	}
	if t := ev.Telemetry; t != nil && t.Key != "" {
		for _, r := range t.Data.Records {
			if r.Name == "gps" {
				continue // locations are never taken from telemetry
			}
			base := "lpp." + strconv.Itoa(int(r.Channel)) + "." + r.Name
			axes := []string{""}
			if len(r.Values) == 3 {
				axes = []string{".x", ".y", ".z"}
				if r.Name == "colour" {
					axes = []string{".r", ".g", ".b"}
				}
			}
			for i, v := range r.Values {
				if i < len(axes) && finite(v) {
					b.Samples = append(b.Samples, Sample{Node: t.Key, Metric: base + axes[i], Unit: lppUnit(r.Name), T: received, V: v, Source: SourceSelfReport})
				}
			}
		}
		if len(b.Samples) > 0 {
			n := NodeObs{Node: t.Key, Heard: received}
			if t.Key == self {
				n.Name = ev.Self.Name // the companion's own telemetry
			}
			b.Nodes = append(b.Nodes, n)
		}
	}
	return b
}

func contact(b *Batch, c mc.Contact, ev mc.TopologyEvent, received time.Time) {
	if len(c.Key) != 64 {
		return
	}
	heard := unix(c.LastAdvert)
	if !Plausible(heard, received) {
		heard = time.Time{}
	}
	b.Nodes = append(b.Nodes, NodeObs{Node: c.Key, Name: c.Name, Role: meshCoreRole(c.Role), Heard: heard})
	if c.Lat != nil && c.Lon != nil {
		at := heard
		if at.IsZero() {
			if m := unix(c.Modified); Plausible(m, received) {
				at = m
			}
		}
		p := Position{Lat: *c.Lat, Lon: *c.Lon, ObservedAt: at, Source: SourceAdvert}
		switch {
		case at.IsZero():
			b.Rejected = append(b.Rejected, "advert position without a plausible time")
		case ValidatePosition(p) != nil:
			b.Rejected = append(b.Rejected, "advert position: "+ValidatePosition(p).Error())
		default:
			b.Positions = append(b.Positions, PositionObs{Node: c.Key, Position: p})
		}
	}
	if byte(c.PathLen) == 0xFF || len(ev.Self.Key) != 64 {
		return // OUT_PATH_UNKNOWN: flood routing, no stored path
	}
	hops, ok := pathHops(byte(c.PathLen), c.OutPath, ev.Version)
	if !ok {
		b.Rejected = append(b.Rejected, "invalid contact path")
		return
	}
	chain := []string{ev.Self.Key}
	for _, h := range hops {
		chain = append(chain, resolveHash(h, ev.Contacts))
	}
	chain = append(chain, c.Key)
	for i := 1; i < len(chain); i++ {
		if chain[i-1] != chain[i] {
			b.Links = append(b.Links, Link{A: chain[i-1], B: chain[i], Kind: KindRoutePath, ObservedAt: received, Source: SourceAdvert})
		}
	}
}

// MeshCoreTraceHops converts a MeshCore trace of a repeater into forward and
// return paths. Hops are hash prefixes, named by the only matching saved
// contact or "hash:<hex>"; the traced repeater is named by its full key.
// Each hop's SNR was measured by that hop; the final hop back to this
// companion carries the SNR the companion measured.
func MeshCoreTraceHops(self string, r mc.TraceResult, contacts []mc.Contact) (route, back []Hop) {
	name := func(i int) string {
		if i == r.TargetIndex {
			return r.Target
		}
		return resolveHash(r.Path[i], contacts)
	}
	route = []Hop{{Node: self}}
	for i := 0; i <= r.TargetIndex && i < len(r.Path); i++ {
		route = append(route, Hop{Node: name(i), SNR: f64(r.SNR[i])})
	}
	back = []Hop{{Node: r.Target}}
	for i := r.TargetIndex + 1; i < len(r.Path); i++ {
		back = append(back, Hop{Node: name(i), SNR: f64(r.SNR[i])})
	}
	back = append(back, Hop{Node: self, SNR: f64(r.Final)})
	return route, back
}

// pathHops splits a contact's out_path into hop hashes. From
// FIRMWARE_VER_CODE 10 the length byte encodes the hash size in bits 6-7 and
// the count in bits 0-5 (src/Packet.h:79-81); earlier firmware uses 1-byte
// hashes and a plain count.
func pathHops(pathLen byte, outPath string, version byte) ([]string, bool) {
	raw, e := hex.DecodeString(outPath)
	if e != nil {
		return nil, false
	}
	size, count := 1, int(pathLen)
	if version >= 10 {
		size, count = int(pathLen>>6)+1, int(pathLen&63)
	}
	if size == 4 || size*count > 64 || size*count > len(raw) {
		return nil, false
	}
	out := make([]string, count)
	for i := range out {
		out[i] = hex.EncodeToString(raw[i*size : (i+1)*size])
	}
	return out, true
}

// resolveHash names a path hop by the only saved contact whose key starts
// with the hash, or "hash:<hex>" when none or several match.
func resolveHash(h string, contacts []mc.Contact) string {
	match := ""
	for _, c := range contacts {
		if strings.HasPrefix(c.Key, h) {
			if match != "" {
				return "hash:" + h
			}
			match = c.Key
		}
	}
	if match == "" {
		return "hash:" + h
	}
	return match
}

// lppUnit gives units for the Cayenne LPP types decoded by
// internal/protocol/meshcore/telemetry.go (CayenneLPP 1.6.1).
func lppUnit(name string) string {
	switch name {
	case "temperature":
		return "°C"
	case "relativeHumidity", "percentage":
		return "%"
	case "barometricPressure":
		return "hPa"
	case "voltage":
		return "V"
	case "current":
		return "A"
	case "frequency":
		return "Hz"
	case "altitude", "distance":
		return "m"
	case "concentration":
		return "ppm"
	case "power":
		return "W"
	case "energy":
		return "kWh"
	case "direction":
		return "°"
	case "luminosity":
		return "lx"
	case "accelerometer":
		return "g"
	case "gyrometer":
		return "°/s"
	case "unixTime":
		return "s"
	}
	return ""
}
