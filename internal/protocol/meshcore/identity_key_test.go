package meshcore

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"

	"github.com/rbenzing/meshbridge/internal/vault"
)

// orlpKey builds the firmware's key form from an RFC 8032 seed: the clamped
// SHA-512 scalar followed by the hash prefix (ed25519_create_keypair).
func orlpKey(seed []byte) (pub, prv []byte) {
	h := sha512.Sum512(seed)
	h[0] &= 248
	h[31] &= 63
	h[31] |= 64
	return ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey), h[:]
}

// derivePublicKey must agree with crypto/ed25519 for the firmware's key form.
func TestDerivePublicKey(t *testing.T) {
	for i := 0; i < 48; i++ {
		seed := sha512.Sum512([]byte{byte(i), 'k'})
		pub, prv := orlpKey(seed[:32])
		if d := derivePublicKey(prv); !bytes.Equal(d[:], pub) {
			t.Fatalf("seed %d: %x != %x", i, d, pub)
		}
	}
	pub, prv := orlpKey(simDeviceSeed)
	if checkKeyPair(pub, prv) != nil {
		t.Fatal("simulated device seed is not a valid firmware identity")
	}
	other, _ := orlpKey(bytes.Repeat([]byte{1}, 32))
	if checkKeyPair(other, prv) == nil || checkKeyPair(pub[:31], prv) == nil {
		t.Fatal("mismatched pair accepted")
	}
	// Firmware from companion-v1.12.0 refuses public keys with a 0x00/0xFF
	// prefix on import (src/Identity.cpp:82-83); older firmware accepted them,
	// so such a key can still be exported and sealed, but not imported.
	for i := 0; ; i++ {
		seed := sha512.Sum512([]byte{byte(i), byte(i >> 8), 'r'})
		p, k := orlpKey(seed[:32])
		if p[0] == 0 || p[0] == 0xff {
			if e := checkKeyPair(p, k); e != nil {
				t.Fatal("reserved-prefix key not exportable:", e)
			}
			if e := checkImportable(p, k); e == nil || !strings.Contains(e.Error(), "reserved") {
				t.Fatal(e)
			}
			break
		}
	}
	// A scalar with the top bit set derives another key in the firmware's ref10
	// code, so it is refused before the destructive write.
	big := append([]byte(nil), prv...)
	big[31] |= 0x80
	bp := derivePublicKey(big)
	if checkKeyPair(bp[:], big) != nil || checkImportable(bp[:], big) == nil {
		t.Fatal("out-of-range scalar accepted for import")
	}
}

// secretForms are the encodings in which a leaked private key would appear.
func secretForms(prv []byte) []string {
	return []string{hex.EncodeToString(prv), strings.ToUpper(hex.EncodeToString(prv)), hex.EncodeToString(prv[:16]),
		base64.StdEncoding.EncodeToString(prv), base64.RawURLEncoding.EncodeToString(prv), string(prv[:16]), fmt.Sprint(prv[:8])}
}

func assertNoSecret(t *testing.T, prv []byte, outputs ...string) {
	t.Helper()
	for _, out := range outputs {
		for _, f := range secretForms(prv) {
			if strings.Contains(out, f) {
				t.Fatalf("private key leaked: %q", out)
			}
		}
	}
}

func TestIdentityKeyCannotLeak(t *testing.T) {
	pub, prv := orlpKey(simDeviceSeed)
	k := newIdentityKey(pub, prv)
	type wrapper struct {
		Key  IdentityKey
		Ptr  *IdentityKey
		Any  any
		hide IdentityKey
	}
	w := wrapper{Key: k, Ptr: &k, Any: k, hide: k}
	var outs []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%T"} {
		outs = append(outs, fmt.Sprintf(verb, k), fmt.Sprintf(verb, &k), fmt.Sprintf(verb, w), fmt.Sprintf(verb, []IdentityKey{k}))
	}
	outs = append(outs, k.String(), k.GoString(), fmt.Sprint(map[string]IdentityKey{"k": k}))
	var logged bytes.Buffer
	log.New(&logged, "", 0).Printf("%v %+v", k, w)
	outs = append(outs, logged.String())
	// Encoders refuse the key instead of emitting it.
	for _, v := range []any{k, &k, w, map[string]any{"k": k}, []IdentityKey{k}} {
		if j, e := json.Marshal(v); e == nil {
			t.Fatalf("JSON encoded the key: %s", j)
		}
	}
	if _, e := k.MarshalText(); e == nil {
		t.Fatal("text")
	}
	if _, e := k.MarshalBinary(); e == nil {
		t.Fatal("binary")
	}
	if e := gob.NewEncoder(&bytes.Buffer{}).Encode(w); e == nil {
		t.Fatal("gob encoded the key")
	}
	if x, e := xml.Marshal(w); e == nil {
		outs = append(outs, string(x))
	}
	var back IdentityKey
	if json.Unmarshal([]byte(`"`+hex.EncodeToString(prv)+`"`), &back) == nil || back.Valid() {
		t.Fatal("key decoded from JSON")
	}
	// The import request carries the key only in an unserialized field.
	r := IdentityImportRequest{Identity: "id", Key: k, Confirm: true}
	j, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	outs = append(outs, string(j), fmt.Sprintf("%v %+v %#v", r, r, r))
	// Errors built from the key never quote it.
	outs = append(outs, fmt.Errorf("wrapped: %v", k).Error(), errors.Join(errIdentityKeyEncode, fmt.Errorf("%+v", w)).Error())
	assertNoSecret(t, prv, outs...)
	if !strings.Contains(k.String(), hex.EncodeToString(pub)) {
		t.Fatal("public key missing from the redacted form")
	}
	// Destroy clears every copy.
	c := k
	c.Destroy()
	if k.Valid() || k.PublicKey() != "" || k.String() != "meshcore.IdentityKey{empty}" {
		t.Fatal("destroyed key still usable")
	}
	if _, e := k.Seal(bytes.Repeat([]byte("p"), 16)); e == nil {
		t.Fatal("sealed a destroyed key")
	}
	var zero IdentityKey
	zero.Destroy()
	if zero.Valid() {
		t.Fatal("zero key valid")
	}
}

func TestIdentityKeySeal(t *testing.T) {
	pub, prv := orlpKey(simDeviceSeed)
	k := newIdentityKey(pub, prv)
	pass := []byte("correct horse battery staple")
	if _, e := k.Seal([]byte("short")); e == nil {
		t.Fatal("weak passphrase accepted")
	}
	b, e := k.Seal(pass)
	if e != nil {
		t.Fatal(e)
	}
	assertNoSecret(t, prv, string(b), base64.StdEncoding.EncodeToString(b))
	got, e := OpenIdentityKey(b, pass)
	if e != nil || got.PublicKey() != hex.EncodeToString(pub) {
		t.Fatal(got, e)
	}
	if e = got.with(func(_, p []byte) error {
		if !bytes.Equal(p, prv) {
			return errors.New("private key changed")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if _, e = OpenIdentityKey(b, []byte("wrong passphrase, wrong")); e == nil {
		t.Fatal("wrong passphrase opened the key")
	}
	tampered := append([]byte(nil), b...)
	tampered[len(tampered)-1] ^= 1
	if _, e = OpenIdentityKey(tampered, pass); e == nil {
		t.Fatal("tampered bundle opened")
	}
	// A settings bundle, or a key whose halves do not match, is refused with
	// an error that does not quote the payload.
	for _, payload := range [][]byte{[]byte(`{"version":1}`), append(append([]byte(identityKeyMagic), bytes.Repeat([]byte{7}, 32)...), prv...)} {
		x, e := vault.SealSettings(payload, pass)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = OpenIdentityKey(x, pass); e == nil {
			t.Fatal("foreign bundle accepted")
		} else {
			assertNoSecret(t, prv, e.Error())
		}
	}
}

func TestIdentityKeyExportImport(t *testing.T) {
	fastSettle(t)
	dev := NewSimulatedDevice(false)
	c := startDevice(t, dev)
	original := c.Snapshot().Self.Key
	for _, r := range []IdentityExportRequest{{Identity: original}, {Identity: strings.Repeat("ab", 32), Confirm: true}} {
		if k, e := c.ExportIdentityKey(r); e == nil || k.Valid() {
			t.Fatalf("export accepted %+v", r)
		}
	}
	key, e := c.ExportIdentityKey(IdentityExportRequest{Identity: original, Confirm: true})
	if e != nil || key.PublicKey() != original {
		t.Fatal(key, e)
	}
	var prv []byte
	_ = key.with(func(_, p []byte) error { prv = append(prv, p...); return nil })
	snap, _ := json.Marshal(c.Snapshot())
	assertNoSecret(t, prv, string(snap), fmt.Sprint(c.Snapshot()))

	// Erase the radio: it comes back with a new identity.
	res, e := c.FactoryReset(FactoryResetRequest{Identity: original, Confirm: true, AcceptDataLoss: true})
	if e != nil {
		t.Fatal(e)
	}
	waitEnded(t, c)
	c = startDevice(t, dev)
	fresh := c.Snapshot().Self.Key
	if chk, e := c.CheckReconnect(res.Reconnect); e != nil || !chk.Fresh || fresh == original {
		t.Fatal(chk, e)
	}
	own, e := c.ExportIdentityKey(IdentityExportRequest{Identity: fresh, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	// Refusals: missing acknowledgements, wrong radio, the identity it already
	// has, an empty key and an inconsistent key pair. None sends command 24.
	bad := newIdentityKey(bytes.Repeat([]byte{0x42}, 32), prv)
	for _, r := range []IdentityImportRequest{
		{Identity: fresh, Key: key, Confirm: true},
		{Identity: fresh, Key: key, AcceptIdentityReplace: true},
		{Identity: original, Key: key, Confirm: true, AcceptIdentityReplace: true},
		{Identity: fresh, Key: own, Confirm: true, AcceptIdentityReplace: true},
		{Identity: fresh, Confirm: true, AcceptIdentityReplace: true},
		{Identity: fresh, Key: bad, Confirm: true, AcceptIdentityReplace: true},
	} {
		_, e := c.ImportIdentityKey(r)
		if e == nil {
			t.Fatalf("import accepted %+v", r)
		}
		assertNoSecret(t, prv, e.Error())
	}
	if hasCommand(dev, cmdImportPrivateKey) || !c.Snapshot().Ready {
		t.Fatal("refused import reached the radio")
	}
	// A factory-reset expectation fails when the identity did not change.
	if chk, e := c.CheckReconnect(ReconnectExpectation{Operation: OpFactoryReset, Identity: fresh, IdentityMayChange: true}); e == nil || chk.Fresh {
		t.Fatal("unchanged identity accepted as a completed factory reset", chk)
	}
	// Restore the original identity: verified by SELF_INFO, session ended.
	imp, e := c.ImportIdentityKey(IdentityImportRequest{Identity: fresh, Key: key, Confirm: true, AcceptIdentityReplace: true})
	if e != nil || !imp.Verified || !imp.SessionEnded || imp.Identity != original || imp.PreviousIdentity != fresh || imp.Risk != RiskDestructive ||
		imp.Reconnect != (ReconnectExpectation{Operation: OpIdentityImport, Identity: original}) {
		t.Fatalf("%+v %v", imp, e)
	}
	j, _ := json.Marshal(imp)
	assertNoSecret(t, prv, string(j), fmt.Sprintf("%+v", imp))
	waitEnded(t, c)
	if dev.Identity() != original {
		t.Fatal("device identity not restored")
	}
	dev.ClearCommands()
	c = startDevice(t, dev)
	if chk, e := c.CheckReconnect(imp.Reconnect); e != nil || chk.IdentityChanged || chk.Identity != original {
		t.Fatal(chk, e)
	}
	onlyReads(t, dev)
}

func TestIdentityKeyRefusedByFirmware(t *testing.T) {
	// The default simulator models a build without ENABLE_PRIVATE_KEY_EXPORT/
	// IMPORT: RESP_CODE_DISABLED is a non-fatal refusal.
	fastRemoteTimeouts(t)
	c, _ := startSim(t, pinnedVersion, true)
	id := c.Snapshot().Self.Key
	if _, e := c.RemoteLogin(RemoteLoginRequest{Identity: id, Key: repeaterKey, Password: "sim-admin", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	if _, e := c.ExportIdentityKey(IdentityExportRequest{Identity: id, Confirm: true}); e == nil || !strings.Contains(e.Error(), "disables") || !c.Snapshot().Ready {
		t.Fatal(e)
	}
	pub, prv := orlpKey(simDeviceSeed)
	k := newIdentityKey(pub, prv)
	if _, e := c.ImportIdentityKey(IdentityImportRequest{Identity: id, Key: k, Confirm: true, AcceptIdentityReplace: true}); e == nil || !strings.Contains(e.Error(), "disables") || !c.Snapshot().Ready {
		t.Fatal(e)
	}
	// A refused import keeps the logins: the identity did not change.
	if len(c.RemoteSessions()) != 1 {
		t.Fatal("refused import changed the session state")
	}
	// Import is gated to v8+ (contacts reloaded from companion-v1.8.0); export from v3.
	c7, s7 := startSim(t, 7, false)
	s7.mu.Lock()
	s7.keyBuild = true
	s7.mu.Unlock()
	if _, e := c7.ImportIdentityKey(IdentityImportRequest{Identity: c7.Snapshot().Self.Key, Key: k, Confirm: true, AcceptIdentityReplace: true}); e == nil || !strings.Contains(e.Error(), "v8") {
		t.Fatal(e)
	}
	s7.mu.Lock()
	sent := bytes.IndexByte(s7.log, cmdImportPrivateKey) >= 0
	s7.mu.Unlock()
	if sent {
		t.Fatal("v7 import sent")
	}
}

// A save failure after the radio started writing the identity ends the
// session: storage may hold part of the new identity.
func TestIdentityImportSaveFailure(t *testing.T) {
	s, l := newSimWith(pinnedVersion, false, false)
	s.mu.Lock()
	s.keyBuild = true
	s.mu.Unlock()
	s.failSave.Store(true)
	c := Start(l)
	t.Cleanup(func() { c.Close() })
	wait(t, c, func(v Snapshot) bool { return v.Ready })
	pub, prv := orlpKey(simDeviceSeed)
	res, e := c.ImportIdentityKey(IdentityImportRequest{Identity: c.Snapshot().Self.Key, Key: newIdentityKey(pub, prv), Confirm: true, AcceptIdentityReplace: true})
	if e == nil || !res.SessionEnded || res.Verified || res.Reconnect.Identity != "" {
		t.Fatalf("%+v %v", res, e)
	}
	waitEnded(t, c)
	if !strings.Contains(c.Snapshot().Error, "failed while saving") {
		t.Fatal(c.Snapshot().Error)
	}
}
