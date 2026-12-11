// Package observe keeps normalized, encrypted, radio-scoped histories of what
// each radio observed: nodes, positions, links, traceroutes and telemetry.
// See docs/MAPS-TOPOLOGY.md for the API contract, provenance rules and the
// storage model.
package observe

import (
	"errors"
	"math"
	"time"
)

// Position sources.
const (
	SourceSelfReport = "self-report" // the node reported it (Meshtastic packets, NodeInfo, NeighborInfo)
	SourceAdvert     = "advert"      // learned from a MeshCore advertisement or contact record
	SourceObserver   = "observer"    // measured by this radio (receive SNR/RSSI, traceroute)
)

// Link kinds.
const (
	KindNeighbor   = "neighbor"
	KindTraceroute = "traceroute"
	KindRoutePath  = "route-path"
)

// StaleAfter marks a node stale when nothing was heard from it for this long.
const StaleAfter = 2 * time.Hour

// Position is one validated position observation.
type Position struct {
	Lat           float64   `json:"lat"`
	Lon           float64   `json:"lon"`
	Alt           *float64  `json:"alt,omitempty"`
	ObservedAt    time.Time `json:"observedAt"`
	Source        string    `json:"source"`
	PrecisionBits *uint32   `json:"precisionBits,omitempty"`
}

// Node is the current, merged view of one node as seen by one radio.
type Node struct {
	Node      string    `json:"node"`
	Firmware  string    `json:"firmware"`
	Network   string    `json:"network"`
	Name      string    `json:"name"`
	ShortName string    `json:"shortName"`
	Role      string    `json:"role"`
	LastHeard time.Time `json:"lastHeard"`
	Stale     bool      `json:"stale"`
	Position  *Position `json:"position,omitempty"`
	Battery   *float64  `json:"battery,omitempty"`
	Voltage   *float64  `json:"voltage,omitempty"`
	SNR       *float64  `json:"snr,omitempty"`
	RSSI      *float64  `json:"rssi,omitempty"`
	Hops      *int      `json:"hops,omitempty"`
}

// Link is one link observation; a→b is the direction of the measurement.
type Link struct {
	A          string    `json:"a"`
	B          string    `json:"b"`
	Kind       string    `json:"kind"`
	SNR        *float64  `json:"snr,omitempty"`
	RSSI       *float64  `json:"rssi,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
	Source     string    `json:"source"`
	Confirmed  bool      `json:"confirmed"`
}

// Hop is one node of a traceroute; SNR is measured on arrival at Node.
type Hop struct {
	Node string   `json:"node"`
	SNR  *float64 `json:"snr,omitempty"`
}

// Route is one traceroute result.
type Route struct {
	Node       string    `json:"node"`
	Route      []Hop     `json:"route"`
	Back       []Hop     `json:"back"`
	ObservedAt time.Time `json:"observedAt"`
	DurationMS int64     `json:"durationMs"`
}

// Sample is one telemetry value.
type Sample struct {
	Node   string    `json:"node"`
	Metric string    `json:"metric"`
	Unit   string    `json:"unit"`
	T      time.Time `json:"t"`
	V      float64   `json:"v"`
	Source string    `json:"source"`
}

// NodeObs is a partial node update; empty and nil fields leave stored values.
type NodeObs struct {
	Node      string
	Name      string
	ShortName string
	Role      string
	Heard     time.Time // zero when this observation is not evidence of hearing the node
	SNR       *float64
	RSSI      *float64
	Hops      *int
}

// PositionObs is a position observation of Node.
type PositionObs struct {
	Node string
	Position
}

// Batch is everything one radio frame contributed, scoped to one radio.
type Batch struct {
	Radio     string
	Firmware  string
	Network   string
	Received  time.Time
	Nodes     []NodeObs
	Positions []PositionObs
	Links     []Link
	Samples   []Sample
	Routes    []Route
	// Rejected lists reasons for discarded data (counted, never stored).
	Rejected []string
}

func (b *Batch) empty() bool {
	return len(b.Nodes)+len(b.Positions)+len(b.Links)+len(b.Samples)+len(b.Routes) == 0
}

// Retention bounds the histories. Days apply by observation time;
// MaxRowsPerRadio applies to each history table per radio.
type Retention struct {
	PositionDays    int `json:"positionDays"`
	TelemetryDays   int `json:"telemetryDays"`
	LinkDays        int `json:"linkDays"`
	MaxRowsPerRadio int `json:"maxRowsPerRadio"`
}

// DefaultRetention is used until the user changes it.
var DefaultRetention = Retention{PositionDays: 30, TelemetryDays: 30, LinkDays: 30, MaxRowsPerRadio: 200000}

func (r Retention) validate() error {
	for _, d := range []int{r.PositionDays, r.TelemetryDays, r.LinkDays} {
		if d < 1 || d > 3650 {
			return errors.New("retention days must be 1–3650")
		}
	}
	if r.MaxRowsPerRadio < 1000 || r.MaxRowsPerRadio > 2000000 {
		return errors.New("maxRowsPerRadio must be 1000–2000000")
	}
	return nil
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// minPlausible is the earliest observation time accepted from a device clock.
var minPlausible = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// maxClockSkew is how far a device timestamp may lead the local receive time.
const maxClockSkew = 10 * time.Minute

// Plausible reports whether a device timestamp can be used as an observation
// time: after 2020 and not ahead of the receive time by more than maxClockSkew.
// Device clocks without GPS or NTP often report 1970 or uptime.
func Plausible(t, received time.Time) bool {
	return !t.IsZero() && !t.Before(minPlausible) && !t.After(received.Add(maxClockSkew))
}

// ValidatePosition rejects coordinates that are not real positions: NaN or
// infinite values, out-of-range latitude/longitude, the 0/0 "unset" value
// (Meshtastic and MeshCore both use it for no position) and implausible
// altitude. Poles (±90) and the antimeridian (±180) are valid.
func ValidatePosition(p Position) error {
	switch {
	case !finite(p.Lat) || !finite(p.Lon):
		return errors.New("non-finite coordinate")
	case p.Lat < -90 || p.Lat > 90:
		return errors.New("latitude out of range")
	case p.Lon < -180 || p.Lon > 180:
		return errors.New("longitude out of range")
	case p.Lat == 0 && p.Lon == 0:
		return errors.New("0/0 is the unset position")
	case p.Alt != nil && (!finite(*p.Alt) || *p.Alt < -1000 || *p.Alt > 100000):
		return errors.New("implausible altitude")
	case p.PrecisionBits != nil && (*p.PrecisionBits < 1 || *p.PrecisionBits > 32):
		return errors.New("invalid precision bits")
	case p.Source != SourceSelfReport && p.Source != SourceAdvert && p.Source != SourceObserver:
		return errors.New("unknown position source")
	case p.ObservedAt.IsZero():
		return errors.New("missing observation time")
	}
	return nil
}

func validNodeID(id string) bool {
	if len(id) == 0 || len(id) > 80 {
		return false
	}
	for _, c := range id {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}
