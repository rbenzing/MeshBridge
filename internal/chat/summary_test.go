package chat

import (
	"path/filepath"
	"testing"
)

func TestSummaries(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "messages.json"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	current, d := sample()
	earlier := current
	earlier.Address = "COM9"
	observe := func(id, radio string, target Target, conversation, text string) {
		t.Helper()
		if e := s.Observe(Record{ID: id, Radio: radio, Target: target, Draft: Draft{Text: text}, Conversation: conversation, Status: "received"}); e != nil {
			t.Fatal(e)
		}
	}
	observe("old", "default", earlier, "channel:0", "over the other port")
	observe("a1", "default", current, "node:87654321", "first")
	observe("a2", "default", current, "node:87654321", "second")
	observe("foreign", "other", current, "channel:0", "another radio")
	if e = s.Bind("default", current); e != nil {
		t.Fatal(e)
	}
	queued, e := s.Queue("default", current, d)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.MarkRead("default", []string{"a1"}); e != nil {
		t.Fatal(e)
	}

	all, hidden := s.Summaries("default", nil)
	if len(all) != 2 || hidden != (Hidden{}) {
		t.Fatalf("%+v %+v", all, hidden)
	}
	// The conversation with the newest message is first.
	if c := all[0]; c.Conversation != "channel:0" || c.Last.ID != queued.ID || c.Queued != 1 || c.Unread != 1 {
		t.Fatalf("%+v", c)
	}
	if c := all[1]; c.Conversation != "node:87654321" || c.Last.Text != "second" || c.Queued != 0 || c.Unread != 1 {
		t.Fatalf("%+v", c)
	}

	// Records of another connection are left out, but counted.
	own, hidden := s.Summaries("default", &current)
	if len(own) != 2 || own[0].Unread != 0 || hidden != (Hidden{Messages: 1, Unread: 1}) {
		t.Fatalf("%+v %+v", own, hidden)
	}
	if none, _ := s.Summaries("nobody", nil); none == nil || len(none) != 0 {
		t.Fatalf("want an empty list, not null: %#v", none)
	}
}
