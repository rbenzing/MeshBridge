package audit

import (
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/vault"
)

// Schema identity. Version 1 is the first schema; a database written by a
// newer MeshBridge (higher version) is refused rather than misread. A later
// version migrates older schemas transactionally inside initialize.
const (
	schemaKind    = "audit-aead"
	SchemaVersion = 1
	keyCheckText  = "MeshBridge audit key check v1"
)

// Bounds independent of the operator's retention.
const (
	maxDevices           = 4096
	maxFirmwarePerDevice = 1000
	enforceInterval      = time.Hour
	maxRowBytes          = 1 << 20
)

var schema = []string{
	`CREATE TABLE audit_schema(id INTEGER PRIMARY KEY CHECK(id=1),kind TEXT NOT NULL,version INTEGER NOT NULL,key_check TEXT NOT NULL)`,
	`CREATE TABLE audit_settings(id INTEGER PRIMARY KEY CHECK(id=1),payload TEXT NOT NULL)`,
	// The chain state: entries before anchor_seq were removed (retention or
	// delete-all); head is the last appended entry. Authenticated by mac.
	`CREATE TABLE audit_chain(id INTEGER PRIMARY KEY CHECK(id=1),anchor_seq INTEGER NOT NULL,anchor_mac TEXT NOT NULL,head_seq INTEGER NOT NULL,head_mac TEXT NOT NULL,pruned INTEGER NOT NULL,mac TEXT NOT NULL)`,
	// Append-only receipt entries (begin and final), chained by mac.
	`CREATE TABLE audit_entries(seq INTEGER PRIMARY KEY,receipt TEXT NOT NULL,kind TEXT NOT NULL,t INTEGER NOT NULL,device TEXT NOT NULL,operation TEXT NOT NULL,outcome TEXT NOT NULL,payload TEXT NOT NULL,digest TEXT NOT NULL,mac TEXT NOT NULL)`,
	`CREATE INDEX audit_entries_receipt ON audit_entries(receipt,kind)`,
	`CREATE INDEX audit_entries_device ON audit_entries(device,seq)`,
	`CREATE INDEX audit_entries_kind ON audit_entries(kind,seq)`,
	`CREATE TABLE audit_devices(id TEXT PRIMARY KEY NOT NULL,protocol TEXT NOT NULL,last INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX audit_devices_last ON audit_devices(last)`,
	`CREATE TABLE audit_firmware(seq INTEGER PRIMARY KEY,device TEXT NOT NULL,t INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX audit_firmware_device ON audit_firmware(device,seq)`,
}

// systemProtocol marks entries the store writes about itself (deletion and
// retention changes).
const systemProtocol = "meshbridge"

// Options configure Open.
type Options struct {
	// AppVersion is recorded in every receipt.
	AppVersion string
}

// Store is the encrypted audit database. All methods are safe for concurrent
// use; every write is one SQLite transaction.
type Store struct {
	db        *storage.DB
	aead      cipher.AEAD
	indexKey  []byte // opaque device indexes
	digestKey []byte // entry and state digests
	chainKey  []byte // chain links and chain state
	version   string
	now       func() time.Time
	mu        sync.Mutex // guards retention, lastEnf, lastError
	retention Retention
	lastEnf   time.Time
	lastError string
}

// Open opens or creates the audit database at path with its key at
// path+".key" (DPAPI-protected on Windows, owner-only file elsewhere). A new
// key is created only together with a new database; an existing database
// without its key, a key without its database, a wrong key and a newer schema
// are refused.
func Open(path string, o Options) (*Store, error) {
	return open(path, o, time.Now)
}

func open(path string, o Options, now func() time.Time) (*Store, error) {
	if !printable(o.AppVersion, 32) {
		return nil, errors.New("audit: invalid application version")
	}
	db, err := storage.OpenDatabase(path)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, retention: DefaultRetention, now: now, version: o.AppVersion}
	if err = s.initialize(path + ".key"); err != nil {
		db.Close()
		return nil, fmt.Errorf("audit: %w", err)
	}
	// A retention failure (for example a damaged chain state) must not stop
	// the store from opening: listing, verification and delete-all remain the
	// operator's way to investigate and recover, while Begin keeps refusing.
	if err = s.Enforce(); err != nil {
		s.setError(fmt.Errorf("retention: %w", err))
	}
	return s, nil
}

func (s *Store) initialize(keyPath string) error {
	return s.db.Transaction(func(tx *storage.Tx) error {
		rows, e := tx.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
		if e != nil {
			return e
		}
		existing := map[string]bool{}
		for _, r := range rows {
			var n string
			if r.Scan(&n) != nil {
				return errors.New("invalid schema listing")
			}
			existing[n] = true
		}
		if !existing["audit_schema"] {
			if len(existing) > 0 {
				return errors.New("not an audit database")
			}
			if _, statErr := os.Lstat(keyPath); statErr == nil {
				return errors.New("a key exists without its database; restore the matching database or move the key aside")
			}
			if e = s.loadKey(keyPath, true); e != nil {
				return e
			}
			for _, q := range schema {
				if e = tx.Exec(q); e != nil {
					return e
				}
			}
			check, e := vault.Seal(s.aead, []byte(keyCheckText), []byte(keyCheckText))
			if e != nil {
				return e
			}
			if e = tx.Exec(`INSERT INTO audit_schema VALUES(1,?,?,?)`, schemaKind, int64(SchemaVersion), check); e != nil {
				return e
			}
			genesis := s.genesis()
			return s.writeChain(tx, chainState{anchorMAC: genesis, headMAC: genesis})
		}
		rows, e = tx.Query(`SELECT kind,version,key_check FROM audit_schema WHERE id=1`)
		if e != nil {
			return e
		}
		var kind, check string
		var version int
		if len(rows) != 1 || rows[0].Scan(&kind, &version, &check) != nil || kind != schemaKind {
			return errors.New("not an audit database")
		}
		if version > SchemaVersion {
			return fmt.Errorf("audit database schema %d was written by a newer MeshBridge (this version supports %d); do not downgrade", version, SchemaVersion)
		}
		if version < 1 {
			return errors.New("invalid audit schema version")
		}
		if e = s.loadKey(keyPath, false); e != nil {
			return e
		}
		p, e := vault.Open(s.aead, check, []byte(keyCheckText))
		if e != nil || string(p) != keyCheckText {
			return errors.New("audit key does not match the database")
		}
		rows, e = tx.Query(`SELECT payload FROM audit_settings WHERE id=1`)
		if e != nil {
			return e
		}
		if len(rows) == 1 {
			var raw string
			var r Retention
			if rows[0].Scan(&raw) != nil || json.Unmarshal([]byte(raw), &r) != nil || r.validate() != nil {
				return errors.New("invalid stored retention settings")
			}
			s.retention = r
		}
		return nil
	})
}

func (s *Store) loadKey(path string, create bool) error {
	key, e := vault.LoadKey(path, create)
	if e != nil {
		return e
	}
	defer clear(key)
	enc := vault.DeriveKey(key, "MeshBridge/audit/row-encryption/v1")
	defer clear(enc)
	if s.aead, e = vault.NewAEAD(enc); e != nil {
		return e
	}
	s.indexKey = vault.DeriveKey(key, "MeshBridge/audit/row-index/v1")
	s.digestKey = vault.DeriveKey(key, "MeshBridge/audit/digest/v1")
	s.chainKey = vault.DeriveKey(key, "MeshBridge/audit/chain/v1")
	return nil
}

// Close closes the database. Writes after Close fail, so callers that
// require a receipt refuse their operation.
func (s *Store) Close() error { return s.db.Close() }

// DeviceID returns the opaque per-installation ID of a device: an HMAC of the
// protocol and identity under a store-derived key.
func (s *Store) DeviceID(protocol, identity string) string {
	return vault.Index(s.indexKey, "device", protocol+"\x00"+identity)
}

func aad(table string, parts ...any) []byte {
	b, _ := json.Marshal(parts)
	return append([]byte("MeshBridge/audit/v1/"+table+"\x00"), b...)
}

func (s *Store) seal(v any, ad []byte) (string, []byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", nil, e
	}
	enc, e := vault.Seal(s.aead, b, ad)
	return enc, b, e
}

func (s *Store) unseal(encoded string, ad []byte, v any) ([]byte, error) {
	if len(encoded) > maxRowBytes {
		return nil, errors.New("audit row too large")
	}
	p, e := vault.Open(s.aead, encoded, ad)
	if e != nil {
		return nil, e
	}
	if v != nil {
		if e = json.Unmarshal(p, v); e != nil {
			return nil, errors.New("invalid audit row")
		}
	}
	return p, nil
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func (s *Store) setError(e error) {
	s.mu.Lock()
	s.lastError = e.Error()
	s.mu.Unlock()
}

// LastError reports the last background failure (retention, inventory), or "".
func (s *Store) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastError
}

// Retention returns the current settings.
func (s *Store) Retention() Retention {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retention
}

// SetRetention validates, stores and applies new settings, and records the
// change as a receipt of the store itself.
func (s *Store) SetRetention(r Retention) (Retention, error) {
	if e := r.validate(); e != nil {
		return Retention{}, e
	}
	old := s.Retention()
	var changed []string
	if r.ReceiptDays != old.ReceiptDays {
		changed = append(changed, "receiptDays")
	}
	if r.MaxReceipts != old.MaxReceipts {
		changed = append(changed, "maxReceipts")
	}
	if r.DeviceDays != old.DeviceDays {
		changed = append(changed, "deviceDays")
	}
	b, _ := json.Marshal(r)
	if e := s.db.Transaction(func(tx *storage.Tx) error {
		if e := tx.Exec(`INSERT OR REPLACE INTO audit_settings VALUES(1,?)`, string(b)); e != nil {
			return e
		}
		return s.systemReceipt(tx, "audit.retention", "", changed)
	}); e != nil {
		return Retention{}, e
	}
	s.mu.Lock()
	s.retention = r
	s.mu.Unlock()
	return r, s.Enforce()
}

// maybeEnforce applies retention at most once per enforceInterval.
func (s *Store) maybeEnforce() {
	s.mu.Lock()
	due := s.now().Sub(s.lastEnf) >= enforceInterval
	s.mu.Unlock()
	if due {
		if e := s.Enforce(); e != nil {
			s.setError(fmt.Errorf("retention: %w", e))
		}
	}
}

// Enforce removes receipts beyond the retention window or count from the
// start of the chain (recording the new anchor), devices not seen within
// DeviceDays with their firmware history, and history beyond the fixed caps.
func (s *Store) Enforce() error {
	s.mu.Lock()
	r := s.retention
	now := s.now()
	s.lastEnf = now
	s.mu.Unlock()
	return s.db.Transaction(func(tx *storage.Tx) error {
		c, e := s.readChain(tx)
		if e != nil {
			return e
		}
		through := int64(0)
		cutoff := ms(now.Add(-time.Duration(r.ReceiptDays) * 24 * time.Hour))
		if v, ok, e := queryInt(tx, `SELECT seq FROM audit_entries WHERE t<? ORDER BY seq DESC LIMIT 1`, cutoff); e != nil {
			return e
		} else if ok {
			through = v
		}
		begins, _, e := queryInt(tx, `SELECT COUNT(*) FROM audit_entries WHERE kind='begin'`)
		if e != nil {
			return e
		}
		if excess := begins - int64(r.MaxReceipts); excess > 0 {
			// Keep the newest MaxReceipts receipts: cut before the first kept begin.
			keep, ok, e := queryInt(tx, `SELECT seq FROM audit_entries WHERE kind='begin' ORDER BY seq LIMIT 1 OFFSET ?`, excess)
			if e != nil {
				return e
			}
			if ok && keep-1 > through {
				through = keep - 1
			}
		}
		if through > c.anchorSeq {
			if v, ok, e := queryInt(tx, `SELECT seq FROM audit_entries WHERE seq<=? ORDER BY seq DESC LIMIT 1`, through); e != nil {
				return e
			} else if ok {
				if _, e = s.prune(tx, &c, v); e != nil {
					return e
				}
			}
		}
		deviceCutoff := ms(now.Add(-time.Duration(r.DeviceDays) * 24 * time.Hour))
		if e = tx.Exec(`DELETE FROM audit_devices WHERE last<?`, deviceCutoff); e != nil {
			return e
		}
		if e = tx.Exec(`DELETE FROM audit_devices WHERE id IN (SELECT id FROM audit_devices ORDER BY last DESC LIMIT -1 OFFSET ?)`, int64(maxDevices)); e != nil {
			return e
		}
		if e = tx.Exec(`DELETE FROM audit_firmware WHERE device NOT IN (SELECT id FROM audit_devices)`); e != nil {
			return e
		}
		return capFirmware(tx)
	})
}

// capFirmware keeps the newest maxFirmwarePerDevice events of each device.
func capFirmware(tx *storage.Tx) error {
	rows, e := tx.Query(`SELECT device,COUNT(*) FROM audit_firmware GROUP BY device HAVING COUNT(*)>?`, int64(maxFirmwarePerDevice))
	if e != nil {
		return e
	}
	for _, row := range rows {
		var device string
		var n int
		if e = row.Scan(&device, &n); e != nil {
			return e
		}
		if e = tx.Exec(`DELETE FROM audit_firmware WHERE seq IN (SELECT seq FROM audit_firmware WHERE device=? ORDER BY seq LIMIT ?)`, device, int64(n-maxFirmwarePerDevice)); e != nil {
			return e
		}
	}
	return nil
}

// queryInt runs a single-value integer query; ok is false when no row.
func queryInt(tx *storage.Tx, q string, args ...any) (int64, bool, error) {
	rows, e := tx.Query(q, args...)
	if e != nil || len(rows) == 0 {
		return 0, false, e
	}
	var v int
	if len(rows) != 1 || rows[0].Scan(&v) != nil {
		return 0, false, errors.New("audit: invalid integer result")
	}
	return int64(v), true, nil
}

// Delete removes one device's receipts (replaced by authenticated
// tombstones so the chain still verifies), inventory record and firmware
// history, or (All) every receipt, device and firmware event. The deletion
// itself is recorded as a receipt of the store.
func (s *Store) Delete(r DeleteRequest) (Deleted, error) {
	if r.All == (r.Device != "") {
		return Deleted{}, errors.New("specify exactly one of device or all")
	}
	if r.Device != "" && !devicePattern.MatchString(r.Device) {
		return Deleted{}, errors.New("invalid device")
	}
	var out Deleted
	err := s.db.Transaction(func(tx *storage.Tx) error {
		if r.All {
			// Delete-all is also the recovery path for a damaged chain state, so
			// it starts a new anchor instead of requiring a valid one.
			c, e := s.readChain(tx)
			if e != nil {
				head, ok, e2 := queryInt(tx, `SELECT seq FROM audit_entries ORDER BY seq DESC LIMIT 1`)
				if e2 != nil {
					return e2
				}
				c = chainState{anchorMAC: s.genesis(), headMAC: s.genesis()}
				if ok {
					c.anchorSeq, c.headSeq = head, head
				}
				n, _, e2 := queryInt(tx, `SELECT COUNT(*) FROM audit_entries`)
				if e2 != nil {
					return e2
				}
				if e2 = tx.Exec(`DELETE FROM audit_entries`); e2 != nil {
					return e2
				}
				c.pruned = n
				out.Entries = int(n)
				if e2 = s.writeChain(tx, c); e2 != nil {
					return e2
				}
			} else if c.headSeq > c.anchorSeq {
				n, e := s.prune(tx, &c, c.headSeq)
				if e != nil {
					return e
				}
				out.Entries = n
			}
			for _, q := range []struct {
				count, del string
				dst        *int
			}{
				{`SELECT COUNT(*) FROM audit_devices`, `DELETE FROM audit_devices`, &out.Devices},
				{`SELECT COUNT(*) FROM audit_firmware`, `DELETE FROM audit_firmware`, &out.FirmwareEvents},
			} {
				n, _, e := queryInt(tx, q.count)
				if e != nil {
					return e
				}
				*q.dst = int(n)
				if e = tx.Exec(q.del); e != nil {
					return e
				}
			}
			return s.systemReceipt(tx, "audit.delete", "all", nil)
		}
		if _, e := s.readChain(tx); e != nil {
			return e
		}
		rows, e := tx.Query(`SELECT seq,digest FROM audit_entries WHERE device=? AND kind!='deleted'`, r.Device)
		if e != nil {
			return e
		}
		for _, row := range rows {
			var seq int
			var digest string
			if e = row.Scan(&seq, &digest); e != nil {
				return e
			}
			if e = tx.Exec(`UPDATE audit_entries SET receipt='',kind='deleted',device='',operation='',outcome='',payload=? WHERE seq=?`,
				s.tombstone(int64(seq), digest), int64(seq)); e != nil {
				return e
			}
		}
		out.Entries = len(rows)
		for _, q := range []struct {
			count, del string
			dst        *int
		}{
			{`SELECT COUNT(*) FROM audit_devices WHERE id=?`, `DELETE FROM audit_devices WHERE id=?`, &out.Devices},
			{`SELECT COUNT(*) FROM audit_firmware WHERE device=?`, `DELETE FROM audit_firmware WHERE device=?`, &out.FirmwareEvents},
		} {
			n, _, e := queryInt(tx, q.count, r.Device)
			if e != nil {
				return e
			}
			*q.dst = int(n)
			if e = tx.Exec(q.del, r.Device); e != nil {
				return e
			}
		}
		return s.systemReceipt(tx, "audit.delete", "device", nil)
	})
	if err != nil {
		return Deleted{}, err
	}
	return out, nil
}
