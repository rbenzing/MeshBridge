package main

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Window size, position, theme and the close guard (docs/ux/07-implementation-plan.md §5.2–5.4).
const (
	defaultWindowWidth  = 1280
	defaultWindowHeight = 800
	minWindowWidth      = 800
	minWindowHeight     = 600
	// A saved position is reused only when at least this much of the window lands on a monitor's work area.
	minVisiblePixels = 100
	maxCloseGuard    = 512
	closeGuardTitle  = "Quit MeshBridge?"
	// quitRetryInterval is how long an accepted close may take to end the window before it is asked for again.
	quitRetryInterval = 500 * time.Millisecond
)

// rect is a screen rectangle in physical pixels (the Win32 virtual-screen coordinates Wails reports).
type rect struct{ left, top, right, bottom int }

func (r rect) intersection(o rect) (int, int) {
	w := min(r.right, o.right) - max(r.left, o.left)
	h := min(r.bottom, o.bottom) - max(r.top, o.top)
	return max(w, 0), max(h, 0)
}

// windowOps is the seam between window persistence and the Wails runtime / Win32; tests substitute a fake.
type windowOps interface {
	size(ctx context.Context) (int, int)
	position(ctx context.Context) (int, int)
	isMaximised(ctx context.Context) bool
	isMinimised(ctx context.Context) bool
	setPosition(ctx context.Context, x, y int)
	center(ctx context.Context)
	setTheme(ctx context.Context, theme string)
	quit(ctx context.Context)
	// workAreas lists every monitor's work area (physical pixels).
	workAreas() []rect
}

type wailsWindow struct{}

func (wailsWindow) size(ctx context.Context) (int, int)       { return wruntime.WindowGetSize(ctx) }
func (wailsWindow) position(ctx context.Context) (int, int)   { return wruntime.WindowGetPosition(ctx) }
func (wailsWindow) isMaximised(ctx context.Context) bool      { return wruntime.WindowIsMaximised(ctx) }
func (wailsWindow) isMinimised(ctx context.Context) bool      { return wruntime.WindowIsMinimised(ctx) }
func (wailsWindow) setPosition(ctx context.Context, x, y int) { wruntime.WindowSetPosition(ctx, x, y) }
func (wailsWindow) center(ctx context.Context)                { wruntime.WindowCenter(ctx) }
func (wailsWindow) workAreas() []rect                         { return monitorWorkAreas() }
func (wailsWindow) quit(ctx context.Context)                  { wruntime.Quit(ctx) }
func (wailsWindow) setTheme(ctx context.Context, theme string) {
	switch theme {
	case "dark":
		wruntime.WindowSetDarkTheme(ctx)
	case "light":
		wruntime.WindowSetLightTheme(ctx)
	default:
		wruntime.WindowSetSystemDefaultTheme(ctx)
	}
}

// windowOptions applies the stored geometry and theme to the Wails options before the window exists: the size
// when a normal size was recorded, the maximised start state, the native title-bar theme and a background colour
// matching the theme (no white flash before the page paints). WebView zoom stays enabled: once Windows options
// are set, Wails v2.14.0 applies IsZoomControlEnabled as given (frontend.go:582), and false would disable it.
func windowOptions(opts *options.App, stored storedPreferences) {
	opts.Width, opts.Height = defaultWindowWidth, defaultWindowHeight
	opts.MinWidth, opts.MinHeight = minWindowWidth, minWindowHeight
	if g := stored.Window; g.hasNormalSize() {
		opts.Width, opts.Height = g.Width, g.Height
	}
	if g := stored.Window; g != nil && g.Maximised {
		opts.WindowStartState = options.Maximised
	}
	theme := windows.SystemDefault
	switch stored.Theme {
	case "light":
		theme = windows.Light
	case "dark":
		theme = windows.Dark
	}
	opts.Windows = &windows.Options{Theme: theme, IsZoomControlEnabled: true}
	opts.BackgroundColour = backgroundFor(stored.Theme)
}

// backgroundFor returns the window background token (--color-bg-window) of the theme; system starts dark.
func backgroundFor(theme string) *options.RGBA {
	if theme == "light" {
		return &options.RGBA{R: 0xf6, G: 0xf7, B: 0xf9, A: 0xff}
	}
	return &options.RGBA{R: 0x19, G: 0x1b, B: 0x1f, A: 0xff}
}

// restorePosition moves the window to its saved position when that rectangle still shows at least 100×100 px on
// a monitor; otherwise it centres the window. Wails positions relative to the work area of the window's current
// monitor, so the saved virtual-screen position is converted against that monitor.
func (d *Desktop) restorePosition(ctx context.Context) {
	g := d.startGeometry
	if !g.hasNormalSize() || g.Maximised {
		return
	}
	saved := rect{g.X, g.Y, g.X + g.Width, g.Y + g.Height}
	areas := d.win.workAreas()
	visible := false
	for _, a := range areas {
		if w, h := saved.intersection(a); w >= minVisiblePixels && h >= minVisiblePixels {
			visible = true
			break
		}
	}
	cx, cy := d.win.position(ctx)
	cw, ch := d.win.size(ctx)
	current, found := monitorAt(areas, cx+cw/2, cy+ch/2)
	if !visible || !found {
		d.win.center(ctx)
		return
	}
	d.win.setPosition(ctx, g.X-current.left, g.Y-current.top)
}

// monitorAt returns the work area containing the point, or the nearest one.
func monitorAt(areas []rect, x, y int) (rect, bool) {
	best, bestDist := rect{}, -1
	for _, a := range areas {
		dx := max(a.left-x, 0, x-(a.right-1))
		dy := max(a.top-y, 0, y-(a.bottom-1))
		if dist := dx*dx + dy*dy; bestDist < 0 || dist < bestDist {
			best, bestDist = a, dist
		}
	}
	return best, bestDist >= 0
}

// domReady runs once per window: later reloads keep wherever the user moved the window.
func (d *Desktop) domReady(ctx context.Context) {
	d.positionOnce.Do(func() { d.restorePosition(ctx) })
}

// saveGeometry records the window size and position, unless the window is minimised. A maximised window keeps
// the last normal size and position and records only that it was maximised.
func (d *Desktop) saveGeometry(ctx context.Context) {
	if d.prefs == nil || d.win.isMinimised(ctx) {
		return
	}
	maximised := d.win.isMaximised(ctx)
	var g windowGeometry
	if !maximised {
		g.X, g.Y = d.win.position(ctx)
		g.Width, g.Height = d.win.size(ctx)
	}
	if err := d.prefs.update(func(s *storedPreferences) error {
		if maximised {
			if s.Window != nil {
				g = *s.Window
			}
			g.Maximised = true
		}
		if err := g.validate(); err != nil {
			return err
		}
		s.Window = &g
		return nil
	}); err != nil {
		log.Printf("save window geometry: %v", err)
	}
}

// SetCloseGuard sets the reason shown before quitting ("" clears it). At most 512 bytes of UTF-8 text.
func (d *Desktop) SetCloseGuard(message string) error {
	if len(message) > maxCloseGuard || !utf8.ValidString(message) || strings.ContainsRune(message, 0) {
		return errors.New("close guard must be at most 512 bytes of UTF-8 text")
	}
	d.mu.Lock()
	d.closeGuard = message
	d.mu.Unlock()
	return nil
}

// beforeClose asks before quitting while the renderer has set a close guard (default No), and records the window
// geometry when the window really closes. A dialog failure keeps the window open: the guard protects unsaved
// changes and running device operations. Once a close is accepted, later requests are too, without asking again.
func (d *Desktop) beforeClose(ctx context.Context) (prevent bool) {
	d.mu.RLock()
	guard, closing := d.closeGuard, d.stopQuitting != nil
	d.mu.RUnlock()
	if closing {
		return false
	}
	if guard != "" {
		answer, err := d.dialogs.message(ctx, wruntime.MessageDialogOptions{Type: wruntime.QuestionDialog, Title: closeGuardTitle,
			Message: guard + "\n\nQuit anyway?", DefaultButton: "No"})
		if err != nil {
			log.Printf("close guard dialog: %v", err)
			return true
		}
		if answer != "Yes" {
			return true
		}
	}
	d.saveGeometry(ctx)
	d.keepQuitting(ctx)
	return false
}

// keepQuitting asks Wails to quit again until the shutdown begins. Wails ends its main loop with a single quit
// message, and in two of about 150 test closes that message was lost: the close was accepted and the geometry
// saved, but the main loop kept waiting and the window stayed open (Wails v2.14.0 with WebView2; which of their
// message loops takes the message is not known).
func (d *Desktop) keepQuitting(ctx context.Context) {
	retry, stop := context.WithCancel(context.Background())
	d.mu.Lock()
	d.stopQuitting = stop
	d.mu.Unlock()
	go func() {
		t := time.NewTicker(quitRetryInterval)
		defer t.Stop()
		for {
			select {
			case <-retry.Done():
				return
			case <-t.C:
				log.Print("the window is still open after an accepted close; quitting again")
				d.win.quit(ctx)
			}
		}
	}()
}
