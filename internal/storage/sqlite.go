// Package storage provides bounded transactional native SQLite access.
package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const MaxPayload = 32 << 20
const schema = `CREATE TABLE IF NOT EXISTS meshbridge_snapshot (id INTEGER PRIMARY KEY CHECK(id=1), payload BLOB NOT NULL)`
const getSQL = `SELECT payload FROM meshbridge_snapshot WHERE id=1`
const putSQL = `INSERT OR REPLACE INTO meshbridge_snapshot(id,payload) VALUES(1,?)`

type native interface {
	exec(string) error
	run(string, ...any) ([]Row, error)
	get() ([]byte, bool, error)
	put([]byte) error
	close() error
}
type DB struct {
	mu sync.Mutex
	n  native
}

func Open(path string) (*DB, error) {
	d, err := OpenDatabase(path)
	if err != nil {
		return nil, err
	}
	if err = d.Transaction(func(tx *Tx) error {
		exists, e := tx.table("meshbridge_meta")
		if e != nil {
			return e
		}
		if exists {
			return errors.New("relational database cannot be opened as snapshot")
		}
		return tx.Exec(schema)
	}); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// OpenDatabase opens a database without creating the legacy snapshot table.
func OpenDatabase(path string) (*DB, error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return nil, errors.New("database path required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	// Reserve a new file with restrictive Unix permissions before SQLite opens it.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err = f.Close(); err != nil {
			return nil, err
		}
	} else if !os.IsExist(err) {
		return nil, err
	}
	n, err := openNative(path)
	if err != nil {
		return nil, err
	}
	for _, q := range []string{"PRAGMA trusted_schema=OFF", "PRAGMA synchronous=FULL", "PRAGMA secure_delete=ON", "PRAGMA foreign_keys=ON"} {
		if err = n.exec(q); err != nil {
			n.close()
			return nil, err
		}
	}
	rows, err := n.run("PRAGMA foreign_keys")
	var enabled int
	if err != nil || len(rows) != 1 || rows[0].Scan(&enabled) != nil || enabled != 1 {
		n.close()
		return nil, errors.New("SQLite foreign key enforcement unavailable")
	}
	return &DB{n: n}, nil
}
func (d *DB) Get() ([]byte, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.n == nil {
		return nil, false, errors.New("database closed")
	}
	return d.n.get()
}
func (d *DB) Put(b []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.n == nil {
		return errors.New("database closed")
	}
	if len(b) == 0 || len(b) > MaxPayload {
		return fmt.Errorf("invalid snapshot length: %d", len(b))
	}
	return d.n.put(b)
}
func (d *DB) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.n == nil {
		return nil
	}
	if err := d.n.close(); err != nil {
		return err
	}
	d.n = nil
	return nil
}
func codeError(op string, code int) error { return fmt.Errorf("sqlite %s: result %d", op, code) }

// ReadLegacy reads a bounded file without modifying it. An absent file is distinct
// from a corrupt or empty file, which migration must never silently ignore.
func ReadLegacy(path string, limit int) ([]byte, bool, error) {
	f, e := os.Open(path)
	if os.IsNotExist(e) {
		return nil, false, nil
	}
	if e != nil {
		return nil, false, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e != nil {
		return nil, false, e
	}
	if len(b) > limit {
		return nil, false, errors.New("legacy file exceeds size limit")
	}
	return b, true, nil
}
