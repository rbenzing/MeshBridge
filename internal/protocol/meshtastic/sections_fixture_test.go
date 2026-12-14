package meshtastic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestSectionsFixture pins the section and field metadata the desktop field catalog is checked against
// (desktop/frontend/src/config/catalog/meshtastic.test.ts: every editable field has a catalog entry and every entry
// names a field). Regenerate with MESHBRIDGE_UPDATE_FIXTURES=1, then run the frontend tests.
func TestSectionsFixture(t *testing.T) {
	want, e := json.MarshalIndent(Sections(), "", " ")
	if e != nil {
		t.Fatal(e)
	}
	want = append(want, '\n')
	path := filepath.Join("..", "..", "..", "desktop", "frontend", "src", "config", "catalog", "meshtastic-sections.json")
	if os.Getenv("MESHBRIDGE_UPDATE_FIXTURES") == "1" {
		if e = os.WriteFile(path, want, 0o644); e != nil {
			t.Fatal(e)
		}
	}
	got, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date (%v); regenerate with MESHBRIDGE_UPDATE_FIXTURES=1 and run the frontend catalog tests", path, e)
	}
}
