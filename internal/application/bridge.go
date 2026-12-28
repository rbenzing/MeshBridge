package application

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/webapp"
)

// Bridge runs the same validated API in process. No HTTP listener, browser
// token, filesystem path, arbitrary method, or URL is exposed to the webview.
type Bridge struct {
	handler http.Handler
	token   string
}

const bridgeHost = "meshbridge.internal"

var routes = map[string]string{
	"settings/report": "GET", "settings/backup": "POST", "settings/restore": "POST", "meshtastic/config": "GET", "meshtastic/config/set": "POST", "meshtastic/display": "GET", "meshtastic/display/set": "POST", "meshcore/contacts": "GET", "meshcore/contacts/set": "POST", "meshcore/device": "GET", "meshcore/device/set": "POST", "meshcore/channel": "GET", "meshcore/channel/set": "POST", "version": "GET", "devices": "GET", "state": "GET", "radios": "GET", "profiles": "GET", "history": "GET", "history/conversations": "GET", "history/unread": "GET",
	"connect": "POST", "disconnect": "POST", "send": "POST", "chat": "POST", "meshcore/chat": "POST",
	"radios/add": "POST", "radios/remove": "POST", "profiles/save": "POST", "profiles/delete": "POST",
	"ble/scan": "GET", "ble/scan/start": "POST", "ble/scan/cancel": "POST",
	"notifications": "GET", "notifications/set": "POST", "history/queue": "POST", "history/dispatch": "POST", "history/read": "POST", "history/delete": "POST",
	// MeshCore local administration.
	"meshcore/capabilities": "GET", "meshcore/tuning": "GET", "meshcore/tuning/set": "POST", "meshcore/autoadd": "GET", "meshcore/autoadd/set": "POST",
	"meshcore/customvars": "GET", "meshcore/customvars/set": "POST", "meshcore/radio-options": "GET", "meshcore/radio-options/set": "POST",
	"meshcore/diagnostics": "GET", "meshcore/telemetry": "GET", "meshcore/advert": "POST", "meshcore/contact": "GET", "meshcore/contact/operation": "POST", "meshcore/contact/export": "GET",
	// MeshCore remote-node administration (long routes: see webapp.LongRoutes).
	"meshcore/remote/capabilities": "GET", "meshcore/remote/sessions": "GET", "meshcore/remote/settings": "GET", "meshcore/remote/login": "POST",
	"meshcore/remote/logout": "POST", "meshcore/remote/status": "POST", "meshcore/remote/telemetry": "POST", "meshcore/remote/get": "POST", "meshcore/remote/set": "POST", "meshcore/remote/password": "POST",
	// Meshtastic settings administration (writes are long routes).
	"meshtastic/sections": "GET", "meshtastic/section": "GET", "meshtastic/channels": "GET", "meshtastic/section/plan": "POST", "meshtastic/section/set": "POST",
	"meshtastic/backup": "POST", "meshtastic/restore": "POST",
	// Observation histories, traceroute (long route) and offline map packages.
	// Map import uses Application.ImportMapPackage; tiles and styles use
	// Application.MapHandler (binary responses never pass through the bridge).
	"observe/nodes": "GET", "observe/positions": "GET", "observe/links": "GET", "observe/routes": "GET",
	"observe/telemetry/metrics": "GET", "observe/telemetry": "GET", "observe/stats": "GET", "observe/retention": "GET",
	"observe/retention/set": "POST", "observe/traceroute": "POST", "observe/export": "POST", "observe/delete": "POST",
	"maps/packages": "GET", "maps/problems": "GET", "maps/delete": "POST",
	// Radio administration: capabilities, audit receipts, inventory, firmware
	// history and privileged operations (admin/execute is a long route).
	"capabilities": "GET", "audit/receipts": "GET", "audit/verify": "GET", "audit/export": "POST", "audit/devices": "GET",
	"audit/firmware": "GET", "audit/retention": "GET", "audit/retention/set": "POST", "audit/delete": "POST",
	"admin/plan": "POST", "admin/execute": "POST",
	// Hardware diagnostics (docs/DIAGNOSTICS.md); none writes to a radio.
	"diagnostics/codes": "GET", "diagnostics/decode": "POST", "diagnostics/capture": "POST", "diagnostics/environment": "POST", "diagnostics/report": "POST",
	// Meshtastic maintenance (write-class operations; the others use admin/*)
	// and remote node administration (long routes).
	"meshtastic/device-state": "GET", "meshtastic/operation": "POST", "meshtastic/request-user": "POST",
	"meshtastic/remote/state": "POST", "meshtastic/remote/section": "POST", "meshtastic/remote/plan": "POST", "meshtastic/remote/set": "POST",
	// MeshCore maintenance outside the approval routes.
	"meshcore/device-pin": "POST", "meshcore/remote/clear-stats": "POST", "meshcore/identity/export": "POST", "meshcore/reconnect-check": "GET",
}

// bridgeTimeout is 30 s, except for routes that wait on a remote mesh node.
func bridgeTimeout(path string) time.Duration {
	if webapp.LongRoutes[path] {
		return webapp.LongRouteTimeout + webapp.LongRouteGrace
	}
	return 30 * time.Second
}

func NewBridge(a *Application) (*Bridge, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(key[:])
	return &Bridge{handler: a.Handler(token, bridgeHost), token: token}, nil
}

func (b *Bridge) Request(route, radio, body string) (string, error) {
	if len(route) > 4096 || len(radio) > 40 || len(body) > 65536 {
		return "", errors.New("request too large")
	}
	path, query, _ := strings.Cut(route, "?")
	if path != "settings/restore" && path != "meshtastic/restore" && len(body) > 16384 {
		return "", errors.New("request too large")
	}
	method, ok := routes[path]
	if !ok {
		return "", errors.New("unsupported desktop operation")
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return "", errors.New("invalid query")
	}
	if q.Has("radio") {
		return "", errors.New("radio must be supplied separately")
	}
	if radio == "" {
		radio = "default"
	}
	q.Set("radio", radio)
	if method == "GET" && body != "" {
		return "", errors.New("unexpected GET body")
	}
	if method == "POST" && (body == "" || !json.Valid([]byte(body))) {
		return "", errors.New("expected JSON body")
	}
	// The browser BLE bridge requires browser-owned GATT. Never create a BLE
	// lease from a desktop host that has no GATT owner yet.
	if path == "connect" {
		var v struct {
			Kind string `json:"kind"`
		}
		if err = json.Unmarshal([]byte(body), &v); err != nil {
			return "", err
		}
		if strings.EqualFold(v.Kind, "ble") {
			return "", errors.New("browser Bluetooth leases need a browser; use native Bluetooth (ble-native) or USB")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeTimeout(path))
	defer cancel()
	switch path {
	case "notifications/set":
		path = "notifications"
	case "observe/retention/set":
		path = "observe/retention"
	case "audit/retention/set":
		path = "audit/retention"
	}
	// The caller's string is immutable; this copy is ours and may hold a remote
	// login password, so clear it once handled.
	raw := []byte(body)
	defer clear(raw)
	r, err := http.NewRequestWithContext(ctx, method, "http://"+bridgeHost+"/api/"+path+"?"+q.Encode(), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	r.Header.Set("Authorization", "Bearer "+b.token)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	b.handler.ServeHTTP(w, r)
	res := w.Result()
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		var v struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &v) == nil && v.Error != "" {
			return "", errors.New(v.Error)
		}
		return "", fmt.Errorf("desktop operation failed (%d)", res.StatusCode)
	}
	if !json.Valid(data) {
		return "", errors.New("invalid response")
	}
	return string(data), nil
}
