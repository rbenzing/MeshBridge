package application

import (
	"errors"
	"fmt"
	"os"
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
