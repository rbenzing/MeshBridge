//go:build meshbridge_native_smoke

package main

import (
	"context"
	_ "embed"
	"encoding/json"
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

const smokeTimeout = 420 * time.Second

// smokeDialogs replaces only the OS prompt UI. Every renderer call still crosses
// the real Wails binding and the production Export/OpenBackup/Confirm code; the
// files are written by the production writer into an isolated directory.
type smokeDialogs struct {
	mu          sync.Mutex
	dir         string
	prompts     []string
	declineNext bool
	cancelNext  bool
	reuseNext   bool
	saves       int
	lastSave    string
	lastBackup  string
}

func (s *smokeDialogs) dialogs() nativeDialogs {
	return nativeDialogs{
		save: func(_ context.Context, o wruntime.SaveDialogOptions) (string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.cancelNext {
				s.cancelNext = false
				return "", nil
			}
			if s.reuseNext {
				// Simulates the user choosing an existing file; the writer must refuse it.
				s.reuseNext = false
				return s.lastSave, nil
			}
			s.saves++
			path := filepath.Join(s.dir, fmt.Sprintf("%02d-%s", s.saves, o.DefaultFilename))
			s.lastSave = path
			if o.DefaultFilename == "meshbridge-local-settings.json" {
				s.lastBackup = path
			}
			return path, nil
		},
		open: func(context.Context, wruntime.OpenDialogOptions) (string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.lastBackup, nil
		},
		message: func(_ context.Context, o wruntime.MessageDialogOptions) (string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.prompts = append(s.prompts, o.Message)
			if s.declineNext {
				s.declineNext = false
				return "No", nil
			}
			return "Yes", nil
		},
	}
}

// SmokeControl scripts the answer to the next OS prompt.
type SmokeControl struct {
	s    *smokeDialogs
	hold simulatorHold
}

func (c *SmokeControl) set(flag *bool) { c.s.mu.Lock(); *flag = true; c.s.mu.Unlock() }

// DeclineNext answers the next confirmation with No.
func (c *SmokeControl) DeclineNext() { c.set(&c.s.declineNext) }

// CancelNext cancels the next save dialog.
func (c *SmokeControl) CancelNext() { c.set(&c.s.cancelNext) }

// ReuseNext makes the next save dialog return the previously saved (existing) file.
func (c *SmokeControl) ReuseNext() { c.set(&c.s.reuseNext) }

// LastPrompt returns the text of the most recent native confirmation.
func (c *SmokeControl) LastPrompt() string {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	if len(c.s.prompts) == 0 {
		return ""
	}
	return c.s.prompts[len(c.s.prompts)-1]
}

// This entire file is excluded from normal releases. Always use fresh simulator
// databases, not a user's real radios, profiles, or chat history.
func configureNativeSmoke(d *Desktop, opts *options.App) (func() error, error) {
	dir, err := os.MkdirTemp("", "meshbridge-native-smoke-")
	if err != nil {
		return nil, err
	}
	exports := filepath.Join(dir, "exports")
	if err = os.Mkdir(exports, 0o700); err != nil {
		return nil, err
	}
	d.profilePath = filepath.Join(dir, "profiles.json")
	scripted := &smokeDialogs{dir: exports}
	d.dialogs = scripted.dialogs()
	// Awaitable from JS (window.go.main.SmokeControl), so a scripted answer is set
	// before the action that triggers the next prompt. Exists only in this build.
	opts.Bind = append(opts.Bind, &SmokeControl{s: scripted})
	opts.Title = "MeshBridge NATIVE SMOKE (simulators only)"
	var mu sync.Mutex
	var started, completed bool
	var result error
	var stopRemote func()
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
			wruntime.EventsOn(ctx, "meshbridge:native-smoke-step", func(data ...interface{}) {
				fmt.Fprintln(os.Stderr, "native smoke step:", data)
			})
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
				complete(verifyLiveEvidence(d, scripted))
			})
			go func() {
				select {
				case <-done:
				case <-time.After(smokeTimeout):
					complete(errors.New("native WebView smoke timed out"))
				}
			}()
			stop, e := startRemoteSim(d)
			if e != nil {
				complete(fmt.Errorf("remote simulator: %w", e))
				return
			}
			mu.Lock()
			stopRemote = stop
			mu.Unlock()
			wruntime.WindowExecJS(ctx, smokeScript)
		})
	}
	return func() error {
		defer os.RemoveAll(dir)
		mu.Lock()
		if stopRemote != nil {
			stopRemote()
		}
		mu.Unlock()
		mu.Lock()
		began, finished, e := started, completed, result
		mu.Unlock()
		if !began || !finished {
			return errors.New("native WebView smoke did not complete")
		}
		if e != nil {
			return e
		}
		return verifyRestart(d.profilePath)
	}, nil
}

// Independently verify that the UI's real Go calls produced the expected
// records, files and prompts. A JS-only success string is not sufficient evidence.
func verifyLiveEvidence(d *Desktop, s *smokeDialogs) error {
	raw, e := d.Request("state", "default", "")
	if e != nil || !strings.Contains(raw, "native-raw-smoke") {
		return fmt.Errorf("raw evidence missing: %v", e)
	}
	history, e := d.Request("history", "second", "")
	if e != nil || !strings.Contains(history, "Echo: native-chat-smoke") || !strings.Contains(history, "native-offline-draft") {
		return fmt.Errorf("chat evidence missing: %v", e)
	}
	// Meshtastic settings written through the section editor (named simulator keeps them across reboots).
	for route, want := range map[string]string{
		"meshtastic/section?section=channel.0":       `"value":"smoke-ch"`,
		"meshtastic/section?section=channel.1":       `"value":"smoke-ch1"`,
		"meshtastic/section?section=owner":           `"value":"Smoke Owner"`,
		"meshtastic/section?section=config.position": `"path":"position_broadcast_secs"`,
	} {
		if got, err := d.Request(route, "second", ""); err != nil || !strings.Contains(got, want) {
			return fmt.Errorf("Meshtastic settings evidence %s missing %s: %v %.400s", route, want, err, got)
		}
	}
	if got, err := d.Request("meshtastic/section?section=channel.2", "second", ""); err != nil || strings.Contains(got, "AAECAwQFBgcICQoLDA0ODw") || !strings.Contains(got, `"redacted":true`) {
		return fmt.Errorf("channel key not redacted by default: %v", err)
	}
	device, e := d.Request("meshcore/device", "third", "")
	for _, want := range []string{`"name":"Native smoke core"`, `"power":14`, `"latE6":12500000`, `"lonE6":-45250000`, `"manualContacts":1`} {
		if e != nil || !strings.Contains(device, want) {
			return fmt.Errorf("MeshCore device write evidence %s missing: %v %s", want, e, device)
		}
	}
	channel, e := d.Request("meshcore/channel?index=2", "third", "")
	if e != nil || !strings.Contains(channel, `"name":"smoke-slot"`) || !strings.Contains(channel, `"keyConfigured":true`) {
		return fmt.Errorf("MeshCore channel write evidence missing: %v %s", e, channel)
	}
	contacts, e := d.Request("meshcore/contacts", "third", "")
	if e != nil || !strings.Contains(contacts, "Demo pending") || strings.Contains(contacts, `"pending":[{`) {
		return fmt.Errorf("MeshCore contact approval evidence missing: %v %s", e, contacts)
	}
	// MeshCore local administration writes made through the UI (tuning restored from the backup taken at 3000).
	for route, want := range map[string]string{
		"meshcore/tuning":        `"airtimeFactorMilli":3000`,
		"meshcore/autoadd":       `"maxHops":3`,
		"meshcore/customvars":    `{"name":"gps","value":"1"}`,
		"meshcore/radio-options": `"pathHashMode":1`,
	} {
		if got, err := d.Request(route, "third", ""); err != nil || !strings.Contains(got, want) {
			return fmt.Errorf("MeshCore admin evidence %s missing %s: %v %s", route, want, err, got)
		}
	}
	scan, e := d.Request("ble/scan", "default", "")
	if e != nil || !strings.Contains(scan, `"running":false`) || !(strings.Contains(scan, `"cancelled":true`) || strings.Contains(scan, `"error":`)) {
		return fmt.Errorf("native BLE scan was not cancelled or failed visibly: %v %s", e, scan)
	}
	profiles, e := d.Request("profiles", "default", "")
	if e != nil || !strings.Contains(profiles, `"name":"native-ble-profile"`) || !strings.Contains(profiles, `"kind":"ble-native"`) {
		return fmt.Errorf("native BLE profile evidence missing: %v %s", e, profiles)
	}
	// Expected exports in UI order: the overwrite attempt and the cancelled dialog
	// must not have produced a file of their own.
	files := []struct{ name, want string }{
		{"01-meshbridge-console.txt", "native-raw-smoke"},
		{"02-meshbridge-history.json", "Echo: native-chat-smoke"},
		{"03-meshbridge-local-settings.json", `"bundle"`},
		{"04-meshbridge-settings-report.json", "{"},
		{"05-meshcore-advert.txt", "11"},
		{"06-meshcore-advert.txt", "22"},
		{"07-meshbridge-local-settings.json", `"bundle"`},
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil || len(entries) != len(files) {
		return fmt.Errorf("expected %d native exports, found %d: %v", len(files), len(entries), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(s.dir, f.name))
		if err != nil || !strings.Contains(string(b), f.want) {
			return fmt.Errorf("native export %s missing or wrong: %v", f.name, err)
		}
		if strings.HasSuffix(f.name, ".json") && !json.Valid(b) {
			return fmt.Errorf("native export %s is not JSON", f.name)
		}
	}
	s.mu.Lock()
	prompts := strings.Join(s.prompts, "\n")
	s.mu.Unlock()
	for _, want := range []string{"Remove this radio session", "Rename", "RF settings", "REBOOTS the radio", "Restore config.lora", "Restore name", "approve contact", "Apply change to third, slot 2", "Transmit", "Include every channel secret", "Change tuning", "location sharing", "Reset the stored route", "Change advert.interval on remote node", "Restore tuning"} {
		if !strings.Contains(prompts, want) {
			return fmt.Errorf("native confirmation %q was not shown; prompts:\n%s", want, prompts)
		}
	}
	return nil
}

// Reopen the actual databases after normal window shutdown.
func verifyRestart(profilePath string) error {
	a, e := application.Open("", profilePath)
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
}
