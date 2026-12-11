package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Fixed v1 format: magic (8), purpose (1), salt (16), nonce (12),
// encrypted 32-byte key and 16-byte tag. All header bytes are authenticated.
const recoveryMagic = "MBKEY001"
const recoveryRounds = 600000
const recoveryHeader = 37
const recoverySize = recoveryHeader + 32 + 16

// purposes are the encrypted stores whose keys can be backed up. A bundle
// records its purpose as the 1-based position in this list, so entries are
// only ever appended. internal/application.KeyFiles maps each to its key file.
var purposes = []string{"chat", "profiles", "observations", "audit"}

// Purposes returns every key purpose, in bundle-byte order.
func Purposes() []string { return append([]string(nil), purposes...) }

func purposeByte(p string) (byte, error) {
	for i, v := range purposes {
		if v == p {
			return byte(i + 1), nil
		}
	}
	return 0, errors.New("key purpose must be one of " + strings.Join(purposes, ", "))
}

// PBKDF2-HMAC-SHA256, one 32-byte output block (RFC 8018).
func deriveRecovery(password, salt []byte, rounds int) []byte {
	h := hmac.New(sha256.New, password)
	h.Write(salt)
	var counter [4]byte
	binary.BigEndian.PutUint32(counter[:], 1)
	h.Write(counter[:])
	u := h.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < rounds; i++ {
		h.Reset()
		h.Write(u)
		u = h.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	clear(u)
	return out
}
func recoveryCipher(password, salt []byte) (cipher.AEAD, error) {
	if len(password) < 16 || len(password) > 1024 {
		return nil, errors.New("recovery passphrase must contain 16–1024 bytes")
	}
	key := deriveRecovery(password, salt, recoveryRounds)
	defer clear(key)
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(b)
}
func wrapRecovery(key, password []byte, purpose string) ([]byte, error) {
	p, e := purposeByte(purpose)
	if e != nil {
		return nil, e
	}
	if len(key) != 32 {
		return nil, errors.New("invalid key length")
	}
	header := make([]byte, recoveryHeader)
	copy(header, recoveryMagic)
	header[8] = p
	if _, e = rand.Read(header[9:]); e != nil {
		return nil, e
	}
	c, e := recoveryCipher(password, header[9:25])
	if e != nil {
		return nil, e
	}
	return c.Seal(header, header[25:37], key, header), nil
}
func unwrapRecovery(b, password []byte, purpose string) ([]byte, error) {
	p, e := purposeByte(purpose)
	if e != nil {
		return nil, e
	}
	if len(b) != recoverySize || string(b[:8]) != recoveryMagic || b[8] != p {
		return nil, errors.New("invalid recovery bundle or wrong key purpose")
	}
	c, e := recoveryCipher(password, b[9:25])
	if e != nil {
		return nil, e
	}
	key, e := c.Open(nil, b[25:37], b[37:], b[:37])
	if e != nil {
		return nil, errors.New("recovery authentication failed")
	}
	return key, nil
}
func writeExclusive(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(path)
		}
	}()
	n, e := f.Write(b)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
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
	if e = syncKeyDirectory(filepath.Dir(path)); e != nil {
		return e
	}
	ok = true
	return nil
}

// ExportRecovery never creates a new source key or overwrites a backup.
func ExportRecovery(keyPath, bundlePath, purpose string, password []byte) error {
	key, e := LoadKey(keyPath, false)
	if e != nil {
		return e
	}
	defer clear(key)
	b, e := wrapRecovery(key, password, purpose)
	if e != nil {
		return e
	}
	defer clear(b)
	return writeExclusive(bundlePath, b)
}

// RestoreRecovery only installs a missing key, protected for the current OS
// account. Database verification still occurs when the application opens it.
func RestoreRecovery(keyPath, bundlePath, purpose string, password []byte) error {
	if _, e := os.Lstat(keyPath); e == nil {
		return errors.New("refusing to overwrite existing key")
	} else if !os.IsNotExist(e) {
		return e
	}
	info, e := os.Lstat(bundlePath)
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() || info.Size() != recoverySize {
		return errors.New("invalid recovery bundle file")
	}
	f, e := os.Open(bundlePath)
	if e != nil {
		return e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, recoverySize+1))
	if e != nil {
		return e
	}
	defer clear(b)
	key, e := unwrapRecovery(b, password, purpose)
	if e != nil {
		return e
	}
	defer clear(key)
	wrapped, e := ProtectKey(key)
	if e != nil {
		return e
	}
	defer clear(wrapped)
	return writeExclusive(keyPath, wrapped)
}
