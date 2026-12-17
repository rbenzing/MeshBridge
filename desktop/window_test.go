package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// fakeWindow records window calls; x/y are virtual-screen pixels as Wails reports them.
type fakeWindow struct {
	x, y, w, h           int
	maximised, minimised bool
	areas                []rect
	moved                [][2]int
	centred              int
	themes               []string
	quits                atomic.Int32
}

func (f *fakeWindow) size(context.Context) (int, int)     { return f.w, f.h }
func (f *fakeWindow) position(context.Context) (int, int) { return f.x, f.y }
func (f *fakeWindow) isMaximised(context.Context) bool    { return f.maximised }
func (f *fakeWindow) isMinimised(context.Context) bool    { return f.minimised }
func (f *fakeWindow) setPosition(_ context.Context, x, y int) {
	f.moved = append(f.moved, [2]int{x, y})
}
func (f *fakeWindow) center(context.Context)               { f.centred++ }
func (f *fakeWindow) setTheme(_ context.Context, t string) { f.themes = append(f.themes, t) }
func (f *fakeWindow) workAreas() []rect                    { return f.areas }
func (f *fakeWindow) quit(context.Context)                 { f.quits.Add(1) }

func TestWindowOptions(t *testing.T) {
	for _, c := range []struct {
		name          string
		stored        storedPreferences
		width, height int
		state         options.WindowStartState
		theme         windows.Theme
		bg            options.RGBA
	}{
		{"defaults", storedPreferences{}, 1280, 800, options.Normal, windows.SystemDefault, options.RGBA{R: 0x19, G: 0x1b, B: 0x1f, A: 255}},
		{"saved size and light theme", storedPreferences{rendererPreferences: rendererPreferences{Theme: "light"}, Window: &windowGeometry{Width: 1400, Height: 900}},
			1400, 900, options.Normal, windows.Light, options.RGBA{R: 0xf6, G: 0xf7, B: 0xf9, A: 255}},
		{"below minimum and dark", storedPreferences{rendererPreferences: rendererPreferences{Theme: "dark"}, Window: &windowGeometry{Width: 799, Height: 900}},
			1280, 800, options.Normal, windows.Dark, options.RGBA{R: 0x19, G: 0x1b, B: 0x1f, A: 255}},
		{"maximised without a normal size", storedPreferences{Window: &windowGeometry{Maximised: true}}, 1280, 800, options.Maximised, windows.SystemDefault, options.RGBA{R: 0x19, G: 0x1b, B: 0x1f, A: 255}},
	} {
		opts := &options.App{}
		windowOptions(opts, c.stored)
		if opts.Width != c.width || opts.Height != c.height || opts.MinWidth != 800 || opts.MinHeight != 600 || opts.WindowStartState != c.state {
			t.Errorf("%s: size %dx%d min %dx%d state %v", c.name, opts.Width, opts.Height, opts.MinWidth, opts.MinHeight, opts.WindowStartState)
		}
		if opts.Windows == nil || opts.Windows.Theme != c.theme || !opts.Windows.IsZoomControlEnabled {
			t.Errorf("%s: windows options %+v (zoom control must stay enabled)", c.name, opts.Windows)
		}
		if opts.BackgroundColour == nil || *opts.BackgroundColour != c.bg {
			t.Errorf("%s: background %+v", c.name, opts.BackgroundColour)
		}
	}
}

func TestRestorePosition(t *testing.T) {
	primary := rect{0, 0, 1920, 1040}
	right := rect{1920, 0, 3840, 1040}
	for _, c := range []struct {
		name    string
		saved   *windowGeometry
		areas   []rect
		moved   [][2]int
		centred int
	}{
		{"nothing saved", nil, []rect{primary}, nil, 0},
		{"maximised", &windowGeometry{X: 100, Y: 100, Width: 1280, Height: 800, Maximised: true}, []rect{primary}, nil, 0},
		// The window currently sits on the primary monitor, so the work-area-relative position equals the saved one.
		{"on the primary monitor", &windowGeometry{X: 300, Y: 120, Width: 1280, Height: 800}, []rect{primary, right}, [][2]int{{300, 120}}, 0},
		{"on a secondary monitor", &windowGeometry{X: 2000, Y: 50, Width: 1280, Height: 800}, []rect{primary, right}, [][2]int{{2000, 50}}, 0},
		{"monitor gone", &windowGeometry{X: 2000, Y: 50, Width: 1280, Height: 800}, []rect{primary}, nil, 1},
		{"only a sliver visible", &windowGeometry{X: 1850, Y: 50, Width: 1280, Height: 800}, []rect{primary}, nil, 1},
		{"exactly 100 px visible", &windowGeometry{X: 1820, Y: 940, Width: 1280, Height: 800}, []rect{primary}, [][2]int{{1820, 940}}, 0},
		{"no monitor information", &windowGeometry{X: 10, Y: 10, Width: 1280, Height: 800}, nil, nil, 1},
	} {
		w := &fakeWindow{x: 320, y: 120, w: 1280, h: 800, areas: c.areas}
		d := &Desktop{win: w, startGeometry: c.saved}
		d.domReady(context.Background())
		d.domReady(context.Background()) // a reload must not move the window again
		if len(w.moved) != len(c.moved) || (len(c.moved) == 1 && w.moved[0] != c.moved[0]) || w.centred != c.centred {
			t.Errorf("%s: moved %v centred %d", c.name, w.moved, w.centred)
		}
	}
	// Work-area origin offset (taskbar at the top or left): the saved virtual-screen position is converted.
	w := &fakeWindow{x: 600, y: 300, w: 1280, h: 800, areas: []rect{{0, 48, 1920, 1080}}}
	(&Desktop{win: w, startGeometry: &windowGeometry{X: 100, Y: 148, Width: 1280, Height: 800}}).restorePosition(context.Background())
	if len(w.moved) != 1 || w.moved[0] != [2]int{100, 100} {
		t.Fatalf("relative position %v", w.moved)
	}
}

func TestSaveGeometry(t *testing.T) {
	d, w, _ := prefsDesktop(t)
	w.x, w.y, w.w, w.h = -1900, 20, 1024, 700
	d.saveGeometry(context.Background())
	got, _ := d.prefs.read()
	if got.Window == nil || *got.Window != (windowGeometry{X: -1900, Y: 20, Width: 1024, Height: 700}) {
		t.Fatalf("normal: %+v", got.Window)
	}
	// Maximised keeps the last normal size and position.
	w.maximised, w.x, w.y, w.w, w.h = true, -8, -8, 3856, 1056
	d.saveGeometry(context.Background())
	got, _ = d.prefs.read()
	if *got.Window != (windowGeometry{X: -1900, Y: 20, Width: 1024, Height: 700, Maximised: true}) {
		t.Fatalf("maximised: %+v", got.Window)
	}
	// Minimised: nothing is recorded.
	w.maximised, w.minimised, w.x, w.y, w.w, w.h = false, true, -32000, -32000, 160, 28
	d.saveGeometry(context.Background())
	if again, _ := d.prefs.read(); *again.Window != *got.Window {
		t.Fatalf("minimised window recorded: %+v", again.Window)
	}
	// Implausible values are refused rather than stored.
	w.minimised, w.x = false, 1<<20
	d.saveGeometry(context.Background())
	if again, _ := d.prefs.read(); *again.Window != *got.Window {
		t.Fatalf("out-of-range geometry recorded: %+v", again.Window)
	}
}

func TestCloseGuard(t *testing.T) {
	var asked []wruntime.MessageDialogOptions
	answer, fail := "No", false
	d, _, _ := prefsDesktop(t)
	d.dialogs = nativeDialogs{message: func(_ context.Context, o wruntime.MessageDialogOptions) (string, error) {
		asked = append(asked, o)
		if fail {
			return "", errors.New("dialog unavailable")
		}
		return answer, nil
	}}
	ctx := context.Background()
	if err := d.SetCloseGuard("2 unsaved changes in Configuration will be lost."); err != nil {
		t.Fatal(err)
	}
	if !d.beforeClose(ctx) {
		t.Fatal("answer No must keep the window open")
	}
	o := asked[0]
	if o.Type != wruntime.QuestionDialog || o.Title != "Quit MeshBridge?" || o.DefaultButton != "No" ||
		o.Message != "2 unsaved changes in Configuration will be lost.\n\nQuit anyway?" {
		t.Fatalf("dialog %+v", o)
	}
	if stored, _ := d.prefs.read(); stored.Window != nil {
		t.Fatal("geometry saved although the window stayed open")
	}
	fail = true
	if !d.beforeClose(ctx) {
		t.Fatal("a dialog failure must keep the window open")
	}
	fail, answer = false, "Yes"
	if d.beforeClose(ctx) {
		t.Fatal("answer Yes must close")
	}
	if stored, _ := d.prefs.read(); stored.Window == nil {
		t.Fatal("geometry not saved on close")
	}
	// Once closing, a repeated request neither asks again nor keeps the window open.
	answer = "No"
	if d.beforeClose(ctx) || len(asked) != 3 {
		t.Fatalf("repeated close asked %d times", len(asked))
	}
	d.shutdown(ctx)
	// Without a guard the window closes without asking.
	open, _, _ := prefsDesktop(t)
	open.dialogs = d.dialogs
	defer open.shutdown(ctx)
	if err := errors.Join(open.SetCloseGuard("unsaved"), open.SetCloseGuard("")); err != nil || open.beforeClose(ctx) || len(asked) != 3 {
		t.Fatalf("cleared guard: %v asked %d", err, len(asked))
	}
	for _, bad := range []string{strings.Repeat("x", maxCloseGuard+1), "\xff", "a\x00b"} {
		if err := d.SetCloseGuard(bad); err == nil {
			t.Errorf("accepted close guard %q", bad[:min(len(bad), 10)])
		}
	}
	if err := d.SetCloseGuard(strings.Repeat("é", maxCloseGuard/2)); err != nil {
		t.Fatalf("512-byte guard refused: %v", err)
	}
}

func TestMonitorAt(t *testing.T) {
	areas := []rect{{0, 0, 1920, 1040}, {1920, 0, 3840, 1040}}
	if a, ok := monitorAt(areas, 2500, 500); !ok || a != areas[1] {
		t.Fatalf("inside: %v %v", a, ok)
	}
	if a, ok := monitorAt(areas, -50, 500); !ok || a != areas[0] {
		t.Fatalf("nearest: %v %v", a, ok)
	}
	if _, ok := monitorAt(nil, 0, 0); ok {
		t.Fatal("no monitors")
	}
}

// A lost quit message must not leave the window open: quitting is asked for again until the shutdown begins.
func TestQuitIsRepeatedUntilShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &fakeWindow{w: 1280, h: 800}
		d := &Desktop{win: w}
		ctx := context.Background()
		if d.beforeClose(ctx) {
			t.Fatal("close refused")
		}
		if w.quits.Load() != 0 {
			t.Fatal("asked to quit again although the first request may still work")
		}
		time.Sleep(3*quitRetryInterval + quitRetryInterval/2)
		if n := w.quits.Load(); n != 3 {
			t.Fatalf("%d repeated quit requests, want 3", n)
		}
		d.shutdown(ctx)
		time.Sleep(5 * quitRetryInterval)
		if n := w.quits.Load(); n != 3 {
			t.Fatalf("still asking to quit after the shutdown began: %d", n)
		}
	})
}
