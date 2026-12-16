// Package application owns the shared radio and database lifecycle for each host.
package application

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/maps"
	"github.com/rbenzing/meshbridge/internal/notify"
	"github.com/rbenzing/meshbridge/internal/observe"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/webapp"
	"net/http"
	"time"
)

const Version = "0.6.25"

type Application struct {
	audit         *audit.Store
	observations  *observe.Store
	maps          *maps.Store
	hub           *radios.Hub
	notifications *notify.Service
	history       *chat.Store
	profiles      *radios.Profiles
	mu            sync.RWMutex
	closed        bool
	closeErr      error
}

func Paths(historyFile, profileFile string) (string, string, error) {
	if profileFile == "" {
		d, err := os.UserConfigDir()
		if err != nil {
			return "", "", err
		}
		profileFile = filepath.Join(d, "MeshBridge", "profiles.json")
	}
	if historyFile == "" {
		historyFile = filepath.Join(filepath.Dir(profileFile), "messages.json")
	}
	hp, err := filepath.Abs(historyFile)
	if err != nil {
		return "", "", err
	}
	pp, err := filepath.Abs(profileFile)
	if err != nil {
		return "", "", err
	}
	op, md := observationPaths(hp)
	ap := auditPath(hp)
	paths := []string{hp, pp, hp + ".sqlite3", hp + ".sqlite3.key", pp + ".sqlite3", pp + ".sqlite3.key", hp + ".lock", pp + ".sqlite3.lock", op, op + ".key", md, ap, ap + ".key"}
	for i, a := range paths {
		for _, b := range paths[:i] {
			if a == b || (runtime.GOOS == "windows" && strings.EqualFold(a, b)) {
				return "", "", errors.New("history and profiles must use distinct files")
			}
		}
	}
	return hp, pp, nil
}

func Open(historyFile, profileFile string) (*Application, error) {
	hp, pp, err := Paths(historyFile, profileFile)
	if err != nil {
		return nil, err
	}
	h, err := chat.OpenSQLite(hp)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	hub := radios.NewWithHistory(nil, h)
	p, err := radios.OpenProfilesSQLite(pp)
	if err != nil {
		hub.Close()
		_ = h.Close()
		return nil, fmt.Errorf("profiles: %w", err)
	}
	op, md := observationPaths(hp)
	o, err := observe.Open(op)
	if err != nil {
		hub.Close()
		_ = errors.Join(p.Close(), h.Close())
		return nil, err
	}
	m, err := maps.OpenStore(md, maps.Limits{})
	if err != nil {
		hub.Close()
		_ = errors.Join(o.Close(), p.Close(), h.Close())
		return nil, fmt.Errorf("map packages: %w", err)
	}
	// Administrative writes are refused without their receipts, so the
	// application does not start without the audit store. An installation
	// that predates it gets a new store (and key) on first open.
	au, err := audit.Open(auditPath(hp), audit.Options{AppVersion: Version})
	if err != nil {
		hub.Close()
		_ = errors.Join(m.Close(), o.Close(), p.Close(), h.Close())
		return nil, err
	}
	hub.SetObservations(o)
	hub.SetAudit(au)
	n := notify.New(func() uint64 { return h.UnreadSummary().Arrivals }, notify.OpenPlatform, time.Second)
	return &Application{hub: hub, history: h, profiles: p, notifications: n, observations: o, maps: m, audit: au}, nil
}

// auditPath places the administration audit database beside the chat
// history database.
func auditPath(history string) string {
	return filepath.Join(filepath.Dir(history), "audit.sqlite3")
}

// observationPaths places the observation database and the map package
// directory beside the chat history database.
func observationPaths(history string) (string, string) {
	d := filepath.Dir(history)
	return filepath.Join(d, "observations.sqlite3"), filepath.Join(d, "maps")
}

// ImportMapPackage copies and validates a PMTiles file chosen by the user
// (desktop native open dialog). The source file is never modified.
func (a *Application) ImportMapPackage(path, name string) (maps.Package, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.closed {
		return maps.Package{}, errors.New("application closed")
	}
	return a.maps.Import(path, name)
}

// MapHandler serves /maps/tile/{id}/{z}/{x}/{y} and /maps/style/{id} for the
// desktop AssetServer (mount it without http.StripPrefix). Tiles are served
// decoded: WebView2 ignores Content-Encoding on host-supplied responses.
func (a *Application) MapHandler() http.Handler {
	h := a.maps.DecodedHandler("/maps/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.closed {
			http.Error(w, "Application closed", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Handler serializes shutdown against all active operations. A closed host cannot
// acquire a new radio session or write to a closed database.
func (a *Application) Handler(token, host string) http.Handler {
	handler := webapp.HandlerWith(a.hub, a.profiles, token, host, Version, webapp.Options{Notifications: a.notifications, Maps: a.maps})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.closed {
			http.Error(w, "Application closed", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	})
}

func (a *Application) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return a.closeErr
	}
	a.closed = true
	a.notifications.Close()
	a.hub.Close()
	a.closeErr = errors.Join(a.audit.Close(), a.observations.Close(), a.maps.Close(), a.profiles.Close(), a.history.Close())
	return a.closeErr
}
