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

const smokeTimeout = 540 * time.Second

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
	mapChoice   string // what the next map-package open dialog returns
	brokenMap   string // a file that is not a PMTiles archive
	fixtureMap  string // the BSD-3 PMTiles fixture (MESHBRIDGE_SMOKE_PMTILES)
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
		open: func(_ context.Context, o wruntime.OpenDialogOptions) (string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if o.Title == mapImportTitle {
				return s.mapChoice, nil
			}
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

// SmokeControl scripts the answer to the next OS prompt and starts the simulator with remote nodes.
type SmokeControl struct {
	s    *smokeDialogs
	d    *Desktop
	hold simulatorHold

	mu         sync.Mutex
	stopRemote func()
}

// StartRemote connects the radio "remote". The script asks for it once it has seen the first start: with a connected
// radio in the list, MeshBridge rightly does not take the user for a new one.
func (c *SmokeControl) StartRemote() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopRemote != nil {
		return errors.New("the remote simulator already runs")
	}
	stop, err := startRemoteSim(c.d)
	if err != nil {
		return fmt.Errorf("remote simulator: %w", err)
	}
	c.stopRemote = stop
	return nil
}

func (c *SmokeControl) shutdown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopRemote != nil {
		c.stopRemote()
	}
}

func (c *SmokeControl) set(flag *bool) { c.s.mu.Lock(); *flag = true; c.s.mu.Unlock() }

// DeclineNext answers the next confirmation with No.
func (c *SmokeControl) DeclineNext() { c.set(&c.s.declineNext) }

// CancelNext cancels the next save dialog.
func (c *SmokeControl) CancelNext() { c.set(&c.s.cancelNext) }

// ReuseNext makes the next save dialog return the previously saved (existing) file.
func (c *SmokeControl) ReuseNext() { c.set(&c.s.reuseNext) }

// PickBrokenMap makes the next map-package open dialog return a file that is not a PMTiles archive.
func (c *SmokeControl) PickBrokenMap() { c.s.mu.Lock(); c.s.mapChoice = c.s.brokenMap; c.s.mu.Unlock() }

// PickFixtureMap makes the next map-package open dialog return the PMTiles test fixture.
func (c *SmokeControl) PickFixtureMap() {
	c.s.mu.Lock()
	c.s.mapChoice = c.s.fixtureMap
	c.s.mu.Unlock()
}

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
	// A license-clean PMTiles package for the real import (internal/maps/testdata, BSD-3; see its PROVENANCE).
	fixture := os.Getenv("MESHBRIDGE_SMOKE_PMTILES")
	if fi, e := os.Stat(fixture); fixture == "" || e != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("MESHBRIDGE_SMOKE_PMTILES must name the PMTiles test fixture: %q %v", fixture, e)
	}
	broken := filepath.Join(dir, "broken.pmtiles")
	if err = os.WriteFile(broken, append([]byte("<script>alert(1)</script>"), make([]byte, 200)...), 0o600); err != nil {
		return nil, err
	}
	scripted := &smokeDialogs{dir: exports, brokenMap: broken, fixtureMap: fixture}
	d.dialogs = scripted.dialogs()
	// Awaitable from JS (window.go.main.SmokeControl), so a scripted answer is set
	// before the action that triggers the next prompt. Exists only in this build.
	control := &SmokeControl{s: scripted, d: d}
	opts.Bind = append(opts.Bind, control)
	run := &smokeRun{}
	var once sync.Once
	// The production close handling (close guard, geometry) still decides; the smoke only records a close that
	// it did not ask for, so an interrupted run names the step it was in instead of failing without a reason.
	beforeClose := opts.OnBeforeClose
	opts.OnBeforeClose = func(ctx context.Context) bool {
		prevent := beforeClose != nil && beforeClose(ctx)
		if !prevent {
			run.closing()
		}
		return prevent
	}
	restore := opts.OnDomReady // window position restore (production behaviour) runs first
	opts.OnDomReady = func(ctx context.Context) {
		if restore != nil {
			restore(ctx)
		}
		once.Do(func() {
			run.begin()
			done := make(chan struct{})
			var end sync.Once
			complete := func(e error) {
				end.Do(func() {
					run.finish(e)
					close(done)
					wruntime.Quit(ctx)
				})
			}
			wruntime.EventsOn(ctx, "meshbridge:native-smoke-step", func(data ...interface{}) {
				fmt.Fprintln(os.Stderr, "native smoke step:", data)
				run.step(fmt.Sprint(data...))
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
			wruntime.WindowExecJS(ctx, smokeScript)
		})
	}
	return func() error {
		defer os.RemoveAll(dir)
		control.shutdown()
		if e := run.err(); e != nil {
			return e
		}
		return verifyRestart(d.profilePath)
	}, nil
}

// smokeRun is the state of one native smoke run: whether it started and finished, its result, the step it is
// in, and whether the window was closed before the smoke itself finished.
type smokeRun struct {
	mu                          sync.Mutex
	started, completed, aborted bool
	result                      error
	current, abortedIn          string
}

func (r *smokeRun) begin()           { r.mu.Lock(); r.started = true; r.mu.Unlock() }
func (r *smokeRun) step(name string) { r.mu.Lock(); r.current = name; r.mu.Unlock() }

func (r *smokeRun) finish(e error) {
	r.mu.Lock()
	r.result, r.completed = e, true
	r.mu.Unlock()
}

// closing records a window close that went ahead while the smoke was still running.
func (r *smokeRun) closing() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started && !r.completed && !r.aborted {
		r.aborted, r.abortedIn = true, r.current
	}
}

func (r *smokeRun) err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.aborted:
		return fmt.Errorf("native WebView smoke interrupted: the window was closed from outside the smoke (its close button or another program) during step %q", r.abortedIn)
	case !r.started || !r.completed:
		return errors.New("native WebView smoke did not complete")
	}
	return r.result
}

// smokeCloseGuard is the guard native_smoke.js sets before it asks the window to quit (answered No).
const smokeCloseGuard = "Native smoke: 1 unsaved change will be lost."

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
	if e != nil || !strings.Contains(profiles, `"name":"fourth"`) || !strings.Contains(profiles, `"kind":"ble-native"`) {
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
		{"08-meshbridge-observations.geojson", `"geometry":null`},
		{"09-meshbridge-observations.geojson", `"coordinates"`},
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
	for _, want := range []string{"Remove the radio “fourth”", "Set the radio clock", "Restore LoRa radio on", "Restore Name on", "as a contact on this radio", "Transmit", "Include every channel key", "location sharing", "Reset the stored route", "Change “Advert interval, nearby” of Sim repeater", "Restore Tuning on",
		"Send a traceroute to Distant node", "Send a traceroute to Sim repeater", "Include locations in the export", "Use these limits for all radios", "Delete everything that is stored about Distant node",
		smokeCloseGuard + "\n\nQuit anyway?"} {
		if !strings.Contains(prompts, want) {
			return fmt.Errorf("native confirmation %q was not shown; prompts:\n%s", want, prompts)
		}
	}
	return verifyObservations(d)
}

// verifyObservations checks the 0.7 observation and map actions the UI made through the real bridge.
func verifyObservations(d *Desktop) error {
	for _, c := range []struct{ route, radio, want string }{
		{"maps/packages", "default", `"name":"test_fixture_1.pmtiles"`},
		{"observe/retention", "obs", `{"positionDays":45,"telemetryDays":46,"linkDays":47,"maxRowsPerRadio":150000}`},
		{"observe/telemetry/metrics?node=!87654321", "obs", `"metric":"device.battery_level"`},
	} {
		if got, err := d.Request(c.route, c.radio, ""); err != nil || !strings.Contains(got, c.want) {
			return fmt.Errorf("observation evidence %s (%s) missing %s: %v %.300s", c.route, c.radio, c.want, err, got)
		}
	}
	// The deleted node's history (positions and the traceroute made from the UI) is gone.
	for _, route := range []string{"observe/positions?node=!0d15ea5e", "observe/routes?node=!0d15ea5e"} {
		if got, err := d.Request(route, "obs", ""); err != nil || strings.Contains(got, `"lat"`) || strings.Contains(got, `"route"`) {
			return fmt.Errorf("deleted node history still present in %s: %v %.300s", route, err, got)
		}
	}
	// Separation: radio obs's observations never appear for the MeshCore radio.
	if got, err := d.Request("observe/nodes", "third", ""); err != nil || strings.Contains(got, "!0d15ea5e") || !strings.Contains(got, `"firmware":"meshcore"`) {
		return fmt.Errorf("observation radio separation: %v %.300s", err, got)
	}
	nodes, err := d.Request("observe/nodes", "remote", "")
	if err != nil {
		return err
	}
	var list []struct{ Node, Name string }
	if err = json.Unmarshal([]byte(nodes), &list); err != nil {
		return err
	}
	for _, n := range list {
		if n.Name == "Sim repeater" {
			if got, err := d.Request("observe/routes?node="+n.Node, "remote", ""); err != nil || !strings.Contains(got, `"node":"hash:ab"`) {
				return fmt.Errorf("MeshCore trace evidence missing: %v %.300s", err, got)
			}
			return nil
		}
	}
	return errors.New("Sim repeater not observed on radio remote")
}

// Reopen the actual databases after normal window shutdown, and check the preferences the session wrote: the
// renderer's own saves (the theme chosen in the command palette, the selected radio and each radio's last page,
// the smoke ending on default) and the window geometry recorded when the window closed.
func verifyRestart(profilePath string) error {
	path, e := preferencesPath(profilePath)
	if e != nil {
		return e
	}
	stored, e := (&preferenceStore{path: path}).read()
	if e != nil {
		return e
	}
	if stored.Version != preferencesVersion || stored.Theme != "system" || stored.LastRadio != "default" || len(stored.LastByRadio) == 0 || stored.Window == nil || (!stored.Window.Maximised && !stored.Window.hasNormalSize()) {
		return fmt.Errorf("desktop preferences after shutdown: %+v window %+v", stored.rendererPreferences, stored.Window)
	}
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
	if e != nil || !strings.Contains(p, `"name":"second"`) {
		return fmt.Errorf("native restart profile missing: %v", e)
	}
	if m, e := b.Request("maps/packages", "default", ""); e != nil || !strings.Contains(m, `"name":"test_fixture_1.pmtiles"`) {
		return fmt.Errorf("native restart map package missing: %v %s", e, m)
	}
	return nil
}
