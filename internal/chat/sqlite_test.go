//go:build ((linux || darwin) && cgo) || (windows && (amd64 || arm64))

package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/storage"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSQLiteMigrationAndOutboxRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	target, d := sample()
	if e = s.Bind("r", target); e != nil {
		t.Fatal(e)
	}
	r, e := s.Queue("r", target, d)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Begin("r", r.ID, target); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	orig, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if old, e := Open(path); e == nil {
		old.Close()
		t.Fatal("legacy writer allowed")
	}
	if other, e := OpenSQLite(path); e == nil {
		other.Close()
		t.Fatal("second writer allowed")
	}
	records, _, _ := s.List("r", "", "", nil, 10, 0)
	if len(records) != 1 || !strings.Contains(records[0].Status, "uncertain") {
		t.Fatal(records)
	}
	if _, e = s.Begin("r", r.ID, target); e == nil {
		t.Fatal("ambiguous send replayed")
	}
	if e = s.Delete("r", r.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Queue("r", target, d); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(raw, orig) {
		t.Fatal("legacy changed", e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	records, _, _ = s.List("r", "", "", nil, 10, 0)
	if len(records) != 1 || records[0].ID == r.ID || records[0].Status != "queued" {
		t.Fatal("migration replay or queue lost", records)
	}
}
func TestSQLiteCorruptLegacyFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	if e := os.WriteFile(path, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if s, e := OpenSQLite(path); e == nil {
		s.Close()
		t.Fatal("corrupt history imported")
	}
	if _, e := os.Stat(path + ".lock"); !os.IsNotExist(e) {
		t.Fatal("lock leaked", e)
	}
	if e := os.WriteFile(path, []byte(`{"version":1,"targets":{},"records":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
}
func TestSQLiteFailedWriteKeepsMemory(t *testing.T) {
	s, e := OpenSQLite(filepath.Join(t.TempDir(), "messages.json"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	target, d := sample()
	if e = s.Bind("r", target); e != nil {
		t.Fatal(e)
	}
	if e = s.db.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Queue("r", target, d); e == nil {
		t.Fatal("write failure ignored")
	}
	records, _, _ := s.List("r", "", "", nil, 10, 0)
	if len(records) != 0 {
		t.Fatal("uncommitted mutation")
	}
}

func TestSnapshotToRelationalMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	target, d := sample()
	d.Text = "O'Brien \u2603; DROP TABLE messages; --"
	now := time.Now().UTC().Truncate(time.Microsecond)
	old := State{Version: 1, Targets: map[string]Target{"r": target}, Records: []Record{
		{ID: "first", Radio: "r", Target: target, Draft: d, Conversation: "channel:0", Sender: "!feed", RadioTimestamp: 4294967295, Created: now, Updated: now, Unread: true, Status: "received"},
		{ID: "second", Radio: "r", Target: target, Draft: d, Conversation: "channel:0", Created: now, Updated: now, Outgoing: true, Status: "dispatching"},
	}}
	b, e := json.Marshal(old)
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
	// Snapshot is authoritative even when a stale or invalid legacy JSON file exists.
	if e = os.WriteFile(path, []byte("stale"), 0600); e != nil {
		t.Fatal(e)
	}
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	items, _, u := s.List("r", "", "", nil, 10, 0)
	if len(items) != 2 || u != 1 || !reflect.DeepEqual(items[1], old.Records[0]) || !strings.Contains(items[0].Status, "uncertain") {
		t.Fatal(items, u)
	}
	if e = s.db.Transaction(func(tx *storage.Tx) error {
		for _, table := range []string{"messages", "radio_targets", "radio_bindings"} {
			rows, e := tx.Query("SELECT count(*) FROM " + table)
			if e != nil {
				return e
			}
			var n int
			if e = rows[0].Scan(&n); e != nil {
				return e
			}
			want := 1
			if table == "messages" {
				want = 2
			}
			if n != want {
				return fmt.Errorf("%s: %d", table, n)
			}
		}
		if _, found, e := tx.LegacySnapshot(); found || e != nil {
			return fmt.Errorf("snapshot not retired: %v", e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	// A radio can change its current identity without rewriting historical identity.
	changed := target
	changed.Identity = "new-id"
	if e = s.Bind("r", changed); e != nil {
		t.Fatal(e)
	}
	if e = s.MarkRead("r", []string{"first"}); e != nil {
		t.Fatal(e)
	}
	if e = s.Delete("r", "second"); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	items, _, u = s.List("r", "", "", nil, 10, 0)
	if len(items) != 1 || u != 0 || items[0].Target != target || s.Target("r") != changed || items[0].Text != d.Text {
		t.Fatal(items, u)
	}
}

func TestRelationalMigrationRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	db, e := storage.Open(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	raw := []byte(`{"version":1,"targets":{},"records":[]}`)
	if e = db.Put(raw); e != nil {
		t.Fatal(e)
	}
	// A conflicting table late in the migration forces all earlier DDL to roll back.
	if e = db.Transaction(func(tx *storage.Tx) error { return tx.Exec(`CREATE TABLE message_tombstones (unexpected TEXT)`) }); e != nil {
		t.Fatal(e)
	}
	db.Close()
	if s, e := OpenSQLite(path); e == nil {
		s.Close()
		t.Fatal("migration conflict ignored")
	}
	db, e = storage.Open(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	got, found, e := db.Get()
	if e != nil || !found || !bytes.Equal(raw, got) {
		t.Fatal("snapshot lost", e)
	}
	if e = db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT name FROM sqlite_master WHERE name IN ('radio_targets','messages','meshbridge_meta')`)
		if e != nil {
			return e
		}
		if len(rows) != 0 {
			return fmt.Errorf("partial schema: %v", rows)
		}
		return tx.Exec(`DROP TABLE message_tombstones`)
	}); e != nil {
		t.Fatal(e)
	}
	db.Close()
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
}

func TestRelationalWriteRollback(t *testing.T) {
	s, e := OpenSQLite(filepath.Join(t.TempDir(), "history.json"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	target, d := sample()
	if e = s.Bind("r", target); e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"a", "b"} {
		if e = s.Observe(Record{ID: id, Radio: "r", Target: target, Draft: d, Status: "received"}); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.db.Transaction(func(tx *storage.Tx) error {
		return tx.Exec(`CREATE TRIGGER reject_read BEFORE INSERT ON messages WHEN NEW.id='` + s.rows.id("message", "b") + `' BEGIN SELECT RAISE(ABORT,'test'); END`)
	}); e != nil {
		t.Fatal(e)
	}
	if e = s.MarkRead("r", []string{"a", "b"}); e == nil {
		t.Fatal("transaction accepted")
	}
	_, _, u := s.List("r", "", "", nil, 10, 0)
	if u != 2 {
		t.Fatal("memory changed")
	}
	if e = s.db.Transaction(func(tx *storage.Tx) error {
		st, e := s.rows.read(tx)
		if e != nil {
			return e
		}
		n := 0
		for _, r := range st.Records {
			if r.Unread {
				n++
			}
		}
		if n != 2 {
			return fmt.Errorf("database partially changed: %d", n)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
