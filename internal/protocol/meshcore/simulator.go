package meshcore

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Synthetic companion; not a substitute for firmware interoperability tests.
// It follows the pinned layouts in docs/MESHCORE-COMMANDS.md and defaults to the
// pinned FIRMWARE_VER_CODE 14.
//
// The default simulator saves "Demo peer" plus four chat contacts with fixed
// ACK and reply behaviours (see simBehaviours and docs/MESHCORE.md) so every
// ACK label and incoming direct messages are reachable from a normal
// simulator connection. It has no repeater, room server or sensor contacts.
func Simulate() io.ReadWriteCloser {
	_, l := newSimWith(pinnedVersion, false, true)
	return l
}

// SimulateWithRemoteNodes adds saved repeater, room server, sensor, legacy,
// silent and unknown-type contacts that answer remote administration through
// the simulated companion. Simulated passwords: "sim-admin" (admin) and
// "sim-guest" (guest/read-write). Synthetic only.
func SimulateWithRemoteNodes() io.ReadWriteCloser {
	_, l := newSimWith(pinnedVersion, true, true)
	return l
}

// simulateVersion is the minimal companion (Demo peer only) used by protocol tests.
func simulateVersion(version byte) io.ReadWriteCloser {
	_, l := newSim(version, false)
	return l
}

// Simulated ACK orderings for PUSH_CODE_SEND_CONFIRMED.
const (
	simAckNormal int32 = iota
	simAckEarly
	simAckDuplicate
	simAckNone
	simAckUnknown
	simAckLate  // CONFIRMED sent lateAckDelay after SENT, past the client's ACK deadline
	simAckReply // normal ACK, then the contact replies with a direct message
)

// lateAckDelay exceeds the client's minimum ACK deadline (ackTimeoutFloor, 10 s)
// plus one 2 s expiry tick, so the timeout label is shown before the late ACK.
const lateAckDelay = 15 * time.Second

// simBehaviours are the default simulator's chat contacts with fixed ACK
// behaviour. Each models a pinned-firmware case: no ACK ever pushed (recipient
// out of range); an ACK pushed after MeshBridge's deadline (the firmware's
// expected-ACK table keeps the entry, MyMesh.cpp:404-425); the same tag pushed
// twice (two expected-ACK entries holding the tag, each cleared on its own
// match, 411-421, e.g. with extra ACK transmissions, 288-290); and a reply
// queued as RESP_CODE_CONTACT_MSG_RECV_V3 with PUSH_CODE_MSG_WAITING (427-460).
var simBehaviours = []struct {
	b    byte
	name string
	mode int32
}{
	{0xa1, "Sim no-ACK", simAckNone},
	{0xa2, "Sim late-ACK", simAckLate},
	{0xa3, "Sim duplicate-ACK", simAckDuplicate},
	{0xa4, "Sim DM reply", simAckReply},
}

// Fixed simulated keys (first byte repeated).
const (
	simSelfByte     = 0x11
	simPeerByte     = 0x22
	simPendingByte  = 0x33
	simRepeaterByte = 0x44
	simRoomByte     = 0x55
	simSensorByte   = 0x66
	simLegacyByte   = 0x77
	simSilentByte   = 0x88
	simUnknownByte  = 0x99
)

type simNode struct {
	contact  []byte // 148-byte RESP_CODE_CONTACT
	legacy   bool   // 8-byte login success, no firmware level
	silent   bool   // never answers remote requests
	level    byte
	admin    bool // current login is admin
	loggedIn bool
	cli      map[string]string
	pw       map[string]string // admin, guest, ro (never readable through the simulated CLI)
	reboots  int
}

type sim struct {
	version byte
	conn    atomic.Pointer[simLink]
	// mu guards the device state below. The serve goroutine holds it while it
	// handles a frame; SimulatedDevice accessors take it from other goroutines.
	mu          sync.Mutex
	pub         [32]byte
	prv         []byte // nil: no private key the simulator can export
	keyBuild    bool   // built with ENABLE_PRIVATE_KEY_EXPORT/IMPORT (platformio.ini:32-33)
	blePIN      uint32 // stored BLE PIN, reported in DEVICE_INFO bytes 4-7
	log         []byte // command code of every frame received, bounded
	reboots     int
	down        bool // restarted with the link left open: silent until reconnect
	name        string
	clockOffset int64
	position    AdvertPosition
	policy      DevicePolicy
	rf          RFSettings
	repeat      bool
	pathHash    byte
	rxDelay     float32
	airtime     float32
	autoFlags   byte
	autoHops    byte
	vars        []CustomVar
	saved       map[string][]byte
	nodes       map[string]*simNode
	pending     []byte
	channels    [4][48]byte
	queue       [][]byte
	ackTag      uint32
	reqTag      uint32
	behaviour   map[string]int32 // per-contact ACK mode, overriding ackMode
	// Test knobs, safe for concurrent use.
	ackMode    atomic.Int32
	ignoreSets atomic.Bool
	// silentReboot keeps the link open but silent after a restart (a USB-UART
	// bridge such as the CP2102) instead of dropping it (native USB, BLE).
	silentReboot atomic.Bool
	// rebootAnswers makes remote nodes reply to "reboot" instead of restarting.
	rebootAnswers atomic.Bool
	// failFormat makes a v7-v8 factory reset fail with ERR_CODE_FILE_IO_ERROR
	// and no reboot, as companion-v1.7.3 to v1.11.0 do when formatting fails.
	failFormat atomic.Bool
	// failSave makes a key import fail with ERR_CODE_FILE_IO_ERROR (MyMesh.cpp:1542).
	failSave atomic.Bool
}

// simLink is one host connection to the simulated companion.
type simLink struct {
	c    net.Conn
	done chan struct{}
}

func simKey(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
func simContact(b byte, role byte, name string, pathLen byte) []byte {
	v := make([]byte, 148)
	v[0] = respContact
	copy(v[1:], simKey(b))
	v[33] = role
	v[35] = pathLen
	if pathLen != 255 {
		v[36] = 0xab
	}
	copy(v[100:], name)
	return v
}

func newSim(version byte, remote bool) (*sim, io.ReadWriteCloser) {
	return newSimWith(version, remote, false)
}
func newSimWith(version byte, remote, behaviours bool) (*sim, io.ReadWriteCloser) {
	s := &sim{version: version, name: "Demo local", rf: RFSettings{910525, 62500, 7, 5, 20}, rxDelay: 0, airtime: 1, blePIN: 123456,
		vars: []CustomVar{{"gps", "0"}, {"gps_interval", "0"}}, saved: map[string][]byte{}, nodes: map[string]*simNode{}, behaviour: map[string]int32{}}
	copy(s.pub[:], simKey(simSelfByte))
	if behaviours {
		for _, x := range simBehaviours {
			c := simContact(x.b, 1, x.name, 255)
			s.saved[string(c[1:33])] = c
			s.behaviour[string(c[1:33])] = x.mode
		}
	}
	peer := simContact(simPeerByte, 1, "Demo peer", 255)
	le.PutUint32(peer[132:], uint32(time.Now().Unix())-600) // last_advert (sim_observe.go)
	le.PutUint32(peer[136:], 26562000)
	le.PutUint32(peer[140:], uint32(4213051296))
	s.saved[string(peer[1:33])] = peer
	s.pending = append([]byte(nil), peer...)
	s.pending[0] = 0x8a
	copy(s.pending[1:33], simKey(simPendingByte))
	clear(s.pending[100:132])
	copy(s.pending[100:], "Demo pending")
	copy(s.channels[0][:32], "Public")
	copy(s.channels[0][32:], bytes.Repeat([]byte{0x11}, 16))
	if remote {
		for _, n := range []struct {
			b      byte
			role   byte
			name   string
			level  byte
			legacy bool
			silent bool
		}{{simRepeaterByte, 2, "Sim repeater", 2, false, false}, {simRoomByte, 3, "Sim room", 1, false, false},
			{simSensorByte, 4, "Sim sensor", 1, false, false}, {simLegacyByte, 2, "Sim legacy", 0, true, false},
			{simSilentByte, 2, "Sim silent", 2, false, true}, {simUnknownByte, 9, "Sim unknown", 0, false, false}} {
			c := simContact(n.b, n.role, n.name, 1)
			if n.b == simRepeaterByte {
				simDatelineAdvert(c)
			}
			s.saved[string(c[1:33])] = c
			role := map[byte]string{2: "repeater", 3: "room_server", 4: "sensor"}[n.role]
			s.nodes[string(c[1:33])] = &simNode{contact: c, legacy: n.legacy, silent: n.silent, level: n.level, cli: map[string]string{
				"name": n.name, "advert.interval": "120", "flood.advert.interval": "12", "advert.loc": "none", "repeat": "on",
				"allow.read.only": "off", "flood.max": "64", "flood.max.advert": "8", "flood.max.unscoped": "64", "owner.info": "",
				"loop.detect": "off", "af": "1.0", "rxdelay": "0.0", "txdelay": "0.5", "direct.txdelay": "0.2",
				"agc.reset.interval": "0", "path.hash.mode": "0", "cad": "off", "role": role,
				"public.key": fmt.Sprintf("%x", c[1:33]), "radio": "910.525,62.5,7,5", "freq": "910.525", "tx": "20", "dutycycle": "50.0%",
				"lat": "0.0", "lon": "0.0"},
				pw: map[string]string{"admin": "sim-admin", "guest": "sim-guest", "ro": ""}}
		}
	}
	return s, s.connect()
}

// connect starts a new host connection. A previous connection is closed and
// its serve goroutine has finished before the new one starts, so the device
// state is only ever handled by one goroutine at a time.
func (s *sim) connect() io.ReadWriteCloser {
	if old := s.conn.Load(); old != nil {
		old.c.Close()
		<-old.done
	}
	a, b := net.Pipe()
	l := &simLink{c: b, done: make(chan struct{})}
	s.mu.Lock()
	s.down = false
	s.queue = nil
	s.mu.Unlock()
	s.conn.Store(l)
	go s.serve(l)
	return a
}

func (s *sim) send(p []byte) {
	l := s.conn.Load()
	if l == nil {
		return
	}
	f, _ := frame('>', p)
	_, _ = l.c.Write(f)
}
func (s *sim) ok()              { s.send([]byte{respOK}) }
func (s *sim) fail(code byte)   { s.send([]byte{respErr, code}) }
func (s *sim) need(v byte) bool { return s.version >= v }

func (s *sim) serve(l *simLink) {
	defer close(l.done)
	defer l.c.Close()
	d := Decoder{Marker: '<'}
	buf := make([]byte, 512)
	for {
		n, e := l.c.Read(buf)
		if e != nil {
			return
		}
		d.Feed(buf[:n], func(p []byte) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.down {
				return // restarted; the host must reconnect
			}
			if len(s.log) < 4096 {
				s.log = append(s.log, p[0])
			}
			s.handle(p)
		})
	}
}

// restart models board.reboot(): volatile state is lost, stored state kept.
// The link drops unless silentReboot is set.
func (s *sim) restart() {
	s.reboots++
	s.queue = nil
	s.down = true
	if l := s.conn.Load(); l != nil && !s.silentReboot.Load() {
		l.c.Close()
	}
}

func (s *sim) contactFor(key []byte) []byte {
	if len(key) < 32 {
		return nil
	}
	return s.saved[string(key[:32])]
}

func (s *sim) handle(p []byte) {
	switch p[0] {
	case cmdDeviceQuery:
		n := 80
		if s.need(9) {
			n = 81
		}
		if s.need(10) {
			n = 82
		}
		v := make([]byte, n)
		v[0], v[1], v[2], v[3] = respDeviceInfo, s.version, 10, 4
		le.PutUint32(v[4:], s.blePIN) // stored BLE PIN: must never surface
		copy(v[20:], "Simulated MeshCore")
		copy(v[60:], "demo")
		if n > 80 && s.repeat {
			v[80] = 1
		}
		if n > 81 {
			v[81] = s.pathHash
		}
		s.send(v)
	case 1:
		v := make([]byte, 58)
		v[0], v[1], v[2], v[3] = 5, 1, byte(s.rf.Power), 22
		copy(v[4:], s.pub[:])
		le.PutUint32(v[36:40], uint32(s.position.LatE6))
		le.PutUint32(v[40:44], uint32(s.position.LonE6))
		v[44], v[45], v[46], v[47] = s.policy.MultiACK, s.policy.Location, s.policy.Telemetry, s.policy.ManualContacts
		le.PutUint32(v[48:], s.rf.FrequencyKHz)
		le.PutUint32(v[52:], s.rf.BandwidthHz)
		v[56], v[57] = s.rf.SF, s.rf.CR
		s.send(append(v, s.name...))
	case 5:
		v := []byte{9, 0, 0, 0, 0}
		le.PutUint32(v[1:], uint32(time.Now().Unix()+s.clockOffset))
		s.send(v)
	case 6:
		if len(p) != 5 {
			s.fail(6)
			return
		}
		s.clockOffset = int64(le.Uint32(p[1:])) - time.Now().Unix()
		s.ok()
	case cmdSendSelfAdvert:
		s.ok()
	case 8:
		if len(p) < 2 || len(p) > 32 {
			s.fail(6)
			return
		}
		s.name = string(p[1:])
		s.ok()
	case 38:
		if !s.need(4) { // first ships in companion-v1.5.0
			s.fail(1)
			return
		}
		s.otherParams(p)
	case cmdSetRadioParams:
		s.radioParams(p)
	case 12:
		if len(p) != 2 {
			s.fail(6)
			return
		}
		next := s.rf
		next.Power = int8(p[1])
		if _, e := rfCommand(s.rf, next, 22); e != nil {
			s.fail(6)
			return
		}
		s.rf = next
		s.ok()
	case 14:
		if len(p) != 9 {
			s.fail(6)
			return
		}
		v := AdvertPosition{int32(le.Uint32(p[1:5])), int32(le.Uint32(p[5:9]))}
		if !v.valid() {
			s.fail(6)
			return
		}
		s.position = v
		s.ok()
	case 4:
		v := []byte{2, 0, 0, 0, 0}
		le.PutUint32(v[1:], uint32(len(s.saved)))
		s.send(v)
		for _, c := range s.saved {
			s.send(c)
		}
		s.send([]byte{4, 0, 0, 0, 0})
		s.rxLog()
	case 9:
		if len(p) != 144 {
			s.fail(6)
			return
		}
		v := make([]byte, 148)
		copy(v, p)
		v[0] = respContact
		s.saved[string(v[1:33])] = v
		s.ok()
	case 15:
		if len(p) != 33 || s.saved[string(p[1:])] == nil {
			s.fail(2)
			return
		}
		delete(s.saved, string(p[1:]))
		s.ok()
	case 10:
		if len(s.queue) > 0 {
			v := s.queue[0]
			s.queue = s.queue[1:]
			s.send(v)
		} else {
			s.send([]byte{10})
		}
	case 2:
		s.text(p)
	case 3:
		s.ok()
		s.enqueue(append([]byte{17, 0xf8, 0, 0, 0, 1, 0, 1, 0, 0, 0}, "Demo channel reply"...))
	case 0x1f:
		if len(p) != 2 || p[1] >= 4 {
			s.fail(2)
			return
		}
		s.send(append([]byte{0x12, p[1]}, s.channels[p[1]][:]...))
	case 0x20:
		if len(p) != 50 || p[1] >= 4 {
			s.fail(2)
			return
		}
		copy(s.channels[p[1]][:], p[2:])
		s.ok()
	case cmdGetBattAndStorage:
		v := []byte{respBattAndStorage, 0x74, 0x0e}
		if s.need(6) {
			v = le.AppendUint32(v, 128)
			v = le.AppendUint32(v, 1024)
		}
		s.send(v)
	default:
		s.admin(p)
	}
}

// admin handles the commands added for local and remote administration.
func (s *sim) admin(p []byte) {
	switch {
	case p[0] == cmdSetTuningParams && len(p) >= 9:
		s.rxDelay, s.airtime = float32(le.Uint32(p[1:5]))/1000, float32(le.Uint32(p[5:9]))/1000
		s.ok()
	case p[0] == cmdGetTuningParams && s.need(7):
		v := le.AppendUint32([]byte{respTuningParams}, uint32(s.rxDelay*1000))
		s.send(le.AppendUint32(v, uint32(s.airtime*1000)))
	case p[0] == cmdSetAutoAddConfig && s.need(9) && len(p) >= 2:
		s.autoFlags = p[1]
		if len(p) >= 3 && s.need(10) {
			s.autoHops = min(p[2], 64)
		}
		s.ok()
	case p[0] == cmdGetAutoAddConfig && s.need(9):
		v := []byte{respAutoAddConfig, s.autoFlags}
		if s.need(10) {
			v = append(v, s.autoHops)
		}
		s.send(v)
	case p[0] == cmdGetCustomVars && s.need(5):
		parts := []string{}
		for _, v := range s.vars {
			parts = append(parts, v.Name+":"+v.Value)
		}
		s.send(append([]byte{respCustomVars}, strings.Join(parts, ",")...))
	case p[0] == cmdSetCustomVar && s.need(5) && len(p) >= 4:
		name, value, ok := strings.Cut(string(p[1:]), ":")
		for i := range s.vars {
			if ok && s.vars[i].Name == name {
				if _, e := strconv.Atoi(value); e != nil {
					break
				}
				if !s.ignoreSets.Load() {
					s.vars[i].Value = value
				}
				s.ok()
				return
			}
		}
		s.fail(6)
	case p[0] == cmdGetAllowedRepeatFq && s.need(9):
		v := []byte{respAllowedRepeatFreq}
		for _, f := range []uint32{433000, 433000, 869495, 869495, 918000, 918000} {
			v = le.AppendUint32(v, f)
		}
		s.send(v)
	case p[0] == cmdSetPathHashMode && s.need(10) && len(p) >= 3 && p[1] == 0:
		if p[2] >= 3 {
			s.fail(6)
			return
		}
		s.pathHash = p[2]
		s.ok()
	case p[0] == cmdGetStats && s.need(9) && len(p) >= 2:
		switch p[1] {
		case 0:
			v := []byte{respStats, 0, 0x74, 0x0e}
			v = le.AppendUint32(v, 3600)
			s.send(append(v, 0, 0, 2))
		case 1:
			v := []byte{respStats, 1, 0x88, 0xff, 0xb0, 0xf8}
			v = le.AppendUint32(v, 12)
			s.send(le.AppendUint32(v, 34))
		case 2:
			v := []byte{respStats, 2}
			for i := uint32(1); i <= 7; i++ {
				v = le.AppendUint32(v, i*10)
			}
			s.send(v)
		default:
			s.fail(6)
		}
	case p[0] == cmdGetContactByKey && len(p) >= 33:
		if c := s.contactFor(p[1:]); c != nil {
			s.send(c)
		} else {
			s.fail(2)
		}
	case p[0] == cmdGetAdvertPath && s.need(6) && len(p) >= 34:
		if c := s.contactFor(p[2:]); c != nil && c[35] != 255 {
			v := le.AppendUint32([]byte{respAdvertPath}, 1700000000)
			s.send(append(v, 1, 0xab))
		} else {
			s.fail(2)
		}
	case p[0] == cmdResetPath && len(p) >= 33:
		if c := s.contactFor(p[1:]); c != nil {
			c[35] = 255
			clear(c[36:100])
			s.ok()
		} else {
			s.fail(2)
		}
	case p[0] == cmdShareContact:
		if s.contactFor(p[1:]) != nil {
			s.ok()
		} else {
			s.fail(2)
		}
	case p[0] == cmdExportContact:
		if len(p) < 33 {
			s.send(append([]byte{respExportContact, 0x11}, s.pub[:]...))
		} else if c := s.contactFor(p[1:]); c != nil {
			s.send(append([]byte{respExportContact, 0x11}, c[1:33]...))
		} else {
			s.fail(2)
		}
	case p[0] == cmdSendLogin && len(p) >= 33:
		s.login(p)
	case p[0] == cmdSendStatusReq && len(p) >= 33:
		s.request(p[1:33], pushStatusResponse)
	case p[0] == cmdSendTelemetryReq && len(p) == 4 && s.need(5):
		// Self telemetry (MyMesh.cpp:1691-1710): voltage 4.12 V and MCU temperature 21.5 C.
		r := append([]byte{pushTelemetryResponse, 0}, s.pub[:6]...)
		s.send(append(r, 1, 116, 0x01, 0x9c, 1, 103, 0x00, 0xd7))
	case p[0] == cmdSendTelemetryReq && len(p) >= 36 && s.need(5):
		s.request(p[4:36], pushTelemetryResponse)
	case p[0] == cmdSendTracePath && len(p) > 10:
		s.trace(p)
	case p[0] == cmdLogout && len(p) >= 33:
		if n := s.nodes[string(p[1:33])]; n != nil {
			n.loggedIn, n.admin = false, false
		}
		s.ok()
	case p[0] == cmdHasConnection && len(p) >= 33:
		s.fail(2) // remotes reply keep-alive 0, so no connection is started (MyMesh.cpp:692-695)
	default:
		s.maintenance(p)
	}
}

func (s *sim) otherParams(p []byte) {
	n := 2
	if s.need(5) {
		n = 4
	}
	if s.need(7) {
		n = 5
	}
	if len(p) != n {
		s.fail(6)
		return
	}
	next := s.policy
	next.ManualContacts = p[1]
	if n >= 4 {
		next.Telemetry, next.Location = p[2], p[3]
	}
	if n == 5 {
		next.MultiACK = p[4]
	}
	if _, e := policyCommand(s.version, s.policy, next); e != nil {
		s.fail(6)
		return
	}
	s.policy = next
	s.ok()
	if s.policy.ManualContacts == 1 {
		s.send(s.pending)
	}
}

func (s *sim) radioParams(p []byte) {
	if len(p) != 11 && !(len(p) == 12 && s.need(9)) {
		s.fail(6)
		return
	}
	next := RFSettings{le.Uint32(p[1:5]), le.Uint32(p[5:9]), p[9], p[10], s.rf.Power}
	repeat := len(p) == 12 && p[11] != 0
	if repeat && !inRanges(next.FrequencyKHz, []FrequencyRange{{433000, 433000}, {869495, 869495}, {918000, 918000}}) {
		s.fail(6)
		return
	}
	if !next.modemEqual(s.rf) {
		if _, e := rfCommand(s.rf, next, 22); e != nil {
			s.fail(6)
			return
		}
	}
	s.rf, s.repeat = next, repeat
	s.ok()
}

func (s *sim) enqueue(f []byte) {
	if len(s.queue) < 16 {
		s.queue = append(s.queue, f)
	}
	s.send([]byte{0x83})
}

func (s *sim) sent(tag uint32) {
	v := le.AppendUint32([]byte{respSent, 0}, tag)
	s.send(le.AppendUint32(v, 200))
}

func (s *sim) text(p []byte) {
	if len(p) < 14 {
		s.fail(6)
		return
	}
	var c []byte
	for _, v := range s.saved {
		if bytes.Equal(v[1:7], p[7:13]) {
			c = v
		}
	}
	if c == nil {
		s.fail(2)
		return
	}
	if p[1] == txtTypeCLIData {
		s.sent(0)
		s.cli(c, string(p[13:]))
		return
	}
	s.ackTag++
	tag := s.ackTag
	confirm := le.AppendUint32(le.AppendUint32([]byte{0x82}, tag), 25)
	mode, fixed := s.behaviour[string(c[1:33])]
	if !fixed {
		mode = s.ackMode.Load()
	}
	switch mode {
	case simAckLate:
		s.sent(tag)
		late := le.AppendUint32(le.AppendUint32([]byte{0x82}, tag), uint32(lateAckDelay/time.Millisecond))
		time.AfterFunc(lateAckDelay, func() { s.send(late) }) // net.Pipe serializes whole-frame writes
	case simAckReply:
		s.sent(tag)
		s.send(confirm)
		r := append([]byte{16, 0x28, 0, 0}, c[1:7]...)
		r = append(r, 0xff, 0) // direct route, TXT_TYPE_PLAIN
		r = le.AppendUint32(r, uint32(time.Now().Unix()))
		s.enqueue(append(r, "Reply: "+string(p[13:])...))
	case simAckEarly:
		s.send(confirm)
		s.sent(tag)
	case simAckDuplicate:
		s.sent(tag)
		s.send(confirm)
		s.send(confirm)
	case simAckNone:
		s.sent(tag)
	case simAckUnknown:
		s.sent(tag)
		s.send(le.AppendUint32(le.AppendUint32([]byte{0x82}, tag+1000), 25))
	default:
		s.sent(tag)
		s.send(confirm)
	}
}

func (s *sim) login(p []byte) {
	n := s.nodes[string(p[1:33])]
	if s.contactFor(p[1:]) == nil {
		s.fail(2)
		return
	}
	v := le.AppendUint32([]byte{respSent, 1}, le.Uint32(p[1:5]))
	s.send(le.AppendUint32(v, 300))
	if n == nil || n.silent {
		return
	}
	pw := string(p[33:])
	prefix := p[1:7]
	readOnly := n.pw["ro"] != "" && pw == n.pw["ro"]
	if pw != n.pw["admin"] && pw != n.pw["guest"] && !readOnly {
		s.send(append([]byte{pushLoginFail, 0}, prefix...))
		return
	}
	n.loggedIn, n.admin = true, pw == n.pw["admin"]
	if n.legacy {
		s.send(append([]byte{pushLoginSuccess, 0}, prefix...))
		return
	}
	isAdmin, perms := byte(0), byte(0)
	switch {
	case n.admin:
		isAdmin, perms = 1, 3
	case readOnly:
		perms = 1
	case n.contact[33] == 3:
		perms = 2
	}
	r := append([]byte{pushLoginSuccess, isAdmin}, prefix...)
	r = le.AppendUint32(r, uint32(time.Now().Unix()))
	s.send(append(r, perms, n.level))
}

func (s *sim) request(key []byte, push byte) {
	c := s.contactFor(key)
	if c == nil {
		s.fail(2)
		return
	}
	s.reqTag++
	s.sent(s.reqTag)
	n := s.nodes[string(key[:32])]
	if (n == nil && c[33] != 1) || (n != nil && (n.silent || !n.loggedIn)) {
		return
	}
	r := append([]byte{push, 0}, key[:6]...)
	if push == pushTelemetryResponse {
		// ch1 voltage 4.12 V, ch1 temperature -2.5 C, ch2 GPS 45.1234,-122.5,10.5 m
		r = append(r, 1, 116, 0x01, 0x9c, 1, 103, 0xff, 0xe7, 2, 136, 0x06, 0xe2, 0xa2, 0xed, 0x4e, 0xd8, 0x00, 0x04, 0x1a)
		s.send(r)
		return
	}
	st := make([]byte, 56)
	le.PutUint16(st[0:], 4012)
	le.PutUint16(st[4:], uint16(0xff88)) // -120 dBm
	le.PutUint16(st[6:], uint16(0xffb0)) // -80 dBm
	le.PutUint32(st[20:], 86400)
	le.PutUint16(st[42:], uint16(0xffd8)) // SNR -10 dB (x4)
	le.PutUint32(st[48:], 77)
	le.PutUint32(st[52:], 3)
	if c[33] == 3 {
		st = st[:52]
	}
	s.send(append(r, st...))
}

// cli emulates the remote CLI for allowlisted commands (CommonCLI.cpp,
// CommonRadioPrefs.cpp) including the reflected "xx|" prefix.
func (s *sim) cli(c []byte, text string) {
	n := s.nodes[string(c[1:33])]
	if n == nil || n.silent || !n.admin {
		return // non-admin CLI data is ignored by the remote (simple_repeater/MyMesh.cpp:830)
	}
	prefix := ""
	if len(text) > 4 && text[2] == '|' {
		prefix, text = text[:3], text[3:]
	}
	reply := "Unknown command"
	switch {
	case text == "ver":
		reply = "v1.19.0 (Build: 3 Dec 2026)"
	case text == "board":
		reply = "Simulated board"
	case text == "clock":
		reply = "12:00 - 1/1/2026 UTC"
	case text == "power":
		reply = "batt:4012 mV usb:n/a solar_chg:n/a ext:no charger:no"
	case text == "neighbors":
		reply = "-none-"
	case text == "reboot" && !s.rebootAnswers.Load():
		// CommonCLI.cpp:196-197: board->reboot() before any reply is formed.
		// The node's logins are volatile; MeshBridge requires a new login.
		n.loggedIn, n.admin = false, false
		n.reboots++
		return
	case text == "clear stats": // CommonCLI.cpp:281-283
		reply = "(OK - stats reset)"
	case strings.HasPrefix(text, "password "):
		// CommonCLI.cpp:269-280: must differ from guest/ro; echoes the new password.
		v := text[9:]
		if v == n.pw["guest"] || (n.pw["ro"] != "" && v == n.pw["ro"]) {
			reply = "Error, must differ from guest and ro passwords"
		} else {
			if !s.ignoreSets.Load() {
				n.pw["admin"] = v
			}
			reply = "password now: " + v
		}
	case strings.HasPrefix(text, "get "):
		if v, ok := n.cli[text[4:]]; ok {
			reply = "> " + v
		} else {
			reply = "??: " + text[4:]
		}
	case strings.HasPrefix(text, "set "):
		k, v, _ := strings.Cut(text[4:], " ")
		reply = s.cliSet(n, k, v)
	}
	r := []byte{16, 0x20, 0, 0}
	r = append(r, c[1:7]...)
	r = append(r, 0xff, txtTypeCLIData)
	r = le.AppendUint32(r, uint32(time.Now().Unix()))
	s.enqueue(append(r, prefix+reply...))
}

// simFtoa approximates StrHelper::ftoa: a float32 printed with up to 7
// fraction digits, trailing zeros removed but one kept (TxtDataHelpers.cpp:56-135).
func simFtoa(f float64) string {
	v := strings.TrimRight(strconv.FormatFloat(float64(float32(f)), 'f', 7, 64), "0")
	if strings.HasSuffix(v, ".") {
		v += "0"
	}
	return v
}

func (s *sim) cliSet(n *simNode, k, v string) string {
	switch k {
	case "guest.password", "ro.password": // CommonCLI.cpp:492-511
		key := map[string]string{"guest.password": "guest", "ro.password": "ro"}[k]
		if v != "" && (v == n.pw["admin"] || (key == "guest" && v == n.pw["ro"]) || (key == "ro" && v == n.pw["guest"])) {
			return "Error, must differ from other passwords"
		}
		if !s.ignoreSets.Load() {
			n.pw[key] = v
		}
		return "OK"
	}
	if _, ok := n.cli[k]; !ok || k == "role" || k == "public.key" || k == "freq" || k == "dutycycle" {
		return "unknown config: " + k
	}
	switch k {
	case "radio": // CommonRadioPrefs.cpp:55-74, stored until reboot
		parts := strings.Split(v, ",")
		if len(parts) != 4 {
			return "Error, invalid radio params"
		}
		f, e1 := strconv.ParseFloat(parts[0], 32)
		bw, e2 := strconv.ParseFloat(parts[1], 32)
		sf, e3 := strconv.Atoi(parts[2])
		cr, e4 := strconv.Atoi(parts[3])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || f < 150 || f > 2500 || sf < 5 || sf > 12 || cr < 5 || cr > 8 || bw < 7 || bw > 500 {
			return "Error, invalid radio params"
		}
		bws := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(bw, 'f', 3, 64), "0"), ".")
		if !s.ignoreSets.Load() {
			n.cli["radio"] = fmt.Sprintf("%s,%s,%d,%d", simFtoa(f), bws, sf, cr)
			n.cli["freq"] = simFtoa(f)
		}
		return "OK - reboot to apply"
	case "tx": // CommonRadioPrefs.cpp:157-162: atoi into int8
		m, _ := strconv.Atoi(v)
		v = strconv.Itoa(int(int8(m)))
	case "lat", "lon": // CommonCLI.cpp:537-546: atof
		f, e := strconv.ParseFloat(v, 64)
		if e != nil {
			f = 0
		}
		v = simFtoa(f)
	case "advert.interval":
		m, e := strconv.Atoi(v)
		if e != nil || (m > 0 && m < 60) || m > 240 {
			return "Error: interval range is 60-240 minutes"
		}
		v = strconv.Itoa(m / 2 * 2)
	case "af", "rxdelay", "txdelay", "direct.txdelay":
		f, e := strconv.ParseFloat(v, 32)
		if e != nil {
			return "Error"
		}
		v = strconv.FormatFloat(float64(float32(f)), 'f', -1, 32)
		if !strings.Contains(v, ".") {
			v += ".0"
		}
	case "name":
		if strings.ContainsAny(v, `[]\:,?*`) {
			return "Error, bad chars"
		}
	}
	if !s.ignoreSets.Load() {
		n.cli[k] = v
	}
	if k == "repeat" {
		return "OK - repeat is now " + strings.ToUpper(v)
	}
	return "OK"
}

// maintenance handles CMD_REBOOT, CMD_FACTORY_RESET, the private key commands
// and CMD_SET_DEVICE_PIN as the pinned firmware does
// (examples/companion_radio/MyMesh.cpp:1503-1547, 1830-1843, 1956-1968).
func (s *sim) maintenance(p []byte) {
	switch {
	case p[0] == cmdReboot && len(p) >= 7 && string(p[1:7]) == "reboot":
		s.restart() // no reply
	case p[0] == cmdFactoryReset && s.need(7) && len(p) >= 6 && string(p[1:6]) == "reset":
		// From companion-v1.12.0 the interfaces are disabled before formatting,
		// so nothing is sent; earlier releases (codes 7-8 here) reply OK first.
		if s.failFormat.Load() && !s.need(9) {
			s.fail(5)
			return
		}
		s.factoryReset()
		if !s.need(9) {
			s.ok()
		}
		s.restart()
	case p[0] == cmdExportPrivateKey:
		if !s.keyBuild || s.prv == nil {
			s.send([]byte{respDisabled})
			return
		}
		s.send(append([]byte{respPrivateKey}, s.prv...))
	case p[0] == cmdImportPrivateKey && len(p) >= 65:
		if !s.keyBuild {
			s.send([]byte{respDisabled})
			return
		}
		pub := derivePublicKey(p[1:65])
		if s.need(9) && (pub[0] == 0 || pub[0] == 0xff) { // validatePrivateKey, companion-v1.12.0+
			s.fail(6)
			return
		}
		if s.failSave.Load() {
			s.fail(5)
			return
		}
		s.pub, s.prv = pub, append([]byte(nil), p[1:65]...)
		s.ok()
	case p[0] == cmdSetDevicePIN && len(p) >= 5:
		pin := le.Uint32(p[1:5])
		if s.need(5) && pin != 0 && (pin < 100000 || pin > 999999) { // range check from companion-v1.6.0
			s.fail(6)
			return
		}
		if !s.ignoreSets.Load() {
			s.blePIN = pin
		}
		s.ok()
	default:
		s.fail(1) // ERR_CODE_UNSUPPORTED_CMD (2050-2052), including a missing reboot/reset magic
	}
}

// factoryReset models DataStore::formatFileSystem and the next boot: a new
// random identity (MyMesh.cpp:935-943) named by its first four key bytes in
// upper-case hex (945-953), default settings, no saved contacts, and only the
// public channel (991).
func (s *sim) factoryReset() {
	s.pub, s.prv = simIdentity(nil)
	s.name = strings.ToUpper(fmt.Sprintf("%x", s.pub[:4]))
	s.position, s.policy, s.repeat, s.pathHash = AdvertPosition{}, DevicePolicy{}, false, 0
	s.rf = RFSettings{910525, 62500, 7, 5, 20}
	s.rxDelay, s.airtime, s.autoFlags, s.autoHops = 0, 1, 0, 0
	s.vars = []CustomVar{{"gps", "0"}, {"gps_interval", "0"}}
	s.saved = map[string][]byte{}
	s.channels = [4][48]byte{}
	copy(s.channels[0][:32], "Public")
	copy(s.channels[0][32:], bytes.Repeat([]byte{0x11}, 16))
	s.blePIN = 0
}

// simIdentity returns an Ed25519 identity in the firmware's form (public key,
// expanded private key) from seed, or from a random seed when seed is nil,
// avoiding the reserved 0x00/0xFF public key prefixes.
func simIdentity(seed []byte) ([32]byte, []byte) {
	for {
		s := seed
		if s == nil {
			s = make([]byte, ed25519.SeedSize)
			if _, e := rand.Read(s); e != nil {
				panic(e)
			}
		}
		h := sha512.Sum512(s)
		h[0] &= 248
		h[31] &= 63
		h[31] |= 64
		var pub [32]byte
		copy(pub[:], ed25519.NewKeyFromSeed(s).Public().(ed25519.PublicKey))
		if (pub[0] != 0 && pub[0] != 0xff) || seed != nil {
			return pub, h[:]
		}
	}
}

// SimulatedDevice is a synthetic companion whose stored state survives
// reconnects, for testing reboot, factory reset and identity key operations.
// Unlike Simulate it has a real Ed25519 identity and is built with private key
// export and import enabled. Synthetic only: not a firmware substitute.
type SimulatedDevice struct{ s *sim }

// simDeviceSeed gives the default SimulatedDevice a fixed, valid identity.
var simDeviceSeed = bytes.Repeat([]byte{0x5a}, 32)

// NewSimulatedDevice creates a device reporting the pinned FIRMWARE_VER_CODE;
// remoteNodes adds the remote nodes of SimulateWithRemoteNodes.
func NewSimulatedDevice(remoteNodes bool) *SimulatedDevice {
	s, l := newSimWith(pinnedVersion, remoteNodes, false)
	l.Close()
	s.mu.Lock()
	s.pub, s.prv = simIdentity(simDeviceSeed)
	s.keyBuild = true
	s.mu.Unlock()
	return &SimulatedDevice{s}
}

// Connect opens a new host connection; a previous one is closed first.
func (d *SimulatedDevice) Connect() io.ReadWriteCloser { return d.s.connect() }

// Identity is the public key the device currently reports.
func (d *SimulatedDevice) Identity() string {
	d.s.mu.Lock()
	defer d.s.mu.Unlock()
	return fmt.Sprintf("%x", d.s.pub)
}

// Commands returns the command code of every frame received so far.
func (d *SimulatedDevice) Commands() []byte {
	d.s.mu.Lock()
	defer d.s.mu.Unlock()
	return append([]byte(nil), d.s.log...)
}

// ClearCommands empties the command log.
func (d *SimulatedDevice) ClearCommands() {
	d.s.mu.Lock()
	defer d.s.mu.Unlock()
	d.s.log = nil
}

// Reboots counts restarts (reboot and factory reset).
func (d *SimulatedDevice) Reboots() int {
	d.s.mu.Lock()
	defer d.s.mu.Unlock()
	return d.s.reboots
}

// SetSilentReboot keeps the link open but silent after a restart, like a
// USB-UART bridge, instead of dropping it.
func (d *SimulatedDevice) SetSilentReboot(v bool) { d.s.silentReboot.Store(v) }
