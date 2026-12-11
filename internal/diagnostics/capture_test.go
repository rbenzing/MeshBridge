package diagnostics

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

func TestCaptureRequestNormalize(t *testing.T) {
	r, err := CaptureRequest{Port: " COM5 ", Confirm: true}.Normalize()
	if err != nil || r.Port != "COM5" || r.Baud != 115200 || r.Seconds != DefaultCaptureSeconds || r.MaxBytes != DefaultCaptureBytes {
		t.Fatal(r, err)
	}
	for _, bad := range []CaptureRequest{
		{Port: "COM5"}, // no confirmation
		{Confirm: true},
		{Port: string(bytes.Repeat([]byte("x"), MaxPortNameBytes+1)), Confirm: true},
		{Port: "COM5", Confirm: true, Baud: 74880},
		{Port: "COM5", Confirm: true, Seconds: MaxCaptureSeconds + 1},
		{Port: "COM5", Confirm: true, Seconds: -1},
		{Port: "COM5", Confirm: true, MaxBytes: MaxCaptureBytes + 1},
		{Port: "COM5", Confirm: true, MaxBytes: -5},
	} {
		if _, err := bad.Normalize(); err == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
	if _, err := (CaptureRequest{Port: "COM5"}).Normalize(); !errors.Is(err, ErrConfirmRequired) {
		t.Fatal(err)
	}
}

// chunkReader returns its chunks one per Read, then (0, nil) forever or end.
type chunkReader struct {
	mu     sync.Mutex
	chunks [][]byte
	end    error
	reads  int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	if len(c.chunks) == 0 {
		return 0, c.end
	}
	n := copy(p, c.chunks[0])
	c.chunks[0] = c.chunks[0][n:]
	if len(c.chunks[0]) == 0 {
		c.chunks = c.chunks[1:]
	}
	return n, nil
}

func TestCaptureEnds(t *testing.T) {
	ctx := context.Background()
	data, end, err := Capture(ctx, &chunkReader{chunks: [][]byte{[]byte("abc"), []byte("def")}}, 60*time.Millisecond, 100)
	if err != nil || end != "time" || string(data) != "abcdef" {
		t.Fatal(string(data), end, err)
	}
	data, end, _ = Capture(ctx, &chunkReader{chunks: [][]byte{bytes.Repeat([]byte("x"), 10000)}}, time.Second, 4097)
	if end != "size" || len(data) != 4097 {
		t.Fatal(end, len(data))
	}
	data, end, err = Capture(ctx, &chunkReader{chunks: [][]byte{[]byte("hi")}, end: io.EOF}, time.Second, 100)
	if end != "closed" || err != nil || string(data) != "hi" {
		t.Fatal(end, err)
	}
	boom := errors.New("read failed")
	_, end, err = Capture(ctx, &chunkReader{end: boom}, time.Second, 100)
	if end != "error" || !errors.Is(err, boom) {
		t.Fatal(end, err)
	}
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	start := time.Now()
	_, end, _ = Capture(cctx, &chunkReader{}, 10*time.Second, 100)
	if end != "cancelled" || time.Since(start) > 2*time.Second {
		t.Fatal(end, time.Since(start))
	}
	// A reader returning (0, nil) is polled, not spun.
	r := &chunkReader{}
	Capture(ctx, r, 100*time.Millisecond, 100)
	if r.reads > 30 {
		t.Fatalf("%d reads in 100 ms", r.reads)
	}
}
