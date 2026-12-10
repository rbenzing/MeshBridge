//go:build meshbridge_native_smoke

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/application"
	"github.com/wailsapp/wails/v2/pkg/options"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed native_smoke.js
var smokeScript string

// This entire file is excluded from normal releases. Always use fresh simulator
// databases, not a user's real radios, profiles, or chat history.
func configureNativeSmoke(d *Desktop, opts *options.App) (func() error, error) {
	dir, err := os.MkdirTemp("", "meshbridge-native-smoke-")
	if err != nil {
		return nil, err
	}
	d.profilePath = filepath.Join(dir, "profiles.json")
	opts.Title = "MeshBridge NATIVE SMOKE (simulators only)"
	var mu sync.Mutex
	var started, completed bool
	var result error
	var once sync.Once
	opts.OnDomReady = func(ctx context.Context) {
		once.Do(func() {
			mu.Lock()
			started = true
			mu.Unlock()
			done := make(chan struct{})
			var end sync.Once
			complete := func(e error) {
				end.Do(func() {
					mu.Lock()
					result = e
					completed = true
					mu.Unlock()
					close(done)
					wruntime.Quit(ctx)
				})
			}
			wruntime.EventsOn(ctx, "meshbridge:native-smoke-result", func(data ...interface{}) {
				if len(data) != 1 {
					complete(errors.New("invalid smoke result"))
					return
				}
				report, ok := data[0].(string)
				if !ok || report != "PASS" {
					complete(fmt.Errorf("WebView smoke: %v", data))
					return
				}
				// Independently verify that the UI's real Go calls produced the expected
				// records. A JS-only success string is not sufficient evidence.
				raw, e := d.Request("state", "default", "")
				if e != nil || !strings.Contains(raw, "native-raw-smoke") {
					complete(fmt.Errorf("raw evidence missing: %v", e))
					return
				}
				history, e := d.Request("history", "second", "")
				if e != nil || !strings.Contains(history, "Echo: native-chat-smoke") || !strings.Contains(history, "native-offline-draft") {
					complete(fmt.Errorf("chat evidence missing: %v", e))
					return
				}
				complete(nil)
			})
			go func() {
				select {
				case <-done:
				case <-time.After(90 * time.Second):
					complete(errors.New("native WebView smoke timed out"))
				}
			}()
			wruntime.WindowExecJS(ctx, smokeScript)
		})
	}
	return func() error {
		defer os.RemoveAll(dir)
		mu.Lock()
		began, finished, e := started, completed, result
		mu.Unlock()
		if !began || !finished {
			return errors.New("native WebView smoke did not complete")
		}
		if e != nil {
			return e
		}
		// Reopen the actual database after normal window shutdown.
		a, e := application.Open("", d.profilePath)
		if e != nil {
			return e
		}
		defer a.Close()
		b, e := application.NewBridge(a)
		if e != nil {
			return e
		}
		// History belongs to a session ID; recreate its session after restarting.
		if _, e = b.Request("radios/add", "default", `{"id":"second"}`); e != nil {
			return e
		}
		h, e := b.Request("history", "second", "")
		if e != nil || !strings.Contains(h, "Echo: native-chat-smoke") || !strings.Contains(h, "native-offline-draft") {
			return fmt.Errorf("native restart history missing: %v", e)
		}
		p, e := b.Request("profiles", "default", "")
		if e != nil || !strings.Contains(p, "native-smoke-profile") {
			return fmt.Errorf("native restart profile missing: %v", e)
		}
		return nil
	}, nil
}
