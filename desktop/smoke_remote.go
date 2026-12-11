//go:build meshbridge_native_smoke

package main

import (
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
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/protocol/meshcore"
)

const smokeRemoteHost = "smoke-remote.internal"

// startRemoteSim connects radio "remote" to meshcore.SimulateWithRemoteNodes (saved
// repeater, room, sensor, legacy, silent and unknown-type nodes) for the remote
// administration smoke. The plain "simulator" transport has no remote nodes, so this
// test-only adapter carries the companion stream over the existing production
// browser-Bluetooth lease routes (connect kind "ble", ble/next, ble/push) of a second
// in-process API handler. Each GATT payload is re-framed as the serial companion
// stream the simulator speaks. This file is excluded from production builds; no
// production code path or hook is added.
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
	out, err := call("POST", "connect?radio=remote", `{"kind":"ble","address":"smoke-remote-simulator","protocol":"meshcore","auto":false}`)
	if err != nil {
		return nil, err
	}
	var lease struct {
		Lease string `json:"lease"`
	}
	if err = json.Unmarshal(out, &lease); err != nil || lease.Lease == "" {
		return nil, fmt.Errorf("no BLE lease: %v %s", err, out)
	}
	sim := meshcore.SimulateWithRemoteNodes()
	q := "radio=remote&lease=" + url.QueryEscape(lease.Lease)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // host -> companion: one GATT write per serial frame '<' len16 payload
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			out, e := call("GET", "ble/next?"+q, "")
			if e != nil {
				fmt.Println("remote simulator next:", e)
				return
			}
			var v struct {
				Hex string `json:"hex"`
			}
			if json.Unmarshal(out, &v) != nil {
				return
			}
			if v.Hex == "" {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			p, e := hex.DecodeString(v.Hex)
			if e != nil {
				return
			}
			if _, e = sim.Write(append([]byte{'<', byte(len(p)), byte(len(p) >> 8)}, p...)); e != nil {
				return
			}
		}
	}()
	go func() { // companion -> host: one GATT notification per '>' frame
		defer wg.Done()
		dec := meshcore.Decoder{Marker: '>'}
		buf := make([]byte, 512)
		for {
			n, e := sim.Read(buf)
			if e != nil {
				if !errors.Is(e, io.EOF) {
					select {
					case <-done:
					default:
						fmt.Println("remote simulator read:", e)
					}
				}
				return
			}
			dec.Feed(buf[:n], func(p []byte) {
				if _, e := call("POST", "ble/push?"+q, fmt.Sprintf(`{"hex":%q}`, hex.EncodeToString(p))); e != nil {
					fmt.Println("remote simulator push:", e)
				}
			})
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			_ = sim.Close()
			wg.Wait()
		})
	}, nil
}
