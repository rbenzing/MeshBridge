package approval

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// clock is a test clock that may be read concurrently.
type clock struct{ ns atomic.Int64 }

func (c *clock) now() time.Time          { return time.Unix(0, c.ns.Load()) }
func (c *clock) advance(d time.Duration) { c.ns.Add(int64(d)) }

func testAuthority() (*Authority, *clock) {
	c := &clock{}
	c.ns.Store(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixNano())
	a := New()
	a.now = c.now
	return a, c
}

func binding(t *testing.T) Binding {
	t.Helper()
	p, err := Params(map[string]any{"mode": "full", "slot": 2})
	if err != nil {
		t.Fatal(err)
	}
	return Binding{Radio: "default", Session: "meshtastic|0a1b2c3d|4", Operation: "meshtastic.factory-reset", Params: p}
}

var destructive = Request{Risk: Destructive, Impact: "Erases every setting and the node database.", Acknowledgement: "ERASE RADIO"}
var disruptive = Request{Risk: Disruptive, Impact: "The radio restarts; the link drops for about ten seconds."}

func TestIssueAndConsume(t *testing.T) {
	a, _ := testAuthority()
	b := binding(t)
	ap, err := a.Issue(b, destructive)
	if err != nil {
		t.Fatal(err)
	}
	if ap.Risk != Destructive || ap.Acknowledgement != "ERASE RADIO" || ap.Impact == "" || ap.Operation != b.Operation || ap.ExpiresAt.IsZero() {
		t.Fatalf("%+v", ap)
	}
	if strings.Contains(ap.Token, "full") || strings.Contains(ap.Token, b.Session) {
		t.Fatal("token reveals its binding")
	}
	r, err := a.Consume(b, ap.Token, "ERASE RADIO")
	if err != nil || r != Destructive {
		t.Fatal(r, err)
	}
	if a.Outstanding() != 0 {
		t.Fatal("approval not consumed")
	}
	// Disruptive approvals need no acknowledgement.
	ap, err = a.Issue(b, disruptive)
	if err != nil {
		t.Fatal(err)
	}
	if r, err = a.Consume(b, ap.Token, ""); err != nil || r != Disruptive {
		t.Fatal(r, err)
	}
}

func TestReplayIsRefused(t *testing.T) {
	a, _ := testAuthority()
	b := binding(t)
	ap, _ := a.Issue(b, disruptive)
	if _, err := a.Consume(b, ap.Token, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Consume(b, ap.Token, ""); !errors.Is(err, ErrUnknown) {
		t.Fatal("replay accepted:", err)
	}
}

func TestExpiry(t *testing.T) {
	a, c := testAuthority()
	b := binding(t)
	ap, _ := a.Issue(b, disruptive)
	c.advance(TTL - time.Millisecond)
	ap2, _ := a.Issue(b, disruptive)
	if _, err := a.Consume(b, ap2.Token, ""); err != nil {
		t.Fatal("valid just before expiry:", err)
	}
	c.advance(time.Millisecond)
	if _, err := a.Consume(b, ap.Token, ""); !errors.Is(err, ErrExpired) {
		t.Fatal("expired approval accepted:", err)
	}
	// Expired approvals are pruned and do not count against the bound.
	for i := 0; i < MaxPending; i++ {
		if _, err := a.Issue(b, disruptive); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := a.Issue(b, disruptive); err == nil {
		t.Fatal("unbounded outstanding approvals")
	}
	c.advance(TTL)
	if a.Outstanding() != 0 {
		t.Fatal("expired approvals reported outstanding")
	}
	if _, err := a.Issue(b, disruptive); err != nil {
		t.Fatal("expired approvals not pruned:", err)
	}
}

// Each mismatch is refused and consumes the approval, so a corrected retry
// must plan again.
func TestBindingMismatches(t *testing.T) {
	for name, change := range map[string]func(*Binding){
		"wrong operation": func(b *Binding) { b.Operation = "meshtastic.reboot" },
		"wrong radio":     func(b *Binding) { b.Radio = "second" },
		"session change":  func(b *Binding) { b.Session = "meshtastic|0a1b2c3d|5" },
		"parameter tamper": func(b *Binding) {
			b.Params, _ = Params(map[string]any{"mode": "full", "slot": 3})
		},
		"missing parameters": func(b *Binding) { b.Params = nil },
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := testAuthority()
			good := binding(t)
			ap, _ := a.Issue(good, destructive)
			bad := good
			change(&bad)
			if _, err := a.Consume(bad, ap.Token, "ERASE RADIO"); !errors.Is(err, ErrMismatch) {
				t.Fatal(err)
			}
			if _, err := a.Consume(good, ap.Token, "ERASE RADIO"); !errors.Is(err, ErrUnknown) {
				t.Fatal("approval survived a mismatched attempt:", err)
			}
		})
	}
}

func TestTokenTamper(t *testing.T) {
	a, _ := testAuthority()
	b := binding(t)
	ap, _ := a.Issue(b, disruptive)
	id, mac, _ := strings.Cut(ap.Token, ".")
	flipped := []byte(mac)
	if flipped[0] == '0' {
		flipped[0] = '1'
	} else {
		flipped[0] = '0'
	}
	if _, err := a.Consume(b, id+"."+string(flipped), ""); !errors.Is(err, ErrMismatch) {
		t.Fatal(err)
	}
	for _, tok := range []string{"", ".", id, id + ".", "x." + mac, strings.Repeat("0", 32) + "." + mac} {
		if _, err := a.Consume(b, tok, ""); !errors.Is(err, ErrUnknown) {
			t.Fatalf("%q: %v", tok, err)
		}
	}
	// A token from another authority (another process) is unknown here.
	other := New()
	ap2, _ := other.Issue(b, disruptive)
	if _, err := a.Consume(b, ap2.Token, ""); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}

func TestAcknowledgement(t *testing.T) {
	for _, typed := range []string{"", "erase radio", "ERASE RADIO ", " ERASE RADIO", "ERASE"} {
		a, _ := testAuthority()
		b := binding(t)
		ap, _ := a.Issue(b, destructive)
		if _, err := a.Consume(b, ap.Token, typed); !errors.Is(err, ErrAcknowledgement) {
			t.Fatalf("%q: %v", typed, err)
		}
		if _, err := a.Consume(b, ap.Token, "ERASE RADIO"); !errors.Is(err, ErrUnknown) {
			t.Fatal("approval survived a wrong acknowledgement")
		}
	}
}

func TestIssueValidation(t *testing.T) {
	a, _ := testAuthority()
	b := binding(t)
	for name, r := range map[string]Request{
		"write needs no approval":    {Risk: Write, Impact: "x"},
		"unknown risk":               {Risk: "severe", Impact: "x"},
		"missing impact":             {Risk: Disruptive},
		"blank impact":               {Risk: Disruptive, Impact: "   "},
		"long impact":                {Risk: Disruptive, Impact: strings.Repeat("x", MaxImpact+1)},
		"control impact":             {Risk: Disruptive, Impact: "a\nb"},
		"destructive without ack":    {Risk: Destructive, Impact: "x"},
		"destructive padded ack":     {Risk: Destructive, Impact: "x", Acknowledgement: " ERASE"},
		"destructive long ack":       {Risk: Destructive, Impact: "x", Acknowledgement: strings.Repeat("A", MaxAckLength+1)},
		"disruptive with ack":        {Risk: Disruptive, Impact: "x", Acknowledgement: "REBOOT"},
		"destructive control in ack": {Risk: Destructive, Impact: "x", Acknowledgement: "A\tB"},
	} {
		if _, err := a.Issue(b, r); err == nil {
			t.Error(name, "accepted")
		}
	}
	for name, bad := range map[string]Binding{
		"no radio":     {Session: "s", Operation: "o"},
		"no session":   {Radio: "r", Operation: "o"},
		"no operation": {Radio: "r", Session: "s"},
		"huge params":  {Radio: "r", Session: "s", Operation: "o", Params: make([]byte, MaxParamBytes+1)},
	} {
		if _, err := a.Issue(bad, disruptive); err == nil {
			t.Error(name, "accepted")
		}
	}
	if _, err := Params(make(chan int)); err == nil {
		t.Fatal("unencodable parameters accepted")
	}
	if a.Outstanding() != 0 {
		t.Fatal("refused requests left approvals")
	}
}

// Concurrent consumers of one approval: exactly one succeeds.
func TestConcurrentConsume(t *testing.T) {
	a, _ := testAuthority()
	b := binding(t)
	for round := 0; round < 20; round++ {
		ap, err := a.Issue(b, destructive)
		if err != nil {
			t.Fatal(err)
		}
		var wins atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := a.Consume(b, ap.Token, "ERASE RADIO"); err == nil {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("round %d: %d consumers succeeded", round, wins.Load())
		}
	}
	// Concurrent issue and consume of distinct approvals.
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ap, err := a.Issue(b, disruptive)
			if err == nil {
				_, err = a.Consume(b, ap.Token, "")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// FuzzConsume: arbitrary tokens and acknowledgements never authorise an
// operation and never panic.
func FuzzConsume(f *testing.F) {
	f.Add("", "")
	f.Add(strings.Repeat("a", 32)+"."+strings.Repeat("b", 64), "ERASE RADIO")
	f.Add("..", "x")
	f.Fuzz(func(t *testing.T, token, ack string) {
		a := New()
		b := Binding{Radio: "default", Session: "s|1", Operation: "op"}
		if _, err := a.Issue(b, Request{Risk: Destructive, Impact: "x", Acknowledgement: "ERASE RADIO"}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Consume(b, token, ack); err == nil {
			t.Fatalf("forged token %q accepted", token)
		}
	})
}
