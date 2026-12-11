package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/rbenzing/meshbridge/internal/application"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// nativeDialogs is the single seam between renderer-triggered prompts and the
// operating system. Production always uses the Wails/Win32 dialogs; only the
// tag-gated native smoke build substitutes a scripted implementation.
type nativeDialogs struct {
	save    func(context.Context, wruntime.SaveDialogOptions) (string, error)
	open    func(context.Context, wruntime.OpenDialogOptions) (string, error)
	message func(context.Context, wruntime.MessageDialogOptions) (string, error)
}

func systemDialogs() nativeDialogs {
	return nativeDialogs{save: wruntime.SaveFileDialog, open: wruntime.OpenFileDialog, message: wruntime.MessageDialog}
}

const (
	maxBackupFile     = 64 << 10
	maxConfirmMessage = 2048
)

// Export only writes a new file selected through a native save dialog. The
// renderer cannot specify a destination path or overwrite a file silently.
// It returns false when the user cancels the dialog.
func (d *Desktop) Export(kind, contents string) (bool, error) {
	filename, pattern, err := exportFormat(kind, contents)
	if err != nil {
		return false, err
	}
	ctx, err := d.window()
	if err != nil {
		return false, err
	}
	path, err := d.dialogs.save(ctx, wruntime.SaveDialogOptions{Title: "Export MeshBridge data", DefaultFilename: filename, Filters: []wruntime.FileFilter{{DisplayName: "MeshBridge export (" + pattern + ")", Pattern: pattern}}})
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

// exportFormat adds the MeshCore advert card (a hex string, public data that may
// include coordinates) to the core export kinds. The browser host downloads the
// same text. TODO(core): move this kind into application.ExportFormat.
func exportFormat(kind, contents string) (filename, pattern string, err error) {
	// Observation exports (0.7): the server renders the file; the location opt-in is decided before this point.
	if ext, ok := observeExports[kind]; ok {
		if contents == "" || len(contents) > application.MaxExportSize || !utf8.ValidString(contents) {
			return "", "", errors.New("observation export must be non-empty UTF-8 text within the export size limit")
		}
		return "meshbridge-observations." + ext, "*." + ext, nil
	}
	if kind != "meshcore-advert" {
		return application.ExportFormat(kind, contents)
	}
	text := strings.TrimSpace(contents)
	if text == "" || len(text) > 4096 || strings.Trim(text, "0123456789abcdefABCDEF") != "" {
		return "", "", errors.New("advert card must be hexadecimal text")
	}
	return "meshcore-advert.txt", "*.txt", nil
}

var observeExports = map[string]string{"observe-geojson": "geojson", "observe-kml": "kml", "observe-csv": "csv"}

const mapImportTitle = "Import an offline map package"

// ImportMapPackage asks the user for an offline map package (PMTiles) with a
// native open dialog and stores a validated copy; the chosen file is never
// modified. The renderer never sees or chooses a path. It returns the stored
// package's name, or "" when the user cancels. A rejected file returns the map
// store's error unchanged, so the user sees why it was refused.
func (d *Desktop) ImportMapPackage() (string, error) {
	ctx, err := d.window()
	if err != nil {
		return "", err
	}
	d.mu.RLock()
	a, err := d.app, d.startupErr
	d.mu.RUnlock()
	if err != nil {
		return "", err
	}
	if a == nil {
		return "", errors.New("desktop application not ready")
	}
	path, err := d.dialogs.open(ctx, wruntime.OpenDialogOptions{Title: mapImportTitle, Filters: []wruntime.FileFilter{{DisplayName: "PMTiles map package (*.pmtiles)", Pattern: "*.pmtiles"}}})
	if err != nil || path == "" {
		return "", err
	}
	p, err := a.ImportMapPackage(path, "")
	if err != nil {
		return "", err
	}
	return p.Name, nil
}

// OpenBackup asks the user for an encrypted settings backup with a native open
// dialog and returns only its opaque bundle. The renderer never sees or chooses
// a filesystem path. An empty result means the user cancelled.
func (d *Desktop) OpenBackup() (string, error) {
	ctx, err := d.window()
	if err != nil {
		return "", err
	}
	path, err := d.dialogs.open(ctx, wruntime.OpenDialogOptions{Title: "Open encrypted MeshBridge settings backup", Filters: []wruntime.FileFilter{{DisplayName: "MeshBridge settings backup (*.json)", Pattern: "*.json"}}})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	return readBackupBundle(path)
}

// readBackupBundle accepts exactly the file shape written by the backup export:
// a JSON object whose only member is a non-empty "bundle" string, at most 64 KiB.
func readBackupBundle(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open backup: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("open backup: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("select a regular backup file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBackupFile+1))
	if err != nil {
		return "", fmt.Errorf("read backup: %w", err)
	}
	if len(data) > maxBackupFile {
		return "", errors.New("backup file exceeds 64 KiB")
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil || len(fields) != 1 {
		return "", errors.New("invalid backup file")
	}
	var bundle string
	if raw, ok := fields["bundle"]; !ok || json.Unmarshal(raw, &bundle) != nil || bundle == "" {
		return "", errors.New("invalid backup file")
	}
	return bundle, nil
}

// Confirm shows a native Yes/No prompt (default No) and reports whether the
// user chose Yes. The message is rendered by Windows as plain text.
func (d *Desktop) Confirm(message string) (bool, error) {
	if message == "" || len(message) > maxConfirmMessage || !utf8.ValidString(message) {
		return false, errors.New("invalid confirmation message")
	}
	ctx, err := d.window()
	if err != nil {
		return false, err
	}
	answer, err := d.dialogs.message(ctx, wruntime.MessageDialogOptions{Type: wruntime.QuestionDialog, Title: "MeshBridge: confirm", Message: message, DefaultButton: "No"})
	if err != nil {
		return false, err
	}
	return answer == "Yes", nil
}

// SetUnreadTitle mirrors the browser host's unread count in the native title bar.
func (d *Desktop) SetUnreadTitle(total int) error {
	if total < 0 {
		return errors.New("invalid unread total")
	}
	ctx, err := d.window()
	if err != nil {
		return err
	}
	wruntime.WindowSetTitle(ctx, unreadTitle(d.title, total))
	return nil
}

func unreadTitle(base string, total int) string {
	if total == 0 {
		return base
	}
	return fmt.Sprintf("%s · %d unread", base, total)
}
