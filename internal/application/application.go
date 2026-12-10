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

	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/notify"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/webapp"
	"net/http"
	"time"
)

const Version = "0.6.20"

type Application struct {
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
	paths := []string{hp, pp, hp + ".sqlite3", hp + ".sqlite3.key", pp + ".sqlite3", pp + ".sqlite3.key", hp + ".lock", pp + ".sqlite3.lock"}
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
	n := notify.New(func() uint64 { return h.UnreadSummary().Arrivals }, notify.OpenPlatform, time.Second)
	return &Application{hub: hub, history: h, profiles: p, notifications: n}, nil
}

// Handler serializes shutdown against all active operations. A closed host cannot
// acquire a new radio session or write to a closed database.
func (a *Application) Handler(token, host string) http.Handler {
	handler := webapp.HandlerHub(a.hub, a.profiles, token, host, Version, a.notifications)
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
	a.closeErr = errors.Join(a.profiles.Close(), a.history.Close())
	return a.closeErr
}
