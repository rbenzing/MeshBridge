package diagnostics

import (
	"strings"
	"testing"
)

// Each case holds text containing private values and the values that must
// not survive redaction. Values are synthetic.
var redactionCases = []struct {
	class      string
	identifier bool // removed only without IncludeIdentifiers
	text       string
	secrets    []string
	keep       []string
}{
	{"mac colon", true, "connect 01:23:45:67:89:AB failed", []string{"01:23:45:67:89:AB"}, []string{"connect", "failed"}},
	{"mac dash", true, "bssid a1-b2-c3-d4-e5-f6", []string{"a1-b2-c3-d4-e5-f6"}, nil},
	{"node bang", true, "Received from !1a2b3c4d hops 2", []string{"1a2b3c4d"}, []string{"hops 2"}},
	{"node key value", true, "Ignore packet fr=0x1a2b3c4d to=0xffffffff id=0x5e6f7081", []string{"1a2b3c4d", "5e6f7081"}, []string{"Ignore packet"}},
	{"node decimal", true, "nodenum=2882400001 ok", []string{"2882400001"}, []string{"ok"}},
	{"public key hex", true, "pubkey 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 end", []string{"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}, []string{"end"}},
	{"public key base64", true, "key=q83vEjRWeJCrze8SNFZ4kKvN7xI0VniQq83vEjRWeJA= set", []string{"q83vEjRWeJCrze8SNFZ4kKvN7xI0VniQq83vEjRWeJA="}, []string{"set"}},
	{"device name key", true, `Set owner long_name="Alice Base Camp" short_name=ABC1`, []string{"Alice Base Camp", "ABC1"}, nil},
	{"meshtastic default name", true, "advertising as Meshtastic_a1b2", []string{"a1b2"}, []string{"advertising as"}},
	{"meshcore ble name", true, "BLE name MeshCore-Ridgeline ready", []string{"Ridgeline"}, []string{"ready"}},
	{"usb serial number", true, `USB\VID_10C4&PID_EA60\A1B2C3D4E5 and FTDIBUS\VID_0403+PID_6001+A50285BIA\0000`, []string{"A1B2C3D4E5", "A50285BI"}, []string{"VID_10C4&PID_EA60"}},
	{"serial by-id", true, "/dev/serial/by-id/usb-Silicon_Labs_CP2102_USB_to_UART_Bridge_Controller_0001-if00-port0", []string{"0001-if00"}, []string{"/dev/serial/by-id/"}},
	{"coordinates key", false, "pos lat=51.5007292 lon=-0.1246254 alt=12 latitude_i=515007292", []string{"51.5007292", "0.1246254", "515007292", "alt=12"}, []string{"lat=", "lon="}},
	{"coordinates pair", false, "fix at 51.500729, -0.124625 accepted", []string{"51.500729", "0.124625"}, []string{"accepted"}},
	{"wifi ssid", false, `wifi_ssid="Home Network 5G" wifi_psk=hunter22 password: s3cret!`, []string{"Home Network", "hunter22", "s3cret"}, nil},
	{"wifi access point", false, "Connecting to WiFi access point CoffeeShopGuest", []string{"CoffeeShopGuest"}, nil},
	{"ip", false, "Obtained IP address: 192.168.1.47", []string{"192.168.1.47"}, nil},
	{"windows user path", false, `C:\Users\alice.smith\AppData\Local\MeshBridge\db.sqlite`, []string{"alice.smith"}, []string{"db.sqlite"}},
	{"windows path", false, `opened D:\Radios\Backups\node.json`, []string{"Radios", "Backups"}, []string{"node.json"}},
	{"unix home", false, "/home/alice/fw/src/main.cpp:1036", []string{"alice", "/fw/"}, []string{"main.cpp"}},
	{"mac home", false, "/Users/alice", []string{"alice"}, nil},
	{"unc path", false, `\\fileserver\share\x.log`, []string{"fileserver"}, nil},
}

func TestRedactEveryClass(t *testing.T) {
	r := NewRedactor(RedactOptions{})
	for _, c := range redactionCases {
		t.Run(c.class, func(t *testing.T) {
			out := r.String(c.text)
			for _, s := range c.secrets {
				if strings.Contains(out, s) {
					t.Fatalf("%q survived: %q", s, out)
				}
			}
			for _, k := range c.keep {
				if !strings.Contains(out, k) {
					t.Fatalf("%q lost: %q", k, out)
				}
			}
			if again := r.String(out); again != out {
				t.Fatalf("not idempotent: %q -> %q", out, again)
			}
		})
	}
}

func TestRedactIncludeIdentifiersKeepsOnlyIdentifiers(t *testing.T) {
	r := NewRedactor(RedactOptions{IncludeIdentifiers: true})
	for _, c := range redactionCases {
		out := r.String(c.text)
		for _, s := range c.secrets {
			if c.identifier && !strings.Contains(out, s) {
				t.Fatalf("%s: opted-in identifier %q removed: %q", c.class, s, out)
			}
			if !c.identifier && strings.Contains(out, s) {
				t.Fatalf("%s: private %q kept despite opt-in: %q", c.class, s, out)
			}
		}
	}
}

func TestRedactLiterals(t *testing.T) {
	r := NewRedactor(RedactOptions{Identifiers: []string{"Base Camp Relay", "ab"}, Private: []string{"rbenz", "DESKTOP-7Q2"}})
	out := r.String(`user rbenz on DESKTOP-7Q2 radio "base camp relay" ab rbenzing`)
	for _, s := range []string{"rbenz ", "DESKTOP-7Q2", "base camp relay"} {
		if strings.Contains(out, s) {
			t.Fatalf("%q survived: %q", s, out)
		}
	}
	// Literals shorter than 3 bytes are ignored and a literal inside a longer
	// word is left alone (the word is not that user).
	if !strings.Contains(out, " ab ") || !strings.Contains(out, "rbenzing") {
		t.Fatal(out)
	}
	opt := NewRedactor(RedactOptions{IncludeIdentifiers: true, Identifiers: []string{"Base Camp Relay"}, Private: []string{"rbenz"}})
	out = opt.String("rbenz Base Camp Relay")
	if strings.Contains(out, "rbenz") || !strings.Contains(out, "Base Camp Relay") {
		t.Fatal(out)
	}
}

func TestRedactKeepsDiagnosticValues(t *testing.T) {
	r := NewRedactor(RedactOptions{})
	in := "ELF file SHA256: " + elfHash + "\nBacktrace: 0x400e14ed:0x3ffb5030 0x400d0802:0x3ffb5050\n" +
		"PC      : 0x400e14ed  PS      : 0x00060030\nrst:0xc (SW_CPU_RESET),boot:0x13 (SPI_FAST_FLASH_BOOT)\nfirmware 2.7.26.54e0d8d on COM3 /dev/ttyUSB0"
	if out := r.String(in); out != in {
		t.Fatalf("diagnostic values altered:\n%s\n%s", in, out)
	}
}
