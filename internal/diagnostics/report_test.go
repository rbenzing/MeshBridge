package diagnostics

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rbenzing/meshbridge/internal/transport"
)

func reportFixture(include bool) Report {
	red := NewRedactor(RedactOptions{IncludeIdentifiers: include, Identifiers: []string{"hilltop"}, Private: []string{"alice"}})
	log := Decode([]byte(romPowerOn+xtensaPanic+mtLine("ERROR", "NOTE! Record critical error 3 at src/main.cpp:1036 long_name=\"Alice Base\" at lat=51.5007292 lon=-0.1246254 from !7e8f9a0b")), DecodeOptions{Redactor: red})
	env := Environment{OS: "windows", Arch: "amd64", SerialAdapters: []SerialAdapter{{Port: "COM5", Bridge: "Silicon Labs CP210x", VID: "10C4", PID: "EA60"}},
		Bluetooth: BluetoothStatus{State: "available", Adapters: []BluetoothAdapter{}}, Findings: []Finding{}}
	return BuildReport(ReportInput{Version: "0.6.21", Now: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), Redactor: red, Environment: env, Log: &log,
		Radios: []RadioInput{
			{ID: "default", Kind: "serial", Protocol: "meshtastic", Address: "COM5", Connected: true, Ready: true, Firmware: "2.7.26.54e0d8d", Model: "HELTEC_V3"},
			{ID: "hilltop", Kind: transport.KindNativeBLE, Protocol: "meshcore", Address: "01:23:45:67:89:AB", LastError: "Bluetooth discovery: " + transport.ErrBLEPairingRequired.Error()},
			{ID: "alice-relay", Kind: "tcp", Protocol: "meshtastic", Address: "192.168.1.20:4403", Connected: true, Events: []string{"Connected: tcp 192.168.1.20:4403", "Meshtastic sync timed out; verify firmware and reconnect"}},
		}})
}

func TestReportRedactedByDefault(t *testing.T) {
	r := reportFixture(false)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	all := string(b)
	for _, secret := range []string{"01:23:45:67:89:AB", "hilltop", "alice", "Alice Base", "51.5007292", "0.1246254", "7e8f9a0b", "192.168.1.20"} {
		if strings.Contains(strings.ToLower(all), strings.ToLower(secret)) {
			t.Errorf("%q in report", secret)
		}
	}
	if r.Format != ReportFormat || r.Application.Version != "0.6.21" || r.Severity != Critical || r.Text == "" || r.Redaction.IncludeIdentifiers {
		t.Fatalf("%+v", r)
	}
	if len(r.Radios) != 3 || r.Radios[0].ID != "default" || r.Radios[0].Firmware != "2.7.26.54e0d8d" || r.Radios[0].Model != "HELTEC_V3" {
		t.Fatalf("%+v", r.Radios)
	}
	if c := r.Radios[1].Connection; c == nil || c.Code != "BLE_PAIRING_REQUIRED" {
		t.Fatalf("%+v", c)
	}
	if c := r.Radios[2].Connection; c == nil || c.Code != "CONN_NO_RESPONSE" || r.Radios[2].Address != "<host>" {
		t.Fatalf("%+v", r.Radios[2])
	}
	if !strings.Contains(r.Text, "ESP_PANIC") || !strings.Contains(r.Text, "not symbolised") || !strings.Contains(r.Text, elfHash) {
		t.Fatal(r.Text)
	}
}

func TestReportIncludeIdentifiers(t *testing.T) {
	r := reportFixture(true)
	b, _ := json.Marshal(r)
	all := string(b)
	for _, kept := range []string{"01:23:45:67:89:AB", "hilltop", "7e8f9a0b"} {
		if !strings.Contains(all, kept) {
			t.Errorf("opted-in identifier %q missing", kept)
		}
	}
	for _, secret := range []string{"alice", "51.5007292", "192.168.1.20"} {
		if strings.Contains(strings.ToLower(all), secret) {
			t.Errorf("private %q kept despite opt-in", secret)
		}
	}
}

func TestReportBound(t *testing.T) {
	var big strings.Builder
	for big.Len() < MaxInputBytes {
		big.WriteString("Guru Meditation Error: Core  0 panic'ed (IllegalInstruction). Exception was unhandled.\nBacktrace:" +
			strings.Repeat(" 0x400e14ed:0x3ffb5030", 40) + "\nrst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\n" + strings.Repeat("z", 600) + "\n")
	}
	log := Decode([]byte(big.String()), DecodeOptions{})
	radios := make([]RadioInput, MaxRadios+5)
	for i := range radios {
		radios[i] = RadioInput{ID: "r", Kind: "serial", LastError: strings.Repeat("e", 2000), Events: make([]string, 100)}
	}
	adapters := make([]SerialAdapter, MaxAdapters)
	for i := range adapters {
		adapters[i] = SerialAdapter{Name: strings.Repeat("n", 128), Bridge: "unknown", Problem: pnpProblem(28), ProblemCode: 28}
	}
	r := BuildReport(ReportInput{Radios: radios, Log: &log, Environment: Environment{SerialAdapters: adapters, Findings: serialFindings(adapters, true, NewRedactor(RedactOptions{}))}, Now: time.Now()})
	b, _ := json.Marshal(r)
	if len(b) > MaxReportBytes || len(r.Radios) != MaxRadios || !r.Truncated {
		t.Fatalf("%d bytes, %d radios, truncated %v", len(b), len(r.Radios), r.Truncated)
	}
}
