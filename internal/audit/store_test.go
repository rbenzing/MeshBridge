package audit

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/storage"
)

type clock struct{ ns atomic.Int64 }

func (c *clock) now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *clock) advance(d time.Duration) { c.ns.Add(int64(d)) }

const testIdentity = "0a1b2c3d"

func newClock() *clock {
	c := &clock{}
	c.ns.Store(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC).UnixNano())
	return c
}

func openAt(t *testing.T, path string, c *clock) *Store {
	t.Helper()
	s, err := open(path, Options{AppVersion: "0.6.21"}, c.now)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newStore(t *testing.T) (*Store, string, *clock) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.sqlite3")
	c := newClock()
	s := openAt(t, path, c)
	t.Cleanup(func() { s.Close() })
	return s, path, c
}

func begin(op string) Begin {
	return Begin{Radio: "default", Protocol: "meshtastic", Identity: testIdentity, Operation: op, Target: "config.lora", Risk: "write",
		Changes: []string{"hop_limit"}, Acknowledged: []string{"confirmReboot"}}
}

func write(t *testing.T, s *Store, b Begin, f Final) string {
	t.Helper()
	id, err := s.Begin(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.Outcome != "" {
		if err = s.Finish(id, f); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func mustVerify(t *testing.T, s *Store) VerifyReport {
	t.Helper()
	r, err := s.Verify()
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK {
		t.Fatalf("chain broken: %+v", r.Break)
	}
	return r
}

// exec modifies the closed database directly, as an attacker with file
// access (but not the key) could.
func exec(t *testing.T, path string, q string, args ...any) {
	t.Helper()
	db, err := storage.OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Transaction(func(tx *storage.Tx) error { return tx.Exec(q, args...) }); err != nil {
		t.Fatal(err)
	}
}

// bulk appends n finalised receipts in one transaction (fast fixtures).
func bulk(t *testing.T, s *Store, n int, op string) {
	t.Helper()
	err := s.db.Transaction(func(tx *storage.Tx) error {
		c, e := s.readChain(tx)
		if e != nil {
			return e
		}
		dev := s.DeviceID("meshtastic", testIdentity)
		for i := 0; i < n; i++ {
			id := newReceiptID()
			t := ms(s.now())
			if e = s.appendEntry(tx, &c, entryColumns{receipt: id, kind: kindBegin, t: t, device: dev, operation: op, outcome: string(Pending)},
				entryPayload{Begin: &beginRecord{Protocol: "meshtastic", Identity: testIdentity, Risk: "write", AppVersion: s.version}}); e != nil {
				return e
			}
			if e = s.appendEntry(tx, &c, entryColumns{receipt: id, kind: kindFinal, t: t, device: dev, operation: op, outcome: string(Verified)},
				entryPayload{Final: &finalRecord{}}); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReceiptLifecycle(t *testing.T) {
	s, _, c := newStore(t)
	before := map[string]any{"hop_limit": 3}
	after := map[string]any{"hop_limit": 5}
	id := write(t, s, begin("meshtastic.section.set"), Final{})
	p, err := s.List(Query{})
	if err != nil || len(p.Receipts) != 1 {
		t.Fatal(p, err)
	}
	r := p.Receipts[0]
	if r.ID != id || r.Outcome != Pending || r.Finished != nil || r.Identity != "" || r.Device != s.DeviceID("meshtastic", testIdentity) ||
		r.Operation != "meshtastic.section.set" || r.Target != "config.lora" || r.AppVersion != "0.6.21" || r.Radio != "default" ||
		len(r.Changes) != 1 || r.Acknowledged[0] != "confirmReboot" {
		t.Fatalf("%+v", r)
	}
	c.advance(time.Second)
	plan := &Plan{Strategy: "transaction", Reboot: true, Rebooted: true, Reason: "firmware reboots when modem_preset changes"}
	if err = s.Finish(id, Final{Outcome: Verified, Before: before, After: after, Plan: plan}); err != nil {
		t.Fatal(err)
	}
	if err = s.Finish(id, Final{Outcome: Failed}); err == nil {
		t.Fatal("receipt finalised twice")
	}
	if err = s.Finish(newReceiptID(), Final{Outcome: Failed}); err == nil {
		t.Fatal("unknown receipt finalised")
	}
	for _, bad := range []Final{{}, {Outcome: Pending}, {Outcome: "maybe"}, {Outcome: Failed, ErrorClass: "Bad Class"}} {
		if s.Finish(write(t, s, begin("meshtastic.section.set"), Final{}), bad) == nil {
			t.Fatalf("invalid final %+v accepted", bad)
		}
	}
	p, _ = s.List(Query{Identifiers: true, Outcome: Verified})
	r = p.Receipts[0]
	if len(p.Receipts) != 1 || r.Outcome != Verified || r.Finished == nil || !r.Finished.After(r.Time) || r.Identity != testIdentity ||
		r.Before == "" || r.After == "" || r.Before == r.After || *r.Plan != *plan {
		t.Fatalf("%+v", p)
	}
	// Digests are keyed and deterministic for equal states.
	id2 := write(t, s, begin("meshtastic.section.set"), Final{Outcome: Verified, Before: after, After: before})
	p, _ = s.List(Query{})
	for _, x := range p.Receipts {
		if x.ID == id2 && (x.Before != r.After || x.After != r.Before) {
			t.Fatal("state digests not comparable", x, r)
		}
	}
	mustVerify(t, s)
}

func TestBeginValidation(t *testing.T) {
	s, _, _ := newStore(t)
	for name, change := range map[string]func(*Begin){
		"protocol":       func(b *Begin) { b.Protocol = "raw" },
		"system":         func(b *Begin) { b.Protocol = systemProtocol },
		"operation":      func(b *Begin) { b.Operation = "Set Things" },
		"long operation": func(b *Begin) { b.Operation = "a." + strings.Repeat("b", 70) },
		"risk":           func(b *Begin) { b.Risk = "severe" },
		"target control": func(b *Begin) { b.Target = "a\nb" },
		"long radio":     func(b *Begin) { b.Radio = strings.Repeat("r", 41) },
		"empty change":   func(b *Begin) { b.Changes = []string{""} },
		"many changes":   func(b *Begin) { b.Changes = make([]string, 65) },
		"ack value":      func(b *Begin) { b.Acknowledged = []string{"confirm=yes"} },
	} {
		b := begin("meshtastic.section.set")
		change(&b)
		if _, err := s.Begin(b); err == nil {
			t.Error(name, "accepted")
		}
	}
	if p, _ := s.List(Query{}); len(p.Receipts) != 0 {
		t.Fatal("invalid begin stored")
	}
}

// Nothing passed as a state appears in the database, a listing or an export:
// only keyed digests are stored.
func TestSecretsNeverStored(t *testing.T) {
	s, path, _ := newStore(t)
	secret := "c2VjcmV0LXBzay12YWx1ZQ-SECRET"
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Unverified, ErrorClass: "unverified",
		Before: map[string]any{"settings.psk": secret}, After: map[string]any{"settings.psk": secret + "2"}})
	p, _ := s.List(Query{Identifiers: true})
	j, _ := json.Marshal(p)
	ej, err := s.Export(ExportRequest{Format: "json", IncludeIdentifiers: true})
	if err != nil {
		t.Fatal(err)
	}
	ec, _ := s.Export(ExportRequest{Format: "csv", IncludeIdentifiers: true})
	s.Close()
	raw, _ := os.ReadFile(path)
	for name, b := range map[string][]byte{"list": j, "json export": []byte(ej.Content), "csv export": []byte(ec.Content), "database": raw} {
		if bytes.Contains(b, []byte("SECRET")) || bytes.Contains(b, []byte("c2VjcmV0")) {
			t.Fatalf("secret in %s", name)
		}
	}
	// Identifiers are encrypted at rest.
	if bytes.Contains(raw, []byte(testIdentity)) {
		t.Fatal("device identity stored in plaintext")
	}
}

func TestPagingAndFilters(t *testing.T) {
	s, _, c := newStore(t)
	bulk(t, s, 520, "meshcore.tuning.set")
	c.advance(time.Hour)
	mid := c.now()
	c.advance(time.Hour)
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Refused, ErrorClass: "stale"})
	write(t, s, begin("meshtastic.section.set"), Final{})
	other := begin("meshtastic.section.set")
	other.Identity = "ffffffff"
	write(t, s, other, Final{Outcome: Failed, ErrorClass: "radio-rejected"})
	p, err := s.List(Query{})
	if err != nil || len(p.Receipts) != DefaultLimit || p.Next == 0 {
		t.Fatal(len(p.Receipts), p.Next, err)
	}
	if p, _ = s.List(Query{Limit: 100000}); len(p.Receipts) != MaxLimit {
		t.Fatal("limit not capped", len(p.Receipts))
	}
	seen := map[string]bool{}
	var last int64
	q := Query{Limit: 77}
	for {
		p, err = s.List(q)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range p.Receipts {
			if seen[r.ID] || (last != 0 && r.Seq >= last) {
				t.Fatal("paging repeated or misordered", r.Seq, last)
			}
			seen[r.ID], last = true, r.Seq
		}
		if p.Next == 0 {
			break
		}
		q.Before = p.Next
	}
	if len(seen) != 523 {
		t.Fatal("paging lost receipts", len(seen))
	}
	count := func(q Query) int {
		t.Helper()
		q.Limit = MaxLimit
		p, err := s.List(q)
		if err != nil {
			t.Fatal(err)
		}
		return len(p.Receipts)
	}
	dev := s.DeviceID("meshtastic", testIdentity)
	for name, c := range map[string]struct {
		q    Query
		want int
	}{
		"operation":       {Query{Operation: "meshtastic.section.set"}, 3},
		"pending":         {Query{Outcome: Pending}, 1},
		"refused":         {Query{Outcome: Refused}, 1},
		"failed":          {Query{Outcome: Failed}, 1},
		"device":          {Query{Device: dev, Operation: "meshtastic.section.set"}, 2},
		"other device":    {Query{Device: s.DeviceID("meshtastic", "ffffffff")}, 1},
		"from":            {Query{From: mid}, 3},
		"to":              {Query{To: mid}, 500},
		"verified window": {Query{To: mid, Outcome: Verified, Operation: "meshcore.tuning.set"}, 500},
	} {
		if n := count(c.q); n != c.want {
			t.Errorf("%s: %d, want %d", name, n, c.want)
		}
	}
	for name, q := range map[string]Query{
		"device":   {Device: "nothex"},
		"op":       {Operation: "DROP TABLE"},
		"outcome":  {Outcome: "lost"},
		"cursor":   {Before: -1},
		"inverted": {From: mid, To: mid.Add(-time.Second)},
	} {
		if _, err := s.List(q); err == nil {
			t.Error(name, "accepted")
		}
	}
	mustVerify(t, s)
}

func TestTamperDetection(t *testing.T) {
	cases := map[string]struct {
		mutate func(t *testing.T, path string)
		seq    int64
		reason string
	}{
		"payload swapped": {func(t *testing.T, p string) {
			exec(t, p, `UPDATE audit_entries SET payload=(SELECT payload FROM audit_entries WHERE seq=1) WHERE seq=3`)
		}, 3, "authentication"},
		"outcome column rewritten": {func(t *testing.T, p string) {
			exec(t, p, `UPDATE audit_entries SET outcome='verified' WHERE seq=4`)
		}, 4, "authentication"},
		"middle entry removed": {func(t *testing.T, p string) { exec(t, p, `DELETE FROM audit_entries WHERE seq=3`) }, 4, "link broken"},
		"last entry removed":   {func(t *testing.T, p string) { exec(t, p, `DELETE FROM audit_entries WHERE seq=6`) }, 6, "ends before"},
		"digest replaced": {func(t *testing.T, p string) {
			exec(t, p, `UPDATE audit_entries SET digest=(SELECT digest FROM audit_entries WHERE seq=1) WHERE seq=2`)
		}, 2, "digest"},
		"forged tombstone": {func(t *testing.T, p string) {
			exec(t, p, `UPDATE audit_entries SET kind='deleted',payload='x',receipt='',device='' WHERE seq=5`)
		}, 5, "tombstone"},
		"chain state rolled back": {func(t *testing.T, p string) { exec(t, p, `UPDATE audit_chain SET head_seq=4`) }, 0, "chain state"},
		"entry appended outside MeshBridge": {func(t *testing.T, p string) {
			exec(t, p, `INSERT INTO audit_entries SELECT 7,receipt,kind,t,device,operation,outcome,payload,digest,mac FROM audit_entries WHERE seq=6`)
		}, 7, "after the recorded head"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.sqlite3")
			c := newClock()
			s := openAt(t, path, c)
			for i := 0; i < 3; i++ {
				write(t, s, begin("meshtastic.section.set"), Final{Outcome: Refused, ErrorClass: "stale"})
			}
			mustVerify(t, s)
			s.Close()
			tc.mutate(t, path)
			s = openAt(t, path, c)
			defer s.Close()
			r, err := s.Verify()
			if err != nil {
				t.Fatal(err)
			}
			if r.OK || r.Break == nil || r.Break.Seq != tc.seq || !strings.Contains(r.Break.Reason, tc.reason) {
				t.Fatalf("%+v %+v", r, r.Break)
			}
		})
	}
}

// A modified chain state blocks new receipts (fail closed) until the
// operator deletes all receipts, which starts a new, verifiable chain.
func TestChainStateTamperFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.sqlite3")
	c := newClock()
	s := openAt(t, path, c)
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Verified})
	s.Close()
	exec(t, path, `UPDATE audit_chain SET pruned=0, anchor_mac='00'`)
	// The store opens (so the operator can list, verify and recover) but
	// reports the problem and refuses new receipts.
	s = openAt(t, path, c)
	defer s.Close()
	if !strings.Contains(s.LastError(), "chain state") {
		t.Fatal("damaged chain state not reported:", s.LastError())
	}
	if p, err := s.List(Query{}); err != nil || len(p.Receipts) != 1 {
		t.Fatal("receipts unreadable", err)
	}
	if _, err := s.Begin(begin("meshtastic.section.set")); !errors.Is(err, ErrChainState) {
		t.Fatal("append to a damaged chain:", err)
	}
	if r, _ := s.Verify(); r.OK {
		t.Fatal("damaged chain verified")
	}
	d, err := s.Delete(DeleteRequest{All: true})
	if err != nil || d.Entries != 2 {
		t.Fatal(d, err)
	}
	r := mustVerify(t, s)
	if r.Pruned != 2 || r.Entries != 2 { // the delete receipt itself
		t.Fatalf("%+v", r)
	}
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Verified})
	mustVerify(t, s)
}

func TestKeyAndSchemaFailClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.sqlite3")
	c := newClock()
	s := openAt(t, path, c)
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Verified})
	s.Close()
	// Wrong key: another store's key.
	otherDir := t.TempDir()
	o := openAt(t, filepath.Join(otherDir, "audit.sqlite3"), c)
	o.Close()
	key, _ := os.ReadFile(path + ".key")
	other, _ := os.ReadFile(filepath.Join(otherDir, "audit.sqlite3.key"))
	if err := os.WriteFile(path+".key", other, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := open(path, Options{}, c.now); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatal("wrong key accepted:", err)
	}
	// Missing key: refused, and no replacement key is created.
	os.Remove(path + ".key")
	if _, err := open(path, Options{}, c.now); err == nil {
		t.Fatal("opened without its key")
	}
	if _, err := os.Stat(path + ".key"); !os.IsNotExist(err) {
		t.Fatal("a new key was created for an existing database")
	}
	if err := os.WriteFile(path+".key", key, 0600); err != nil {
		t.Fatal(err)
	}
	s = openAt(t, path, c)
	mustVerify(t, s)
	s.Close()
	// Newer schema: refused, not misread.
	exec(t, path, `UPDATE audit_schema SET version=2`)
	if _, err := open(path, Options{}, c.now); err == nil || !strings.Contains(err.Error(), "newer MeshBridge") {
		t.Fatal("newer schema accepted:", err)
	}
	exec(t, path, `UPDATE audit_schema SET version=1`)
	// Key without its database: refused.
	keyOnly := filepath.Join(t.TempDir(), "audit.sqlite3")
	if err := os.WriteFile(keyOnly+".key", key, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := open(keyOnly, Options{}, c.now); err == nil || !strings.Contains(err.Error(), "key exists without") {
		t.Fatal("key without database accepted:", err)
	}
	// Another store's database is not an audit database.
	foreign := filepath.Join(t.TempDir(), "other.sqlite3")
	db, _ := storage.OpenDatabase(foreign)
	_ = db.Transaction(func(tx *storage.Tx) error { return tx.Exec(`CREATE TABLE observe_schema(id INTEGER)`) })
	db.Close()
	if _, err := open(foreign, Options{}, c.now); err == nil || !strings.Contains(err.Error(), "not an audit database") {
		t.Fatal(err)
	}
	if _, err := os.Stat(foreign + ".key"); !os.IsNotExist(err) {
		t.Fatal("key created for a foreign database")
	}
	// The original store still opens and verifies after all refusals.
	s = openAt(t, path, c)
	defer s.Close()
	if p, _ := s.List(Query{}); len(p.Receipts) != 1 {
		t.Fatal("receipts lost")
	}
	mustVerify(t, s)
}

func TestRetention(t *testing.T) {
	s, path, c := newStore(t)
	bulk(t, s, 5, "meshcore.tuning.set")
	c.advance(40 * 24 * time.Hour)
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Verified})
	if _, err := s.SetRetention(Retention{ReceiptDays: 0, MaxReceipts: 1000, DeviceDays: 1}); err == nil {
		t.Fatal("invalid retention accepted")
	}
	if _, err := s.SetRetention(Retention{ReceiptDays: 30, MaxReceipts: 1000, DeviceDays: 30}); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, s)
	if r.Pruned != 10 || r.AnchorSeq != 10 {
		t.Fatalf("%+v", r)
	}
	p, _ := s.List(Query{Limit: MaxLimit})
	if len(p.Receipts) != 2 || p.Receipts[0].Operation != "audit.retention" || p.Receipts[0].Changes[0] != "receiptDays" {
		t.Fatalf("%+v", p.Receipts)
	}
	// The count cap keeps the newest receipts (a low cap set directly: the
	// validated minimum is 1000).
	bulk(t, s, 6, "meshcore.autoadd.set")
	s.mu.Lock()
	s.retention.MaxReceipts = 3
	s.mu.Unlock()
	if err := s.Enforce(); err != nil {
		t.Fatal(err)
	}
	p, _ = s.List(Query{Limit: MaxLimit})
	if len(p.Receipts) != 3 || p.Receipts[2].Operation != "meshcore.autoadd.set" {
		t.Fatalf("%+v", p.Receipts)
	}
	mustVerify(t, s)
	// Retention survives a restart; begin enforces it at most hourly.
	s.Close()
	s = openAt(t, path, c)
	defer s.Close()
	if s.Retention().ReceiptDays != 30 {
		t.Fatal("retention not persisted")
	}
	exec := func(q string) {
		if err := s.db.Transaction(func(tx *storage.Tx) error { return tx.Exec(q) }); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE audit_settings SET payload='{"receiptDays":0}'`)
	s.Close()
	if _, err := open(path, Options{}, c.now); err == nil {
		t.Fatal("invalid stored retention accepted")
	}
}

func TestInventoryAndFirmwareHistory(t *testing.T) {
	s, _, c := newStore(t)
	rep := DeviceReport{Radio: "default", Protocol: "meshcore", Identity: strings.Repeat("ab", 32), Model: "Heltec V3", Firmware: "v1.18.0", Transport: "serial"}
	if err := s.RecordDevice(rep); err != nil {
		t.Fatal(err)
	}
	c.advance(time.Minute)
	if err := s.RecordDevice(rep); err != nil { // reconnect, same firmware
		t.Fatal(err)
	}
	c.advance(time.Minute)
	rep.Firmware, rep.Transport = "v1.19.0", "ble-native"
	if err := s.RecordDevice(rep); err != nil {
		t.Fatal(err)
	}
	devs, err := s.Devices(0, 0, false)
	if err != nil || len(devs) != 1 {
		t.Fatal(devs, err)
	}
	d := devs[0]
	if d.ID != s.DeviceID("meshcore", rep.Identity) || d.Identity != "" || d.Firmware != "v1.19.0" || d.Transport != "ble-native" || d.Model != "Heltec V3" ||
		!d.LastSeen.After(d.FirstSeen) {
		t.Fatalf("%+v", d)
	}
	if devs, _ = s.Devices(0, 0, true); devs[0].Identity != rep.Identity {
		t.Fatal("identity not returned on request")
	}
	ev, err := s.Firmware(d.ID, 0, 0, false)
	if err != nil || len(ev) != 2 || ev[0].Source != SourceObserved || ev[0].From != "v1.18.0" || ev[0].To != "v1.19.0" ||
		ev[1].Source != SourceFirstSeen || ev[1].Identity != "" {
		t.Fatalf("%+v %v", ev, err)
	}
	// The firmware manager reports a flash; the reconnect that follows is not
	// a second change.
	flash := FlashReport{Protocol: "meshcore", Identity: rep.Identity, From: "v1.19.0", To: "v1.20.0", Outcome: Verified, Artifact: "companion-v1.20.0.bin sha256:00ff"}
	if err = s.RecordFirmwareFlash(flash); err != nil {
		t.Fatal(err)
	}
	rep.Firmware = "v1.20.0"
	if err = s.RecordDevice(rep); err != nil {
		t.Fatal(err)
	}
	failed := flash
	failed.Outcome, failed.Detail = Failed, "transfer interrupted"
	if err = s.RecordFirmwareFlash(failed); err != nil {
		t.Fatal(err)
	}
	ev, _ = s.Firmware(d.ID, 0, 0, true)
	if len(ev) != 4 || ev[0].Outcome != Failed || ev[0].Source != SourceFlash || ev[1].To != "v1.20.0" || ev[1].Identity != rep.Identity {
		t.Fatalf("%+v", ev)
	}
	if page, _ := s.Firmware("", ev[1].Seq, 1, false); len(page) != 1 || page[0].Seq != ev[2].Seq {
		t.Fatal("firmware paging", page)
	}
	if devs, _ = s.Devices(0, 0, false); devs[0].Firmware != "v1.20.0" {
		t.Fatal("verified flash did not update the inventory")
	}
	for _, bad := range []FlashReport{{}, {Protocol: "meshcore", Identity: "x", To: "1", Outcome: Pending}, {Protocol: "meshcore", Identity: "x", Outcome: Verified}} {
		if s.RecordFirmwareFlash(bad) == nil {
			t.Fatalf("invalid flash report %+v accepted", bad)
		}
	}
	if s.RecordDevice(DeviceReport{Protocol: "meshcore"}) == nil {
		t.Fatal("device without identity accepted")
	}
	if _, err = s.Devices(0, -1, false); err == nil {
		t.Fatal("negative offset accepted")
	}
	if _, err = s.Firmware("zz", 0, 0, false); err == nil {
		t.Fatal("invalid device accepted")
	}
	// Devices not seen within DeviceDays are removed with their history.
	c.advance(800 * 24 * time.Hour)
	if err = s.Enforce(); err != nil {
		t.Fatal(err)
	}
	if devs, _ = s.Devices(0, 0, false); len(devs) != 0 {
		t.Fatal("stale device kept")
	}
	if ev, _ = s.Firmware("", 0, 0, false); len(ev) != 0 {
		t.Fatal("firmware history of a removed device kept")
	}
}

func TestDelete(t *testing.T) {
	s, _, _ := newStore(t)
	keep := begin("meshtastic.section.set")
	keep.Identity = "ffffffff"
	write(t, s, keep, Final{Outcome: Verified})
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Verified})
	write(t, s, begin("meshtastic.section.set"), Final{})
	if err := s.RecordDevice(DeviceReport{Protocol: "meshtastic", Identity: testIdentity, Firmware: "2.7.26"}); err != nil {
		t.Fatal(err)
	}
	dev := s.DeviceID("meshtastic", testIdentity)
	for _, bad := range []DeleteRequest{{}, {Device: dev, All: true}, {Device: "x"}} {
		if _, err := s.Delete(bad); err == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
	d, err := s.Delete(DeleteRequest{Device: dev})
	if err != nil || d.Entries != 3 || d.Devices != 1 || d.FirmwareEvents != 1 {
		t.Fatal(d, err)
	}
	r := mustVerify(t, s)
	if r.Deleted != 3 {
		t.Fatalf("%+v", r)
	}
	if p, _ := s.List(Query{Device: dev}); len(p.Receipts) != 0 {
		t.Fatal("device receipts kept")
	}
	p, _ := s.List(Query{})
	if len(p.Receipts) != 2 || p.Receipts[0].Operation != "audit.delete" || p.Receipts[0].Target != "device" || p.Receipts[0].Device != "" ||
		p.Receipts[0].Protocol != systemProtocol || p.Receipts[1].Device != s.DeviceID("meshtastic", "ffffffff") {
		t.Fatalf("%+v", p.Receipts)
	}
	d, err = s.Delete(DeleteRequest{All: true})
	if err != nil || d.Entries != 3+2+2 {
		t.Fatal(d, err)
	}
	r = mustVerify(t, s)
	if r.Pruned != 7 || r.Entries != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestExport(t *testing.T) {
	s, _, _ := newStore(t)
	b := begin("meshcore.contacts.set")
	b.Protocol, b.Target, b.Subject = "meshcore", "=HYPERLINK(\"x\")", strings.Repeat("cd", 32)
	write(t, s, b, Final{Outcome: Verified, Plan: &Plan{Strategy: "direct"}})
	write(t, s, begin("meshtastic.section.set"), Final{Outcome: Unverified, ErrorClass: "unverified"})
	for _, bad := range []ExportRequest{{Format: "xml"}, {Format: "json", From: "yesterday"}, {Format: "csv", Outcome: "lost"}, {Format: "json", Device: "x"}} {
		if _, err := s.Export(bad); err == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
	e, err := s.Export(ExportRequest{Format: "json"})
	if err != nil || e.Mime != "application/json" || !strings.HasSuffix(e.Filename, ".json") {
		t.Fatal(e, err)
	}
	for _, id := range []string{testIdentity, b.Subject, `"radio"`, "default"} {
		if strings.Contains(e.Content, id) {
			t.Fatalf("redacted export contains %q", id)
		}
	}
	var doc exportDoc
	if err = json.Unmarshal([]byte(e.Content), &doc); err != nil || doc.Format != ExportFormat || doc.Identifiers || !doc.Chain.OK || len(doc.Receipts) != 2 {
		t.Fatalf("%+v %v", doc, err)
	}
	e, _ = s.Export(ExportRequest{Format: "json", IncludeIdentifiers: true, Outcome: "verified"})
	if err = json.Unmarshal([]byte(e.Content), &doc); err != nil || !doc.Identifiers || len(doc.Receipts) != 1 || doc.Receipts[0].Subject != b.Subject ||
		doc.Receipts[0].Identity != testIdentity || doc.Receipts[0].Radio != "default" {
		t.Fatal("identifier opt-in or outcome filter ignored", e.Content)
	}
	e, err = s.Export(ExportRequest{Format: "csv"})
	if err != nil || e.Mime != "text/csv" {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(e.Content)).ReadAll()
	if err != nil || len(rows) != 3 || len(rows[0]) != len(csvHeader) {
		t.Fatal(rows, err)
	}
	if strings.Contains(e.Content, testIdentity) || strings.Contains(e.Content, b.Subject) {
		t.Fatal("redacted CSV contains identifiers")
	}
	var target string
	for _, r := range rows[1:] {
		if r[5] == "meshcore.contacts.set" {
			target = r[6]
		}
	}
	if !strings.HasPrefix(target, "'=") {
		t.Fatalf("formula not neutralised: %q", target)
	}
	e, _ = s.Export(ExportRequest{Format: "csv", IncludeIdentifiers: true})
	rows, _ = csv.NewReader(strings.NewReader(e.Content)).ReadAll()
	if len(rows[0]) != len(csvHeader)+3 || !strings.Contains(e.Content, testIdentity) {
		t.Fatal("identifier columns missing with opt-in")
	}
}

func TestConcurrentReceipts(t *testing.T) {
	s, _, _ := newStore(t)
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				b := begin("meshtastic.section.set")
				b.Radio = "radio-" + string(rune('a'+g))
				id, err := s.Begin(b)
				if err == nil {
					err = s.Finish(id, Final{Outcome: Verified})
				}
				if err != nil {
					errs <- err
					return
				}
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			if _, err := s.Verify(); err != nil {
				errs <- err
			}
			if err := s.RecordDevice(DeviceReport{Protocol: "meshtastic", Identity: testIdentity, Firmware: "2.7.26"}); err != nil {
				errs <- err
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if r := mustVerify(t, s); r.Entries != 128 {
		t.Fatalf("%+v", r)
	}
	if p, _ := s.List(Query{Outcome: Verified, Limit: MaxLimit}); len(p.Receipts) != 64 {
		t.Fatal(len(p.Receipts))
	}
}

// A closed store refuses receipts: callers that require one refuse to write.
func TestClosedStoreRefuses(t *testing.T) {
	s, _, _ := newStore(t)
	s.Close()
	if _, err := s.Begin(begin("meshtastic.section.set")); err == nil {
		t.Fatal("receipt written to a closed store")
	}
}

func FuzzBeginRoundTrip(f *testing.F) {
	path := filepath.Join(f.TempDir(), "audit.sqlite3")
	s, err := open(path, Options{AppVersion: "fuzz"}, time.Now)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { s.Close() })
	f.Add("meshtastic.section.set", "config.lora", "hop_limit", "default")
	f.Add("a", "=cmd|' /C calc'!A0", "\"quoted\",field", "r")
	f.Add("x.y-z", "é", "line\nbreak", "")
	f.Fuzz(func(t *testing.T, op, target, change, radio string) {
		b := Begin{Radio: radio, Protocol: "meshcore", Identity: "id", Operation: op, Target: target, Risk: "write", Changes: []string{change}}
		id, err := s.Begin(b)
		if err != nil {
			return
		}
		if err = s.Finish(id, Final{Outcome: Verified}); err != nil {
			t.Fatal(err)
		}
		p, err := s.List(Query{Limit: 1})
		if err != nil || len(p.Receipts) != 1 {
			t.Fatal(p, err)
		}
		r := p.Receipts[0]
		if r.ID != id || r.Operation != op || r.Target != target || r.Changes[0] != change || r.Radio != radio {
			t.Fatalf("round trip %+v", r)
		}
		e, err := s.Export(ExportRequest{Format: "csv", Operation: op})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(strings.NewReader(e.Content)).ReadAll()
		if err != nil || len(rows) < 2 || len(rows[1]) != len(csvHeader) {
			t.Fatal("csv", err)
		}
	})
}
