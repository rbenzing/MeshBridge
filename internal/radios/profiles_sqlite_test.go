//go:build ((linux || darwin) && cgo) || (windows && (amd64 || arm64))

package radios

import (
	"bytes"
	"encoding/json"
	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/transport"
	"github.com/rbenzing/meshbridge/internal/vault"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteProfilesMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	p, e := OpenProfiles(path)
	if e != nil {
		t.Fatal(e)
	}
	v := Profile{Name: "heltec", Spec: transport.Spec{Kind: "serial", Address: "COM5", Baud: 115200, Protocol: "meshtastic"}, Auto: true}
	if e = p.Save(v); e != nil {
		t.Fatal(e)
	}
	orig, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	p, e = OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if items := p.List(); len(items) != 1 || items[0] != v {
		t.Fatal(items)
	}
	if other, e := OpenProfilesSQLite(path); e == nil {
		other.Close()
		t.Fatal("second writer allowed")
	}
	if e = p.Delete(v.Name); e != nil {
		t.Fatal(e)
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	p, e = OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if len(p.List()) != 0 {
		t.Fatal("deleted profile resurrected")
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(raw, orig) {
		t.Fatal("legacy changed", e)
	}
	if e = p.Save(v); e != nil {
		t.Fatal(e)
	}
	if e = p.db.Close(); e != nil {
		t.Fatal(e)
	}
	if e = p.Delete(v.Name); e == nil || len(p.List()) != 1 {
		t.Fatal("failed mutation committed")
	}
}

func TestProfileSnapshotToRelational(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	v := Profile{Name: "radio1", Spec: transport.Spec{Kind: "serial", Address: "COM5", Baud: 115200, Protocol: "meshcore"}, Auto: true}
	b, e := json.Marshal([]Profile{v})
	if e != nil {
		t.Fatal(e)
	}
	db, e := storage.Open(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Put(b); e != nil {
		t.Fatal(e)
	}
	db.Close()
	p, e := OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if items := p.List(); len(items) != 1 || items[0] != v {
		t.Fatal(items)
	}
	if e = p.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT id,payload FROM encrypted_profiles`)
		if e != nil {
			return e
		}
		var id string
		var ct string
		if len(rows) != 1 || rows[0].Scan(&id, &ct) != nil || id != p.crypto.id(v.Name) || bytes.Contains([]byte(ct), []byte(v.Spec.Address)) {
			t.Fatal("profile not encrypted")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestEncryptedProfileRelationalMigrationAndTamper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	db, e := storage.OpenDatabase(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Transaction(func(tx *storage.Tx) error {
		if e := tx.Exec(profileSchema); e != nil {
			return e
		}
		if e := tx.Exec(`INSERT INTO device_profiles VALUES(?,?,?,?,?,?)`, "private_radio", "tcp", "private-host.example:4403", int64(115200), "meshtastic", int64(0)); e != nil {
			return e
		}
		return tx.FinishMigration("profiles")
	}); e != nil {
		t.Fatal(e)
	}
	db.Close()
	p, e := OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	if a := p.List(); len(a) != 1 || a[0].Spec.Address != "private-host.example:4403" {
		t.Fatal(a)
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte("private-host.example:4403")) || bytes.Contains(raw, []byte("private_radio")) {
		t.Fatal("migrated profile plaintext in database")
	}
	keyPath := path + ".sqlite3.key"
	key, e := os.ReadFile(keyPath)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(keyPath); e != nil {
		t.Fatal(e)
	}
	if p, e = OpenProfilesSQLite(path); e == nil {
		p.Close()
		t.Fatal("missing key accepted")
	}
	wrong, e := vault.ProtectKey(bytes.Repeat([]byte{7}, 32))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(keyPath, wrong, 0600); e != nil {
		t.Fatal(e)
	}
	if p, e = OpenProfilesSQLite(path); e == nil {
		p.Close()
		t.Fatal("wrong key accepted")
	}
	if e = os.WriteFile(keyPath, key, 0600); e != nil {
		t.Fatal(e)
	}
	p, e = OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = p.db.Transaction(func(tx *storage.Tx) error { return tx.Exec(`UPDATE encrypted_profiles SET payload='AAAA'`) }); e != nil {
		t.Fatal(e)
	}
	p.Close()
	if p, e = OpenProfilesSQLite(path); e == nil {
		p.Close()
		t.Fatal("tampering accepted")
	}
}
func TestEncryptedProfileEmptyKeyVerification(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	p, e := OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	p.Close()
	if e = os.Remove(path + ".sqlite3.key"); e != nil {
		t.Fatal(e)
	}
	if p, e = OpenProfilesSQLite(path); e == nil {
		p.Close()
		t.Fatal("empty store accepted missing key")
	}
}

func TestProfilePortableKeyRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	p, e := OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	v := Profile{Name: "recovery", Spec: transport.Spec{Kind: "serial", Address: "COM9", Baud: 115200, Protocol: "meshcore"}, Auto: true}
	if e = p.Save(v); e != nil {
		t.Fatal(e)
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	kp := path + ".sqlite3.key"
	bundle := path + ".mbkey"
	password := []byte("profile recovery test passphrase")
	if e = vault.ExportRecovery(kp, bundle, "profiles", password); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(kp); e != nil {
		t.Fatal(e)
	}
	if e = vault.RestoreRecovery(kp, bundle, "profiles", password); e != nil {
		t.Fatal(e)
	}
	p, e = OpenProfilesSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	items := p.List()
	if len(items) != 1 || items[0] != v {
		t.Fatal("profile recovery failed", items)
	}
}
