package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample() (Target, Draft) {
	ch := byte(0)
	return Target{Protocol: "meshtastic", Identity: "12345678", Kind: "serial", Address: "COM5"}, Draft{To: 0xffffffff, Channel: &ch, Text: "hello world"}
}
func TestDurableOutboxAndCrashRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.json")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	target, d := sample()
	if e = s.Bind("default", target); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(path); e == nil {
		t.Fatal("second writer allowed")
	}
	r, e := s.Queue("default", target, d)
	if e != nil {
		t.Fatal(e)
	}
	other := target
	other.Identity = "87654321"
	if _, e = s.Begin("default", r.ID, other); e == nil {
		t.Fatal("wrong radio accepted")
	}
	if _, e = s.Begin("other", r.ID, target); e == nil {
		t.Fatal("wrong session accepted")
	}
	if _, e = s.Begin("default", r.ID, target); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Begin("default", r.ID, target); e == nil {
		t.Fatal("duplicate dispatch accepted")
	}
	s.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	items, _, _ := s.List("default", "HELLO", "channel:0", &target, 100, 0)
	if len(items) != 1 || !strings.Contains(items[0].Status, "uncertain after restart") {
		t.Fatalf("%+v", items)
	}
	if _, e = s.Begin("default", r.ID, target); e == nil {
		t.Fatal("uncertain send replayed")
	}
	if s.Target("default") != target {
		t.Fatal("target lost")
	}
}
func TestObserveReadDeleteAndPagination(t *testing.T) {
	s, _ := Open("")
	defer s.Close()
	target, d := sample()
	s.Bind("r", target)
	for _, id := range []string{"a", "b", "c"} {
		if e := s.Observe(Record{ID: id, Radio: "r", Target: target, Draft: d, Conversation: "channel:0", Status: "received"}); e != nil {
			t.Fatal(e)
		}
	}
	p, next, u := s.List("r", "hello", "channel:0", &target, 2, 0)
	if len(p) != 2 || p[0].ID != "c" || u != 3 || next == 0 {
		t.Fatalf("%+v %d %d", p, next, u)
	}
	p, _, _ = s.List("r", "", "", nil, 2, next)
	if len(p) != 1 || p[0].ID != "a" {
		t.Fatal(p)
	}
	if e := s.MarkRead("other", []string{"a"}); e != nil {
		t.Fatal(e)
	}
	_, _, u = s.List("r", "", "", nil, 10, 0)
	if u != 3 {
		t.Fatal(u)
	}
	s.MarkRead("r", []string{"a"})
	s.Delete("r", "b")
	_, _, u = s.List("r", "", "", nil, 10, 0)
	if u != 1 {
		t.Fatal(u)
	}
	r, e := s.Queue("r", target, d)
	if e != nil {
		t.Fatal(e)
	}
	r.Status = "submitted"
	if e = s.Observe(r); e != nil {
		t.Fatal(e)
	}
	if e = s.Delete("r", r.ID); e != nil {
		t.Fatal(e)
	}
	r.Status = "ack"
	s.Observe(r)
	p, _, _ = s.List("r", "", "", nil, 10, 0)
	if len(p) != 2 {
		t.Fatal("deleted record resurrected", p)
	}
}
func TestPersistenceFailureDoesNotMutate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	target, d := sample()
	if e = s.Bind("r", target); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(path); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Queue("r", target, d); e == nil {
		t.Fatal("write failure ignored")
	}
	p, _, _ := s.List("r", "", "", nil, 10, 0)
	if len(p) != 0 {
		t.Fatal("failed write committed")
	}
}
func TestCorruptQueueRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	raw := `{"version":1,"targets":{},"records":[{"id":"a","radio":"r","target":{"protocol":"meshtastic","identity":"123","kind":"serial","address":"COM5"},"to":1,"text":"x","outgoing":true,"status":"queued"}]}`
	os.WriteFile(path, []byte(raw), 0600)
	if s, e := Open(path); e == nil {
		s.Close()
		t.Fatal("invalid queue accepted")
	}
	if _, e := os.Stat(path + ".lock"); !os.IsNotExist(e) {
		t.Fatal("lock leaked", e)
	}
}
