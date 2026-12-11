package meshcore

import (
	"io"
	"strings"
	"testing"
	"time"
)

func FuzzAdminResponses(f *testing.F) {
	for _, s := range []string{"17 dc050000 d0070000", "19 1f 40", "1a e89a0600 e89a0600", "0c 740e 80000000 00040000",
		"18 00 740e 100e0000 0100 02", "18 01 88ff b0 f6 0c000000 22000000", "16 00f15365 42 aabbccdd", "0d 0e 32 08"} {
		f.Add(mustHex(s))
	}
	f.Add(append([]byte{21}, "gps:1,gps_interval:60"...))
	f.Fuzz(func(t *testing.T, p []byte) {
		for _, v := range []byte{5, 9, 14} {
			_, _ = decodeTuning(p)
			if a, e := decodeAutoAdd(v, p); e == nil && (a.MaxHops != nil) != (v >= 10) {
				t.Fatal("max hops presence")
			}
			if vars, e := decodeCustomVars(p); e == nil {
				for _, x := range vars {
					if x.Name == "" || strings.ContainsAny(x.Name, ":,") {
						t.Fatal("bad custom var name", x)
					}
				}
			}
			if r, e := decodeRepeatFrequencies(p); e == nil && len(r) != (len(p)-1)/8 {
				t.Fatal("range count")
			}
			var d Diagnostics
			_ = decodeBattery(v >= 6, p, &d)
			for k := byte(0); k < 4; k++ {
				_ = decodeStats(k, p, &d)
			}
			if a, e := decodeAdvertPath(p); e == nil {
				if n, ok := pathBytes(a.PathLen); !ok || len(a.Path) != 2*n {
					t.Fatal("advert path length")
				}
			}
			if dv, e := device(p); e == nil && ((dv.ClientRepeat != nil) && dv.Version < 9 || (dv.PathHashMode != nil) && dv.Version < 10) {
				t.Fatal("version-gated device field decoded")
			}
		}
	})
}

// FuzzMaintenanceInputs covers the 0.8 decoders: RESP_CODE_PRIVATE_KEY, the
// sealed identity payload, BLE PIN validation and the reboot/reset reply path.
func FuzzMaintenanceInputs(f *testing.F) {
	pub, prv := orlpKey(simDeviceSeed)
	f.Add(append([]byte{respPrivateKey}, prv...), "654321")
	f.Add(append(append([]byte(identityKeyMagic), pub...), prv...), "100000")
	f.Add([]byte{respDisabled}, "099999")
	f.Add([]byte{respErr, 5}, "")
	f.Fuzz(func(t *testing.T, p []byte, pin string) {
		if k, e := decodePrivateKeyReply(p); e == nil && (len(p) != 65 || p[0] != respPrivateKey || len(k) != 64) {
			t.Fatal("private key reply layout")
		}
		if pb, pk, e := parseIdentityPayload(p); e == nil {
			if len(pb) != 32 || len(pk) != 64 || pb[0] == 0 || pb[0] == 0xff {
				t.Fatal("identity payload accepted with a bad layout")
			}
			if d := derivePublicKey(pk); string(d[:]) != string(pb) {
				t.Fatal("identity payload accepted with a mismatched pair")
			}
		} else if !fixedErrors[e.Error()] {
			t.Fatal("unexpected (possibly payload-bearing) error:", e)
		}
		for _, reset := range []bool{false, true} {
			v, e := pinValue(DevicePINRequest{PIN: pin, ResetToDefault: reset})
			switch {
			case e != nil:
				if !fixedErrors[e.Error()] {
					t.Fatal("unexpected (possibly PIN-bearing) error:", e)
				}
			case reset:
				if pin != "" || v != 0 {
					t.Fatal("reset with a PIN")
				}
			case len(pin) != 6 || v < 100000 || v > 999999 || strings.Trim(pin, "0123456789") != "":
				t.Fatalf("accepted PIN %q", pin)
			}
		}
		// A reply to reboot or factory reset over a live client must never be
		// reported as success unless it is OK (reset) or nothing at all.
		if len(p) > 0 && p[0] < 0x80 {
			c := &Client{frames: make(chan []byte, 1), readErr: make(chan error, 1), stop: make(chan struct{}), link: nopLink{}, acks: newAckTracker(),
				remote: map[string]RemoteSession{}, pendingContacts: map[string][]byte{}, s: Snapshot{Device: Device{Version: pinnedVersion}}}
			c.frames <- append([]byte(nil), p...)
			if r, dropped, e := c.fire([]byte{cmdReboot}, time.Minute); e != nil || dropped || r == nil || r[0] != p[0] {
				t.Fatal("reply not surfaced", r, e)
			}
		}
	})
}

// fixedErrors are the only messages the fuzzed decoders may return; none of
// them can carry input bytes.
var fixedErrors = map[string]bool{
	"not a MeshCore identity key bundle":                   true,
	"malformed identity key":                               true,
	"identity public key uses a reserved 0x00/0xFF prefix": true,
	"identity private key does not match its public key":   true,
	"BLE PIN must be six digits, 100000-999999":            true,
	"give either a PIN or resetToDefault":                  true,
}

// nopLink accepts writes for the fuzzed reply path.
type nopLink struct{}

func (nopLink) Read([]byte) (int, error)    { return 0, io.EOF }
func (nopLink) Write(p []byte) (int, error) { return len(p), nil }
func (nopLink) Close() error                { return nil }

func FuzzRemoteResponses(f *testing.F) {
	f.Add(mustHex("85 01 444444444444 00f15365 03 02"))
	f.Add(mustHex("86 00 444444444444"))
	f.Add(mustHex("01 74 019c 01 67 ffe7 02 88 06e2a2 ed4ed8 00041a"))
	f.Add(make([]byte, 56))
	f.Fuzz(func(t *testing.T, p []byte) {
		if s, e := decodeLogin(p); e == nil && !s.Legacy && (s.Permissions == nil || s.FirmwareLevel == nil) {
			t.Fatal("incomplete login")
		}
		for _, role := range []string{RoleRepeater, RoleRoom, RoleSensor, RoleChat, RoleUnknown} {
			if s, e := decodeStatus(role, p); e == nil && (len(p) < 52 || (role == RoleRoom) != (s.Posted != nil)) {
				t.Fatal("status layout")
			}
		}
		tm := decodeTelemetry(p)
		used := 0
		for _, r := range tm.Records {
			x := lppTypes[r.Type]
			used += 2 + x.width*x.count
			if len(r.Values) != x.count {
				t.Fatal("value count")
			}
		}
		if used+tm.Undecoded != len(p) {
			t.Fatalf("telemetry accounting %d+%d != %d", used, tm.Undecoded, len(p))
		}
	})
}

func FuzzRemoteCLIValues(f *testing.F) {
	f.Add("name", "Hill top")
	f.Add("af", "1.25")
	f.Add("owner.info", "a|b")
	f.Add("advert.interval", "180")
	f.Add("radio", "918.25,125,9,5")
	f.Add("lat", "-45.123456")
	f.Add("tx", "-9")
	f.Fuzz(func(t *testing.T, name, value string) {
		for _, role := range []string{RoleRepeater, RoleRoom} {
			spec, ok := remoteSpec(name, role)
			if !ok {
				continue
			}
			canon, e := spec.validValue(value)
			if e != nil {
				continue
			}
			if !spec.Writable || !spec.sameValue(canon, canon) {
				t.Fatal("accepted value for read-only or non-reflexive setting")
			}
			p, e := cliCommand(mustHex(repeaterKey), "ab|", "set "+spec.Name+" "+canon)
			if e != nil {
				t.Fatalf("valid value rejected by CLI framing: %q %v", canon, e)
			}
			if len(p) > MaxFrame || strings.ContainsAny(string(p[13:]), "\r\n\x00") {
				t.Fatal("unsafe CLI frame")
			}
		}
	})
}

func FuzzAckTracker(f *testing.F) {
	f.Add([]byte{0, 1, 1, 1, 2, 9, 0, 1, 1, 1})
	f.Add([]byte{1, 3, 0, 3, 1, 3, 2, 200, 1, 3})
	f.Fuzz(func(t *testing.T, ops []byte) {
		a := newAckTracker()
		now := time.Unix(1700000000, 0)
		var next uint64
		acked := map[uint64]int{}
		for i := 0; i+1 < len(ops); i += 2 {
			tag := uint32(ops[i+1] % 8)
			var u []ackUpdate
			switch ops[i] % 3 {
			case 0:
				next++
				u = a.expect(tag, next, time.Duration(ops[i+1])*time.Second, now)
			case 1:
				u = a.confirm(tag, 1, now)
			case 2:
				now = now.Add(time.Duration(ops[i+1]) * time.Second)
				u = a.expire(now)
			}
			for _, x := range u {
				if x.id == 0 || x.id > next {
					t.Fatal("update for unknown message", x)
				}
				if x.status == StatusAcknowledged || x.status == StatusLateAck {
					if acked[x.id]++; acked[x.id] > 1 {
						t.Fatal("message acknowledged twice", x)
					}
				}
			}
			if len(a.pending) > maxPendingAcks || len(a.early) > maxEarlyAcks || len(a.settled) > maxSettledAcks {
				t.Fatal("unbounded table")
			}
		}
	})
}

// FuzzPushFrames feeds arbitrary frames through the push and CLI-reply paths
// with an outstanding remote request.
func FuzzPushFrames(f *testing.F) {
	f.Add(mustHex("82 01000000 19000000"))
	f.Add(mustHex("87 00 444444444444 0000"))
	f.Add(append(mustHex("10 20 0000 444444444444 ff 01 00000000"), "ab|> x"...))
	f.Fuzz(func(t *testing.T, p []byte) {
		if len(p) == 0 {
			return
		}
		c := &Client{acks: newAckTracker(), pendingContacts: map[string][]byte{}, remote: map[string]RemoteSession{}, s: Snapshot{Device: Device{Version: pinnedVersion}}}
		c.wait = &remoteWait{codes: []byte{pushLoginSuccess, pushLoginFail, pushStatusResponse, pushTelemetryResponse}, prefix: mustHex("444444444444"), nonce: "ab|"}
		if p[0] >= 0x80 {
			c.push(p)
		} else if m, e := message(p); e == nil && m.TextType == txtTypeCLIData && m.Peer != "" {
			c.offerCLI(m)
		}
		if (c.wait.frame != nil && p[0] < 0x80) || (c.wait.done && p[0] >= 0x80 && c.wait.frame == nil) {
			t.Fatal("inconsistent wait")
		}
		if p[0] < 0x80 && c.wait.done && !strings.HasPrefix(string(p[16:]), "ab|") {
			t.Fatal("CLI reply without nonce accepted")
		}
		if c.wait.frame != nil && (len(c.wait.frame) < 8 || string(c.wait.frame[2:8]) != string(c.wait.prefix)) {
			t.Fatal("uncorrelated frame accepted")
		}
		if len(c.pendingContacts) > maxPendingContacts {
			t.Fatal("pending contacts unbounded")
		}
	})
}
