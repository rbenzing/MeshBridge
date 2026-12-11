package firmware

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
)

// Detached manifest signatures.
//
// A signature file is JSON:
//
//	{"format":"meshbridge.firmware-signature/1","algorithm":"ed25519",
//	 "keyId":"<32 hex>","signature":"<base64 of 64 bytes>"}
//
// The signed message is the ASCII prefix "meshbridge.firmware-manifest/1\n"
// followed by Manifest.Canonical(). Ed25519 is RFC 8032 (Go crypto/ed25519).
// A trusted key file is JSON:
//
//	{"format":"meshbridge.firmware-key/1","name":"<label>","publicKey":"<base64 of 32 bytes>"}
//
// The key ID is the first 16 bytes of SHA-256(public key), hex encoded.
// Upstream Meshtastic and MeshCore releases are not signed (see
// docs/FIRMWARE.md); signatures are for operators who curate manifests.

const (
	SignatureFormat  = "meshbridge.firmware-signature/1"
	TrustedKeyFormat = "meshbridge.firmware-key/1"
	maxSignatureFile = 4 << 10
)

// Authentication statuses.
const (
	// AuthIntegrityOnly: the manifest has no signature. Artifact SHA-256 values
	// are checked, which proves the files match the manifest, not who made it.
	AuthIntegrityOnly = "integrity-checked-only"
	// AuthSigned: the manifest signature verified against a trusted key.
	AuthSigned = "authenticated"
)

// Authentication records how a manifest was authenticated.
type Authentication struct {
	Status  string `json:"status"`
	KeyID   string `json:"keyId,omitempty"`
	KeyName string `json:"keyName,omitempty"`
}

// TrustedKey is an operator-imported Ed25519 public key.
type TrustedKey struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	PublicKey ed25519.PublicKey `json:"-"`
}

type keyFile struct {
	Format    string `json:"format"`
	Name      string `json:"name"`
	PublicKey string `json:"publicKey"`
}

type signatureFile struct {
	Format    string `json:"format"`
	Algorithm string `json:"algorithm"`
	KeyID     string `json:"keyId"`
	Signature string `json:"signature"`
}

// KeyID returns the identifier of an Ed25519 public key.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:16])
}

// ParseTrustedKey parses an operator-supplied trusted key file.
func ParseTrustedKey(r io.Reader) (TrustedKey, error) {
	data, err := readBounded(r, maxSignatureFile)
	if err != nil {
		return TrustedKey{}, refuse(CodeTrustedKeyInvalid, "%v", err)
	}
	var k keyFile
	if err := strictUnmarshal(data, &k); err != nil {
		return TrustedKey{}, refuse(CodeTrustedKeyInvalid, "%v", err)
	}
	if k.Format != TrustedKeyFormat {
		return TrustedKey{}, refuse(CodeTrustedKeyInvalid, "format must be %q", TrustedKeyFormat)
	}
	if !printableText(k.Name, 64) {
		return TrustedKey{}, refuse(CodeTrustedKeyInvalid, "name must be 1-64 printable characters")
	}
	pub, err := base64.StdEncoding.Strict().DecodeString(k.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return TrustedKey{}, refuse(CodeTrustedKeyInvalid, "publicKey must be base64 of %d bytes", ed25519.PublicKeySize)
	}
	return TrustedKey{ID: KeyID(pub), Name: k.Name, PublicKey: ed25519.PublicKey(pub)}, nil
}

// MarshalTrustedKey encodes pub as a trusted key file.
func MarshalTrustedKey(name string, pub ed25519.PublicKey) ([]byte, error) {
	if !printableText(name, 64) || len(pub) != ed25519.PublicKeySize {
		return nil, refuse(CodeTrustedKeyInvalid, "invalid name or key length")
	}
	return json.Marshal(keyFile{Format: TrustedKeyFormat, Name: name, PublicKey: base64.StdEncoding.EncodeToString(pub)})
}

func signedMessage(m *Manifest) ([]byte, error) {
	c, err := m.Canonical()
	if err != nil {
		return nil, err
	}
	return append([]byte(ManifestFormat+"\n"), c...), nil
}

// SignManifest produces a detached signature file for m. It is used by
// operator tooling and tests; MeshBridge itself never holds private keys.
func SignManifest(m *Manifest, priv ed25519.PrivateKey) ([]byte, error) {
	msg, err := signedMessage(m)
	if err != nil {
		return nil, err
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok || len(priv) != ed25519.PrivateKeySize {
		return nil, refuse(CodeSignatureInvalid, "invalid private key")
	}
	return json.Marshal(signatureFile{
		Format:    SignatureFormat,
		Algorithm: "ed25519",
		KeyID:     KeyID(pub),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg)),
	})
}

// Authenticate checks an optional detached signature. A nil or empty sig
// yields AuthIntegrityOnly. A signature that is present but malformed, made by
// an unknown key or invalid is a Refusal: it is never downgraded to
// integrity-only.
func Authenticate(m *Manifest, sig []byte, keys []TrustedKey) (Authentication, error) {
	if len(bytes.TrimSpace(sig)) == 0 {
		return Authentication{Status: AuthIntegrityOnly}, nil
	}
	if len(sig) > maxSignatureFile {
		return Authentication{}, refuse(CodeSignatureInvalid, "signature file larger than %d bytes", maxSignatureFile)
	}
	var s signatureFile
	if err := strictUnmarshal(sig, &s); err != nil {
		return Authentication{}, refuse(CodeSignatureInvalid, "%v", err)
	}
	if s.Format != SignatureFormat || s.Algorithm != "ed25519" {
		return Authentication{}, refuse(CodeSignatureInvalid, "unsupported signature format or algorithm")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s.Signature)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return Authentication{}, refuse(CodeSignatureInvalid, "signature must be base64 of %d bytes", ed25519.SignatureSize)
	}
	msg, err := signedMessage(m)
	if err != nil {
		return Authentication{}, refuse(CodeSignatureInvalid, "%v", err)
	}
	for _, k := range keys {
		if k.ID != s.KeyID || len(k.PublicKey) != ed25519.PublicKeySize {
			continue
		}
		if !ed25519.Verify(k.PublicKey, msg, raw) {
			return Authentication{}, refuse(CodeSignatureInvalid, "signature does not verify with trusted key %s", k.ID)
		}
		return Authentication{Status: AuthSigned, KeyID: k.ID, KeyName: k.Name}, nil
	}
	return Authentication{}, refuse(CodeSignatureInvalid, "signed by key %s, which is not a trusted key", s.KeyID)
}
