package meshcore

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/rbenzing/meshbridge/internal/vault"
)

// Identity key backup and restore (CMD_EXPORT_PRIVATE_KEY 23, CMD_IMPORT_PRIVATE_KEY 24).
//
// Firmware facts at the pin (examples/companion_radio/MyMesh.cpp unless named):
//   - Export replies RESP_CODE_PRIVATE_KEY [14, prv_key 64] (1519-1524): the
//     65-byte buffer only fits the private half, so LocalIdentity::writeTo
//     copies prv_key alone (src/Identity.cpp:139-145). The private key is the
//     orlp/ed25519 expanded form: clamped scalar (bytes 0-31) and hash prefix.
//   - Import takes [24, prv_key 64] (1528-1547). LocalIdentity::readFrom with 64
//     bytes derives the public key from the scalar (src/Identity.cpp:151-159).
//     From companion-v1.12.0 validatePrivateKey rejects keys whose public key
//     starts with 0x00 or 0xFF (src/Identity.cpp:78-120). The identity is saved,
//     OK is written, then contacts are reloaded to recompute shared secrets
//     (1535-1540; the reload first ships in companion-v1.8.0).
//   - Both reply RESP_CODE_DISABLED [15] when the build omits
//     ENABLE_PRIVATE_KEY_EXPORT / ENABLE_PRIVATE_KEY_IMPORT (1525-1526,
//     1545-1546; enabled by default in platformio.ini:32-33).

const (
	cmdExportPrivateKey = 23
	cmdImportPrivateKey = 24
	respPrivateKey      = 14
	respDisabled        = 15

	identityKeyMagic = "MBMCID01" // sealed payload: magic, public key 32, private key 64
)

var (
	errIdentityKeyEncode = errors.New("meshcore identity key cannot be encoded; seal it with IdentityKey.Seal")
	errIdentityKeyEmpty  = errors.New("meshcore identity key is empty or destroyed")
)

// IdentityKey holds a companion's private identity key. It is opaque: it cannot
// be marshalled to JSON, text or binary, and fmt prints only the public key.
// Copies share the same secret, so Destroy clears it for every copy. The only
// way to persist it is Seal, which encrypts it with vault.SealSettings.
type IdentityKey struct{ k *identitySecret }

type identitySecret struct {
	mu  sync.Mutex
	pub [32]byte
	prv [64]byte
	set bool
}

func newIdentityKey(pub, prv []byte) IdentityKey {
	s := &identitySecret{set: true}
	copy(s.pub[:], pub)
	copy(s.prv[:], prv)
	return IdentityKey{s}
}

// with runs fn on the secret under its lock; it fails if the key is empty.
func (k IdentityKey) with(fn func(pub, prv []byte) error) error {
	if k.k == nil {
		return errIdentityKeyEmpty
	}
	k.k.mu.Lock()
	defer k.k.mu.Unlock()
	if !k.k.set {
		return errIdentityKeyEmpty
	}
	return fn(k.k.pub[:], k.k.prv[:])
}

// Valid reports whether the key holds secret material.
func (k IdentityKey) Valid() bool { return k.with(func(_, _ []byte) error { return nil }) == nil }

// PublicKey returns the public identity (hex) the key belongs to, or "".
func (k IdentityKey) PublicKey() string {
	var out string
	_ = k.with(func(pub, _ []byte) error { out = hex.EncodeToString(pub); return nil })
	return out
}

// Destroy overwrites the secret. Every copy of the key becomes empty.
func (k IdentityKey) Destroy() {
	if k.k == nil {
		return
	}
	k.k.mu.Lock()
	defer k.k.mu.Unlock()
	clear(k.k.prv[:])
	clear(k.k.pub[:])
	k.k.set = false
}

func (k IdentityKey) String() string {
	if p := k.PublicKey(); p != "" {
		return "meshcore.IdentityKey{public:" + p + " private:[redacted]}"
	}
	return "meshcore.IdentityKey{empty}"
}
func (k IdentityKey) GoString() string { return k.String() }

// Format applies to every verb, so %x, %q and %#v cannot expose the secret.
func (k IdentityKey) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(k.String())) }

func (IdentityKey) MarshalJSON() ([]byte, error)   { return nil, errIdentityKeyEncode }
func (IdentityKey) MarshalText() ([]byte, error)   { return nil, errIdentityKeyEncode }
func (IdentityKey) MarshalBinary() ([]byte, error) { return nil, errIdentityKeyEncode }
func (IdentityKey) GobEncode() ([]byte, error)     { return nil, errIdentityKeyEncode }
func (*IdentityKey) UnmarshalJSON([]byte) error    { return errIdentityKeyEncode }
func (*IdentityKey) UnmarshalText([]byte) error    { return errIdentityKeyEncode }

// Passphrase bounds match the encrypted settings backup (docs/SETTINGS-BACKUP.md).
const (
	minIdentityPassphrase = 16
	maxIdentityPassphrase = 1024
)

// Seal encrypts the key for storage with vault.SealSettings (MBCFG001 envelope:
// PBKDF2-HMAC-SHA256 600,000 rounds, AES-256-GCM). The plaintext payload is
// "MBMCID01" || public key || private key and is cleared after sealing. The
// returned bundle can be stored on its own or embedded (base64) in a settings
// backup payload; OpenIdentityKey reverses it.
func (k IdentityKey) Seal(passphrase []byte) ([]byte, error) {
	if len(passphrase) < minIdentityPassphrase || len(passphrase) > maxIdentityPassphrase {
		return nil, errors.New("identity key passphrase must contain 16-1024 bytes")
	}
	var sealed []byte
	err := k.with(func(pub, prv []byte) error {
		payload := make([]byte, 0, len(identityKeyMagic)+96)
		payload = append(append(append(payload, identityKeyMagic...), pub...), prv...)
		defer clear(payload)
		var e error
		sealed, e = vault.SealSettings(payload, passphrase)
		return e
	})
	return sealed, err
}

// OpenIdentityKey decrypts a bundle made by Seal. It verifies that the private
// key derives the recorded public key before returning it.
func OpenIdentityKey(bundle, passphrase []byte) (IdentityKey, error) {
	p, err := vault.OpenSettings(bundle, passphrase)
	if err != nil {
		return IdentityKey{}, err
	}
	defer clear(p)
	pub, prv, err := parseIdentityPayload(p)
	if err != nil {
		return IdentityKey{}, err
	}
	return newIdentityKey(pub, prv), nil
}

// parseIdentityPayload splits a decrypted Seal payload and checks the pair.
func parseIdentityPayload(p []byte) (pub, prv []byte, err error) {
	if len(p) != len(identityKeyMagic)+96 || string(p[:len(identityKeyMagic)]) != identityKeyMagic {
		return nil, nil, errors.New("not a MeshCore identity key bundle")
	}
	pub, prv = p[len(identityKeyMagic):len(identityKeyMagic)+32], p[len(identityKeyMagic)+32:]
	if err = checkKeyPair(pub, prv); err != nil {
		return nil, nil, err
	}
	return pub, prv, nil
}

// checkKeyPair requires that the scalar derives the recorded public key. It is
// applied to exported and unsealed keys; checkImportable adds the import rules.
func checkKeyPair(pub, prv []byte) error {
	if len(pub) != 32 || len(prv) != 64 {
		return errors.New("malformed identity key")
	}
	d := derivePublicKey(prv)
	if !bytes.Equal(d[:], pub) {
		return errors.New("identity private key does not match its public key")
	}
	return nil
}

// checkImportable applies the firmware's import rules ahead of a destructive
// write: a matching pair, a scalar below 2^255 (ref10 ge_scalarmult_base, used
// by ed25519_derive_pub, requires prv[31] <= 127; a larger scalar would derive
// another public key on the radio than here), and no 0x00/0xFF public key
// prefix (validatePrivateKey from companion-v1.12.0, src/Identity.cpp:78-83).
// Older firmware accepted those prefixes, so export does not apply this rule.
func checkImportable(pub, prv []byte) error {
	if e := checkKeyPair(pub, prv); e != nil {
		return e
	}
	if prv[31]&0x80 != 0 {
		return errors.New("identity private key scalar is out of range")
	}
	if pub[0] == 0x00 || pub[0] == 0xff {
		return errors.New("identity public key uses a reserved 0x00/0xFF prefix")
	}
	return nil
}

// ---- Ed25519 public key derivation (ed25519_derive_pub: [scalar]B) ----
//
// Go's crypto/ed25519 works from seeds, but the firmware exchanges the expanded
// scalar, so the base-point multiplication is done here with math/big on the
// twisted Edwards curve -x^2 + y^2 = 1 + d x^2 y^2 over GF(2^255-19) (RFC 8032
// section 5.1). It is used for host-side validation only, is not constant-time,
// and is tested against crypto/ed25519.
var (
	edP  = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	edD  = bigFromDecimal("37095705934669439343138083508754565189542113879843219016388785533085940283555")
	edBx = bigFromDecimal("15112221349535400772501151409588531511454012693041857206046113283949847762202")
	edBy = bigFromDecimal("46316835694926478169428394003475163141307993866256225615783033603165251855960")
)

func bigFromDecimal(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("invalid curve constant")
	}
	return v
}

// edAdd is the complete affine addition law for a = -1.
func edAdd(x1, y1, x2, y2 *big.Int) (*big.Int, *big.Int) {
	m := func(a, b *big.Int) *big.Int { return new(big.Int).Mod(new(big.Int).Mul(a, b), edP) }
	x1y2, y1x2, y1y2, x1x2 := m(x1, y2), m(y1, x2), m(y1, y2), m(x1, x2)
	t := m(edD, m(x1x2, y1y2))
	one := big.NewInt(1)
	dx := new(big.Int).ModInverse(new(big.Int).Mod(new(big.Int).Add(one, t), edP), edP)
	dy := new(big.Int).ModInverse(new(big.Int).Mod(new(big.Int).Sub(one, t), edP), edP)
	return m(new(big.Int).Add(x1y2, y1x2), dx), m(new(big.Int).Add(y1y2, x1x2), dy)
}

// derivePublicKey multiplies the base point by the little-endian scalar in
// prv[0:32] and encodes the point (y little-endian, x parity in bit 255).
func derivePublicKey(prv []byte) [32]byte {
	var le [32]byte
	for i := 0; i < 32; i++ {
		le[i] = prv[31-i]
	}
	s := new(big.Int).SetBytes(le[:])
	clear(le[:])
	x, y := big.NewInt(0), big.NewInt(1) // neutral element
	for i := s.BitLen() - 1; i >= 0; i-- {
		x, y = edAdd(x, y, x, y)
		if s.Bit(i) == 1 {
			x, y = edAdd(x, y, edBx, edBy)
		}
	}
	s.SetInt64(0)
	var out [32]byte
	yb := y.FillBytes(make([]byte, 32))
	for i := 0; i < 32; i++ {
		out[i] = yb[31-i]
	}
	out[31] |= byte(x.Bit(0)) << 7
	return out
}

// ---- Export and import operations ----

// IdentityExportRequest asks for the private key of the radio whose public key
// is Identity. Risk class: secret.
type IdentityExportRequest struct {
	Identity string `json:"identity"`
	Confirm  bool   `json:"confirm"`
}

// decodePrivateKeyReply parses RESP_CODE_PRIVATE_KEY [14, prv 64] (MyMesh.cpp:1521-1524).
func decodePrivateKeyReply(p []byte) ([]byte, error) {
	if len(p) != 65 || p[0] != respPrivateKey {
		return nil, errors.New("invalid private key response")
	}
	return p[1:], nil
}

// ExportIdentityKey reads the companion's private key into an opaque
// IdentityKey after re-verifying the radio identity. The key is checked against
// the public key reported in SELF_INFO before it is returned. The reply frame is
// cleared; the transport's own read buffer may hold the bytes until reused.
func (c *Client) ExportIdentityKey(r IdentityExportRequest) (IdentityKey, error) {
	return runOp(c, localOpWait, func() (IdentityKey, error, bool) {
		if !c.Capabilities().IdentityExport {
			return IdentityKey{}, errors.New("identity key export not validated for this companion protocol version"), false
		}
		if !r.Confirm {
			return IdentityKey{}, unconfirmed(false), false
		}
		s, e, fatal := c.verifyIdentity(r.Identity)
		if e != nil {
			return IdentityKey{}, e, fatal
		}
		reply, e := c.exchange([]byte{cmdExportPrivateKey}, respPrivateKey, respDisabled, respErr)
		if e != nil {
			return IdentityKey{}, e, true
		}
		defer clear(reply)
		switch reply[0] {
		case respDisabled:
			return IdentityKey{}, errors.New("this firmware build disables private key export (ENABLE_PRIVATE_KEY_EXPORT)"), false
		case respErr:
			return IdentityKey{}, rejected("private key export", reply), false
		}
		prv, e := decodePrivateKeyReply(reply)
		if e != nil {
			return IdentityKey{}, e, true
		}
		pub, _ := hex.DecodeString(s.Key)
		if e := checkKeyPair(pub, prv); e != nil {
			return IdentityKey{}, errors.New("exported key does not match the radio's public identity; not returned"), false
		}
		return newIdentityKey(pub, prv), nil, false
	})
}

// IdentityImportRequest replaces the radio's identity with Key. Identity is the
// radio's current public key, re-verified before the write. Risk class:
// destructive; AcceptIdentityReplace is the operator's acknowledgement that the
// current identity is lost unless it was exported.
type IdentityImportRequest struct {
	Identity              string      `json:"identity"`
	Key                   IdentityKey `json:"-"`
	Confirm               bool        `json:"confirm"`
	AcceptIdentityReplace bool        `json:"acceptIdentityReplace"`
}

// IdentityImportResult reports a verified identity replacement. The session is
// always ended afterwards; Reconnect is what CheckReconnect must find next.
type IdentityImportResult struct {
	Risk             RiskClass            `json:"risk"`
	PreviousIdentity string               `json:"previousIdentity"`
	Identity         string               `json:"identity"`
	Verified         bool                 `json:"verified"`
	SessionEnded     bool                 `json:"sessionEnded"`
	Outcome          string               `json:"outcome"`
	Reconnect        ReconnectExpectation `json:"reconnect"`
	At               time.Time            `json:"at"`
}

// ImportIdentityKey writes a private key and verifies by re-reading SELF_INFO
// that the radio reports the key's public identity. The network proof is
// discarded before the write and the remote logins once the radio accepts the
// key; on success the session ends
// (the identity it was bound to no longer exists) and the caller reconnects.
func (c *Client) ImportIdentityKey(r IdentityImportRequest) (IdentityImportResult, error) {
	return runOp(c, localOpWait, func() (IdentityImportResult, error, bool) {
		if !c.Capabilities().IdentityImport {
			return IdentityImportResult{}, errors.New("identity key import requires companion protocol v8-v14"), false
		}
		if !r.Confirm || !r.AcceptIdentityReplace {
			return IdentityImportResult{}, errors.New("identity import requires confirm and acceptIdentityReplace"), false
		}
		var cmd []byte
		var want string
		if e := r.Key.with(func(pub, prv []byte) error {
			if e := checkImportable(pub, prv); e != nil {
				return e
			}
			want = hex.EncodeToString(pub)
			cmd = append([]byte{cmdImportPrivateKey}, prv...)
			return nil
		}); e != nil {
			return IdentityImportResult{}, e, false
		}
		defer clear(cmd)
		s, e, fatal := c.verifyIdentity(r.Identity)
		if e != nil {
			return IdentityImportResult{}, e, fatal
		}
		if s.Key == want {
			return IdentityImportResult{}, errors.New("radio already uses this identity; nothing imported"), false
		}
		// Fail safe: the proof is discarded before sending, as for RF edits.
		c.mu.Lock()
		clear(c.networkSlots)
		c.s.Self.Network = ""
		c.mu.Unlock()
		out := IdentityImportResult{Risk: RiskDestructive, PreviousIdentity: s.Key, SessionEnded: true, At: time.Now().UTC()}
		reply, e := c.exchange(cmd, respOK, respErr, respDisabled)
		if e != nil {
			out.Outcome = "no reply to the import: the radio's identity is unknown; reconnect and check which public key it reports"
			return out, e, true
		}
		switch {
		case reply[0] == respDisabled:
			return IdentityImportResult{}, errors.New("this firmware build disables private key import (ENABLE_PRIVATE_KEY_IMPORT)"), false
		case reply[0] == respErr && len(reply) >= 2 && (reply[1] == 1 || reply[1] == 6):
			// Unsupported command or key refused by validatePrivateKey: nothing saved.
			return IdentityImportResult{}, rejected("identity import", reply), false
		case reply[0] == respErr:
			// ERR_CODE_FILE_IO_ERROR (1542) or unknown: storage may hold part of
			// the new identity, which a reboot would load.
			out.Outcome = "the radio failed while saving the identity; storage state is unknown; reconnect and verify before any write"
			c.endSession("identity import failed while saving; reconnect and verify")
			return out, rejected("identity import", reply), true
		}
		// Accepted from here on: the reconnect must find the key's identity.
		out.Reconnect = ReconnectExpectation{Operation: OpIdentityImport, Identity: want}
		c.mu.Lock()
		clear(c.remote) // logins were made under the previous identity
		c.mu.Unlock()
		// freshSelf refuses a changed key by design; read SELF_INFO directly.
		p, e := c.exchange(append([]byte{1, 3, 0, 0, 0, 0, 0, 0}, []byte("MeshBridge")...), 5)
		var now Self
		if e == nil {
			now, e = self(p)
		}
		if e != nil {
			out.Outcome = "the radio accepted the key but its identity could not be re-read; reconnect and call CheckReconnect"
			c.endSession("identity key accepted but unverified; reconnect and verify")
			return out, fmt.Errorf("identity key accepted but not verified: %w", e), true
		}
		out.Identity = now.Key
		if now.Key != want {
			out.Outcome = "radio accepted the key but reports another public key; reconnect and verify before any write"
			c.endSession("identity import readback mismatch; reconnect and verify")
			return out, errors.New("identity import readback mismatch; reconnect and verify"), true
		}
		out.Verified = true
		out.Outcome = "identity replaced and verified by SELF_INFO; reconnect to continue"
		c.endSession("radio identity replaced; reconnect")
		return out, nil, true
	})
}
