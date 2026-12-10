package chat

import (
	"crypto/cipher"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
)

// A target is immutable, shared by historical messages and current radio bindings.
var chatSchema = []string{
	`CREATE TABLE radio_targets (id INTEGER PRIMARY KEY, protocol TEXT NOT NULL CHECK(protocol IN ('meshtastic','meshcore')), identity TEXT NOT NULL CHECK(length(identity)>0), kind TEXT NOT NULL CHECK(length(kind)>0), address TEXT NOT NULL, UNIQUE(protocol,identity,kind,address))`,
	`CREATE TABLE radio_bindings (radio TEXT PRIMARY KEY NOT NULL CHECK(length(radio)>0), target_id INTEGER NOT NULL REFERENCES radio_targets(id), network_proof TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE messages (id TEXT PRIMARY KEY NOT NULL CHECK(length(id)>0), ordinal INTEGER NOT NULL CHECK(ordinal>=0), radio TEXT NOT NULL CHECK(length(radio)>0), target_id INTEGER NOT NULL REFERENCES radio_targets(id), destination INTEGER NOT NULL CHECK(destination BETWEEN 0 AND 4294967295), peer TEXT NOT NULL, channel INTEGER CHECK(channel BETWEEN 0 AND 255), text TEXT NOT NULL, conversation TEXT NOT NULL, sender TEXT NOT NULL, radio_timestamp INTEGER NOT NULL CHECK(radio_timestamp BETWEEN 0 AND 4294967295), outgoing INTEGER NOT NULL CHECK(outgoing IN (0,1)), status TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL, unread INTEGER NOT NULL CHECK(unread IN (0,1)), network_proof TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX messages_radio_order ON messages(radio,ordinal)`,
	`CREATE INDEX messages_conversation ON messages(radio,conversation,ordinal)`,
	`CREATE INDEX messages_target ON messages(target_id)`,
	`CREATE INDEX bindings_target ON radio_bindings(target_id)`,
	`CREATE TABLE message_tombstones (id TEXT PRIMARY KEY NOT NULL CHECK(length(id)>0))`,
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
func channelValue(v *byte) any {
	if v == nil {
		return nil
	}
	return int64(*v)
}
func targetArgs(t Target) []any { return []any{t.Protocol, t.Identity, t.Kind, t.Address} }

const targetLookup = `(SELECT id FROM radio_targets WHERE protocol=? AND identity=? AND kind=? AND address=?)`

func ensureTarget(tx *storage.Tx, t Target) error {
	return tx.Exec(`INSERT OR IGNORE INTO radio_targets(protocol,identity,kind,address) VALUES(?,?,?,?)`, targetArgs(t)...)
}
func saveBinding(tx *storage.Tx, radio string, t Target) error {
	if e := ensureTarget(tx, t); e != nil {
		return e
	}
	return tx.Exec(`INSERT OR REPLACE INTO radio_bindings(radio,target_id,network_proof) VALUES(?,`+targetLookup+`,?)`, append(append([]any{radio}, targetArgs(t)...), t.Network)...)
}
func saveRecord(tx *storage.Tx, i int, r Record, c cipher.AEAD) error {
	if e := ensureTarget(tx, r.Target); e != nil {
		return e
	}
	aad, e := recordAAD(r)
	if e != nil {
		return e
	}
	ciphertext, e := seal(c, r.Text, aad)
	if e != nil {
		return e
	}
	args := append([]any{r.ID, int64(i), r.Radio}, targetArgs(r.Target)...)
	args = append(args, int64(r.To), r.Peer, channelValue(r.Channel), ciphertext, r.Conversation, r.Sender, int64(r.RadioTimestamp), boolInt(r.Outgoing), r.Status, r.Created.Format(time.RFC3339Nano), r.Updated.Format(time.RFC3339Nano), boolInt(r.Unread), r.Target.Network)
	return tx.Exec(`INSERT OR REPLACE INTO messages(id,ordinal,radio,target_id,destination,peer,channel,text,conversation,sender,radio_timestamp,outgoing,status,created,updated,unread,network_proof) VALUES(?,?,?,`+targetLookup+`,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
}

// Apply only changed rows. Deletions may shift ordinal values but ordinary chat
// appends/status updates do not rewrite the entire history.
func writeChat(tx *storage.Tx, old, next State, c cipher.AEAD) error {
	for k := range old.Targets {
		if _, ok := next.Targets[k]; !ok {
			if e := tx.Exec(`DELETE FROM radio_bindings WHERE radio=?`, k); e != nil {
				return e
			}
		}
	}
	for k, t := range next.Targets {
		if old.Targets[k] != t {
			if e := saveBinding(tx, k, t); e != nil {
				return e
			}
		}
	}
	idx := make(map[string]int, len(old.Records))
	for i, r := range old.Records {
		idx[r.ID] = i
	}
	for i, r := range next.Records {
		j, ok := idx[r.ID]
		delete(idx, r.ID)
		if !ok || i != j || !reflect.DeepEqual(old.Records[j], r) {
			if e := saveRecord(tx, i, r, c); e != nil {
				return e
			}
		}
	}
	for k := range idx {
		if e := tx.Exec(`DELETE FROM messages WHERE id=?`, k); e != nil {
			return e
		}
	}
	for k, v := range next.Deleted {
		if v && !old.Deleted[k] {
			if e := tx.Exec(`INSERT INTO message_tombstones(id) VALUES(?)`, k); e != nil {
				return e
			}
		}
	}
	for k, v := range old.Deleted {
		if v && !next.Deleted[k] {
			if e := tx.Exec(`DELETE FROM message_tombstones WHERE id=?`, k); e != nil {
				return e
			}
		}
	}
	return tx.Exec(`DELETE FROM radio_targets WHERE NOT EXISTS (SELECT 1 FROM radio_bindings WHERE target_id=radio_targets.id) AND NOT EXISTS (SELECT 1 FROM messages WHERE target_id=radio_targets.id)`)
}
func readChat(tx *storage.Tx, c cipher.AEAD) (State, error) {
	s := State{Version: 1, Targets: map[string]Target{}, Records: []Record{}, Deleted: map[string]bool{}}
	// A missing referenced identity must fail rather than silently losing history in a join.
	fk, e := tx.Query(`PRAGMA foreign_key_check`)
	if e != nil {
		return s, e
	}
	if len(fk) > 0 {
		return s, errors.New("history foreign key violation")
	}
	rows, e := tx.Query(`SELECT b.radio,t.protocol,t.identity,t.kind,t.address,b.network_proof FROM radio_bindings b JOIN radio_targets t ON t.id=b.target_id`)
	if e != nil {
		return s, e
	}
	if len(rows) > 256 {
		return s, errors.New("history radio limit")
	}
	for _, row := range rows {
		var k string
		var t Target
		if e = row.Scan(&k, &t.Protocol, &t.Identity, &t.Kind, &t.Address, &t.Network); e != nil {
			return s, e
		}
		s.Targets[k] = t
	}
	rows, e = tx.Query(`SELECT m.id,m.ordinal,m.radio,t.protocol,t.identity,t.kind,t.address,m.destination,m.peer,m.channel,m.text,m.conversation,m.sender,m.radio_timestamp,m.outgoing,m.status,m.created,m.updated,m.unread,m.network_proof FROM messages m JOIN radio_targets t ON t.id=m.target_id ORDER BY m.ordinal`)
	if e != nil {
		return s, e
	}
	if len(rows) > maxRecords {
		return s, errors.New("history record limit")
	}
	for i, row := range rows {
		var r Record
		var ordinal int
		var created, updated string
		if e = row.Scan(&r.ID, &ordinal, &r.Radio, &r.Target.Protocol, &r.Target.Identity, &r.Target.Kind, &r.Target.Address, &r.To, &r.Peer, &r.Channel, &r.Text, &r.Conversation, &r.Sender, &r.RadioTimestamp, &r.Outgoing, &r.Status, &created, &updated, &r.Unread, &r.Target.Network); e != nil {
			return s, e
		}
		if ordinal != i {
			return s, errors.New("invalid message order")
		}
		if r.Created, e = time.Parse(time.RFC3339Nano, created); e != nil {
			return s, e
		}
		if r.Updated, e = time.Parse(time.RFC3339Nano, updated); e != nil {
			return s, e
		}
		if c != nil {
			aad, e := recordAAD(r)
			if e != nil {
				return s, e
			}
			r.Text, e = unseal(c, r.Text, aad)
			if e != nil {
				return s, e
			}
		}
		s.Records = append(s.Records, r)
	}
	rows, e = tx.Query(`SELECT id FROM message_tombstones`)
	if e != nil {
		return s, e
	}
	if len(rows) > maxRecords {
		return s, errors.New("history tombstone limit")
	}
	for _, row := range rows {
		var id string
		if e = row.Scan(&id); e != nil {
			return s, e
		}
		s.Deleted[id] = true
	}
	return s, nil
}
func (s *Store) initializeSQLite(legacy string) error {
	return s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name='meshbridge_meta'`)
		if e != nil {
			return e
		}
		kind := ""
		if len(rows) > 0 {
			rows, e = tx.Query(`SELECT kind FROM meshbridge_meta WHERE id=1`)
			if e != nil {
				return e
			}
			if len(rows) != 1 || rows[0].Scan(&kind) != nil {
				return errors.New("invalid history schema")
			}
			if kind != "chat" && kind != encryptedKind && kind != previousEncryptedKind && kind != legacyEncryptedKind {
				return errors.New("unsupported history schema")
			}
			if _, e = tx.Initialized(kind); e != nil {
				return e
			}
		}
		encrypted := kind == encryptedKind || kind == previousEncryptedKind || kind == legacyEncryptedKind
		s.cipher, e = loadCipher(legacy+".sqlite3.key", !encrypted, &s.networkKey, &s.rows)
		if e != nil {
			return e
		}
		if encrypted {
			rows, e = tx.Query(`SELECT payload FROM chat_key_check WHERE id=1`)
			if e != nil {
				return e
			}
			var payload string
			if len(rows) != 1 || rows[0].Scan(&payload) != nil {
				return errors.New("invalid history key verifier")
			}
			check, e := unseal(s.cipher, payload, []byte(keyCheck))
			if e != nil || check != keyCheck {
				return errors.New("history key verification failed")
			}
		}
		if kind == encryptedKind {
			old, e := s.rows.read(tx)
			if e != nil {
				return e
			}
			b, e := json.Marshal(old)
			if e != nil {
				return e
			}
			if len(b) > maxFile {
				return errors.New("history storage limit")
			}
			dirty, e := s.load(b)
			if e != nil {
				return e
			}
			if dirty {
				return s.rows.write(tx, old, s.state)
			}
			return nil
		}
		if kind != "" {
			if kind != previousEncryptedKind {
				for _, table := range []string{"radio_bindings", "messages"} {
					rows, err := tx.Query("PRAGMA table_info(" + table + ")")
					if err != nil {
						return err
					}
					found := false
					for _, row := range rows {
						if len(row) > 1 && row[1] == "network_proof" {
							found = true
						}
					}
					if !found {
						if err = tx.Exec("ALTER TABLE " + table + " ADD COLUMN network_proof TEXT NOT NULL DEFAULT ''"); err != nil {
							return err
						}
					}
				}
			}
			var c cipher.AEAD
			if encrypted {
				c = s.cipher
			}
			old, e := readChat(tx, c)
			if e != nil {
				return e
			}
			b, e := json.Marshal(old)
			if e != nil {
				return e
			}
			if len(b) > maxFile {
				return errors.New("history storage limit")
			}
			if _, e = s.load(b); e != nil {
				return e
			}
			for _, table := range []string{"messages", "radio_bindings", "radio_targets", "message_tombstones"} {
				if e = tx.Exec("DROP TABLE " + table); e != nil {
					return e
				}
			}
		} else {
			b, found, e := tx.LegacySnapshot()
			if e != nil {
				return e
			}
			if !found {
				b, found, e = storage.ReadLegacy(legacy, maxFile)
				if e != nil {
					return e
				}
			}
			if found {
				if _, e = s.load(b); e != nil {
					return e
				}
			}
		}
		for _, q := range protectedSchema {
			if e = tx.Exec(q); e != nil {
				return e
			}
		}
		if e = s.rows.write(tx, State{}, s.state); e != nil {
			return e
		}
		if !encrypted {
			if e = installKeyCheck(tx, s.cipher); e != nil {
				return e
			}
		}
		if kind != "" {
			return tx.Exec(`UPDATE meshbridge_meta SET kind=? WHERE id=1`, encryptedKind)
		}
		return tx.FinishMigration(encryptedKind)
	})
}
func installKeyCheck(tx *storage.Tx, c cipher.AEAD) error {
	if e := tx.Exec(`CREATE TABLE chat_key_check(id INTEGER PRIMARY KEY CHECK(id=1),payload TEXT NOT NULL)`); e != nil {
		return e
	}
	payload, e := seal(c, keyCheck, []byte(keyCheck))
	if e != nil {
		return e
	}
	return tx.Exec(`INSERT INTO chat_key_check VALUES(1,?)`, payload)
}
