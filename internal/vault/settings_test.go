package vault

import (
	"bytes"
	"testing"
)

func TestSettingsBundle(t *testing.T) {
	p := []byte("private settings marker")
	pw := []byte("test passphrase longer than sixteen")
	b, e := SealSettings(p, pw)
	if e != nil {
		t.Fatal(e)
	}
	c, e := SealSettings(p, pw)
	if e != nil || bytes.Equal(b, c) || bytes.Contains(b, p) {
		t.Fatal("nonrandom or plaintext bundle", e)
	}
	out, e := OpenSettings(b, pw)
	if e != nil || !bytes.Equal(out, p) {
		t.Fatal(e)
	}
	b[len(b)-1] ^= 1
	if _, e = OpenSettings(b, pw); e == nil {
		t.Fatal("tampered accepted")
	}
	if _, e = OpenSettings(c, []byte("incorrect long password")); e == nil {
		t.Fatal("wrong key")
	}
	if _, e = SealSettings(make([]byte, MaxSettingsPayload+1), pw); e == nil {
		t.Fatal("oversize accepted")
	}
	if _, e = OpenSettings([]byte("MBCFG001"), pw); e == nil {
		t.Fatal("truncated accepted")
	}
}
