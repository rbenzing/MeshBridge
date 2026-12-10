package radios

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/vault"
)

const profileSchema = `CREATE TABLE device_profiles(name TEXT PRIMARY KEY NOT NULL, kind TEXT NOT NULL, address TEXT NOT NULL, baud INTEGER NOT NULL, protocol TEXT NOT NULL, auto_reconnect INTEGER NOT NULL CHECK(auto_reconnect IN (0,1)))`
const profileKind = "profiles-aead-v1"
const profileCheck = "MeshBridge/profile/key-check/v1"

type profileCipher struct {
	aead     cipher.AEAD
	indexKey [32]byte
}

func profileCrypto(key []byte) (*profileCipher, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid profile key length")
	}
	derive := func(label string) []byte { h := hmac.New(sha256.New, key); h.Write([]byte(label)); return h.Sum(nil) }
	enc := derive("MeshBridge/profile/encryption/v1")
	defer clear(enc)
	block, e := aes.NewCipher(enc)
	if e != nil {
		return nil, e
	}
	c, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	p := &profileCipher{aead: c}
	idx := derive("MeshBridge/profile/index/v1")
	copy(p.indexKey[:], idx)
	clear(idx)
	return p, nil
}
func (c *profileCipher) id(name string) string {
	h := hmac.New(sha256.New, c.indexKey[:])
	h.Write([]byte(name))
	return hex.EncodeToString(h.Sum(nil))
}
func (c *profileCipher) seal(id string, b []byte) (string, error) {
	n := make([]byte, c.aead.NonceSize())
	if _, e := rand.Read(n); e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(c.aead.Seal(n, n, b, []byte("MeshBridge/profile/row/v1\x00"+id))), nil
}
func (c *profileCipher) open(id string, encoded string) ([]byte, error) {
	if len(encoded) > 350000 {
		return nil, errors.New("encrypted profile too large")
	}
	b, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, errors.New("invalid encrypted profile encoding")
	}
	n := c.aead.NonceSize()
	if len(b) < n+c.aead.Overhead() || len(b) > 256*1024 {
		return nil, errors.New("invalid encrypted profile")
	}
	p, e := c.aead.Open(nil, b[:n], b[n:], []byte("MeshBridge/profile/row/v1\x00"+id))
	if e != nil {
		return nil, errors.New("profile authentication failed")
	}
	return p, nil
}
func (p *Profiles) writeProfiles(tx *storage.Tx, old, next map[string]Profile) error {
	for name := range old {
		if _, ok := next[name]; !ok {
			if e := tx.Exec(`DELETE FROM encrypted_profiles WHERE id=?`, p.crypto.id(name)); e != nil {
				return e
			}
		}
	}
	for name, v := range next {
		if old[name] == v {
			continue
		}
		id := p.crypto.id(name)
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		ct, e := p.crypto.seal(id, b)
		clear(b)
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT OR REPLACE INTO encrypted_profiles(id,payload) VALUES(?,?)`, id, ct); e != nil {
			return e
		}
	}
	return nil
}
func (p *Profiles) initializeSQLite(legacy string) error {
	return p.db.Transaction(func(tx *storage.Tx) error {
		tables, e := tx.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name IN ('meshbridge_meta','encrypted_profiles','profile_key_check')`)
		if e != nil {
			return e
		}
		hasMeta, hasEncrypted, hasCheck := false, false, false
		for _, row := range tables {
			var name string
			if e = row.Scan(&name); e != nil {
				return e
			}
			switch name {
			case "meshbridge_meta":
				hasMeta = true
			case "encrypted_profiles":
				hasEncrypted = true
			case "profile_key_check":
				hasCheck = true
			}
		}
		kind := ""
		if hasMeta {
			rows, e := tx.Query(`SELECT kind FROM meshbridge_meta WHERE id=1`)
			if e != nil {
				return e
			}
			if len(rows) != 1 || rows[0].Scan(&kind) != nil || (kind != "profiles" && kind != profileKind) {
				return errors.New("unsupported profile database")
			}
			if _, e = tx.Initialized(kind); e != nil {
				return e
			}
		}
		encrypted := kind == profileKind
		if hasEncrypted != encrypted || hasCheck != encrypted {
			return errors.New("inconsistent encrypted profile schema")
		}
		key, e := vault.LoadKey(legacy+".sqlite3.key", !encrypted)
		if e != nil {
			return e
		}
		defer clear(key)
		p.crypto, e = profileCrypto(key)
		if e != nil {
			return e
		}
		if encrypted {
			rows, e := tx.Query(`SELECT payload FROM profile_key_check WHERE id=1`)
			if e != nil {
				return e
			}
			var payload string
			if len(rows) != 1 || rows[0].Scan(&payload) != nil {
				return errors.New("missing profile key verifier")
			}
			plain, e := p.crypto.open(profileCheck, payload)
			if e != nil || string(plain) != profileCheck {
				return errors.New("profile key verification failed")
			}
			clear(plain)
			rows, e = tx.Query(`SELECT id,payload FROM encrypted_profiles ORDER BY id LIMIT 65`)
			if e != nil {
				return e
			}
			if len(rows) > 64 {
				return errors.New("too many profiles")
			}
			for _, row := range rows {
				var id string
				var ct string
				if e = row.Scan(&id, &ct); e != nil {
					return e
				}
				b, e := p.crypto.open(id, ct)
				if e != nil {
					return e
				}
				var v Profile
				e = json.Unmarshal(b, &v)
				clear(b)
				if e != nil {
					return e
				}
				if e = validProfile(v); e != nil {
					return e
				}
				if !hmac.Equal([]byte(id), []byte(p.crypto.id(v.Name))) {
					return errors.New("profile identity mismatch")
				}
				if _, ok := p.items[v.Name]; ok {
					return errors.New("duplicate profile")
				}
				p.items[v.Name] = v
			}
			return profileSize(p.items)
		}
		if kind == "profiles" {
			rows, e := tx.Query(`SELECT name,kind,address,baud,protocol,auto_reconnect FROM device_profiles ORDER BY name LIMIT 65`)
			if e != nil {
				return e
			}
			if len(rows) > 64 {
				return errors.New("too many profiles")
			}
			for _, row := range rows {
				var v Profile
				if e = row.Scan(&v.Name, &v.Spec.Kind, &v.Spec.Address, &v.Spec.Baud, &v.Spec.Protocol, &v.Auto); e != nil {
					return e
				}
				if e = validProfile(v); e != nil {
					return e
				}
				p.items[v.Name] = v
			}
		} else {
			b, found, e := tx.LegacySnapshot()
			if e != nil {
				return e
			}
			if !found {
				b, found, e = storage.ReadLegacy(legacy, 256*1024)
				if e != nil {
					return e
				}
			}
			if found {
				if len(b) > 256*1024 {
					return errors.New("profile snapshot too large")
				}
				if e = p.load(b); e != nil {
					return e
				}
			}
		}
		if e = profileSize(p.items); e != nil {
			return e
		}
		if e = tx.Exec(`CREATE TABLE encrypted_profiles(id TEXT PRIMARY KEY NOT NULL,payload TEXT NOT NULL)`); e != nil {
			return e
		}
		if e = tx.Exec(`CREATE TABLE profile_key_check(id INTEGER PRIMARY KEY CHECK(id=1),payload TEXT NOT NULL)`); e != nil {
			return e
		}
		check, e := p.crypto.seal(profileCheck, []byte(profileCheck))
		if e != nil {
			return e
		}
		if e = tx.Exec(`INSERT INTO profile_key_check VALUES(1,?)`, check); e != nil {
			return e
		}
		if e = p.writeProfiles(tx, nil, p.items); e != nil {
			return e
		}
		if kind == "profiles" {
			if e = tx.Exec(`DROP TABLE device_profiles`); e != nil {
				return e
			}
			return tx.Exec(`UPDATE meshbridge_meta SET kind=? WHERE id=1`, profileKind)
		}
		return tx.FinishMigration(profileKind)
	})
}

func profileSize(items map[string]Profile) error {
	b, e := json.Marshal(list(items))
	if e != nil {
		return e
	}
	defer clear(b)
	if len(b) > 256*1024 {
		return errors.New("profile storage limit")
	}
	return nil
}
