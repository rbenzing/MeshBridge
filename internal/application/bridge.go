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
)

// Bridge runs the same validated API in process. No HTTP listener, browser
// token, filesystem path, arbitrary method, or URL is exposed to the webview.
type Bridge struct {
	handler http.Handler
	token   string
}

const bridgeHost = "meshbridge.internal"

var routes = map[string]string{
	"settings/report": "GET", "settings/backup": "POST", "settings/restore": "POST", "meshtastic/config": "GET", "meshtastic/config/set": "POST", "meshtastic/display": "GET", "meshtastic/display/set": "POST", "meshcore/contacts": "GET", "meshcore/contacts/set": "POST", "meshcore/device": "GET", "meshcore/device/set": "POST", "meshcore/channel": "GET", "meshcore/channel/set": "POST", "version": "GET", "devices": "GET", "state": "GET", "radios": "GET", "profiles": "GET", "history": "GET", "history/unread": "GET",
	"connect": "POST", "disconnect": "POST", "send": "POST", "chat": "POST", "meshcore/chat": "POST",
	"radios/add": "POST", "radios/remove": "POST", "profiles/save": "POST", "profiles/delete": "POST",
	"ble/scan": "GET", "ble/scan/start": "POST", "ble/scan/cancel": "POST",
	"notifications": "GET", "notifications/set": "POST", "history/queue": "POST", "history/dispatch": "POST", "history/read": "POST", "history/delete": "POST",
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
	if path != "settings/restore" && len(body) > 16384 {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if path == "notifications/set" {
		path = "notifications"
	}
	r, err := http.NewRequestWithContext(ctx, method, "http://"+bridgeHost+"/api/"+path+"?"+q.Encode(), bytes.NewBufferString(body))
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
