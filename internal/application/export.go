package application

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

const MaxExportSize = 8 * 1024 * 1024

// ExportFormat validates the data category before displaying a save dialog.
func ExportFormat(kind, contents string) (filename, pattern string, err error) {
	if len(contents) > MaxExportSize {
		return "", "", errors.New("export exceeds 8 MiB")
	}
	switch kind {
	case "console":
		return "meshbridge-console.txt", "*.txt", nil
	case "settings-backup":
		return "meshbridge-local-settings.json", "*.json", nil
	case "settings":
		return "meshbridge-settings-report.json", "*.json", nil
	case "history":
		return "meshbridge-history.json", "*.json", nil
	case "audit-json":
		return "meshbridge-audit.json", "*.json", nil
	case "audit-csv":
		return "meshbridge-audit.csv", "*.csv", nil
	case "meshcore-identity":
		// The sealed key from meshcore/identity/export (base64 text); it opens
		// only with the passphrase it was sealed with.
		text := strings.TrimSpace(contents)
		if b, err := base64.StdEncoding.Strict().DecodeString(text); err != nil || len(b) == 0 || len(text) > 4096 {
			return "", "", errors.New("identity key export must be the sealed key from MeshBridge")
		}
		return "meshcore-identity.mbid", "*.mbid", nil
	default:
		return "", "", errors.New("unsupported export type")
	}
}

// WriteNewExport writes only to a previously nonexistent, user-selected path.
// The caller must obtain the path from a native dialog, not from the renderer.
func WriteNewExport(path, contents string) error {
	if path == "" {
		return errors.New("missing export path")
	}
	if len(contents) > MaxExportSize {
		return errors.New("export exceeds 8 MiB")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("choose a new export file: %w", err)
	}
	if _, err = f.WriteString(contents); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		err = errors.Join(err, os.Remove(path))
	}
	return err
}
