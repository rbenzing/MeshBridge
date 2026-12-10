// Package networkproof creates installation-local, keyed configuration fingerprints.
// It is not radio attestation and must not be used as a public network identifier.
package networkproof

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

func Digest(key [32]byte, domain string, parts ...[]byte) string {
	if key == ([32]byte{}) {
		return ""
	}
	h := hmac.New(sha256.New, key[:])
	h.Write([]byte("MeshBridge/network/v1\x00"))
	var n [4]byte
	write := func(p []byte) { binary.BigEndian.PutUint32(n[:], uint32(len(p))); h.Write(n[:]); h.Write(p) }
	write([]byte(domain))
	for _, p := range parts {
		write(p)
	}
	return hex.EncodeToString(h.Sum(nil))
}
