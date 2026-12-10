package chat

import (
	"bytes"
	"testing"
)

func TestRecordEncryption(t *testing.T) {
	c, e := makeCipher(make([]byte, 32))
	if e != nil {
		t.Fatal(e)
	}
	target, d := sample()
	r := Record{ID: "one", Radio: "r", Target: target, Draft: d, Status: "queued"}
	aad, e := recordAAD(r)
	if e != nil {
		t.Fatal(e)
	}
	a, e := seal(c, r.Text, aad)
	if e != nil {
		t.Fatal(e)
	}
	b, e := seal(c, r.Text, aad)
	if e != nil || a == b {
		t.Fatal("nonce reuse", e)
	}
	if got, e := unseal(c, a, aad); e != nil || got != r.Text {
		t.Fatal("round trip", e)
	}
	r.Status = "received"
	changed, _ := recordAAD(r)
	if _, e = unseal(c, a, changed); e == nil {
		t.Fatal("metadata mutation accepted")
	}
	wrong, _ := makeCipher(bytes.Repeat([]byte{1}, 32))
	if _, e = unseal(wrong, a, aad); e == nil {
		t.Fatal("wrong key accepted")
	}
	for _, v := range []string{"", "!", a[:10], "A" + a[1:]} {
		if v == a {
			continue
		}
		if _, e = unseal(c, v, aad); e == nil {
			t.Fatal("invalid data accepted")
		}
	}
}

func TestUnreadSummaryAllRadios(t *testing.T) {
	s, _ := Open("")
	defer s.Close()
	target, d := sample()
	for _, radio := range []string{"r1", "r2"} {
		if e := s.Observe(Record{ID: radio, Radio: radio, Target: target, Draft: d, Status: "received"}); e != nil {
			t.Fatal(e)
		}
	}
	v := s.UnreadSummary()
	if v.Total != 2 || v.Arrivals != 2 || v.ByRadio["r1"] != 1 || v.ByRadio["r2"] != 1 {
		t.Fatal(v)
	}
	if e := s.MarkRead("r1", []string{"r1"}); e != nil {
		t.Fatal(e)
	}
	if e := s.Observe(Record{ID: "r2", Radio: "r2", Target: target, Draft: d, Status: "received"}); e != nil {
		t.Fatal(e)
	}
	v = s.UnreadSummary()
	if v.Total != 1 || v.Arrivals != 2 {
		t.Fatal(v)
	}
	if e := s.Observe(Record{ID: "new", Radio: "r1", Target: target, Draft: d, Status: "received"}); e != nil {
		t.Fatal(e)
	}
	v = s.UnreadSummary()
	if v.Total != 2 || v.Arrivals != 3 {
		t.Fatal(v)
	}
}
