package chat

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/vault"
)

const legacyEncryptedKind = "chat-aead-v1"
const previousEncryptedKind = "chat-aead-v2"
const encryptedKind = "chat-aead-v3"
const keyCheck = "MeshBridge chat key check v1"

// The local key is separate from the archive; Windows additionally binds it to
// the current OS account with DPAPI. Never create a replacement for an encrypted archive.
func loadCipher(path string, allowCreate bool, networkKey *[32]byte, rows *rowCrypto) (cipher.AEAD, error) {
	derive := func(key []byte) (cipher.AEAD, error) {
		c, err := makeCipher(key)
		if err != nil {
			return nil, err
		}
		h := hmac.New(sha256.New, key)
		h.Write([]byte("MeshBridge/network-proof/v1"))
		copy(networkKey[:], h.Sum(nil))
		return c, rows.init(key)
	}
	key, err := vault.LoadKey(path, allowCreate)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return derive(key)
}

func makeCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid history key length")
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(b)
}
func seal(c cipher.AEAD, text string, aad []byte) (string, error) {
	nonce := make([]byte, c.NonceSize())
	if _, e := rand.Read(nonce); e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(c.Seal(nonce, nonce, []byte(text), aad)), nil
}
func unseal(c cipher.AEAD, text string, aad []byte) (string, error) {
	b, e := base64.StdEncoding.Strict().DecodeString(text)
	if e != nil || len(b) < c.NonceSize()+c.Overhead() {
		return "", errors.New("invalid encrypted history payload")
	}
	p, e := c.Open(nil, b[:c.NonceSize()], b[c.NonceSize():], aad)
	if e != nil {
		return "", errors.New("history authentication failed (wrong key or modified record)")
	}
	defer clear(p)
	return string(p), nil
}

// Authenticate message metadata too, including destination, status, timestamps,
// and radio identity. Normalize time zones to avoid representation differences.
func recordAAD(r Record) ([]byte, error) {
	r.Text = ""
	r.Created = r.Created.UTC()
	r.Updated = r.Updated.UTC()
	b, e := json.Marshal(r)
	if e != nil {
		return nil, fmt.Errorf("history metadata: %w", e)
	}
	return append([]byte("MeshBridge/chat/record/v1\x00"), b...), nil
}
