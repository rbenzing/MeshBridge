package observe

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
)

// Query limits: Default when the caller passes 0, Max as a hard cap.
const (
	DefaultNodes     = 500
	MaxNodes         = maxNodesPerRadio
	DefaultPositions = 1000
	MaxPositions     = 10000
	DefaultLinks     = 2000
	MaxLinks         = 5000
	DefaultRoutes    = 100
	MaxRoutes        = 1000
	DefaultPoints    = 1000
	MaxPoints        = 10000
	maxMetrics       = 256
)

func limit(n, def, max int) int {
	if n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// window converts an inclusive time window to millisecond bounds; zero
// values are open-ended.
func window(from, to time.Time) (int64, int64, error) {
	a, b := int64(math.MinInt64), int64(math.MaxInt64)
	if !from.IsZero() {
		a = ms(from)
	}
	if !to.IsZero() {
		b = ms(to)
	}
	if a > b {
		return 0, 0, errors.New("from must not be after to")
	}
	return a, b, nil
}

// Nodes returns the radio's nodes, most recently heard first. q filters by
// node ID, name or short name (case-insensitive substring).
func (s *Store) Nodes(radio, q string, n int) ([]Node, error) {
	n = limit(n, DefaultNodes, MaxNodes)
	q = strings.ToLower(strings.TrimSpace(q))
	rid := s.index("radio", radio)
	now := s.now()
	out := []Node{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT id,payload FROM obs_nodes WHERE radio=? ORDER BY heard DESC,id LIMIT ?`, rid, int64(MaxNodes))
		if e != nil {
			return e
		}
		for _, row := range rows {
			var id, p string
			var r nodeRecord
			if e = row.Scan(&id, &p); e != nil {
				return e
			}
			if e = s.unseal(p, aad("node", id, rid), &r); e != nil {
				return e
			}
			v := r.V
			if q != "" && !strings.Contains(strings.ToLower(v.Node), q) && !strings.Contains(strings.ToLower(v.Name), q) && !strings.Contains(strings.ToLower(v.ShortName), q) {
				continue
			}
			v.Stale = v.LastHeard.IsZero() || now.Sub(v.LastHeard) > StaleAfter
			out = append(out, v)
			if len(out) == n {
				break
			}
		}
		return nil
	})
	return out, err
}

// Positions returns a node's position trail in the window, oldest first: the
// newest n positions when the window holds more.
func (s *Store) Positions(radio, node string, from, to time.Time, n int) ([]Position, error) {
	if !validNodeID(node) {
		return nil, errors.New("node required")
	}
	a, b, e := window(from, to)
	if e != nil {
		return nil, e
	}
	n = limit(n, DefaultPositions, MaxPositions)
	rid, nid := s.index("radio", radio), s.index("node", radio, node)
	out := []Position{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT id,t,payload FROM obs_positions WHERE radio=? AND node=? AND t>=? AND t<=? ORDER BY t DESC LIMIT ?`, rid, nid, a, b, int64(n))
		if e != nil {
			return e
		}
		for i := len(rows) - 1; i >= 0; i-- {
			var id, p string
			var t int
			var v Position
			if e = rows[i].Scan(&id, &t, &p); e != nil {
				return e
			}
			if e = s.unseal(p, aad("position", id, rid, nid, strconv.Itoa(t)), &v); e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// Links returns the newest observation of each (a, b, kind) in the window,
// newest first.
func (s *Store) Links(radio string, from, to time.Time, n int) ([]Link, error) {
	a, b, e := window(from, to)
	if e != nil {
		return nil, e
	}
	n = limit(n, DefaultLinks, MaxLinks)
	rid := s.index("radio", radio)
	out := []Link{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		// SQLite takes bare columns from the row holding MAX(t).
		rows, e := tx.Query(`SELECT id,link,MAX(t),payload FROM obs_links WHERE radio=? AND t>=? AND t<=? GROUP BY link ORDER BY MAX(t) DESC LIMIT ?`, rid, a, b, int64(n))
		if e != nil {
			return e
		}
		for _, row := range rows {
			var id, lid, p string
			var t int
			var v Link
			if e = row.Scan(&id, &lid, &t, &p); e != nil {
				return e
			}
			if e = s.unseal(p, aad("link", id, rid, lid, strconv.Itoa(t)), &v); e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// Routes returns a node's traceroute history in the window, oldest first.
func (s *Store) Routes(radio, node string, from, to time.Time, n int) ([]Route, error) {
	if !validNodeID(node) {
		return nil, errors.New("node required")
	}
	a, b, e := window(from, to)
	if e != nil {
		return nil, e
	}
	n = limit(n, DefaultRoutes, MaxRoutes)
	rid, nid := s.index("radio", radio), s.index("node", radio, node)
	out := []Route{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT id,t,payload FROM obs_routes WHERE radio=? AND node=? AND t>=? AND t<=? ORDER BY t DESC LIMIT ?`, rid, nid, a, b, int64(n))
		if e != nil {
			return e
		}
		for i := len(rows) - 1; i >= 0; i-- {
			var id, p string
			var t int
			var v Route
			if e = rows[i].Scan(&id, &t, &p); e != nil {
				return e
			}
			if e = s.unseal(p, aad("route", id, rid, nid, strconv.Itoa(t)), &v); e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// Metric summarizes one telemetry series of a node.
type Metric struct {
	Metric string    `json:"metric"`
	Unit   string    `json:"unit"`
	Count  int       `json:"count"`
	First  time.Time `json:"first"`
	Last   time.Time `json:"last"`
}

// Series is one metric's values in a window, oldest first.
type Series struct {
	Metric string  `json:"metric"`
	Unit   string  `json:"unit"`
	Points []Point `json:"points"`
}

// Point is one telemetry value.
type Point struct {
	T time.Time `json:"t"`
	V float64   `json:"v"`
}

// Metrics lists a node's telemetry series, by metric name.
func (s *Store) Metrics(radio, node string) ([]Metric, error) {
	if !validNodeID(node) {
		return nil, errors.New("node required")
	}
	rid, nid := s.index("radio", radio), s.index("node", radio, node)
	out := []Metric{}
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT metric,COUNT(*),MIN(t),MAX(t) FROM obs_telemetry WHERE radio=? AND node=? GROUP BY metric LIMIT ?`, rid, nid, int64(maxMetrics))
		if e != nil {
			return e
		}
		for _, row := range rows {
			var mid string
			var count, first, last int
			if e = row.Scan(&mid, &count, &first, &last); e != nil {
				return e
			}
			latest, e := tx.Query(`SELECT id,t,payload FROM obs_telemetry WHERE radio=? AND node=? AND metric=? ORDER BY t DESC LIMIT 1`, rid, nid, mid)
			if e != nil {
				return e
			}
			var id, p string
			var t int
			var x Sample
			if len(latest) != 1 || latest[0].Scan(&id, &t, &p) != nil {
				return errors.New("telemetry index mismatch")
			}
			if e = s.unseal(p, aad("sample", id, rid, nid, mid, strconv.Itoa(t)), &x); e != nil {
				return e
			}
			out = append(out, Metric{Metric: x.Metric, Unit: x.Unit, Count: count, First: time.UnixMilli(int64(first)).UTC(), Last: time.UnixMilli(int64(last)).UTC()})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Metric < out[j].Metric })
	return out, err
}

// Series returns a node's values of one metric in the window, oldest first:
// the newest n values when the window holds more.
func (s *Store) Series(radio, node, metric string, from, to time.Time, n int) (Series, error) {
	out := Series{Metric: metric, Points: []Point{}}
	if !validNodeID(node) || metric == "" || len(metric) > 96 {
		return out, errors.New("node and metric required")
	}
	a, b, e := window(from, to)
	if e != nil {
		return out, e
	}
	n = limit(n, DefaultPoints, MaxPoints)
	rid, nid, mid := s.index("radio", radio), s.index("node", radio, node), s.index("metric", metric)
	err := s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT id,t,payload FROM obs_telemetry WHERE radio=? AND node=? AND metric=? AND t>=? AND t<=? ORDER BY t DESC LIMIT ?`, rid, nid, mid, a, b, int64(n))
		if e != nil {
			return e
		}
		for i := len(rows) - 1; i >= 0; i-- {
			var id, p string
			var t int
			var x Sample
			if e = rows[i].Scan(&id, &t, &p); e != nil {
				return e
			}
			if e = s.unseal(p, aad("sample", id, rid, nid, mid, strconv.Itoa(t)), &x); e != nil {
				return e
			}
			if x.Metric != metric {
				return errors.New("telemetry index mismatch")
			}
			out.Unit = x.Unit
			out.Points = append(out.Points, Point{T: x.T, V: x.V})
		}
		return nil
	})
	return out, err
}
