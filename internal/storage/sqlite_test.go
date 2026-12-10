//go:build ((linux || darwin) && cgo) || (windows && (amd64 || arm64))

package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteTransactionAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mesh ü.sqlite3")
	d, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if _, found, e := d.Get(); found || e != nil {
		t.Fatalf("new database: %v %v", found, e)
	}
	payload := []byte{0, 1, 2, 0, 255, 5}
	if e = d.Put(payload); e != nil {
		t.Fatal(e)
	}
	if e = d.n.exec(`CREATE TRIGGER reject_write BEFORE INSERT ON meshbridge_snapshot BEGIN SELECT RAISE(ABORT,'test failure'); END`); e != nil {
		t.Fatal(e)
	}
	if e = d.Put([]byte("should not commit")); e == nil {
		t.Fatal("failed write accepted")
	}
	if e = d.n.exec(`DROP TRIGGER reject_write`); e != nil {
		t.Fatal(e)
	}
	if e = d.Put(nil); e == nil {
		t.Fatal("empty payload accepted")
	}
	if e = d.Close(); e != nil {
		t.Fatal(e)
	}
	if _, _, e = d.Get(); e == nil {
		t.Fatal("closed database read succeeded")
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.HasPrefix(raw, []byte("SQLite format 3\x00")) {
		t.Fatalf("not SQLite: %v", e)
	}
	d, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	got, found, e := d.Get()
	if !found || e != nil || !bytes.Equal(got, payload) {
		t.Fatalf("rollback/restart: %v %v %v", got, found, e)
	}
	if e = d.Put([]byte("replacement")); e != nil {
		t.Fatal(e)
	}
	got, found, e = d.Get()
	if !found || e != nil || string(got) != "replacement" {
		t.Fatal("replacement failed", e)
	}
}
func TestCorruptFileNotReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	raw := []byte("not a SQLite database")
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if d, e := Open(path); e == nil {
		d.Close()
		t.Fatal("corrupt database accepted")
	}
	got, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(got, raw) {
		t.Fatal("corrupt file overwritten", e)
	}
}

func TestRelationalSchemaGuardAndBoundValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "typed.sqlite3")
	d, e := OpenDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if e = d.Transaction(func(tx *Tx) error {
		if e := tx.Exec(`CREATE TABLE example (v TEXT, n INTEGER, k INTEGER)`); e != nil {
			return e
		}
		if e := tx.Exec(`INSERT INTO example VALUES(?,?,?)`, "quoted ' ü\x00tail", int64(4294967295), nil); e != nil {
			return e
		}
		return tx.FinishMigration("example")
	}); e != nil {
		t.Fatal(e)
	}
	if e = d.Transaction(func(tx *Tx) error {
		if ready, e := tx.Initialized("wrong"); ready || e == nil {
			return errors.New("accepted wrong schema")
		}
		if ready, e := tx.Initialized("example"); !ready || e != nil {
			return errors.New("missing schema")
		}
		rows, e := tx.Query(`SELECT v,n,k FROM example`)
		if e != nil {
			return e
		}
		var v string
		var n uint32
		var k *byte
		if e = rows[0].Scan(&v, &n, &k); e != nil {
			return e
		}
		if v != "quoted ' ü\x00tail" || n != 4294967295 || k != nil {
			return errors.New("bound value mismatch")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if old, e := Open(path); e == nil {
		old.Close()
		t.Fatal("legacy snapshot API accepted relational schema")
	}
	// Simulate a pre-0.6.3 binary having recreated its snapshot table.
	if e = d.Transaction(func(tx *Tx) error { return tx.Exec(schema) }); e != nil {
		t.Fatal(e)
	}
	if e = d.Transaction(func(tx *Tx) error { _, e := tx.Initialized("example"); return e }); e == nil {
		t.Fatal("downgrade not detected")
	}
}

// A database written by a newer MeshBridge schema must not be opened (and
// possibly corrupted) by this binary; the newer data stays untouched.
func TestNewerSchemaVersionFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newer.sqlite3")
	d, e := OpenDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	e = d.Transaction(func(tx *Tx) error {
		if e := tx.Exec(`CREATE TABLE example (v TEXT)`); e != nil {
			return e
		}
		if e := tx.FinishMigration("example"); e != nil {
			return e
		}
		// A future release would carry its own meta definition and version.
		if e := tx.Exec(`DROP TABLE meshbridge_meta`); e != nil {
			return e
		}
		if e := tx.Exec(`CREATE TABLE meshbridge_meta(id INTEGER PRIMARY KEY CHECK(id=1),kind TEXT NOT NULL,version INTEGER NOT NULL)`); e != nil {
			return e
		}
		return tx.Exec(`INSERT INTO meshbridge_meta VALUES(1,'example',2)`)
	})
	d.Close()
	if e != nil {
		t.Fatal(e)
	}
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	d, e = OpenDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	e = d.Transaction(func(tx *Tx) error { _, e := tx.Initialized("example"); return e })
	d.Close()
	if e == nil {
		t.Fatal("newer schema version accepted")
	}
	after, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("rejected newer database was modified", e)
	}
}
