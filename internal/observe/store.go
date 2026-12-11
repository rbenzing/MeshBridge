package observe

import (
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/vault"
)

// Schema identity. Version 1 is the first schema; a database written by a
// newer MeshBridge (higher version) is refused rather than misread.
const (
	schemaKind    = "observe-aead"
	SchemaVersion = 1
	keyCheckText  = "MeshBridge observe key check v1"
)

// Bounds on what one radio may hold, independent of the user's retention.
const (
	maxNodesPerRadio = 4096
	queueSize        = 4096
	groupMax         = 256 // batches per group commit
	maxBatchItems    = 512
	enforceInterval  = time.Minute
)

var schema = []string{
	`CREATE TABLE observe_schema(id INTEGER PRIMARY KEY CHECK(id=1),kind TEXT NOT NULL,version INTEGER NOT NULL,key_check TEXT NOT NULL)`,
	`CREATE TABLE obs_settings(id INTEGER PRIMARY KEY CHECK(id=1),payload TEXT NOT NULL)`,
	`CREATE TABLE obs_nodes(id TEXT PRIMARY KEY NOT NULL,radio TEXT NOT NULL,firmware TEXT NOT NULL,network TEXT NOT NULL,heard INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX obs_nodes_radio ON obs_nodes(radio,heard)`,
	`CREATE TABLE obs_positions(id TEXT PRIMARY KEY NOT NULL,radio TEXT NOT NULL,firmware TEXT NOT NULL,network TEXT NOT NULL,node TEXT NOT NULL,t INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX obs_positions_node ON obs_positions(radio,node,t)`,
	`CREATE INDEX obs_positions_time ON obs_positions(radio,firmware,network,t)`,
	`CREATE TABLE obs_links(id TEXT PRIMARY KEY NOT NULL,radio TEXT NOT NULL,firmware TEXT NOT NULL,network TEXT NOT NULL,link TEXT NOT NULL,t INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX obs_links_time ON obs_links(radio,t)`,
	`CREATE INDEX obs_links_network ON obs_links(radio,firmware,network,t)`,
	`CREATE TABLE obs_routes(id TEXT PRIMARY KEY NOT NULL,radio TEXT NOT NULL,firmware TEXT NOT NULL,network TEXT NOT NULL,node TEXT NOT NULL,t INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX obs_routes_node ON obs_routes(radio,node,t)`,
	`CREATE TABLE obs_telemetry(id TEXT PRIMARY KEY NOT NULL,radio TEXT NOT NULL,firmware TEXT NOT NULL,network TEXT NOT NULL,node TEXT NOT NULL,metric TEXT NOT NULL,t INTEGER NOT NULL,payload TEXT NOT NULL)`,
	`CREATE INDEX obs_telemetry_series ON obs_telemetry(radio,node,metric,t)`,
	`CREATE INDEX obs_telemetry_time ON obs_telemetry(radio,firmware,network,t)`,
}

// historyTables are pruned by retention; the value names the retention field.
var historyTables = []struct{ name, days string }{
	{"obs_positions", "position"}, {"obs_telemetry", "telemetry"}, {"obs_links", "link"}, {"obs_routes", "link"},
}

// Stats makes ingestion observable: nothing is dropped silently.
type Stats struct {
	Written   uint64 `json:"written"`   // batches committed
	Dropped   uint64 `json:"dropped"`   // batches refused because the queue was full or the store closed
	Rejected  uint64 `json:"rejected"`  // individual observations rejected by validation
	Failed    uint64 `json:"failed"`    // batches whose transaction failed
	LastError string `json:"lastError"` // last write or retention error
}

// Store is the encrypted observation database. All methods are safe for
// concurrent use. Ingest is asynchronous and never blocks a radio reader.
type Store struct {
	db        *storage.DB
	aead      cipher.AEAD
	indexKey  []byte
	queue     chan job
	done      chan struct{}
	qmu       sync.RWMutex // guards closed against sends on the closed queue
	closed    bool
	closeErr  error
	written   atomic.Uint64
	dropped   atomic.Uint64
	rejected  atomic.Uint64
	failed    atomic.Uint64
	mu        sync.Mutex // guards lastError, retention, lastEnforce
	lastError string
	retention Retention
	lastEnf   time.Time
	now       func() time.Time
}

type job struct {
	b     *Batch
	flush chan struct{}
}

// Open opens or creates the observation database at path with its key at
// path+".key" (DPAPI-protected on Windows, owner-only file elsewhere). A new
// key is created only together with a new database; an existing database
// without its key is refused.
func Open(path string) (*Store, error) {
	return open(path, time.Now)
}

func open(path string, now func() time.Time) (*Store, error) {
	db, err := storage.OpenDatabase(path)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, queue: make(chan job, queueSize), done: make(chan struct{}), retention: DefaultRetention, now: now}
	if err = s.initialize(path + ".key"); err != nil {
		db.Close()
		return nil, fmt.Errorf("observations: %w", err)
	}
	go s.worker()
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
		if !existing["observe_schema"] {
			if len(existing) > 0 {
				return errors.New("not an observation database")
			}
			// Migration from nothing: create the schema and the key together.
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
			return tx.Exec(`INSERT INTO observe_schema VALUES(1,?,?,?)`, schemaKind, int64(SchemaVersion), check)
		}
		rows, e = tx.Query(`SELECT kind,version,key_check FROM observe_schema WHERE id=1`)
		if e != nil {
			return e
		}
		var kind, check string
		var version int
		if len(rows) != 1 || rows[0].Scan(&kind, &version, &check) != nil || kind != schemaKind {
			return errors.New("not an observation database")
		}
		if version > SchemaVersion {
			return fmt.Errorf("observation database schema %d was written by a newer MeshBridge (this version supports %d); do not downgrade", version, SchemaVersion)
		}
		if version < 1 {
			return errors.New("invalid observation schema version")
		}
		if e = s.loadKey(keyPath, false); e != nil {
			return e
		}
		p, e := vault.Open(s.aead, check, []byte(keyCheckText))
		if e != nil || string(p) != keyCheckText {
			return errors.New("observation key does not match the database")
		}
		rows, e = tx.Query(`SELECT payload FROM obs_settings WHERE id=1`)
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
	enc := vault.DeriveKey(key, "MeshBridge/observe/row-encryption/v1")
	defer clear(enc)
	if s.aead, e = vault.NewAEAD(enc); e != nil {
		return e
	}
	s.indexKey = vault.DeriveKey(key, "MeshBridge/observe/row-index/v1")
	return nil
}

func (s *Store) index(domain string, parts ...string) string {
	b, _ := json.Marshal(parts)
	return vault.Index(s.indexKey, domain, string(b))
}

func aad(table string, parts ...string) []byte {
	b, _ := json.Marshal(parts)
	return append([]byte("MeshBridge/observe/v1/"+table+"\x00"), b...)
}

func (s *Store) seal(v any, ad []byte) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	defer clear(b)
	return vault.Seal(s.aead, b, ad)
}

func (s *Store) unseal(encoded string, ad []byte, v any) error {
	if len(encoded) > 1<<20 {
		return errors.New("observation row too large")
	}
	p, e := vault.Open(s.aead, encoded, ad)
	if e != nil {
		return fmt.Errorf("observation row: %w", e)
	}
	defer clear(p)
	return json.Unmarshal(p, v)
}

func ms(t time.Time) int64 { return t.UnixMilli() }

// Ingest queues a batch for writing. It never blocks: when the queue is full
// the batch is dropped and counted in Stats.Dropped.
func (s *Store) Ingest(b Batch) {
	if n := len(b.Rejected); n > 0 {
		s.rejected.Add(uint64(n))
	}
	if b.Radio == "" || b.empty() {
		return
	}
	s.qmu.RLock()
	defer s.qmu.RUnlock()
	if s.closed {
		s.dropped.Add(1)
		return
	}
	select {
	case s.queue <- job{b: &b}:
	default:
		s.dropped.Add(1)
	}
}

// Flush waits until every batch queued before the call is written.
func (s *Store) Flush() {
	s.qmu.RLock()
	if s.closed {
		s.qmu.RUnlock()
		return
	}
	ch := make(chan struct{})
	s.queue <- job{flush: ch}
	s.qmu.RUnlock()
	<-ch
}

// Stats returns ingestion counters.
func (s *Store) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{Written: s.written.Load(), Dropped: s.dropped.Load(), Rejected: s.rejected.Load(), Failed: s.failed.Load(), LastError: s.lastError}
}

func (s *Store) setError(e error) {
	s.mu.Lock()
	s.lastError = e.Error()
	s.mu.Unlock()
}

// Close drains the queue and closes the database.
func (s *Store) Close() error {
	s.qmu.Lock()
	if s.closed {
		s.qmu.Unlock()
		return s.closeErr
	}
	s.closed = true
	close(s.queue)
	s.qmu.Unlock()
	<-s.done
	s.closeErr = s.db.Close()
	return s.closeErr
}

// worker writes queued batches. Batches already waiting are committed
// together (group commit: one synchronous commit per burst rather than per
// frame); if that transaction fails, each batch is retried alone so one bad
// batch cannot discard the others.
func (s *Store) worker() {
	defer close(s.done)
	for j := range s.queue {
		group := []job{j}
	fill:
		for len(group) < groupMax {
			select {
			case k, ok := <-s.queue:
				if !ok {
					break fill
				}
				group = append(group, k)
			default:
				break fill
			}
		}
		s.commit(group)
		s.mu.Lock()
		due := s.now().Sub(s.lastEnf) >= enforceInterval
		s.mu.Unlock()
		if due {
			if e := s.Enforce(); e != nil {
				s.setError(e)
			}
		}
	}
}

func (s *Store) commit(group []job) {
	var batches []*Batch
	for _, j := range group {
		if j.b != nil {
			batches = append(batches, j.b)
		}
	}
	if len(batches) > 0 {
		e := s.db.Transaction(func(tx *storage.Tx) error {
			for _, b := range batches {
				if e := s.writeTx(tx, b); e != nil {
					return e
				}
			}
			return nil
		})
		if e == nil {
			s.written.Add(uint64(len(batches)))
		} else {
			for _, b := range batches {
				if e = s.db.Transaction(func(tx *storage.Tx) error { return s.writeTx(tx, b) }); e != nil {
					s.failed.Add(1)
					s.setError(e)
				} else {
					s.written.Add(1)
				}
			}
		}
	}
	for _, j := range group {
		if j.flush != nil {
			close(j.flush)
		}
	}
}

// nodeRecord is the encrypted node row: the merged view plus the observation
// time of each field, so out-of-order observations never overwrite newer data.
type nodeRecord struct {
	V  Node                 `json:"v"`
	At map[string]time.Time `json:"at"`
}

func (r *nodeRecord) newer(field string, at time.Time) bool {
	if old, ok := r.At[field]; ok && at.Before(old) {
		return false
	}
	r.At[field] = at
	return true
}

func (s *Store) writeTx(tx *storage.Tx, b *Batch) error {
	now := b.Received
	if now.IsZero() {
		now = s.now()
	}
	radio := s.index("radio", b.Radio)
	network := ""
	if b.Network != "" {
		network = s.index("network", b.Network)
	}
	nodes := map[string]*nodeRecord{}
	node := func(id string) (*nodeRecord, error) {
		if r := nodes[id]; r != nil {
			return r, nil
		}
		key := s.index("node", b.Radio, id)
		rows, e := tx.Query(`SELECT payload FROM obs_nodes WHERE id=?`, key)
		if e != nil {
			return nil, e
		}
		r := &nodeRecord{V: Node{Node: id, Firmware: b.Firmware}, At: map[string]time.Time{}}
		if len(rows) == 1 {
			var p string
			if e = rows[0].Scan(&p); e != nil {
				return nil, e
			}
			if e = s.unseal(p, aad("node", key, radio), r); e != nil {
				return nil, e
			}
			if r.At == nil {
				r.At = map[string]time.Time{}
			}
		}
		if b.Network != "" && r.newer("network", now) {
			r.V.Network = b.Network
		}
		r.V.Firmware = b.Firmware
		nodes[id] = r
		return r, nil
	}
	count := 0
	for _, o := range b.Nodes {
		if count++; count > maxBatchItems || !validNodeID(o.Node) {
			continue
		}
		r, e := node(o.Node)
		if e != nil {
			return e
		}
		if o.Heard.After(now) {
			o.Heard = now // a device clock ahead of ours
		}
		at := o.Heard
		if at.IsZero() {
			at = now
		}
		if o.Heard.After(r.V.LastHeard) {
			r.V.LastHeard = o.Heard.UTC()
		}
		for _, f := range []struct {
			name string
			v    string
			dst  *string
		}{{"name", o.Name, &r.V.Name}, {"shortName", o.ShortName, &r.V.ShortName}, {"role", o.Role, &r.V.Role}} {
			if f.v != "" && r.newer(f.name, at) {
				*f.dst = f.v
			}
		}
		if o.SNR != nil && r.newer("snr", at) {
			r.V.SNR = o.SNR
		}
		if o.RSSI != nil && r.newer("rssi", at) {
			r.V.RSSI = o.RSSI
		}
		if o.Hops != nil && r.newer("hops", at) {
			r.V.Hops = o.Hops
		}
	}
	for _, p := range b.Positions {
		if count++; count > maxBatchItems || !validNodeID(p.Node) || ValidatePosition(p.Position) != nil || p.ObservedAt.After(now.Add(maxClockSkew)) {
			s.rejected.Add(1)
			continue
		}
		p.ObservedAt = p.ObservedAt.UTC()
		r, e := node(p.Node)
		if e != nil {
			return e
		}
		if r.newer("position", p.ObservedAt) {
			v := p.Position
			r.V.Position = &v
		}
		nid := s.index("node", b.Radio, p.Node)
		t := strconv.FormatInt(ms(p.ObservedAt), 10)
		id := s.index("position", b.Radio, p.Node, t, p.Source, strconv.FormatFloat(p.Lat, 'g', -1, 64), strconv.FormatFloat(p.Lon, 'g', -1, 64))
		enc, e := s.seal(p.Position, aad("position", id, radio, nid, t))
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT OR IGNORE INTO obs_positions VALUES(?,?,?,?,?,?,?)`, id, radio, b.Firmware, network, nid, ms(p.ObservedAt), enc); e != nil {
			return e
		}
	}
	for _, l := range b.Links {
		if count++; count > maxBatchItems || !validNodeID(l.A) || !validNodeID(l.B) || l.A == l.B || l.ObservedAt.IsZero() ||
			(l.Kind != KindNeighbor && l.Kind != KindTraceroute && l.Kind != KindRoutePath) || (l.SNR != nil && !finite(*l.SNR)) {
			s.rejected.Add(1)
			continue
		}
		if l.Kind == KindRoutePath {
			l.Confirmed = false // a stored route is never evidence of adjacency
		}
		l.ObservedAt = l.ObservedAt.UTC()
		lid := s.index("link", b.Radio, l.A, l.B, l.Kind)
		t := strconv.FormatInt(ms(l.ObservedAt), 10)
		id, verb := s.index("linkobs", b.Radio, l.A, l.B, l.Kind, t), "INSERT OR IGNORE"
		if l.Kind == KindRoutePath {
			// One row per stored path, refreshed when seen again.
			id, verb = s.index("linkobs", b.Radio, l.A, l.B, l.Kind), "INSERT OR REPLACE"
		}
		enc, e := s.seal(l, aad("link", id, radio, lid, t))
		if e != nil {
			return e
		}
		if e = tx.Exec(verb+` INTO obs_links VALUES(?,?,?,?,?,?,?)`, id, radio, b.Firmware, network, lid, ms(l.ObservedAt), enc); e != nil {
			return e
		}
	}
	for _, x := range b.Samples {
		if count++; count > maxBatchItems || !validNodeID(x.Node) || x.Metric == "" || len(x.Metric) > 96 || !finite(x.V) || x.T.IsZero() || x.T.After(now.Add(maxClockSkew)) {
			s.rejected.Add(1)
			continue
		}
		x.T = x.T.UTC()
		r, e := node(x.Node)
		if e != nil {
			return e
		}
		v := x.V
		switch x.Metric {
		case "device.battery_level":
			if r.newer("battery", x.T) {
				r.V.Battery = &v
			}
		case "device.voltage", "lpp.1.voltage":
			if r.newer("voltage", x.T) {
				r.V.Voltage = &v
			}
		}
		nid := s.index("node", b.Radio, x.Node)
		mid := s.index("metric", x.Metric)
		t := strconv.FormatInt(ms(x.T), 10)
		id := s.index("sample", b.Radio, x.Node, x.Metric, t, x.Source)
		enc, e := s.seal(x, aad("sample", id, radio, nid, mid, t))
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT OR IGNORE INTO obs_telemetry VALUES(?,?,?,?,?,?,?,?)`, id, radio, b.Firmware, network, nid, mid, ms(x.T), enc); e != nil {
			return e
		}
	}
	for _, rt := range b.Routes {
		if count++; count > maxBatchItems || !validNodeID(rt.Node) || rt.ObservedAt.IsZero() || len(rt.Route) > 16 || len(rt.Back) > 16 {
			s.rejected.Add(1)
			continue
		}
		rt.ObservedAt = rt.ObservedAt.UTC()
		nid := s.index("node", b.Radio, rt.Node)
		t := strconv.FormatInt(ms(rt.ObservedAt), 10)
		id := s.index("route", b.Radio, rt.Node, t)
		enc, e := s.seal(rt, aad("route", id, radio, nid, t))
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT OR IGNORE INTO obs_routes VALUES(?,?,?,?,?,?,?)`, id, radio, b.Firmware, network, nid, ms(rt.ObservedAt), enc); e != nil {
			return e
		}
	}
	for id, r := range nodes {
		key := s.index("node", b.Radio, id)
		r.V.Stale = false
		enc, e := s.seal(r, aad("node", key, radio))
		if e != nil {
			return e
		}
		heard := int64(0)
		if !r.V.LastHeard.IsZero() {
			heard = ms(r.V.LastHeard)
		}
		if e = tx.Exec(`INSERT OR REPLACE INTO obs_nodes VALUES(?,?,?,?,?,?)`, key, radio, b.Firmware, network, heard, enc); e != nil {
			return e
		}
	}
	return nil
}

// Retention returns the current settings.
func (s *Store) Retention() Retention {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retention
}

// SetRetention validates, stores and immediately applies new settings.
func (s *Store) SetRetention(r Retention) (Retention, error) {
	if e := r.validate(); e != nil {
		return Retention{}, e
	}
	b, _ := json.Marshal(r)
	if e := s.db.Transaction(func(tx *storage.Tx) error {
		return tx.Exec(`INSERT OR REPLACE INTO obs_settings VALUES(1,?)`, string(b))
	}); e != nil {
		return Retention{}, e
	}
	s.mu.Lock()
	s.retention = r
	s.mu.Unlock()
	return r, s.Enforce()
}

// Enforce deletes history older than the retention window and the oldest
// rows beyond the per-radio caps, and caps nodes per radio.
func (s *Store) Enforce() error {
	s.mu.Lock()
	r := s.retention
	now := s.now()
	s.lastEnf = now
	s.mu.Unlock()
	days := map[string]int{"position": r.PositionDays, "telemetry": r.TelemetryDays, "link": r.LinkDays}
	return s.db.Transaction(func(tx *storage.Tx) error {
		for _, t := range historyTables {
			cutoff := ms(now.Add(-time.Duration(days[t.days]) * 24 * time.Hour))
			if e := tx.Exec(`DELETE FROM `+t.name+` WHERE t<?`, cutoff); e != nil {
				return e
			}
			if e := capRows(tx, t.name, "t", r.MaxRowsPerRadio); e != nil {
				return e
			}
		}
		return capRows(tx, "obs_nodes", "heard", maxNodesPerRadio)
	})
}

// capRows deletes the oldest rows of each radio beyond limit. Table and
// column names are constants from this file.
func capRows(tx *storage.Tx, table, column string, limit int) error {
	rows, e := tx.Query(`SELECT radio,COUNT(*) FROM `+table+` GROUP BY radio HAVING COUNT(*)>?`, int64(limit))
	if e != nil {
		return e
	}
	for _, row := range rows {
		var radio string
		var n int
		if e = row.Scan(&radio, &n); e != nil {
			return e
		}
		if e = tx.Exec(`DELETE FROM `+table+` WHERE rowid IN (SELECT rowid FROM `+table+` WHERE radio=? ORDER BY `+column+` LIMIT ?)`, radio, int64(n-limit)); e != nil {
			return e
		}
	}
	return nil
}

// Delete removes one node's observations (node != "") or all observations of
// a radio. Observations still queued when Delete runs are written afterwards.
func (s *Store) Delete(radio, node string, all bool) (int, error) {
	if radio == "" || (node == "") == !all {
		return 0, errors.New("specify exactly one of node or all")
	}
	if node != "" && !validNodeID(node) {
		return 0, errors.New("invalid node")
	}
	rid := s.index("radio", radio)
	deleted := 0
	err := s.db.Transaction(func(tx *storage.Tx) error {
		count := func(table, where string, args ...any) error {
			rows, e := tx.Query(`SELECT COUNT(*) FROM `+table+` WHERE `+where, args...)
			if e != nil {
				return e
			}
			var n int
			if len(rows) != 1 || rows[0].Scan(&n) != nil {
				return errors.New("count failed")
			}
			deleted += n
			return tx.Exec(`DELETE FROM `+table+` WHERE `+where, args...)
		}
		if all {
			for _, t := range []string{"obs_nodes", "obs_positions", "obs_links", "obs_routes", "obs_telemetry"} {
				if e := count(t, `radio=?`, rid); e != nil {
					return e
				}
			}
			return nil
		}
		nid := s.index("node", radio, node)
		if e := count("obs_nodes", `id=?`, nid); e != nil {
			return e
		}
		for _, t := range []string{"obs_positions", "obs_routes", "obs_telemetry"} {
			if e := count(t, `radio=? AND node=?`, rid, nid); e != nil {
				return e
			}
		}
		// Links store endpoints only inside the encrypted payload.
		rows, e := tx.Query(`SELECT id,link,t,payload FROM obs_links WHERE radio=?`, rid)
		if e != nil {
			return e
		}
		for _, row := range rows {
			var id, lid, p string
			var t int
			var l Link
			if e = row.Scan(&id, &lid, &t, &p); e != nil {
				return e
			}
			if e = s.unseal(p, aad("link", id, rid, lid, strconv.Itoa(t)), &l); e != nil {
				return e
			}
			if l.A == node || l.B == node {
				if e = tx.Exec(`DELETE FROM obs_links WHERE id=?`, id); e != nil {
					return e
				}
				deleted++
			}
		}
		return nil
	})
	return deleted, err
}
