package networkproof

import "testing"

func TestDigest(t *testing.T) {
	key := [32]byte{1}
	a := Digest(key, "mesh", []byte("a"), []byte("bc"))
	if len(a) != 64 || a != Digest(key, "mesh", []byte("a"), []byte("bc")) {
		t.Fatal("unstable proof")
	}
	for _, b := range []string{Digest(key, "mesh", []byte("ab"), []byte("c")), Digest(key, "other", []byte("a"), []byte("bc")), Digest([32]byte{2}, "mesh", []byte("a"), []byte("bc"))} {
		if b == a {
			t.Fatal("domain or boundary collision")
		}
	}
	if Digest([32]byte{}, "mesh", []byte("a")) != "" {
		t.Fatal("missing key accepted")
	}
}
