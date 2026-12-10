package radios

import (
	"context"
	"github.com/rbenzing/meshbridge/internal/transport"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func waitFor(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}
func TestRadioIsolation(t *testing.T) {
	h := New(nil)
	defer h.Close()
	a, _ := h.Get("")
	if e := h.Add("second"); e != nil {
		t.Fatal(e)
	}
	b, _ := h.Get("second")
	for _, e := range []*Entry{a, b} {
		if err := h.Connect(context.Background(), e, transport.Spec{Kind: "simulator"}, false); err != nil {
			t.Fatal(err)
		}
	}
	if e := a.Manager.Send([]byte("only-a")); e != nil {
		t.Fatal(e)
	}
	waitFor(t, func() bool {
		for _, e := range a.Manager.Snapshot(0).Events {
			if e.Kind == "rx" && e.Text == "only-a" {
				return true
			}
		}
		return false
	})
	for _, e := range b.Manager.Snapshot(0).Events {
		if e.Text == "only-a" {
			t.Fatal("cross-session leakage")
		}
	}
	if e := h.Remove(b); e != nil {
		t.Fatal(e)
	}
	if _, e := h.Get("second"); e == nil {
		t.Fatal("removed session found")
	}
	if !a.Manager.Snapshot(0).Connected {
		t.Fatal("other radio disconnected")
	}
	if h.Connect(context.Background(), b, transport.Spec{Kind: "simulator"}, false) == nil {
		t.Fatal("removed entry accepted")
	}
}
func TestTCPReconnectAndExclusiveEndpoint(t *testing.T) {
	h := New(nil)
	defer h.Close()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	spec := transport.Spec{Kind: "tcp", Address: l.Addr().String(), Protocol: "raw"}
	a, _ := h.Get("")
	h.Add("second")
	b, _ := h.Get("second")
	if e = h.Connect(context.Background(), a, spec, true); e != nil {
		t.Fatal(e)
	}
	c, e := l.Accept()
	if e != nil {
		t.Fatal(e)
	}
	if h.Connect(context.Background(), b, spec, false) == nil {
		t.Fatal("duplicate endpoint")
	}
	c.Close()
	_ = l.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
	c2, e := l.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer c2.Close()
	waitFor(t, func() bool { return a.Manager.Snapshot(0).Connected })
	if e = h.Disconnect(a); e != nil {
		t.Fatal(e)
	}
	if e = h.Connect(context.Background(), b, spec, false); e != nil {
		t.Fatal(e)
	}
	c3, e := l.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer c3.Close()
	waitFor(t, func() bool { return b.Manager.Snapshot(0).Connected })
	if a.Manager.Snapshot(0).Connected {
		t.Fatal("manual disconnect ignored")
	}
}
func TestProfilesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	p, e := OpenProfiles(path)
	if e != nil {
		t.Fatal(e)
	}
	v := Profile{Name: "heltec", Spec: transport.Spec{Kind: "serial", Address: "COM5", Baud: 115200, Protocol: "meshtastic"}, Auto: true}
	if e = p.Save(v); e != nil {
		t.Fatal(e)
	}
	v.Spec.Baud = 57600
	if e = p.Save(v); e != nil {
		t.Fatal(e)
	}
	p, e = OpenProfiles(path)
	if e != nil || len(p.List()) != 1 || p.List()[0] != v {
		t.Fatalf("roundtrip: %v %v", p, e)
	}
	if p.Save(Profile{Name: "bad/../x", Spec: v.Spec}) == nil {
		t.Fatal("invalid name")
	}
	if e = p.Delete(v.Name); e != nil {
		t.Fatal(e)
	}
	p, e = OpenProfiles(path)
	if e != nil || len(p.List()) != 0 {
		t.Fatal("delete not persisted")
	}
}
