package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/rbenzing/meshbridge/internal/application"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var bundle embed.FS

// Desktop is the only object bound to the renderer. Every exported method is
// callable from the webview; keep the set minimal and validate all inputs.
type Desktop struct {
	bridge      *application.Bridge
	app         *application.Application
	mu          sync.RWMutex
	ctx         context.Context
	startupErr  error
	profilePath string
	title       string
	dialogs     nativeDialogs
	prefs       *preferenceStore
	win         windowOps
	closeGuard  string
	// stopQuitting ends the repeated quit requests; it is set once a close has been accepted.
	stopQuitting context.CancelFunc
	// startGeometry is the window geometry read at launch; positionOnce applies its position once.
	startGeometry *windowGeometry
	positionOnce  sync.Once
}

// Open databases only during a real window startup, never when Wails generates bindings.
func (d *Desktop) startup(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
	a, err := application.Open("", d.profilePath)
	if err == nil {
		var b *application.Bridge
		if b, err = application.NewBridge(a); err == nil {
			d.app, d.bridge = a, b
			return
		}
		_ = a.Close()
	}
	d.startupErr = err
	go d.failStartup(ctx, err)
}

// failStartup makes a startup failure loud: the user sees why, and the process
// exits non-zero (run returns startupErr) instead of showing an unusable window.
func (d *Desktop) failStartup(ctx context.Context, err error) {
	if _, e := d.dialogs.message(ctx, wruntime.MessageDialogOptions{Type: wruntime.ErrorDialog, Title: startupFailedTitle,
		Message: "MeshBridge could not open its databases and will close.\n\n" + err.Error() +
			"\n\nIf another MeshBridge window or the browser host is using the same data, close it and start MeshBridge again."}); e != nil {
		log.Print(e)
	}
	wruntime.Quit(ctx)
}

const startupFailedTitle = "MeshBridge could not start"

func (d *Desktop) startupError() error {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.startupErr
}
func (d *Desktop) shutdown(_ context.Context) {
	d.mu.Lock()
	a := d.app
	d.app = nil
	d.bridge = nil
	d.ctx = nil
	if d.stopQuitting != nil {
		d.stopQuitting()
	}
	d.mu.Unlock()
	if a != nil {
		if err := a.Close(); err != nil {
			log.Print(err)
		}
	}
}
func (d *Desktop) Request(route, radio, body string) (string, error) {
	d.mu.RLock()
	b, err := d.bridge, d.startupErr
	d.mu.RUnlock()
	if err != nil {
		return "", err
	}
	if b == nil {
		return "", errors.New("desktop application not ready")
	}
	return b.Request(route, radio, body)
}

// window returns the live Wails context needed by native dialogs and window calls.
func (d *Desktop) window() (context.Context, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.ctx == nil {
		return nil, errors.New("window not ready")
	}
	return d.ctx, nil
}

// maps routes /maps/ (offline map tiles and styles) on the Wails asset server
// to the application's map handler, unchanged (no StripPrefix: the handler
// expects the full path). Every other request goes to the embedded assets.
func (d *Desktop) maps(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/maps/") {
			next.ServeHTTP(w, r)
			return
		}
		d.mu.RLock()
		a := d.app
		d.mu.RUnlock()
		if a == nil {
			http.Error(w, "map packages unavailable", http.StatusServiceUnavailable)
			return
		}
		a.MapHandler().ServeHTTP(w, r)
	})
}

func run() error {
	assets, err := fs.Sub(bundle, "frontend/dist")
	if err != nil {
		return err
	}
	d := &Desktop{dialogs: systemDialogs(), win: wailsWindow{}}
	defer d.shutdown(context.Background())
	opts := &options.App{Title: "MeshBridge " + application.Version, AssetServer: &assetserver.Options{Assets: assets, Middleware: d.maps}, OnStartup: d.startup, OnDomReady: d.domReady, OnBeforeClose: d.beforeClose, OnShutdown: d.shutdown, Bind: []interface{}{d}}
	finish, err := configureNativeSmoke(d, opts)
	if err != nil {
		return err
	}
	d.title = opts.Title
	// Preferences sit beside the profile database (known only after the smoke build may have isolated it). If
	// they cannot be located or read, the window opens with the defaults and the reason is logged.
	var stored storedPreferences
	if path, err := preferencesPath(d.profilePath); err != nil {
		log.Printf("desktop preferences unavailable: %v", err)
	} else {
		d.prefs = &preferenceStore{path: path}
		if stored, err = d.prefs.read(); err != nil {
			log.Print(err)
		}
	}
	d.startGeometry = stored.Window
	windowOptions(opts, stored)
	runErr := wails.Run(opts)
	d.shutdown(context.Background())
	return errors.Join(runErr, d.startupError(), finish())
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
