// Package chat provides bounded, durable local message history and an explicit outbox.
package chat

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/storage"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxRecords = 10000
const maxFile = 32 << 20

type Target struct {
	Protocol string `json:"protocol"`
	Identity string `json:"identity"`
	Kind     string `json:"kind"`
	Address  string `json:"address"`
	Network  string `json:"network,omitempty"`
}

func (t Target) Valid() bool {
	return (t.Protocol == "meshtastic" || t.Protocol == "meshcore") && t.Identity != "" && t.Kind != "" && (t.Network == "" || t.NetworkVerified())
}

type Draft struct {
	To      uint32 `json:"to"`
	Peer    string `json:"peer"`
	Channel *byte  `json:"channel"`
	Text    string `json:"text"`
}
type Record struct {
	ID     string `json:"id"`
	Radio  string `json:"radio"`
	Target Target `json:"target"`
	Draft
	Conversation   string    `json:"conversation"`
	Sender         string    `json:"sender,omitempty"`
	RadioTimestamp uint32    `json:"radioTimestamp,omitempty"`
	Outgoing       bool      `json:"outgoing"`
	Status         string    `json:"status"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
	Unread         bool      `json:"unread"`
}
type State struct {
	Version int               `json:"version"`
	Targets map[string]Target `json:"targets"`
	Records []Record          `json:"records"`
	Deleted map[string]bool   `json:"deleted,omitempty"`
}
type Store struct {
	mu         sync.Mutex
	path, lock string
	state      State
	index      map[string]int
	closed     bool
	db         *storage.DB
	cipher     cipher.AEAD
	rows       rowCrypto
	arrivals   uint64
	networkKey [32]byte
}

func ID() (string, error) {
	var b [16]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}
func newStore(path string) *Store {
	s := &Store{path: path, state: State{Version: 1, Targets: map[string]Target{}, Records: []Record{}}, index: map[string]int{}}
	if _, err := rand.Read(s.networkKey[:]); err != nil {
		clear(s.networkKey[:]) // no proof is produced if entropy is unavailable
	}
	return s
}

// NetworkKey is an internal, domain-separated proof key; never return it through APIs.
func (s *Store) NetworkKey() [32]byte { return s.networkKey }
func (t Target) NetworkVerified() bool {
	b, err := hex.DecodeString(t.Network)
	return err == nil && len(b) == 32
}
func (s *Store) acquire() error {
	if e := os.MkdirAll(filepath.Dir(s.path), 0700); e != nil {
		return e
	}
	s.lock = s.path + ".lock"
	if e := os.Mkdir(s.lock, 0700); e != nil {
		return fmt.Errorf("history lock (another instance or stale lock): %w", e)
	}
	return nil
}
func Open(path string) (*Store, error) {
	s := newStore(path)
	if path == "" {
		return s, nil
	}
	if e := s.acquire(); e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	b, found, e := storage.ReadLegacy(path, maxFile)
	if e != nil {
		return nil, e
	}
	if found {
		dirty, e := s.load(b)
		if e != nil {
			return nil, e
		}
		if dirty {
			if e = s.persist(s.state); e != nil {
				return nil, e
			}
		}
	}
	ok = true
	return s, nil
}

// OpenSQLite migrates the legacy JSON archive exactly once, leaving the source unchanged.
// The legacy-path lock protects both old and new binaries from concurrent history access.
func OpenSQLite(legacy string) (*Store, error) {
	if legacy == "" {
		return nil, errors.New("history path required")
	}
	s := newStore(legacy)
	if e := s.acquire(); e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	db, e := storage.OpenDatabase(legacy + ".sqlite3")
	if e != nil {
		return nil, e
	}
	s.db = db
	if e = s.initializeSQLite(legacy); e != nil {
		return nil, e
	}
	ok = true
	return s, nil
}
func (s *Store) load(b []byte) (bool, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var loaded State
	if e := d.Decode(&loaded); e != nil {
		return false, e
	}
	if d.Decode(new(any)) != io.EOF {
		return false, errors.New("trailing history data")
	}
	s.state = loaded
	if s.state.Records == nil {
		return false, errors.New("missing history records")
	}
	if len(s.state.Deleted) > maxRecords || s.state.Version != 1 || s.state.Targets == nil || len(s.state.Targets) > 256 || len(s.state.Records) > maxRecords {
		return false, errors.New("unsupported or oversized history")
	}
	for k, t := range s.state.Targets {
		if k == "" || !t.Valid() {
			return false, errors.New("invalid history target")
		}
	}
	dirty := len(s.state.Deleted) > 0
	s.state.Deleted = nil
	for i, r := range s.state.Records {
		if r.Status == "queued" && (!r.Outgoing || Validate(r.Target, r.Draft) != nil) {
			return false, errors.New("invalid queued draft")
		}
		if r.ID == "" || !r.Target.Valid() || r.Radio == "" || !utf8.ValidString(r.Text) || len(r.Text) > 4096 {
			return false, errors.New("invalid history record")
		}
		if _, exists := s.index[r.ID]; exists {
			return false, errors.New("duplicate history record")
		}
		s.index[r.ID] = i
		if r.Status == "dispatching" || r.Status == "submitting" {
			s.state.Records[i].Status = "send outcome uncertain after restart"
			s.state.Records[i].Updated = time.Now().UTC()
			dirty = true
		}
	}
	return dirty, nil
}
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var e error
	if s.db != nil {
		e = s.db.Close()
	}
	if s.lock != "" {
		e = errors.Join(e, os.Remove(s.lock))
	}
	return e
}
func (s *Store) persist(next State) error {
	if s.closed {
		return errors.New("history closed")
	}
	if s.path == "" {
		return nil
	}
	b, e := json.Marshal(next)
	if e != nil {
		return e
	}
	if len(b) > maxFile {
		return errors.New("history storage limit reached; export and delete old messages")
	}
	if s.db != nil {
		return s.db.Transaction(func(tx *storage.Tx) error { return s.rows.write(tx, s.state, next) })
	}
	f, e := os.CreateTemp(filepath.Dir(s.path), ".chat-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), s.path)
}
func (s *Store) Bind(radio string, t Target) error {
	if !t.Valid() {
		return errors.New("unverified radio identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Targets[radio] == t {
		return nil
	}
	if len(s.state.Targets) >= 256 {
		if _, ok := s.state.Targets[radio]; !ok {
			return errors.New("history radio limit")
		}
	}
	next := s.state
	next.Targets = make(map[string]Target, len(s.state.Targets)+1)
	for k, v := range s.state.Targets {
		next.Targets[k] = v
	}
	next.Targets[radio] = t
	if e := s.persist(next); e != nil {
		return e
	}
	s.state = next
	return nil
}
func (s *Store) Target(radio string) Target {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Targets[radio]
}
func (s *Store) put(r Record) error { // caller holds lock
	next := s.state
	next.Records = append([]Record(nil), s.state.Records...)
	i, ok := s.index[r.ID]
	if ok {
		next.Records[i] = r
	} else {
		if len(next.Records) >= maxRecords {
			return errors.New("history record limit reached; export and delete old messages")
		}
		i = len(next.Records)
		next.Records = append(next.Records, r)
	}
	if e := s.persist(next); e != nil {
		return e
	}
	s.state = next
	s.index[r.ID] = i
	return nil
}

// Observe persists protocol events before the live message buffer can evict them.
func (s *Store) Observe(r Record) error {
	if r.ID == "" || r.Radio == "" || !r.Target.Valid() {
		return errors.New("message identity unavailable")
	}
	if len(r.Text) > 4096 || !utf8.ValidString(r.Text) {
		return errors.New("oversized history message")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Deleted[r.ID] {
		return nil
	}
	now := time.Now().UTC()
	r.Created = now
	r.Updated = now
	r.Unread = !r.Outgoing
	if i, ok := s.index[r.ID]; ok {
		old := s.state.Records[i]
		// The queued record owns its original network proof; later delivery events
		// may arrive after a configuration update. Never rewrite that proof.
		if old.Outgoing && r.Outgoing {
			r.Target.Network = old.Target.Network
		}
		if old.Radio != r.Radio || old.Target != r.Target || old.Text != r.Text || old.Outgoing != r.Outgoing {
			return errors.New("history ID collision")
		}
		if old.Status == r.Status {
			return nil
		}
		r.Created = old.Created
		r.Unread = old.Unread
	}
	_, existed := s.index[r.ID]
	if err := s.put(r); err != nil {
		return err
	}
	if !existed && !r.Outgoing {
		s.arrivals++
	}
	return nil
}

// UnreadSummary is intentionally content-free. Arrivals is a process-local
// monotonic count, independent of read/delete actions or the selected radio.
type UnreadSummary struct {
	Total    int            `json:"total"`
	ByRadio  map[string]int `json:"byRadio"`
	Arrivals uint64         `json:"arrivals"`
}

func (s *Store) UnreadSummary() UnreadSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := UnreadSummary{ByRadio: map[string]int{}, Arrivals: s.arrivals}
	for _, r := range s.state.Records {
		if r.Unread {
			out.Total++
			out.ByRadio[r.Radio]++
		}
	}
	return out
}
func Validate(t Target, d Draft) error {
	if !t.Valid() || !utf8.ValidString(d.Text) || len(d.Text) == 0 || strings.ContainsRune(d.Text, 0) {
		return errors.New("invalid target or text")
	}
	if t.Protocol == "meshtastic" {
		if d.To == 0 || d.Peer != "" || d.Channel == nil || *d.Channel > 7 || len(d.Text) > 200 {
			return errors.New("invalid Meshtastic draft (1–200 bytes)")
		}
	} else {
		if d.To != 0 || len(d.Text) > 133 {
			return errors.New("invalid MeshCore draft (1–133 bytes)")
		}
		if d.Channel == nil {
			b, e := hex.DecodeString(d.Peer)
			if e != nil || len(b) != 32 {
				return errors.New("full contact key required")
			}
		} else if d.Peer != "" {
			return errors.New("choose contact or channel")
		}
	}
	return nil
}
func Conversation(t Target, d Draft) string {
	if t.Protocol == "meshtastic" && d.To != 0xffffffff {
		return fmt.Sprintf("node:%08x", d.To)
	}
	if t.Protocol == "meshcore" && d.Channel == nil {
		return "peer:" + strings.ToLower(d.Peer)
	}
	if d.Channel != nil {
		return fmt.Sprintf("channel:%d", *d.Channel)
	}
	return "unknown"
}
func (s *Store) Queue(radio string, t Target, d Draft) (Record, error) {
	if e := Validate(t, d); e != nil {
		return Record{}, e
	}
	d.Peer = strings.ToLower(d.Peer)
	id, e := ID()
	if e != nil {
		return Record{}, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Targets[radio] != t {
		return Record{}, errors.New("radio target changed; refresh")
	}
	now := time.Now().UTC()
	r := Record{ID: id, Radio: radio, Target: t, Draft: d, Conversation: Conversation(t, d), Outgoing: true, Status: "queued", Created: now, Updated: now}
	return r, s.put(r)
}
func (s *Store) Begin(radio, id string, t Target) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.index[id]
	if !ok {
		return Record{}, errors.New("unknown message")
	}
	r := s.state.Records[i]
	if r.Radio != radio || r.Target != t || r.Status != "queued" || Validate(t, r.Draft) != nil {
		return Record{}, errors.New("message not queued for this verified radio")
	}
	r.Status = "dispatching"
	r.Updated = time.Now().UTC()
	return r, s.put(r)
}
func (s *Store) Finish(id string, sendErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.index[id]
	if !ok {
		return errors.New("unknown message")
	}
	r := s.state.Records[i]
	if r.Status != "dispatching" && r.Status != "submitting" {
		return nil
	}
	if sendErr != nil {
		r.Status = "send failed or uncertain; review before resending"
	} else {
		r.Status = "submitted; delivery unconfirmed"
	}
	r.Updated = time.Now().UTC()
	return s.put(r)
}
func (s *Store) List(radio, q, conv string, t *Target, limit int, before int) ([]Record, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit < 1 || limit > 500 {
		limit = 100
	}
	if before <= 0 || before > len(s.state.Records) {
		before = len(s.state.Records)
	}
	out := []Record{}
	unread := 0
	q = strings.ToLower(q)
	for _, r := range s.state.Records {
		if r.Radio == radio && r.Unread {
			unread++
		}
	}
	i := before - 1
	for ; i >= 0 && len(out) < limit; i-- {
		r := s.state.Records[i]
		if r.Radio != radio || (t != nil && r.Target != *t) || (conv != "" && r.Conversation != conv) || !strings.Contains(strings.ToLower(r.Text+" "+r.Conversation+" "+r.Status), q) {
			continue
		}
		out = append(out, r)
	}
	return out, i + 1, unread
}
func (s *Store) Conversations(radio string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]bool{}
	for _, r := range s.state.Records {
		if r.Radio == radio {
			m[r.Conversation] = true
		}
	}
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
func (s *Store) MarkRead(radio string, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Records = append([]Record(nil), s.state.Records...)
	changed := false
	for _, id := range ids {
		if i, ok := s.index[id]; ok && next.Records[i].Radio == radio && next.Records[i].Unread {
			next.Records[i].Unread = false
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if e := s.persist(next); e != nil {
		return e
	}
	s.state = next
	return nil
}
func (s *Store) Delete(radio, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.index[id]
	if !ok || s.state.Records[i].Radio != radio {
		return errors.New("unknown message")
	}
	status := s.state.Records[i].Status
	if status == "dispatching" || status == "submitting" {
		return errors.New("message in flight")
	}
	next := s.state
	next.Deleted = make(map[string]bool, len(s.state.Deleted)+1)
	for k, v := range s.state.Deleted {
		next.Deleted[k] = v
	}
	if s.state.Records[i].Outgoing && status != "queued" {
		if len(next.Deleted) >= maxRecords {
			return errors.New("history deletion limit reached")
		}
		next.Deleted[id] = true
	}
	next.Records = append(append([]Record{}, s.state.Records[:i]...), s.state.Records[i+1:]...)
	if e := s.persist(next); e != nil {
		return e
	}
	s.state = next
	s.index = map[string]int{}
	for j, r := range next.Records {
		s.index[r.ID] = j
	}
	return nil
}
