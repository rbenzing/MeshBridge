package radios

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/transport"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type Profile struct {
	Name string         `json:"name"`
	Spec transport.Spec `json:"spec"`
	Auto bool           `json:"auto"`
}
type Profiles struct {
	mu     sync.Mutex
	path   string
	items  map[string]Profile
	db     *storage.DB
	crypto *profileCipher
	lock   *storage.Lock
	closed bool
}

func OpenProfiles(path string) (*Profiles, error) {
	p := &Profiles{path: path, items: map[string]Profile{}}
	if path == "" {
		return p, nil
	}
	b, found, e := storage.ReadLegacy(path, 256*1024)
	if e != nil {
		return nil, e
	}
	if found {
		if e = p.load(b); e != nil {
			return nil, e
		}
	}
	return p, nil
}
func OpenProfilesSQLite(legacy string) (*Profiles, error) {
	if legacy == "" {
		return nil, errors.New("profile path required")
	}
	p := &Profiles{path: legacy, items: map[string]Profile{}}
	if e := os.MkdirAll(filepath.Dir(legacy), 0700); e != nil {
		return nil, e
	}
	l, e := storage.AcquireLock(legacy + ".sqlite3.lock")
	if e != nil {
		return nil, fmt.Errorf("profiles lock: %w", e)
	}
	p.lock = l
	ok := false
	defer func() {
		if !ok {
			p.Close()
		}
	}()
	db, e := storage.OpenDatabase(legacy + ".sqlite3")
	if e != nil {
		return nil, e
	}
	p.db = db
	if e = p.initializeSQLite(legacy); e != nil {
		return nil, e
	}
	ok = true
	return p, nil
}
func (p *Profiles) load(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var items []Profile
	if e := d.Decode(&items); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("invalid profile file")
	}
	if items == nil {
		return errors.New("missing profiles array")
	}
	if len(items) > 64 {
		return errors.New("too many profiles")
	}
	for _, v := range items {
		if e := validProfile(v); e != nil {
			return e
		}
		if _, ok := p.items[v.Name]; ok {
			return errors.New("duplicate profile")
		}
		p.items[v.Name] = v
	}
	return nil
}
func (p *Profiles) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	var e error
	if p.db != nil {
		e = p.db.Close()
	}
	if p.lock != nil {
		e = errors.Join(e, p.lock.Release())
	}
	return e
}
func validProfile(v Profile) error {
	if !idPattern.MatchString(v.Name) {
		return errors.New("profile name must be 1–40 letters, digits, underscores or hyphens")
	}
	if v.Spec.Kind == "ble" {
		return errors.New("BLE device permissions are browser-owned; select again for each connection")
	}
	return validate(v.Spec, v.Auto)
}
func list(items map[string]Profile) []Profile {
	out := []Profile{}
	for _, v := range items {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
func (p *Profiles) List() []Profile { p.mu.Lock(); defer p.mu.Unlock(); return list(p.items) }
func (p *Profiles) Save(v Profile) error {
	if e := validProfile(v); e != nil {
		return e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.items[v.Name]; !ok && len(p.items) >= 64 {
		return errors.New("profile limit reached")
	}
	next := map[string]Profile{}
	for k, x := range p.items {
		next[k] = x
	}
	next[v.Name] = v
	return p.commit(next)
}
func (p *Profiles) Delete(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.items[name]; !ok {
		return errors.New("unknown profile")
	}
	next := map[string]Profile{}
	for k, v := range p.items {
		if k != name {
			next[k] = v
		}
	}
	return p.commit(next)
}
func (p *Profiles) commit(next map[string]Profile) error {
	if p.closed {
		return errors.New("profiles closed")
	}
	if p.db != nil {
		b, e := json.Marshal(list(next))
		if e != nil {
			return e
		}
		if len(b) > 256*1024 {
			return errors.New("profile storage limit")
		}
		if e = p.db.Transaction(func(tx *storage.Tx) error { return p.writeProfiles(tx, p.items, next) }); e != nil {
			return e
		}
	} else if p.path != "" {
		dir := filepath.Dir(p.path)
		if e := os.MkdirAll(dir, 0700); e != nil {
			return e
		}
		f, e := os.CreateTemp(dir, ".profiles-*")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		e = enc.Encode(list(next))
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			return e
		}
		if e = os.Rename(f.Name(), p.path); e != nil {
			return e
		}
	}
	p.items = next
	return nil
}
