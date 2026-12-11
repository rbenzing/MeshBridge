//go:build meshbridge_native_smoke

// Package remotesim connects a MeshBridge radio session to
// meshcore.SimulateWithRemoteNodes (saved repeater, room, sensor, legacy,
// silent and unknown-type nodes, and contacts with stored paths). The plain
// "simulator" transport has no remote nodes, so this test-only adapter carries
// the companion stream over the existing production browser-Bluetooth lease
// routes (connect kind "ble", ble/next, ble/push) of a MeshBridge API. Each
// GATT payload is re-framed as the serial companion stream the simulator
// speaks. It is built only with the meshbridge_native_smoke tag; no production
// code path or hook is added.
package remotesim

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/protocol/meshcore"
)

// Call performs one authenticated API request (route includes the query) and
// returns the response body of a 200 reply, or an error.
type Call func(method, route, body string) ([]byte, error)

// Start connects the existing radio session to a fresh remote-node simulator.
// stop disconnects the simulator and waits for the pump to end.
func Start(call Call, radio string) (stop func(), err error) {
	out, err := call("POST", "connect?radio="+url.QueryEscape(radio), `{"kind":"ble","address":"smoke-remote-simulator","protocol":"meshcore","auto":false}`)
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
	q := "radio=" + url.QueryEscape(radio) + "&lease=" + url.QueryEscape(lease.Lease)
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
