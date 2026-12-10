package storage

import (
	"errors"
	"fmt"
	"math"
)

// Row contains only SQLite NULL, INTEGER, TEXT or BLOB values.
type Row []any

func (r Row) Scan(dest ...any) error {
	if len(r) != len(dest) {
		return errors.New("sqlite unexpected column count")
	}
	for i, p := range dest {
		v := r[i]
		ok := false
		switch d := p.(type) {
		case *string:
			*d, ok = v.(string)
		case *int:
			if n, b := v.(int64); b && int64(int(n)) == n {
				*d = int(n)
				ok = true
			}
		case *uint32:
			if n, b := v.(int64); b && n >= 0 && n <= math.MaxUint32 {
				*d = uint32(n)
				ok = true
			}
		case *bool:
			if n, b := v.(int64); b && (n == 0 || n == 1) {
				*d = n == 1
				ok = true
			}
		case **byte:
			if v == nil {
				*d = nil
				ok = true
			} else if n, b := v.(int64); b && n >= 0 && n <= 255 {
				x := byte(n)
				*d = &x
				ok = true
			}
		case *[]byte:
			*d, ok = v.([]byte)
		}
		if !ok {
			return fmt.Errorf("sqlite invalid column %d", i)
		}
	}
	return nil
}

// Tx is valid only inside Transaction. SQL text must be static, with values bound.
type Tx struct{ n native }

func (t *Tx) Query(q string, args ...any) ([]Row, error) {
	if t.n == nil {
		return nil, errors.New("transaction closed")
	}
	return t.n.run(q, args...)
}
func (t *Tx) Exec(q string, args ...any) error {
	r, e := t.Query(q, args...)
	if e == nil && len(r) != 0 {
		return errors.New("unexpected query result")
	}
	return e
}
func (d *DB) Transaction(fn func(*Tx) error) (err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.n == nil {
		return errors.New("database closed")
	}
	if err = d.n.exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	t := &Tx{n: d.n}
	committed := false
	defer func() {
		t.n = nil
		if !committed {
			err = errors.Join(err, d.n.exec("ROLLBACK"))
		}
	}()
	if err = fn(t); err != nil {
		return err
	}
	if err = d.n.exec("COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}
func (t *Tx) table(name string) (bool, error) {
	r, e := t.Query("SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", name)
	return len(r) > 0, e
}

// Initialized verifies the store kind and schema version; mismatches fail closed.
func (t *Tx) Initialized(kind string) (bool, error) {
	found, e := t.table("meshbridge_meta")
	if e != nil || !found {
		return false, e
	}
	rows, e := t.Query("SELECT kind,version FROM meshbridge_meta WHERE id=1")
	if e != nil {
		return false, e
	}
	var k string
	var v int
	if len(rows) != 1 || rows[0].Scan(&k, &v) != nil || k != kind || v != 1 {
		return false, errors.New("wrong database type or unsupported schema version")
	}
	legacy, e := t.table("meshbridge_snapshot")
	if e != nil {
		return false, e
	}
	if legacy {
		return false, errors.New("legacy snapshot coexists with relational schema; possible downgrade, restore a verified backup or reconcile offline")
	}
	return true, nil
}
func (t *Tx) LegacySnapshot() ([]byte, bool, error) {
	found, e := t.table("meshbridge_snapshot")
	if e != nil || !found {
		return nil, false, e
	}
	return t.n.get()
}

// FinishMigration records the schema and retires the snapshot in the same transaction.
func (t *Tx) FinishMigration(kind string) error {
	if e := t.Exec("CREATE TABLE meshbridge_meta(id INTEGER PRIMARY KEY CHECK(id=1),kind TEXT NOT NULL,version INTEGER NOT NULL CHECK(version=1))"); e != nil {
		return e
	}
	if e := t.Exec("INSERT INTO meshbridge_meta VALUES(1,?,1)", kind); e != nil {
		return e
	}
	return t.Exec("DROP TABLE IF EXISTS meshbridge_snapshot")
}

// queryBounds limits result materialization even when a database is corrupt.
type queryBounds struct{ bytes int }

func (b *queryBounds) add(n int) error {
	if n < 0 || n > MaxPayload || b.bytes > 2*MaxPayload-n {
		return errors.New("sqlite query size limit")
	}
	b.bytes += n
	return nil
}
