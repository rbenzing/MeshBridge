package meshcore

import (
	"bytes"
	"strings"
	"testing"
)

func TestTracePathConstruction(t *testing.T) {
	key := strings.Repeat("44", 32)
	out := "abcd" + strings.Repeat("00", 62)
	// v14, 1-byte hashes, two stored hops: out, target, back.
	p, flags, e := tracePath(Contact{Key: key, PathLen: 2, OutPath: out}, 14)
	if e != nil || flags != 0 || !bytes.Equal(bytes.Join(p, nil), []byte{0xab, 0xcd, 0x44, 0xcd, 0xab}) {
		t.Fatalf("%x %d %v", p, flags, e)
	}
	// v14, 2-byte stored hashes (path_len 0x41): 2-byte trace hashes, path_sz 1.
	p, flags, e = tracePath(Contact{Key: key, PathLen: 0x41, OutPath: out}, 14)
	if e != nil || flags != 1 || !bytes.Equal(bytes.Join(p, nil), []byte{0xab, 0xcd, 0x44, 0x44, 0xab, 0xcd}) {
		t.Fatalf("%x %d %v", p, flags, e)
	}
	// 3-byte stored hashes are traced with their first 2 bytes.
	p, flags, _ = tracePath(Contact{Key: key, PathLen: int8(-0x80 + 1), OutPath: "abcdef" + strings.Repeat("00", 61)}, 14)
	if flags != 1 || !bytes.Equal(p[0], []byte{0xab, 0xcd}) {
		t.Fatalf("%x", p)
	}
	// Before code 10 the length byte is a plain count.
	if p, _, e = tracePath(Contact{Key: key, PathLen: 0, OutPath: out}, 9); e != nil || len(p) != 1 || p[0][0] != 0x44 {
		t.Fatal("direct neighbour:", p, e)
	}
	for _, c := range []Contact{{Key: key, PathLen: -1, OutPath: out}, {Key: key, PathLen: int8(-0x40 + 1), OutPath: out}, {Key: "zz", PathLen: 1, OutPath: out}, {Key: key, PathLen: 2, OutPath: "ab"}} {
		if _, _, e = tracePath(c, 14); e == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
	if _, _, e = tracePath(Contact{Key: key, PathLen: 40, OutPath: strings.Repeat("11", 64)}, 14); e == nil {
		t.Fatal("81-hop trace accepted")
	}
}

func TestTracePathSimulator(t *testing.T) {
	fastRemoteTimeouts(t)
	c, _ := startSim(t, pinnedVersion, true)
	self := c.Snapshot().Self.Key
	r, e := c.TracePath(self, repeaterKey)
	if e != nil {
		t.Fatal(e)
	}
	if r.Target != repeaterKey || strings.Join(r.Path, ",") != "ab,44,ab" || r.TargetIndex != 1 || r.SNR[0] != 6 || r.SNR[2] != 3 || r.Final != 7.25 {
		t.Fatalf("%+v", r)
	}
	if _, e = c.TracePath(self, strings.Repeat("22", 32)); e == nil || !strings.Contains(e.Error(), "repeater") {
		t.Fatal("chat contact traced:", e)
	}
	if _, e = c.TracePath(strings.Repeat("00", 32), repeaterKey); e == nil {
		t.Fatal("wrong identity accepted")
	}
	if _, e = c.TracePath(self, strings.Repeat("ee", 32)); e == nil {
		t.Fatal("unknown contact traced")
	}
	if _, e = c.TracePath(self, silentKey); e == nil || !strings.Contains(e.Error(), "timeout") {
		t.Fatal("silent path:", e)
	}
	// The session survives a trace timeout and a late or foreign push is ignored.
	if r, e = c.TracePath(self, repeaterKey); e != nil || r.Final != 7.25 {
		t.Fatal("after timeout:", r, e)
	}
}

func TestParseTraceRejectsMismatch(t *testing.T) {
	sent := []byte{0xab, 0x44, 0xab}
	good := append(append([]byte{pushTraceData, 0, 3, 0, 1, 2, 3, 4, 0, 0, 0, 0}, sent...), 24, 18, 12, 29)
	if r, e, _ := parseTrace(good, "k", sent, 3, 0); e != nil || r.SNR[1] != 4.5 {
		t.Fatal(r, e)
	}
	for _, bad := range [][]byte{good[:len(good)-1], append(append([]byte{}, good[:12]...), append([]byte{0xab, 0x45, 0xab}, 24, 18, 12, 29)...)} {
		if _, e, _ := parseTrace(bad, "k", sent, 3, 0); e == nil {
			t.Fatalf("accepted %x", bad)
		}
	}
}
