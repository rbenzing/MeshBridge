package meshcore

import (
	"bytes"
	"encoding/hex"
	"net"
	"strings"
	"testing"
	"time"
)

func TestFrameGolden(t *testing.T) {
	f, e := Frame([]byte{22, 3})
	if e != nil || hex.EncodeToString(f) != "3c02001603" {
		t.Fatalf("%x %v", f, e)
	}
	d := Decoder{Marker: '>'}
	var frames [][]byte
	emit := func(p []byte) { frames = append(frames, p) }
	for _, b := range []byte{0, 0x3e, 0xff, 0xff, 0x3e, 2, 0, 13, 3, 0x3e, 1, 0, 10} {
		d.Feed([]byte{b}, emit)
	}
	if len(frames) != 2 || !bytes.Equal(frames[0], []byte{13, 3}) || !bytes.Equal(frames[1], []byte{10}) {
		t.Fatal(frames)
	}
}
func TestMessageGolden(t *testing.T) {
	p, _ := hex.DecodeString("10f80000010203040506ff00040302016869")
	m, e := message(p)
	if e != nil || m.Peer != "010203040506" || m.Text != "hi" || m.Timestamp != 0x01020304 || m.SNR == nil || *m.SNR != -2 || m.PathLen != 255 {
		t.Fatalf("%+v %v", m, e)
	}
	p, _ = hex.DecodeString("11040000020100040302016869")
	m, e = message(p)
	if e != nil || m.Channel == nil || *m.Channel != 2 || m.Text != "hi" {
		t.Fatalf("%+v %v", m, e)
	}
	for _, p := range [][]byte{{}, {16, 1}, {17, 1, 0, 0, 1}, {7, 1, 2, 3, 4, 5, 6, 0, 2, 1, 0, 0, 0}} {
		if _, e := message(p); e == nil {
			t.Fatalf("accepted %x", p)
		}
	}
}
func TestTextGolden(t *testing.T) {
	p, e := textCommand(strings.Repeat("12", 32), nil, "hi", 0x01020304, "name", 4)
	if e != nil || hex.EncodeToString(p) != "020000040302011212121212126869" {
		t.Fatalf("%x %v", p, e)
	}
	ch := byte(1)
	p, e = textCommand("", &ch, "hi", 0x01020304, "name", 4)
	if e != nil || hex.EncodeToString(p) != "030001040302016869" {
		t.Fatalf("%x %v", p, e)
	}
	for _, s := range []string{"", strings.Repeat("é", 70), "a\x00b"} {
		if _, e := textCommand("", &ch, s, 1, "name", 4); e == nil {
			t.Fatal("invalid text accepted")
		}
	}
}
func wait(t *testing.T, c *Client, fn func(Snapshot) bool) {
	t.Helper()
	end := time.Now().Add(5 * time.Second)
	for time.Now().Before(end) {
		s := c.Snapshot()
		if fn(s) {
			return
		}
		if s.Error != "" {
			t.Fatal(s.Error)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout %+v", c.Snapshot())
}
func TestClient(t *testing.T) {
	c := Start(Simulate())
	defer c.Close()
	wait(t, c, func(s Snapshot) bool { return s.Ready })
	s := c.Snapshot()
	if len(s.Contacts) != 1+len(simBehaviours) || s.Contacts[0].Name != "Demo peer" || s.Device.MaxChannels != 4 || s.Self.Frequency != 910.525 {
		t.Fatalf("%+v", s)
	}
	if e := c.Send(strings.Repeat("ff", 32), nil, "test"); e == nil {
		t.Fatal("unknown contact accepted")
	}
	if e := c.Send(s.Contacts[0].Key, nil, "test"); e != nil {
		t.Fatal(e)
	}
	wait(t, c, func(s Snapshot) bool { return len(s.Messages) == 1 && s.Messages[0].Status == "mesh acknowledged" })
	ch := byte(0)
	if e := c.Send("", &ch, "channel"); e != nil {
		t.Fatal(e)
	}
	wait(t, c, func(s Snapshot) bool { return len(s.Messages) == 3 && s.Messages[2].Text == "Demo channel reply" })
	c.Close()
	wait(t, c, func(s Snapshot) bool { return !s.Connected })
}
func FuzzDecode(f *testing.F) {
	f.Add([]byte{0x3e, 1, 0, 10})
	f.Fuzz(func(t *testing.T, p []byte) {
		d := Decoder{Marker: '>'}
		d.Feed(p, func(b []byte) {
			if len(b) == 0 || len(b) > MaxFrame {
				t.Fatal("invalid bounds")
			}
			_, _ = message(b)
			_, _ = contact(b)
			_, _ = device(b)
			_, _ = self(b)
		})
	})
}

func TestBadHandshakeCloses(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := Start(a)
	defer c.Close()
	go func() { buf := make([]byte, 10); _, _ = b.Read(buf); _, _ = b.Write([]byte{'>', 1, 0, 13}) }()
	select {
	case <-c.done:
	case <-time.After(time.Second):
		t.Fatal("invalid handshake did not close")
	}
	if s := c.Snapshot(); s.Ready || s.Connected || s.Error == "" {
		t.Fatalf("%+v", s)
	}
}
