package application

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/observe"
	"github.com/rbenzing/meshbridge/internal/vault"
)

// Every key file the application creates must be in the registry, and the
// registry must name every recovery purpose once, so a new encrypted store
// cannot be left out of key backup.
func TestKeyRegistryCoversEveryStore(t *testing.T) {
	d := t.TempDir()
	hp, pp := filepath.Join(d, "messages.json"), filepath.Join(d, "profiles.json")
	a, err := Open(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := KeyFiles(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	var purposes []string
	for _, f := range files {
		registered[filepath.Clean(f.Path)] = true
		purposes = append(purposes, f.Purpose)
		if _, e := os.Stat(f.Path); e != nil {
			t.Fatalf("%s key %s not created by Open: %v", f.Purpose, f.Path, e)
		}
	}
	want := vault.Purposes()
	sort.Strings(purposes)
	sort.Strings(want)
	if strings.Join(purposes, ",") != strings.Join(want, ",") {
		t.Fatalf("registry purposes %v, vault purposes %v", purposes, want)
	}
	e := filepath.WalkDir(d, func(path string, de os.DirEntry, err error) error {
		if err == nil && !de.IsDir() && strings.HasSuffix(path, ".key") && !registered[filepath.Clean(path)] {
			t.Errorf("key file %s is not in the recovery registry", path)
		}
		return err
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = KeyFileFor("maps", hp, pp); e == nil {
		t.Fatal("unknown purpose accepted")
	}
}

// Export the observations key, lose it, restore it, and read the history.
func TestObservationKeyRecoveryRoundTrip(t *testing.T) {
	d := t.TempDir()
	hp, pp := filepath.Join(d, "messages.json"), filepath.Join(d, "profiles.json")
	a, err := Open(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	a.observations.Ingest(observe.Batch{Radio: "default", Firmware: "meshtastic", Received: at,
		Nodes:     []observe.NodeObs{{Node: "!0000abcd", Name: "Recovered", Heard: at}},
		Positions: []observe.PositionObs{{Node: "!0000abcd", Position: observe.Position{Lat: 12.5, Lon: -45.25, ObservedAt: at, Source: observe.SourceSelfReport}}}})
	a.observations.Flush()
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	key, err := KeyFileFor("observations", hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "observations.mbkey")
	pass := []byte("correct horse battery staple 42")
	if err = vault.ExportRecovery(key, bundle, "observations", pass); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(key)
	if err = os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(hp, pp); err == nil {
		t.Fatal("opened without the observations key")
	}
	if _, e := os.Stat(key); !os.IsNotExist(e) {
		t.Fatal("a replacement key was created for an existing database")
	}
	if err = vault.RestoreRecovery(key, bundle, "observations", []byte("wrong passphrase, long enough")); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
	if err = vault.RestoreRecovery(key, bundle, "chat", pass); err == nil {
		t.Fatal("bundle restored under the wrong purpose")
	}
	if _, e := os.Stat(key); !os.IsNotExist(e) {
		t.Fatal("failed restore left a key file")
	}
	if err = vault.RestoreRecovery(key, bundle, "observations", pass); err != nil {
		t.Fatal(err)
	}
	a, err = Open(hp, pp)
	if err != nil {
		t.Fatal("restored key rejected:", err)
	}
	defer a.Close()
	n, err := a.observations.Nodes("default", "", 0)
	if err != nil || len(n) != 1 || n[0].Name != "Recovered" || n[0].Position == nil || n[0].Position.Lon != -45.25 {
		t.Fatal("history not readable after restore:", n, err)
	}
	t.Logf("restored key file differs from original bytes: %v (DPAPI re-wraps the same key)", string(original) != func() string { b, _ := os.ReadFile(key); return string(b) }())
}
