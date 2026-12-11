package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

// Row encryption shared by the encrypted SQLite stores (chat-aead-v3 and the
// observation store): AES-256-GCM with a fresh random 96-bit nonce per write,
// encoded as base64(nonce || ciphertext || tag), plus HMAC-SHA256 opaque
// indexes. Keys for separate purposes are derived from the store key with
// domain-separated HMAC labels.

// NewAEAD returns AES-256-GCM for a 32-byte key.
func NewAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid store key length")
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(b)
}

// DeriveKey returns HMAC-SHA256(key, label). Callers clear the result.
func DeriveKey(key []byte, label string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(label))
	return h.Sum(nil)
}

// Index returns the hex HMAC-SHA256 of domain NUL value under an index key.
func Index(key []byte, domain, value string) string {
	return MAC(key, domain+"\x00"+value)
}

// MAC returns the hex HMAC-SHA256 of value (an opaque index without a domain
// label, as used by profiles-aead-v1).
func MAC(key []byte, value string) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(value))
	return hex.EncodeToString(h.Sum(nil))
}

// Seal encrypts plain with a fresh random nonce, authenticating aad.
func Seal(c cipher.AEAD, plain, aad []byte) (string, error) {
	nonce := make([]byte, c.NonceSize())
	if _, e := rand.Read(nonce); e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(c.Seal(nonce, nonce, plain, aad)), nil
}

// ErrMalformed and ErrAuthentication distinguish a damaged encoding from a
// wrong key or modified record.
var (
	ErrMalformed      = errors.New("invalid encrypted payload")
	ErrAuthentication = errors.New("authentication failed (wrong key or modified record)")
)

// Open reverses Seal. The caller owns (and should clear) the plaintext.
func Open(c cipher.AEAD, encoded string, aad []byte) ([]byte, error) {
	b, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || len(b) < c.NonceSize()+c.Overhead() {
		return nil, ErrMalformed
	}
	p, e := c.Open(nil, b[:c.NonceSize()], b[c.NonceSize():], aad)
	if e != nil {
		return nil, ErrAuthentication
	}
	return p, nil
}
