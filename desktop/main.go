package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"os"
	"sync"

	"github.com/rbenzing/meshbridge/internal/application"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var bundle embed.FS

type Desktop struct {
	bridge      *application.Bridge
	app         *application.Application
	mu          sync.RWMutex
	ctx         context.Context
	startupErr  error
	profilePath string
}

// Open databases only during a real window startup, never when Wails generates bindings.
func (d *Desktop) startup(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
	a, err := application.Open("", d.profilePath)
	if err != nil {
		d.startupErr = err
		return
	}
	b, err := application.NewBridge(a)
	if err != nil {
		_ = a.Close()
		d.startupErr = err
		return
	}
	d.app, d.bridge = a, b
}
func (d *Desktop) shutdown(_ context.Context) {
	d.mu.Lock()
	a := d.app
	d.app = nil
	d.bridge = nil
	d.ctx = nil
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

// Export only writes a new file selected through a native save dialog. The
// renderer cannot specify a destination path or overwrite a file silently.
func (d *Desktop) Export(kind, contents string) (bool, error) {
	filename, pattern, err := application.ExportFormat(kind, contents)
	if err != nil {
		return false, err
	}
	d.mu.RLock()
	ctx := d.ctx
	d.mu.RUnlock()
	if ctx == nil {
		return false, errors.New("window not ready")
	}
	path, err := wruntime.SaveFileDialog(ctx, wruntime.SaveDialogOptions{Title: "Export MeshBridge data", DefaultFilename: filename, Filters: []wruntime.FileFilter{{DisplayName: "MeshBridge export", Pattern: pattern}}})
	if err != nil {
		return false, err
	}
	if path == "" {
		return false, nil
	}
	if err = application.WriteNewExport(path, contents); err != nil {
		return false, err
	}
	return true, nil
}
func run() error {
	assets, err := fs.Sub(bundle, "frontend/dist")
	if err != nil {
		return err
	}
	d := &Desktop{}
	defer d.shutdown(context.Background())
	opts := &options.App{Title: "MeshBridge " + application.Version, Width: 1200, Height: 850, MinWidth: 800, MinHeight: 600, AssetServer: &assetserver.Options{Assets: assets}, OnStartup: d.startup, OnShutdown: d.shutdown, Bind: []interface{}{d}}
	finish, err := configureNativeSmoke(d, opts)
	if err != nil {
		return err
	}
	runErr := wails.Run(opts)
	d.shutdown(context.Background())
	return errors.Join(runErr, finish())
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
