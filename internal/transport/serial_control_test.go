package transport

import (
	"context"
	"errors"
	"testing"
)

func TestOpenSerialControlValidation(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, addr string
		baud       int
	}{
		{"empty address", " ", 115200},
		{"unsupported baud", "COM5", 9600},
		{"zero baud", "COM5", 0},
		{"oversized baud", "COM5", 3000000},
	} {
		if p, err := OpenSerialControl(ctx, tc.addr, tc.baud); err == nil {
			p.Close()
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if p, err := OpenSerialControl(cancelled, "COM5", 115200); !errors.Is(err, context.Canceled) {
		if p != nil {
			p.Close()
		}
		t.Fatalf("cancelled context: got %v", err)
	}
}

func TestValidControlBaud(t *testing.T) {
	for _, b := range []int{115200, 230400, 460800, 921600} {
		if !ValidControlBaud(b) {
			t.Fatalf("%d rejected", b)
		}
	}
	for _, b := range []int{0, 9600, 57600, 1000000} {
		if ValidControlBaud(b) {
			t.Fatalf("%d accepted", b)
		}
	}
}
