//go:build ((linux || darwin) && cgo) || (windows && (amd64 || arm64))

package chat

import (
	"bytes"
	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/vault"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func plainDatabase(t *testing.T, path string) Record {
	t.Helper()
	db, e := storage.OpenDatabase(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	target, d := sample()
	d.Text = "private payload marker 923489823 ☃"
	now := time.Now().UTC()
	r := Record{ID: "plain", Radio: "r", Target: target, Draft: d, Conversation: "channel:0", Status: "queued", Outgoing: true, Created: now, Updated: now}
	e = db.Transaction(func(tx *storage.Tx) error {
		for _, q := range chatSchema {
			if e := tx.Exec(q); e != nil {
				return e
			}
		}
		if e := saveBinding(tx, r.Radio, target); e != nil {
			return e
		}
		args := append([]any{r.ID, int64(0), r.Radio}, targetArgs(r.Target)...)
		args = append(args, int64(r.To), r.Peer, channelValue(r.Channel), r.Text, r.Conversation, r.Sender, int64(0), int64(1), r.Status, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), int64(0))
		if e := tx.Exec(`INSERT INTO messages(id,ordinal,radio,target_id,destination,peer,channel,text,conversation,sender,radio_timestamp,outgoing,status,created,updated,unread) VALUES(?,?,?,`+targetLookup+`,?,?,?,?,?,?,?,?,?,?,?,?)`, args...); e != nil {
			return e
		}
		return tx.FinishMigration("chat")
	})
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func TestEncryptedRelationalMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	r := plainDatabase(t, path)
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	items, _, _ := s.List("r", "private payload", "", nil, 10, 0)
	if len(items) != 1 || items[0].Text != r.Text {
		t.Fatal("migration/search lost message")
	}
	e = s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query("SELECT payload FROM messages WHERE id=?", s.rows.id("message", r.ID))
		if e != nil {
			return e
		}
		var c string
		if len(rows) != 1 || rows[0].Scan(&c) != nil || c == r.Text {
			t.Fatal("plaintext stored")
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path + ".sqlite3")
	if e != nil || bytes.Contains(raw, []byte(r.Text)) {
		t.Fatal("plaintext present in current database file", e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Begin("r", r.ID, r.Target); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	items, _, _ = s.List("r", "", "", nil, 10, 0)
	if len(items) != 1 || items[0].Text != r.Text || items[0].Status != "send outcome uncertain after restart" {
		t.Fatal("recovery failed", items)
	}
	s.Close()
}
func TestEncryptedHistoryMissingAndWrongKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
	kp := path + ".sqlite3.key"
	original, e := os.ReadFile(kp)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(kp); e != nil {
		t.Fatal(e)
	}
	if s, e = OpenSQLite(path); e == nil {
		s.Close()
		t.Fatal("missing key accepted")
	}
	if _, e = os.Stat(kp); !os.IsNotExist(e) {
		t.Fatal("key silently regenerated")
	}
	wrong, e := vault.ProtectKey(bytes.Repeat([]byte{3}, 32))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(kp, wrong, 0600); e != nil {
		t.Fatal(e)
	}
	if s, e = OpenSQLite(path); e == nil {
		s.Close()
		t.Fatal("wrong key accepted even for empty database")
	}
	if e = os.WriteFile(kp, original, 0600); e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
}
func TestEncryptedHistoryTamper(t *testing.T) {
	for _, q := range []string{`UPDATE messages SET payload='bad'`, `UPDATE messages SET ordinal=42`, `UPDATE messages SET conversation='bad'`, `DELETE FROM messages`, `DELETE FROM radio_bindings`, `UPDATE radio_targets SET payload='bad'`, `UPDATE chat_manifest SET payload='bad'`} {
		t.Run(q, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "messages.json")
			plainDatabase(t, path)
			s, e := OpenSQLite(path)
			if e != nil {
				t.Fatal(e)
			}
			if e = s.db.Transaction(func(tx *storage.Tx) error { return tx.Exec(q) }); e != nil {
				t.Fatal(e)
			}
			s.Close()
			if s, e = OpenSQLite(path); e == nil {
				s.Close()
				t.Fatal("modified record accepted")
			}
		})
	}
}
func TestEncryptedMigrationRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	r := plainDatabase(t, path)
	db, e := storage.OpenDatabase(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Transaction(func(tx *storage.Tx) error { return tx.Exec("CREATE TABLE chat_key_check (conflict TEXT)") }); e != nil {
		t.Fatal(e)
	}
	db.Close()
	if s, e := OpenSQLite(path); e == nil {
		s.Close()
		t.Fatal("migration conflict accepted")
	}
	db, e = storage.OpenDatabase(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	e = db.Transaction(func(tx *storage.Tx) error {
		ok, e := tx.Initialized("chat")
		if e != nil {
			return e
		}
		if !ok {
			t.Fatal("schema switched despite rollback")
		}
		st, e := readChat(tx, nil)
		if e != nil {
			return e
		}
		if len(st.Records) != 1 || st.Records[0].Text != r.Text {
			t.Fatal("plaintext original not preserved")
		}
		return tx.Exec("DROP TABLE chat_key_check")
	})
	db.Close()
	if e != nil {
		t.Fatal(e)
	}
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
}

func TestV1NetworkProofMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	r := plainDatabase(t, path)
	db, e := storage.OpenDatabase(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	var key [32]byte
	var rows rowCrypto
	c, e := loadCipher(path+".sqlite3.key", true, &key, &rows)
	if e != nil {
		t.Fatal(e)
	}
	e = db.Transaction(func(tx *storage.Tx) error {
		if e := saveRecord(tx, 0, r, c); e != nil {
			return e
		}
		if e := installKeyCheck(tx, c); e != nil {
			return e
		}
		for _, q := range []string{"ALTER TABLE messages DROP COLUMN network_proof", "ALTER TABLE radio_bindings DROP COLUMN network_proof", "UPDATE meshbridge_meta SET kind='chat-aead-v1' WHERE id=1"} {
			if e := tx.Exec(q); e != nil {
				return e
			}
		}
		return nil
	})
	db.Close()
	if e != nil {
		t.Fatal(e)
	}
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	if s.NetworkKey() != key {
		t.Fatal("proof key changed")
	}
	items, _, _ := s.List("r", "", "", nil, 10, 0)
	if len(items) != 1 || items[0].ID != r.ID || items[0].Target.Network != "" {
		t.Fatal("legacy message lost or assigned proof")
	}
	target := r.Target
	target.Network = string(bytes.Repeat([]byte{'a'}, 64))
	if e = s.Bind("r", target); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Begin("r", r.ID, target); e == nil {
		t.Fatal("legacy draft released under new proof")
	}
	record, e := s.Queue("r", target, r.Draft)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.Target("r") != target || s.NetworkKey() != key {
		t.Fatal("proof not persisted")
	}
	if _, e = s.Begin("r", record.ID, target); e != nil {
		t.Fatal(e)
	}
}

func TestV2MetadataMigrationAndPortableRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	r := plainDatabase(t, path)
	r.Target.Identity = "private-node-identity-09817822"
	r.Target.Address = "private-serial-address-234987"
	r.Target.Network = string(bytes.Repeat([]byte{'b'}, 64))
	r.Radio = "private-radio-name-789123"
	r.Sender = "private-sender-name-234971"
	r.Conversation = "private-conversation-093781"
	r.Peer = "private-peer-0928173"
	r.Status = "received"
	r.Outgoing = false
	db, e := storage.OpenDatabase(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	var k [32]byte
	var rc rowCrypto
	c, e := loadCipher(path+".sqlite3.key", true, &k, &rc)
	if e != nil {
		t.Fatal(e)
	}
	e = db.Transaction(func(tx *storage.Tx) error {
		if e := tx.Exec("DELETE FROM radio_bindings"); e != nil {
			return e
		}
		if e := saveBinding(tx, r.Radio, r.Target); e != nil {
			return e
		}
		if e := saveRecord(tx, 0, r, c); e != nil {
			return e
		}
		if e := tx.Exec("DELETE FROM radio_targets WHERE id NOT IN (SELECT target_id FROM messages) AND id NOT IN (SELECT target_id FROM radio_bindings)"); e != nil {
			return e
		}
		if e := installKeyCheck(tx, c); e != nil {
			return e
		}
		return tx.Exec("UPDATE meshbridge_meta SET kind='chat-aead-v2' WHERE id=1")
	})
	db.Close()
	if e != nil {
		t.Fatal(e)
	}
	s, e := OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	if s.Target(r.Radio) != r.Target || s.NetworkKey() != k {
		t.Fatal("binding/proof key lost")
	}
	items, _, _ := s.List(r.Radio, "private payload", "", nil, 10, 0)
	if len(items) != 1 || items[0].ID != r.ID || items[0].Sender != r.Sender || items[0].Peer != r.Peer || items[0].Conversation != r.Conversation {
		t.Fatal("metadata lost")
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path + ".sqlite3")
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{r.Target.Identity, r.Target.Address, r.Target.Network, r.Radio, r.Sender, r.Conversation, r.Peer, r.Text} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("plaintext remains: %q", secret)
		}
	}
	kp := path + ".sqlite3.key"
	bundle := path + ".mbkey"
	password := []byte("portable recovery test passphrase")
	if e = vault.ExportRecovery(kp, bundle, "chat", password); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(kp); e != nil {
		t.Fatal(e)
	}
	if e = vault.RestoreRecovery(kp, bundle, "chat", password); e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.NetworkKey() != k || s.Target(r.Radio) != r.Target {
		t.Fatal("restored archive binding mismatch")
	}
	items, _, _ = s.List(r.Radio, "private payload", "", nil, 10, 0)
	if len(items) != 1 || items[0].Text != r.Text {
		t.Fatal("restored message missing")
	}
}
