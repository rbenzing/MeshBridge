package diagnostics

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzDecode(f *testing.F) {
	for _, s := range []string{romPowerOn, xtensaPanic, heapAbort, mtLine("ERROR", "NOTE! Record critical error 3 at src/main.cpp:1036"),
		"ERROR: radio init failed: -2\r\n", "rst:0x1 (POWERON_RESET),boot:0x3 (DOWNLOAD_BOOT(UART0/UART1/SDIO_REI_REO_V2))", "\x94\xc3\x00\x02\x08\x01", "\x1b[0;31mE (1) boot: x\x1b"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		r := Decode(in, DecodeOptions{})
		if len(r.Findings) == 0 || len(r.Findings) > MaxFindings || len(r.Panics) > MaxPanics || len(r.Resets) > MaxResets {
			t.Fatalf("bounds: %d findings %d panics %d resets", len(r.Findings), len(r.Panics), len(r.Resets))
		}
		for _, f := range r.Findings {
			if len(f.Evidence) > 4*MaxLineBytes || !utf8.ValidString(f.Evidence) {
				t.Fatalf("evidence %q", f.Evidence)
			}
			if _, ok := Lookup(f.Code); !ok {
				t.Fatalf("unknown code %s", f.Code)
			}
		}
		for _, p := range r.Panics {
			if len(p.Backtrace) > MaxBacktrace {
				t.Fatal(len(p.Backtrace))
			}
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	})
}

func FuzzRedact(f *testing.F) {
	for _, c := range redactionCases {
		f.Add(c.text)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r := NewRedactor(RedactOptions{Private: []string{"alice"}})
		out := r.String(s)
		if again := r.String(out); again != out {
			t.Fatalf("not idempotent: %q -> %q -> %q", s, out, again)
		}
		if reMAC := identifierPatterns[0].re; reMAC.MatchString(out) {
			t.Fatalf("MAC survived: %q", out)
		}
		if strings.Contains(strings.ToLower(out), "alice") && !strings.Contains(strings.ToLower(s), "alice") {
			t.Fatal("redaction introduced text")
		}
	})
}

func FuzzClassifyMessage(f *testing.F) {
	for _, s := range []string{"endpoint already reserved by radio x", "Bluetooth MTU 10 below the ATT minimum", "Meshtastic sync timed out", "EOF", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c := ClassifyMessage(s, nil)
		if strings.TrimSpace(s) == "" {
			if c.Code != "" {
				t.Fatal(c)
			}
			return
		}
		if _, ok := Lookup(c.Code); !ok {
			t.Fatalf("unknown code %q", c.Code)
		}
	})
}

func FuzzClassifyPnP(f *testing.F) {
	for _, d := range pnpFixture {
		f.Add(d.Name, d.InstanceID, d.Class, d.Service, d.Problem)
	}
	f.Add("", "", "", "", 0)
	f.Fuzz(func(t *testing.T, name, id, class, service string, problem int) {
		serial, bt := classifyPnP([]pnpDevice{{Name: name, InstanceID: id, Class: class, Service: service, Problem: problem}})
		for _, a := range serial {
			if a.Bridge == "" || len(a.Name) > 128 {
				t.Fatalf("%+v", a)
			}
		}
		for _, a := range bt {
			if len(a.Name) > 128 {
				t.Fatalf("%+v", a)
			}
		}
	})
}
