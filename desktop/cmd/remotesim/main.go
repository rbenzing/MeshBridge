//go:build meshbridge_native_smoke

// Command remotesim connects one radio session of a running MeshBridge browser
// host to the remote-node MeshCore simulator (package remotesim), for UI tests
// that need simulated remote nodes and stored contact paths. Test-only: built
// with the meshbridge_native_smoke tag. It prints "ready" once connected and
// runs until its standard input closes.
//
// Usage: remotesim -url 'http://127.0.0.1:PORT/#TOKEN' -radio remote
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/desktop/remotesim"
)

func main() {
	session := flag.String("url", "", "local session URL printed by the host (token in the fragment)")
	radio := flag.String("radio", "remote", "radio session to add and connect")
	flag.Parse()
	u, err := url.Parse(*session)
	if err != nil || u.Fragment == "" || u.Host == "" {
		log.Fatal("remotesim: -url must be the host's local session URL")
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{Proxy: nil}}
	call := func(method, route, body string) ([]byte, error) {
		r, err := http.NewRequest(method, "http://"+u.Host+"/api/"+route, bytes.NewBufferString(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Authorization", "Bearer "+u.Fragment)
		r.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(r)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err == nil && resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("%s %s: %d %s", method, route, resp.StatusCode, strings.TrimSpace(string(b)))
		}
		return b, err
	}
	if _, err = call("POST", "radios/add?radio=default", fmt.Sprintf(`{"id":%q}`, *radio)); err != nil {
		log.Fatal(err)
	}
	stop, err := remotesim.Start(call, *radio)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("ready")
	_, err = io.Copy(io.Discard, os.Stdin)
	stop()
	if err != nil && !errors.Is(err, io.EOF) {
		log.Fatal(err)
	}
}
