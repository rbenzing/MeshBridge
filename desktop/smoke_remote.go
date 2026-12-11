//go:build meshbridge_native_smoke

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/rbenzing/meshbridge/desktop/remotesim"
)

const smokeRemoteHost = "smoke-remote.internal"

// startRemoteSim connects radio "remote" to the remote-node MeshCore simulator
// (package remotesim) through a second in-process API handler, for the remote
// administration and route-path topology smoke. This file is excluded from
// production builds; no production code path or hook is added.
func startRemoteSim(d *Desktop) (stop func(), err error) {
	d.mu.RLock()
	a := d.app
	d.mu.RUnlock()
	if a == nil {
		return nil, errors.New("application not started")
	}
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(secret[:])
	h := a.Handler(token, smokeRemoteHost)
	call := func(method, route, body string) ([]byte, error) {
		r := httptest.NewRequest(method, "http://"+smokeRemoteHost+"/api/"+route, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			return nil, fmt.Errorf("%s %s: %d %s", method, route, w.Code, strings.TrimSpace(w.Body.String()))
		}
		return w.Body.Bytes(), nil
	}
	if _, err = d.Request("radios/add", "default", `{"id":"remote"}`); err != nil {
		return nil, err
	}
	return remotesim.Start(call, "remote")
}
