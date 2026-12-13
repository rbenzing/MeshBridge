//go:build meshbridge_native_smoke

package main

import (
	"errors"
	"strings"
	"testing"
)

// A close the smoke did not ask for must fail the run and name the step it interrupted; closes the production
// handler prevented, and the smoke's own quit after it finished, must not.
func TestSmokeRunReportsInterruptedStep(t *testing.T) {
	r := &smokeRun{}
	r.begin()
	r.step("[meshtastic chat]")
	r.step("[meshtastic settings: written, unverified]")
	r.closing()
	r.step("[later step]")
	r.finish(nil)
	err := r.err()
	if err == nil || !strings.Contains(err.Error(), "interrupted") || !strings.Contains(err.Error(), `"[meshtastic settings: written, unverified]"`) {
		t.Fatalf("err = %v, want an interruption naming the step in progress", err)
	}
}

func TestSmokeRunResults(t *testing.T) {
	failed := errors.New("WebView smoke: step failed")
	for _, tc := range []struct {
		name string
		run  func(*smokeRun)
		want string // "" means nil
	}{
		{"never started", func(r *smokeRun) {}, "did not complete"},
		{"closed before start", func(r *smokeRun) { r.closing() }, "did not complete"},
		{"started, never finished", func(r *smokeRun) { r.begin() }, "did not complete"},
		{"passed, then its own quit", func(r *smokeRun) { r.begin(); r.finish(nil); r.closing() }, ""},
		{"failed, then its own quit", func(r *smokeRun) { r.begin(); r.finish(failed); r.closing() }, failed.Error()},
	} {
		r := &smokeRun{}
		tc.run(r)
		err := r.err()
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: err = %v, want nil", tc.name, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}
