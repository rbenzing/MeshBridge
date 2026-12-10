package transport_test

import (
	"bytes"
	"context"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
	"io"
	"testing"
	"time"
)

func TestBLEWireBoundaries(t *testing.T) {
	for _, p := range []string{"meshcore", "meshtastic"} {
		t.Run(p, func(t *testing.T) {
			b, e := transport.NewBLELink(p)
			if e != nil {
				t.Fatal(e)
			}
			defer b.Close()
			payload := []byte{1, 2, 3}
			var f, in []byte
			if p == "meshtastic" {
				f, _ = mt.Frame(payload)
				in = f
			} else {
				f, _ = mc.Frame(payload)
				in = append([]byte{'>', 3, 0}, payload...)
			}
			if n, e := b.Write(f); e != nil || n != len(f) {
				t.Fatal(n, e)
			}
			out, e := b.Next()
			if e != nil || !bytes.Equal(out, payload) {
				t.Fatal(out, e)
			}
			if e = b.Push(payload); e != nil {
				t.Fatal(e)
			}
			got := make([]byte, len(in))
			if _, e = io.ReadFull(b, got); e != nil || !bytes.Equal(got, in) {
				t.Fatal(got, e)
			}
			if _, e = b.Write([]byte{1}); e == nil {
				t.Fatal("invalid frame accepted")
			}
			if e = b.Push(make([]byte, 513)); e == nil {
				t.Fatal("oversized frame accepted")
			}
			b.Close()
			if _, e = b.Next(); e == nil {
				t.Fatal("closed lease accepted")
			}
		})
	}
}
func TestBLESimulatedRoundTrip(t *testing.T) {
	for _, p := range []string{"meshcore", "meshtastic"} {
		t.Run(p, func(t *testing.T) {
			m := new(session.Manager)
			defer m.Disconnect()
			b, e := transport.NewBLELink(p)
			if e != nil {
				t.Fatal(e)
			}
			defer b.Close()
			var sim io.ReadWriteCloser
			if p == "meshcore" {
				sim = mc.Simulate()
			} else {
				sim = mt.Simulate()
			}
			defer sim.Close()
			done := make(chan struct{})
			defer close(done)
			go func() {
				buf := make([]byte, 4096)
				push := func(p []byte) { _ = b.Push(p) }
				d1 := new(mt.Decoder)
				d2 := mc.Decoder{Marker: '>'}
				for {
					n, e := sim.Read(buf)
					if n > 0 {
						if p == "meshtastic" {
							d1.Feed(buf[:n], push)
						} else {
							d2.Feed(buf[:n], push)
						}
					}
					if e != nil {
						return
					}
				}
			}()
			go func() {
				for {
					select {
					case <-done:
						return
					default:
					}
					payload, e := b.Next()
					if e != nil {
						return
					}
					if len(payload) > 0 {
						var f []byte
						if p == "meshtastic" {
							f, _ = mt.Frame(payload)
						} else {
							f, _ = mc.Frame(payload)
						}
						if _, e = sim.Write(f); e != nil {
							return
						}
					} else {
						time.Sleep(time.Millisecond)
					}
				}
			}()
			if e = m.ConnectUsing(context.Background(), transport.Spec{Kind: "ble", Address: "test", Protocol: p}, func(context.Context, transport.Spec) (transport.Link, error) { return b, nil }); e != nil {
				t.Fatal(e)
			}
			until := time.Now().Add(3 * time.Second)
			for !m.Snapshot(0).Ready && time.Now().Before(until) {
				time.Sleep(time.Millisecond)
			}
			if !m.Snapshot(0).Ready {
				t.Fatal("BLE synchronization failed")
			}
			if p == "meshtastic" {
				e = m.Chat(0xffffffff, 0, "BLE test")
			} else {
				ch := byte(0)
				e = m.CoreChat("", &ch, "BLE test")
			}
			if e != nil {
				t.Fatal(e)
			}
			for time.Now().Before(until) {
				s := m.Snapshot(0)
				if p == "meshtastic" && len(s.Messages) >= 2 {
					return
				}
				if p == "meshcore" && len(s.MeshCore.Messages) >= 1 {
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Fatal("message not recorded")
		})
	}
}
