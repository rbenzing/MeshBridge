package webapp

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/maps"
	"github.com/rbenzing/meshbridge/internal/observe"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
)

var errNoObservations = errors.New("observation history unavailable")

// registerObserve adds the radio-scoped observation API (docs/MAPS-TOPOLOGY.md).
func registerObserve(api *http.ServeMux, h *radios.Hub, radio func(*http.Request) *radios.Entry) {
	store := func() (*observe.Store, error) {
		if s := h.Observations(); s != nil {
			return s, nil
		}
		return nil, errNoObservations
	}
	q := func(r *http.Request, k string) string { return r.URL.Query().Get(k) }
	num := func(r *http.Request, k string) (int, error) {
		v := q(r, k)
		if v == "" {
			return 0, nil
		}
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 {
			return 0, errors.New("invalid " + k)
		}
		return n, nil
	}
	window := func(r *http.Request) (from, to time.Time, n int, err error) {
		if from, err = observe.ParseTime(q(r, "from")); err != nil {
			return
		}
		if to, err = observe.ParseTime(q(r, "to")); err != nil {
			return
		}
		n, err = num(r, "limit")
		return
	}
	getRoute(api, "observe/nodes", func(r *http.Request) ([]observe.Node, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		n, e := num(r, "limit")
		if e != nil {
			return nil, e
		}
		return s.Nodes(radio(r).ID, q(r, "q"), n)
	})
	getRoute(api, "observe/positions", func(r *http.Request) ([]observe.Position, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		from, to, n, e := window(r)
		if e != nil {
			return nil, e
		}
		return s.Positions(radio(r).ID, q(r, "node"), from, to, n)
	})
	getRoute(api, "observe/links", func(r *http.Request) ([]observe.Link, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		from, to, n, e := window(r)
		if e != nil {
			return nil, e
		}
		return s.Links(radio(r).ID, from, to, n)
	})
	getRoute(api, "observe/routes", func(r *http.Request) ([]observe.Route, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		from, to, n, e := window(r)
		if e != nil {
			return nil, e
		}
		return s.Routes(radio(r).ID, q(r, "node"), from, to, n)
	})
	getRoute(api, "observe/telemetry/metrics", func(r *http.Request) ([]observe.Metric, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		return s.Metrics(radio(r).ID, q(r, "node"))
	})
	getRoute(api, "observe/telemetry", func(r *http.Request) (observe.Series, error) {
		s, e := store()
		if e != nil {
			return observe.Series{}, e
		}
		from, to, n, e := window(r)
		if e != nil {
			return observe.Series{}, e
		}
		return s.Series(radio(r).ID, q(r, "node"), q(r, "metric"), from, to, n)
	})
	getRoute(api, "observe/stats", func(r *http.Request) (observe.Stats, error) {
		s, e := store()
		if e != nil {
			return observe.Stats{}, e
		}
		return s.Stats(), nil
	})
	type traceRequest struct {
		Identity string `json:"identity"`
		Node     string `json:"node"`
		Confirm  bool   `json:"confirm"`
	}
	postRoute(api, "observe/traceroute", func(r *http.Request, v traceRequest) (observe.Route, error) {
		return h.Traceroute(r.Context(), radio(r), v.Identity, v.Node, v.Confirm)
	})
	postRoute(api, "meshtastic/request-user", func(r *http.Request, v traceRequest) (session.UserInfo, error) {
		return h.RequestUserInfo(r.Context(), radio(r), v.Identity, v.Node, v.Confirm)
	})
	postRoute(api, "observe/export", func(r *http.Request, v observe.ExportRequest) (observe.Export, error) {
		s, e := store()
		if e != nil {
			return observe.Export{}, e
		}
		return s.Export(radio(r).ID, v)
	})
	getRoute(api, "observe/retention", func(r *http.Request) (observe.Retention, error) {
		s, e := store()
		if e != nil {
			return observe.Retention{}, e
		}
		return s.Retention(), nil
	})
	postRoute(api, "observe/retention", func(r *http.Request, v observe.Retention) (observe.Retention, error) {
		s, e := store()
		if e != nil {
			return observe.Retention{}, e
		}
		return s.SetRetention(v)
	})
	type deleteRequest struct {
		Node    string `json:"node"`
		All     bool   `json:"all"`
		Confirm bool   `json:"confirm"`
	}
	postRoute(api, "observe/delete", func(r *http.Request, v deleteRequest) (map[string]int, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		if !v.Confirm {
			return nil, errors.New("deleting observation history requires explicit confirmation")
		}
		n, e := s.Delete(radio(r).ID, v.Node, v.All)
		return map[string]int{"deleted": n}, e
	})
}

// registerMaps adds the offline map package API. Tiles and styles are served
// by the package store's own handler (also mounted by the desktop host).
func registerMaps(api *http.ServeMux, m *maps.Store) {
	store := func() (*maps.Store, error) {
		if m == nil {
			return nil, errors.New("map packages unavailable")
		}
		return m, nil
	}
	getRoute(api, "maps/packages", func(r *http.Request) ([]maps.Package, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		return s.List(), nil
	})
	// Problems found when the store opened (missing or invalid package files,
	// files not in the index); empty when there are none.
	getRoute(api, "maps/problems", func(r *http.Request) ([]string, error) {
		s, e := store()
		if e != nil {
			return nil, e
		}
		return append([]string{}, s.Problems()...), nil
	})
	type deleteRequest struct {
		ID      string `json:"id"`
		Confirm bool   `json:"confirm"`
	}
	postRoute(api, "maps/delete", func(r *http.Request, v deleteRequest) (okResult, error) {
		s, e := store()
		if e != nil {
			return okResult{}, e
		}
		if !v.Confirm {
			return okResult{}, errors.New("deleting a map package requires explicit confirmation")
		}
		return ok(s.Delete(v.ID))
	})
	// The upload is streamed to a temporary file by the store, which bounds
	// and validates it; a large file gets a longer read deadline.
	api.HandleFunc("POST /api/maps/import", func(w http.ResponseWriter, r *http.Request) {
		s, e := store()
		if e != nil {
			respond(w, nil, e)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/octet-stream") {
			respond(w, nil, errors.New("expected application/octet-stream"))
			return
		}
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(30 * time.Minute))
		_ = rc.SetWriteDeadline(time.Now().Add(31 * time.Minute))
		p, e := s.ImportReader(http.MaxBytesReader(w, r.Body, maps.DefaultMaxPackageBytes+1), r.URL.Query().Get("name"))
		respond(w, p, e)
	})
	if m != nil {
		api.Handle("GET /api/maps/tile/", m.Handler("/api/maps/"))
		api.Handle("GET /api/maps/style/", m.Handler("/api/maps/"))
	}
}
