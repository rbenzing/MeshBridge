package webapp

// Secret-handling audit (0.6.21): remote login passwords, channel PSKs and
// backup passphrases supplied through the API must never come back in a
// response body (success or error), in the session state/events, or in log
// output. Every secret is a distinctive canary checked in all the encodings a
// leak could take.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
)

const (
	canaryPassword   = "CANARYpw7f3aQ" // fits MeshCore's 15-byte login limit
	canaryPassphrase = "CANARY-7f3a-backup-passphrase"
)

var (
	canaryPSK        = []byte("CANARY-7f3a-PSK!") // 16 bytes: a valid AES-128 key
	canaryCoreSecret = []byte("CANARY-7f3a-MCK!")
)

// encodings returns the forms in which a secret could leak.
func encodings(secret []byte) []string {
	return []string{string(secret), base64.StdEncoding.EncodeToString(secret), base64.RawStdEncoding.EncodeToString(secret),
		base64.URLEncoding.EncodeToString(secret), hex.EncodeToString(secret), strings.ToUpper(hex.EncodeToString(secret)),
		fmt.Sprint(secret), fmt.Sprintf("%x", secret), fmt.Sprintf("% x", secret)}
}

type secretAudit struct {
	t       *testing.T
	h       http.Handler
	m       *session.Manager
	log     *bytes.Buffer
	secrets []string
}

func newSecretAudit(t *testing.T, m *session.Manager) *secretAudit {
	t.Helper()
	var buf bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })
	a := &secretAudit{t: t, m: m, log: &buf}
	for _, s := range [][]byte{[]byte(canaryPassword), []byte(canaryPassphrase), canaryPSK, canaryCoreSecret} {
		a.secrets = append(a.secrets, encodings(s)...)
	}
	a.h = Handler(m, "secret", "localhost", "test")
	return a
}

// digest is a run of hexadecimal digits as long as a random ID or a hash.
var digest = regexp.MustCompile(`[0-9a-fA-F]{32,}`)

// leaks reports whether s contains the secret. A secret of a few digits, such as a Bluetooth PIN, turns up inside
// random IDs and hashes by chance, so it does not count there; its encoded forms and every longer secret do.
func leaks(s, secret string) bool {
	if len(secret) < 8 && strings.Trim(secret, "0123456789") == "" {
		s = digest.ReplaceAllString(s, "<digest>")
	}
	return strings.Contains(s, secret)
}

func TestLeaks(t *testing.T) {
	const pin = "735193"
	random := "d6e754aac1a0d7a013ce87119459be54a790db725c9" + pin + "09918ad50b11c10" // an ID that contains it by chance
	for s, want := range map[string]bool{
		`{"device":"` + random + `"}`:                     false,
		`{"device":"` + random + `","pin":"` + pin + `"}`: true,
		"pin " + pin + " refused":                         true,
		`{"pin":` + pin + `}`:                             true,
		"code" + pin:                                      true,
	} {
		if got := leaks(s, pin); got != want {
			t.Errorf("leaks(%q) = %v, want %v", s, got, want)
		}
	}
	for _, long := range encodings(canaryPSK) {
		if !leaks(strings.Repeat("ab", 16)+long+strings.Repeat("cd", 16), long) {
			t.Errorf("a longer secret inside a digest was not found: %q", long)
		}
	}
}

func (a *secretAudit) check(where, s string) {
	a.t.Helper()
	for _, c := range a.secrets {
		if leaks(s, c) {
			a.t.Fatalf("%s leaks a supplied secret (%d-byte form): %s", where, len(c), strings.ReplaceAll(s, c, "<CANARY>"))
		}
	}
}

// call performs a request and checks the response body.
func (a *secretAudit) call(method, path, body string) (int, string) {
	a.t.Helper()
	r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer secret")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	out := w.Body.String()
	a.check(method+" "+path+" response", out)
	return w.Code, out
}

func (a *secretAudit) must(method, path, body string) string {
	a.t.Helper()
	code, out := a.call(method, path, body)
	if code != 200 {
		a.t.Fatalf("%s %s: %d %s", method, path, code, out)
	}
	return out
}

func (a *secretAudit) fail(method, path, body string) {
	a.t.Helper()
	if code, out := a.call(method, path, body); code == 200 {
		a.t.Fatalf("%s %s unexpectedly succeeded: %s", method, path, out)
	}
}

// finish checks state, events and captured log output.
func (a *secretAudit) finish() {
	a.t.Helper()
	_, state := a.call("GET", "state", "")
	a.check("state", state)
	b, _ := json.Marshal(a.m.Snapshot(0))
	a.check("session snapshot", string(b))
	for _, e := range a.m.Snapshot(0).Events {
		a.check("event", e.Text+e.Hex)
	}
	a.check("log output", a.log.String())
}

func waitReady(t *testing.T, m *session.Manager) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for !m.Snapshot(0).Ready {
		if time.Now().After(end) {
			t.Fatal("not ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func jsonString(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestMeshtasticSecretsNeverEchoed(t *testing.T) {
	m := new(session.Manager)
	defer m.Disconnect()
	a := newSecretAudit(t, m)
	a.must("POST", "connect", fmt.Sprintf(`{"kind":"simulator","protocol":"meshtastic","address":"secret-audit-%d"}`, time.Now().UnixNano())) // a fresh simulated radio
	waitReady(t, m)
	var ch session.MeshtasticSection
	if err := json.Unmarshal([]byte(a.must("GET", "meshtastic/section?section=channel.1", "")), &ch); err != nil {
		t.Fatal(err)
	}
	edit := func(revision string, psk any, confirm bool) string {
		return jsonString(map[string]any{"local": ch.Local, "section": "channel.1", "revision": revision, "confirm": confirm, "allowSecrets": true,
			"expected": map[string]any{"settings.name": "", "role": "DISABLED"}, "changes": map[string]any{"settings.name": "Ops", "role": "SECONDARY", "settings.psk": psk}})
	}
	psk := base64.StdEncoding.EncodeToString(canaryPSK)
	// Failure paths first, each before anything is written.
	a.fail("POST", "meshtastic/section/set", edit("stale-revision", psk, true))
	a.fail("POST", "meshtastic/section/set", edit(ch.Revision, psk, false))
	a.fail("POST", "meshtastic/section/set", edit(ch.Revision, string(canaryPSK), true))                                         // not base64
	a.fail("POST", "meshtastic/section/set", edit(ch.Revision, base64.StdEncoding.EncodeToString(append(canaryPSK, 'x')), true)) // bad length
	a.fail("POST", "meshtastic/section/set", edit(ch.Revision, 12345, true))                                                     // wrong type
	a.fail("POST", "meshtastic/section/set", strings.Replace(edit(ch.Revision, psk, true), `"`+psk+`"`, psk, 1))                 // malformed JSON
	a.fail("POST", "meshtastic/section/set", strings.Replace(edit(ch.Revision, psk, true), `{`, `{"bogus":"`+psk+`",`, 1))       // secret as the value of an unknown field
	// Plan and verified write.
	a.must("POST", "meshtastic/section/plan", edit(ch.Revision, psk, true))
	a.must("POST", "meshtastic/section/set", edit(ch.Revision, psk, true))
	a.must("GET", "meshtastic/channels", "")
	// Backups: the passphrase never returns; secrets travel only encrypted.
	a.fail("POST", "meshtastic/backup", jsonString(map[string]any{"passphrase": canaryPassphrase[:10]}))
	bundle := a.must("POST", "meshtastic/backup", jsonString(map[string]any{"passphrase": canaryPassphrase, "includeSecrets": true}))
	var b struct {
		Bundle string `json:"bundle"`
	}
	if err := json.Unmarshal([]byte(bundle), &b); err != nil || b.Bundle == "" {
		t.Fatal(err)
	}
	a.fail("POST", "meshtastic/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase + "-wrong"}))
	a.fail("POST", "meshtastic/restore", jsonString(map[string]any{"bundle": base64.StdEncoding.EncodeToString([]byte(canaryPassphrase)), "passphrase": canaryPassphrase}))
	a.must("POST", "meshtastic/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase}))
	a.fail("POST", "settings/backup", jsonString(map[string]any{"passphrase": canaryPassphrase[:10]}))
	old := a.must("POST", "settings/backup", jsonString(map[string]any{"passphrase": canaryPassphrase}))
	if err := json.Unmarshal([]byte(old), &b); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "settings/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase}))
	a.fail("POST", "settings/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase + "-wrong"}))
	a.finish()
}

func TestMeshCoreSecretsNeverEchoed(t *testing.T) {
	m := new(session.Manager)
	defer m.Disconnect()
	open := func(context.Context, transport.Spec) (transport.Link, error) {
		return mc.SimulateWithRemoteNodes().(transport.Link), nil
	}
	if err := m.ConnectUsing(context.Background(), transport.Spec{Kind: "simulator", Protocol: "meshcore"}, open); err != nil {
		t.Fatal(err)
	}
	waitReady(t, m)
	a := newSecretAudit(t, m)
	identity := m.Snapshot(0).MeshCore.Self.Key
	repeater := strings.Repeat("44", 32)
	login := func(key, password string, confirm bool) string {
		return jsonString(map[string]any{"identity": identity, "key": key, "password": password, "confirm": confirm})
	}
	a.fail("POST", "meshcore/remote/login", login(repeater, canaryPassword, true)) // rejected by the node
	a.fail("POST", "meshcore/remote/login", login(repeater, canaryPassword, false))
	a.fail("POST", "meshcore/remote/login", login(repeater, canaryPassword+canaryPassword, true))  // too long
	a.fail("POST", "meshcore/remote/login", login(strings.Repeat("55", 32), canaryPassword, true)) // unknown node
	a.fail("POST", "meshcore/remote/login", strings.Replace(login(repeater, canaryPassword, true), `"`+canaryPassword+`"`, canaryPassword, 1))
	a.fail("POST", "meshcore/remote/login", strings.Replace(login(repeater, canaryPassword, true), `"`+canaryPassword+`"`, "[1,2]", 1))
	// A successful login: its (synthetic) password must not come back either.
	a.secrets = append(a.secrets, "sim-admin")
	a.must("POST", "meshcore/remote/login", login(repeater, "sim-admin", true))
	a.must("GET", "meshcore/remote/sessions", "")

	var slot mc.ChannelInfo
	if err := json.Unmarshal([]byte(a.must("GET", "meshcore/channel?index=1", "")), &slot); err != nil {
		t.Fatal(err)
	}
	set := func(secret, revision string) string {
		return jsonString(map[string]any{"identity": identity, "index": 1, "name": "Ops", "secret": secret, "confirm": true, "expectedName": slot.Name, "revision": revision})
	}
	secret := hex.EncodeToString(canaryCoreSecret)
	a.fail("POST", "meshcore/channel/set", set(secret, "stale"))
	a.fail("POST", "meshcore/channel/set", set(string(canaryCoreSecret), slot.Revision)) // not hex
	a.fail("POST", "meshcore/channel/set", set(secret+"00", slot.Revision))              // wrong length
	a.must("POST", "meshcore/channel/set", set(secret, slot.Revision))
	a.must("GET", "meshcore/channel?index=1", "")
	// Backups of the channel inventory carry keys only encrypted.
	bundle := a.must("POST", "settings/backup", jsonString(map[string]any{"passphrase": canaryPassphrase, "allChannels": true}))
	var b struct {
		Bundle string `json:"bundle"`
	}
	if err := json.Unmarshal([]byte(bundle), &b); err != nil || b.Bundle == "" {
		t.Fatal(err)
	}
	a.must("POST", "settings/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase}))
	a.fail("POST", "settings/restore", jsonString(map[string]any{"bundle": b.Bundle, "passphrase": canaryPassphrase + "-wrong"}))
	a.finish()
}
