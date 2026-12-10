package chat

import (
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"

	"github.com/rbenzing/meshbridge/internal/storage"
)

// Only opaque keyed indexes, message order, and encrypted payloads are persisted.
// Target relationships remain relational; all payload and index consistency is
// verified before the store is exposed to application services.
var protectedSchema = []string{
	`CREATE TABLE radio_targets(id TEXT PRIMARY KEY NOT NULL,payload TEXT NOT NULL)`,
	`CREATE TABLE radio_bindings(radio TEXT PRIMARY KEY NOT NULL,target_id TEXT NOT NULL REFERENCES radio_targets(id),payload TEXT NOT NULL)`,
	`CREATE TABLE messages(id TEXT PRIMARY KEY NOT NULL,ordinal INTEGER NOT NULL CHECK(ordinal>=0),radio TEXT NOT NULL,target_id TEXT NOT NULL REFERENCES radio_targets(id),conversation TEXT NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX messages_radio_order ON messages(radio,ordinal)`,
	`CREATE INDEX messages_conversation ON messages(radio,conversation,ordinal)`,
	`CREATE INDEX messages_target ON messages(target_id)`,
	`CREATE INDEX bindings_target ON radio_bindings(target_id)`,
	`CREATE TABLE message_tombstones(id TEXT PRIMARY KEY NOT NULL,payload TEXT NOT NULL)`,
	`CREATE TABLE chat_manifest(id INTEGER PRIMARY KEY CHECK(id=1),payload TEXT NOT NULL)`,
}

type rowCrypto struct {
	aead     cipher.AEAD
	indexKey [32]byte
}

func (c *rowCrypto) init(key []byte) error {
	derive := func(label string) []byte { h := hmac.New(sha256.New, key); h.Write([]byte(label)); return h.Sum(nil) }
	k := derive("MeshBridge/chat/row-encryption/v3")
	defer clear(k)
	var e error
	c.aead, e = makeCipher(k)
	if e != nil {
		return e
	}
	idx := derive("MeshBridge/chat/row-index/v3")
	copy(c.indexKey[:], idx)
	clear(idx)
	return nil
}
func (c rowCrypto) id(domain, value string) string {
	h := hmac.New(sha256.New, c.indexKey[:])
	h.Write([]byte(domain + "\x00" + value))
	return hex.EncodeToString(h.Sum(nil))
}
func (c rowCrypto) targetID(t Target) string {
	b, _ := json.Marshal(t)
	return c.id("target", string(b))
}
func rowAAD(domain string, parts ...string) []byte {
	b, _ := json.Marshal(parts)
	return append([]byte("MeshBridge/chat/v3/"+domain+"\x00"), b...)
}
func (c rowCrypto) pack(v any, aad []byte) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	defer clear(b)
	return seal(c.aead, string(b), aad)
}
func (c rowCrypto) unpack(encoded string, aad []byte, v any) error {
	p, e := unseal(c.aead, encoded, aad)
	if e != nil {
		return e
	}
	return json.Unmarshal([]byte(p), v)
}
func (c rowCrypto) target(tx *storage.Tx, t Target) (string, error) {
	id := c.targetID(t)
	p, e := c.pack(t, rowAAD("target", id))
	if e != nil {
		return "", e
	}
	return id, tx.Exec(`INSERT OR IGNORE INTO radio_targets VALUES(?,?)`, id, p)
}
func (c rowCrypto) manifest(s State) (string, error) {
	// Canonicalize time representations and empty tombstones, then authenticate
	// the entire logical state (including missing rows and reordered records).
	s.Records = append([]Record{}, s.Records...)
	for i := range s.Records {
		s.Records[i].Created = s.Records[i].Created.UTC()
		s.Records[i].Updated = s.Records[i].Updated.UTC()
	}
	if len(s.Deleted) == 0 {
		s.Deleted = nil
	}
	b, e := json.Marshal(s)
	if e != nil {
		return "", e
	}
	defer clear(b)
	return c.id("manifest", string(b)), nil
}
func (c rowCrypto) write(tx *storage.Tx, old, next State) error {
	for radio := range old.Targets {
		if _, ok := next.Targets[radio]; !ok {
			if e := tx.Exec(`DELETE FROM radio_bindings WHERE radio=?`, c.id("radio", radio)); e != nil {
				return e
			}
		}
	}
	for radio, t := range next.Targets {
		if old.Targets[radio] == t {
			continue
		}
		tid, e := c.target(tx, t)
		if e != nil {
			return e
		}
		rid := c.id("radio", radio)
		p, e := c.pack(radio, rowAAD("binding", rid, tid))
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT OR REPLACE INTO radio_bindings VALUES(?,?,?)`, rid, tid, p); e != nil {
			return e
		}
	}
	idx := make(map[string]int, len(old.Records))
	for i, r := range old.Records {
		idx[r.ID] = i
	}
	for i, r := range next.Records {
		j, ok := idx[r.ID]
		delete(idx, r.ID)
		if ok && j == i && reflect.DeepEqual(old.Records[j], r) {
			continue
		}
		tid, e := c.target(tx, r.Target)
		if e != nil {
			return e
		}
		id, rid, cid := c.id("message", r.ID), c.id("radio", r.Radio), c.id("conversation", r.Conversation)
		p, e := c.pack(r, rowAAD("message", id, strconv.Itoa(i), rid, tid, cid))
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT OR REPLACE INTO messages VALUES(?,?,?,?,?,?)`, id, int64(i), rid, tid, cid, p); e != nil {
			return e
		}
	}
	for id := range idx {
		if e := tx.Exec(`DELETE FROM messages WHERE id=?`, c.id("message", id)); e != nil {
			return e
		}
	}
	for id, v := range next.Deleted {
		if v && !old.Deleted[id] {
			key := c.id("tombstone", id)
			p, e := c.pack(id, rowAAD("tombstone", key))
			if e != nil {
				return e
			}
			if e = tx.Exec(`INSERT INTO message_tombstones VALUES(?,?)`, key, p); e != nil {
				return e
			}
		}
	}
	for id, v := range old.Deleted {
		if v && !next.Deleted[id] {
			if e := tx.Exec(`DELETE FROM message_tombstones WHERE id=?`, c.id("tombstone", id)); e != nil {
				return e
			}
		}
	}
	if e := tx.Exec(`DELETE FROM radio_targets WHERE NOT EXISTS (SELECT 1 FROM radio_bindings WHERE target_id=radio_targets.id) AND NOT EXISTS (SELECT 1 FROM messages WHERE target_id=radio_targets.id)`); e != nil {
		return e
	}
	digest, e := c.manifest(next)
	if e != nil {
		return e
	}
	p, e := c.pack(digest, rowAAD("manifest", "1"))
	if e != nil {
		return e
	}
	return tx.Exec(`INSERT OR REPLACE INTO chat_manifest VALUES(1,?)`, p)
}
func (c rowCrypto) read(tx *storage.Tx) (State, error) {
	s := State{Version: 1, Targets: map[string]Target{}, Records: []Record{}, Deleted: map[string]bool{}}
	invalid := errors.New("encrypted history index or manifest mismatch")
	fk, e := tx.Query(`PRAGMA foreign_key_check`)
	if e != nil {
		return s, e
	}
	if len(fk) > 0 {
		return s, invalid
	}
	rows, e := tx.Query(`SELECT id,payload FROM radio_targets`)
	if e != nil {
		return s, e
	}
	if len(rows) > maxRecords+256 {
		return s, invalid
	}
	targets := map[string]Target{}
	used := map[string]bool{}
	for _, row := range rows {
		var id, p string
		var t Target
		if row.Scan(&id, &p) != nil {
			return s, invalid
		}
		if e = c.unpack(p, rowAAD("target", id), &t); e != nil {
			return s, e
		}
		if c.targetID(t) != id || !t.Valid() {
			return s, invalid
		}
		targets[id] = t
	}
	rows, e = tx.Query(`SELECT radio,target_id,payload FROM radio_bindings`)
	if e != nil {
		return s, e
	}
	if len(rows) > 256 {
		return s, invalid
	}
	for _, row := range rows {
		var rid, tid, p, radio string
		if row.Scan(&rid, &tid, &p) != nil {
			return s, invalid
		}
		if e = c.unpack(p, rowAAD("binding", rid, tid), &radio); e != nil {
			return s, e
		}
		t, ok := targets[tid]
		if !ok || c.id("radio", radio) != rid || radio == "" {
			return s, invalid
		}
		s.Targets[radio] = t
		used[tid] = true
	}
	rows, e = tx.Query(`SELECT id,ordinal,radio,target_id,conversation,payload FROM messages ORDER BY ordinal`)
	if e != nil {
		return s, e
	}
	if len(rows) > maxRecords {
		return s, invalid
	}
	for i, row := range rows {
		var id, rid, tid, cid, p string
		var ordinal int
		var r Record
		if row.Scan(&id, &ordinal, &rid, &tid, &cid, &p) != nil || ordinal != i {
			return s, invalid
		}
		if e = c.unpack(p, rowAAD("message", id, strconv.Itoa(i), rid, tid, cid), &r); e != nil {
			return s, e
		}
		t, ok := targets[tid]
		if !ok || t != r.Target || c.id("message", r.ID) != id || c.id("radio", r.Radio) != rid || c.id("conversation", r.Conversation) != cid {
			return s, invalid
		}
		s.Records = append(s.Records, r)
		used[tid] = true
	}
	if len(used) != len(targets) {
		return s, invalid
	}
	rows, e = tx.Query(`SELECT id,payload FROM message_tombstones`)
	if e != nil {
		return s, e
	}
	if len(rows) > maxRecords {
		return s, invalid
	}
	for _, row := range rows {
		var key, p, id string
		if row.Scan(&key, &p) != nil {
			return s, invalid
		}
		if e = c.unpack(p, rowAAD("tombstone", key), &id); e != nil {
			return s, e
		}
		if id == "" || c.id("tombstone", id) != key {
			return s, invalid
		}
		s.Deleted[id] = true
	}
	rows, e = tx.Query(`SELECT payload FROM chat_manifest WHERE id=1`)
	if e != nil {
		return s, e
	}
	var p, digest string
	if len(rows) != 1 || rows[0].Scan(&p) != nil {
		return s, invalid
	}
	if e = c.unpack(p, rowAAD("manifest", "1"), &digest); e != nil {
		return s, e
	}
	actual, e := c.manifest(s)
	if e != nil {
		return s, e
	}
	if !hmac.Equal([]byte(actual), []byte(digest)) {
		return s, invalid
	}
	return s, nil
}
