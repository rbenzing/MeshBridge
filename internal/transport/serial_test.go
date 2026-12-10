package transport

import (
	"context"
	"testing"
)

func TestSerialValidation(t *testing.T) {
	for _, s := range []Spec{{Kind: "serial", Address: "", Baud: 115200}, {Kind: "serial", Address: "COM5", Baud: 1}} {
		if l, e := OpenSerial(context.Background(), s); e == nil {
			l.Close()
			t.Fatal("expected validation error")
		}
	}
}
