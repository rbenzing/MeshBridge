package transport

import (
	"bytes"
	"testing"
)

// An undelivered MeshCore login frame must be cleared when the link closes.
func TestBLEClearsUndeliveredPayloadOnClose(t *testing.T) {
	b, err := NewBLELink("meshcore")
	if err != nil {
		t.Fatal(err)
	}
	login := append([]byte{26}, bytes.Repeat([]byte{0x44}, 32)...)
	login = append(login, "sim-admin"...)
	frame := append([]byte{'<', byte(len(login)), 0}, login...)
	if _, err = b.Write(frame); err != nil {
		t.Fatal(err)
	}
	queued := <-b.out // keep a reference to the queued copy, then requeue it
	b.out <- queued
	if !bytes.Contains(queued, []byte("sim-admin")) {
		t.Fatal("unexpected queued payload")
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(queued, make([]byte, len(queued))) || len(b.out) != 0 {
		t.Fatalf("payload outlived the link: %x", queued)
	}
	if _, err = b.Write(frame); err == nil || len(b.out) != 0 {
		t.Fatal("write after close queued a payload")
	}
}
