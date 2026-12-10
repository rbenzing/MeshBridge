package meshcore

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Remote administration of repeaters, room servers and sensors through the
// companion. Requests are relayed by the companion (CMD_SEND_LOGIN 26,
// CMD_SEND_STATUS_REQ 27, CMD_SEND_TELEMETRY_REQ 39, CMD_SEND_TXT_MSG 2 with
// TXT_TYPE_CLI_DATA) and answered by pushes 0x85-0x87/0x8B or a queued CLI_DATA
// message. The firmware keeps one pending request and clears the others when a
// new one is sent (MyMesh.h:174-176), matching MeshBridge's single worker.

const (
	maxRemoteSessions = 16
	maxPasswordBytes  = 15 // sendLogin truncates longer passwords (BaseChatMesh.cpp:629,633)
	maxCLIText        = 156
	remoteOpWait      = 150 * time.Second
)

// The reply wait is 1.5x the firmware's estimate plus a margin, within
// [floor, ceil]. Tests shorten the floor and margin.
var (
	remoteTimeoutFloor  = 6 * time.Second
	remoteTimeoutMargin = 4 * time.Second
)

const remoteTimeoutCeil = 40 * time.Second

// remoteTimeout derives a reply deadline from RESP_CODE_SENT's estimate (ms).
func remoteTimeout(estMillis uint32) time.Duration {
	d := 3*time.Duration(estMillis)*time.Millisecond/2 + remoteTimeoutMargin
	if d < remoteTimeoutFloor {
		return remoteTimeoutFloor
	}
	if d > remoteTimeoutCeil {
		return remoteTimeoutCeil
	}
	return d
}

// Contact advertisement types (src/helpers/AdvertDataHelpers.h:7-11).
const (
	RoleChat     = "chat"
	RoleRepeater = "repeater"
	RoleRoom     = "room"
	RoleSensor   = "sensor"
	RoleUnknown  = "unknown"
)

func roleName(t byte) string {
	switch t {
	case 1:
		return RoleChat
	case 2:
		return RoleRepeater
	case 3:
		return RoleRoom
	case 4:
		return RoleSensor
	}
	return RoleUnknown
}

// Remote firmware levels audited at the pin (FIRMWARE_VER_LEVEL:
// simple_repeater/MyMesh.cpp:54 = 2, simple_room_server/MyMesh.cpp:15 = 1).
var knownRemoteLevel = map[string]byte{RoleRepeater: 2, RoleRoom: 1}

// RemoteSession is the result of a successful login during this connection.
// It is held in memory only and discarded on logout or disconnect.
type RemoteSession struct {
	Key           string  `json:"key"`
	Name          string  `json:"name"`
	Role          string  `json:"role"`
	Admin         bool    `json:"admin"`
	AccessLevel   string  `json:"accessLevel"` // guest, read-only, read-write, admin or unknown (legacy reply)
	Permissions   *byte   `json:"permissions,omitempty"`
	FirmwareLevel *byte   `json:"firmwareLevel,omitempty"`
	ServerTime    *uint32 `json:"serverTime,omitempty"`
	Legacy        bool    `json:"legacy"`
	LoggedInAt    int64   `json:"loggedInAt"`
}

// RemoteCapabilities is the role/version gate for one contact.
type RemoteCapabilities struct {
	Key       string         `json:"key"`
	Role      string         `json:"role"`
	Login     bool           `json:"login"`
	Status    bool           `json:"status"`
	Telemetry bool           `json:"telemetry"`
	CLI       bool           `json:"cli"`
	Logout    bool           `json:"logout"`
	Reason    string         `json:"reason,omitempty"`
	Session   *RemoteSession `json:"session,omitempty"`
}

func remoteCapabilities(caps Capabilities, role string, s *RemoteSession) RemoteCapabilities {
	r := RemoteCapabilities{Role: role, Session: s}
	switch {
	case !caps.Known:
		r.Reason = "companion protocol version not validated"
		return r
	case role == RoleUnknown:
		r.Reason = "unknown advertised node type"
		return r
	case role == RoleChat:
		r.Telemetry = caps.RemoteTelemetry
		r.Reason = "chat nodes do not accept administration logins"
		return r
	}
	r.Login = caps.RemoteLogin
	if s == nil {
		r.Reason = "login required"
		return r
	}
	r.Logout = true
	r.Telemetry = caps.RemoteTelemetry
	switch role {
	case RoleRepeater:
		r.Status = caps.RemoteStatus
	case RoleRoom:
		// ServerStats gained noise_floor in room-server-v1.9.0, the first release
		// reporting FIRMWARE_VER_LEVEL; older layouts are not decoded.
		r.Status = caps.RemoteStatus && s.FirmwareLevel != nil
	case RoleSensor:
		r.Reason = "sensor status and CLI were not audited at the pin"
	}
	if role == RoleRepeater || role == RoleRoom {
		switch {
		case s.Legacy || s.FirmwareLevel == nil:
			r.Reason = "legacy login reply; remote CLI disabled"
		case *s.FirmwareLevel > knownRemoteLevel[role]:
			r.Reason = "remote firmware level newer than the pin; remote CLI disabled"
		case !s.Admin:
			r.Reason = "remote CLI requires an admin login"
		default:
			r.CLI = caps.RemoteCLI
		}
	}
	return r
}

// RemoteCapabilities reports what may be attempted for a saved contact,
// from the synchronized snapshot (no radio traffic).
func (c *Client) RemoteCapabilities(key string) (RemoteCapabilities, error) {
	if _, e := decodeKey(key); e != nil {
		return RemoteCapabilities{}, e
	}
	snap := c.Snapshot()
	c.mu.Lock()
	var sess *RemoteSession
	if s, ok := c.remote[key]; ok {
		sess = &s
	}
	c.mu.Unlock()
	for _, v := range snap.Contacts {
		if v.Key == key {
			out := remoteCapabilities(CapabilitiesFor(snap.Device.Version), roleName(v.Role), sess)
			out.Key = key
			return out, nil
		}
	}
	return RemoteCapabilities{}, errors.New("contact not saved on radio")
}

// RemoteSessions lists the remote logins held by this connection.
func (c *Client) RemoteSessions() []RemoteSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]RemoteSession, 0, len(c.remote))
	for _, s := range c.remote {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// RemoteLoginRequest carries a password in memory only. It is never logged,
// persisted, returned or included in errors; String and MarshalJSON redact it.
type RemoteLoginRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Password string `json:"password"`
	Confirm  bool   `json:"confirm"`
}

func (r RemoteLoginRequest) String() string {
	return fmt.Sprintf("{Identity:%s Key:%s Password:[redacted] Confirm:%t}", r.Identity, r.Key, r.Confirm)
}
func (r RemoteLoginRequest) GoString() string { return r.String() }
func (r RemoteLoginRequest) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Identity string `json:"identity"`
		Key      string `json:"key"`
		Confirm  bool   `json:"confirm"`
	}{r.Identity, r.Key, r.Confirm})
}

// RemoteRequest identifies the radio and the remote contact for an operation.
type RemoteRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
}

// remoteWait is the single outstanding remote request (worker-owned).
type remoteWait struct {
	codes  []byte
	prefix []byte
	nonce  string
	frame  []byte
	text   string
	done   bool
}

func (c *Client) offerRemote(p []byte) {
	w := c.wait
	if w == nil || w.done || len(p) < 8 || bytes.IndexByte(w.codes, p[0]) < 0 || !bytes.Equal(p[2:8], w.prefix) {
		return // late, unrelated or uncorrelated: never attributed
	}
	w.frame = append([]byte(nil), p...)
	w.done = true
}
func (c *Client) offerCLI(m Message) {
	w := c.wait
	if w == nil || w.done || w.nonce == "" || m.Peer != hex.EncodeToString(w.prefix) || !strings.HasPrefix(m.Text, w.nonce) {
		return // dropped: not chat, and not the outstanding request
	}
	w.text = m.Text[len(w.nonce):]
	w.done = true
}

// awaitRemote waits for the outstanding request, servicing pushes and, for
// CLI requests, the message queue. A timeout is not fatal: the companion
// remains consistent and a late reply is discarded by correlation.
func (c *Client) awaitRemote(timeout time.Duration, cli bool) (error, bool) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	for !c.wait.done {
		select {
		case <-c.stop:
			return errClosed, true
		case e := <-c.readErr:
			return e, true
		case <-t.C:
			return errors.New("no response from remote node before timeout"), false
		case <-poll.C:
			if cli {
				if e := c.drain(); e != nil {
					return e, true
				}
			}
		case p := <-c.frames:
			if p[0] < 0x80 {
				return errors.New("unsolicited response; reconnect"), true
			}
			c.push(p)
			if cli && p[0] == 0x83 {
				if e := c.drain(); e != nil {
					return e, true
				}
			}
		}
	}
	return nil, false
}

// remoteTarget freshly validates the radio identity and the contact's
// advertised role, which is reread rather than taken from the snapshot.
func (c *Client) remoteTarget(r RemoteRequest) ([]byte, Contact, Capabilities, error, bool) {
	caps := c.Capabilities()
	if !caps.Known {
		return nil, Contact{}, caps, errors.New("remote administration not validated for this protocol version"), false
	}
	k, e := decodeKey(r.Key)
	if e != nil {
		return nil, Contact{}, caps, e, false
	}
	s, e, fatal := c.verifyIdentity(r.Identity)
	if e != nil {
		return nil, Contact{}, caps, e, fatal
	}
	if s.Key == r.Key {
		return nil, Contact{}, caps, errors.New("remote target is this radio"), false
	}
	v, found, e := c.readContact(k)
	if e != nil {
		return nil, Contact{}, caps, e, true
	}
	if !found {
		return nil, Contact{}, caps, errors.New("contact not saved on radio"), false
	}
	return k, v, caps, nil, false
}

// sendRemote writes a relayed request, checks RESP_CODE_SENT and waits for the
// correlated reply registered in w.
func (c *Client) sendRemote(cmd []byte, w *remoteWait, tag []byte, cli bool) (error, bool) {
	c.wait = w
	defer func() { c.wait = nil }()
	reply, e := c.exchange(cmd, respSent, respErr)
	if e != nil {
		return e, true
	}
	if reply[0] == respErr {
		return rejected("remote request", reply), false
	}
	if len(reply) < 10 {
		return errors.New("short sent response; reconnect"), true
	}
	if tag != nil && !bytes.Equal(reply[2:6], tag) {
		return errors.New("sent response for a different request; reconnect"), true
	}
	return c.awaitRemote(remoteTimeout(le.Uint32(reply[6:10])), cli)
}

func (c *Client) session(key string) (RemoteSession, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.remote[key]
	return s, ok
}

// decodeLogin parses PUSH_CODE_LOGIN_SUCCESS/FAIL (MyMesh.cpp:681-710).
func decodeLogin(p []byte) (RemoteSession, error) {
	if len(p) < 8 {
		return RemoteSession{}, errors.New("short login response")
	}
	switch {
	case p[0] == pushLoginFail:
		return RemoteSession{}, errors.New("remote node rejected the login")
	case p[0] == pushLoginSuccess && len(p) == 8:
		return RemoteSession{Legacy: true, AccessLevel: "unknown"}, nil
	case p[0] == pushLoginSuccess && len(p) >= 14:
		perms, level, ts := p[12], p[13], le.Uint32(p[8:12])
		access := [...]string{"guest", "read-only", "read-write", "admin"}[perms&3] // ClientACL.h:7-11
		return RemoteSession{Admin: p[1] == 1, AccessLevel: access, Permissions: &perms, FirmwareLevel: &level, ServerTime: &ts}, nil
	}
	return RemoteSession{}, errors.New("unrecognized login response")
}

// RemoteLogin logs in to a repeater, room server or sensor.
func (c *Client) RemoteLogin(r RemoteLoginRequest) (RemoteSession, error) {
	pw := []byte(r.Password)
	return runOp(c, remoteOpWait, func() (RemoteSession, error, bool) {
		defer clear(pw) // the request string itself is immutable; see docs/MESHCORE-COMMANDS.md
		if !r.Confirm || len(pw) > maxPasswordBytes || !utf8.Valid(pw) || bytes.IndexByte(pw, 0) >= 0 {
			return RemoteSession{}, errors.New("unconfirmed login or invalid password (0-15 UTF-8 bytes)"), false
		}
		k, v, caps, e, fatal := c.remoteTarget(RemoteRequest{r.Identity, r.Key})
		if e != nil {
			return RemoteSession{}, e, fatal
		}
		if !remoteCapabilities(caps, roleName(v.Role), nil).Login {
			return RemoteSession{}, errors.New("login not supported for this node type or protocol version"), false
		}
		cmd := append(append([]byte{cmdSendLogin}, k...), pw...)
		defer clear(cmd)
		w := &remoteWait{codes: []byte{pushLoginSuccess, pushLoginFail}, prefix: k[:6]}
		if e, fatal := c.sendRemote(cmd, w, k[:4], false); e != nil {
			return RemoteSession{}, e, fatal
		}
		s, e := decodeLogin(w.frame)
		if e != nil {
			return RemoteSession{}, e, false
		}
		s.Key, s.Name, s.Role, s.LoggedInAt = v.Key, v.Name, roleName(v.Role), time.Now().Unix()
		c.mu.Lock()
		if _, ok := c.remote[s.Key]; !ok && len(c.remote) >= maxRemoteSessions {
			oldest := ""
			for k, x := range c.remote {
				if oldest == "" || x.LoggedInAt < c.remote[oldest].LoggedInAt {
					oldest = k
				}
			}
			delete(c.remote, oldest)
		}
		c.remote[s.Key] = s
		c.mu.Unlock()
		return s, nil, false
	})
}

// RemoteLogout ends the companion's connection to the node (CMD_LOGOUT,
// MyMesh.cpp:1739-1742), verifies with CMD_HAS_CONNECTION (1732-1738) that no
// keep-alive connection remains, and discards the local session. The remote
// node's ACL entry is unaffected; that is firmware behaviour.
func (c *Client) RemoteLogout(r RemoteRequest) error {
	_, err := runOp(c, localOpWait, func() (struct{}, error, bool) {
		k, _, _, e, fatal := c.remoteTarget(r)
		if e != nil {
			return struct{}{}, e, fatal
		}
		if _, ok := c.session(r.Key); !ok {
			return struct{}{}, errors.New("not logged in to this node"), false
		}
		reply, e := c.exchange(append([]byte{cmdLogout}, k...), respOK, respErr)
		if e != nil {
			return struct{}{}, e, true
		}
		if reply[0] != respOK {
			return struct{}{}, rejected("logout", reply), false
		}
		c.mu.Lock()
		delete(c.remote, r.Key)
		c.mu.Unlock()
		reply, e = c.exchange(append([]byte{cmdHasConnection}, k...), respOK, respErr)
		if e != nil {
			return struct{}{}, e, true
		}
		if reply[0] == respOK {
			return struct{}{}, errors.New("logout not confirmed: companion still reports a connection"), false
		}
		return struct{}{}, nil, false
	})
	return err
}

// RemoteStatus is REQ_TYPE_GET_STATUS: RepeaterStats (simple_repeater/MyMesh.h:45-61)
// or ServerStats (simple_room_server/MyMesh.cpp:26-41), little-endian structs.
type RemoteStatus struct {
	Role          string  `json:"role"`
	BatteryMV     uint16  `json:"batteryMV"`
	TxQueueLen    uint16  `json:"txQueueLen"`
	NoiseFloor    int16   `json:"noiseFloor"`
	LastRSSI      int16   `json:"lastRssi"`
	PacketsRecv   uint32  `json:"packetsRecv"`
	PacketsSent   uint32  `json:"packetsSent"`
	AirTimeSecs   uint32  `json:"airTimeSecs"`
	UptimeSecs    uint32  `json:"uptimeSecs"`
	SentFlood     uint32  `json:"sentFlood"`
	SentDirect    uint32  `json:"sentDirect"`
	RecvFlood     uint32  `json:"recvFlood"`
	RecvDirect    uint32  `json:"recvDirect"`
	ErrEvents     uint16  `json:"errEvents"`
	LastSNR       float64 `json:"lastSnr"`
	DirectDups    uint16  `json:"directDups"`
	FloodDups     uint16  `json:"floodDups"`
	RxAirTimeSecs *uint32 `json:"rxAirTimeSecs,omitempty"`
	RecvErrors    *uint32 `json:"recvErrors,omitempty"`
	Posted        *uint16 `json:"posted,omitempty"`
	PostPushes    *uint16 `json:"postPushes,omitempty"`
}

// decodeStatus decodes the stats following PUSH_CODE_STATUS_RESPONSE's
// 8-byte header (MyMesh.cpp:716-725). Repeater layouts shorter than 52 bytes
// predate repeater-v1.8.0 and are ambiguous (offset 4 was curr_free_queue_len
// before v1.7.0), so they are refused rather than guessed.
func decodeStatus(role string, d []byte) (RemoteStatus, error) {
	min := map[string]int{RoleRepeater: 52, RoleRoom: 52}[role]
	if min == 0 {
		return RemoteStatus{}, errors.New("status not supported for this node type")
	}
	if len(d) < min {
		return RemoteStatus{}, fmt.Errorf("unsupported %s status layout (%d bytes)", role, len(d))
	}
	u16 := func(i int) uint16 { return le.Uint16(d[i:]) }
	u32 := func(i int) uint32 { return le.Uint32(d[i:]) }
	s := RemoteStatus{Role: role, BatteryMV: u16(0), TxQueueLen: u16(2), NoiseFloor: int16(u16(4)), LastRSSI: int16(u16(6)),
		PacketsRecv: u32(8), PacketsSent: u32(12), AirTimeSecs: u32(16), UptimeSecs: u32(20), SentFlood: u32(24), SentDirect: u32(28),
		RecvFlood: u32(32), RecvDirect: u32(36), ErrEvents: u16(40), LastSNR: float64(int16(u16(42))) / 4, DirectDups: u16(44), FloodDups: u16(46)}
	if role == RoleRoom {
		p, q := u16(48), u16(50)
		s.Posted, s.PostPushes = &p, &q
		return s, nil
	}
	rx := u32(48)
	s.RxAirTimeSecs = &rx
	if len(d) >= 56 {
		n := u32(52)
		s.RecvErrors = &n
	}
	return s, nil
}

// RemoteStatus requests and decodes a logged-in repeater or room server's status.
func (c *Client) RemoteStatus(r RemoteRequest) (RemoteStatus, error) {
	return runOp(c, remoteOpWait, func() (RemoteStatus, error, bool) {
		k, v, caps, e, fatal := c.remoteTarget(r)
		if e != nil {
			return RemoteStatus{}, e, fatal
		}
		s, ok := c.session(r.Key)
		role := roleName(v.Role)
		if !ok || s.Role != role {
			return RemoteStatus{}, errors.New("login to this node first"), false
		}
		if !remoteCapabilities(caps, role, &s).Status {
			return RemoteStatus{}, errors.New("status not supported for this node, role or version"), false
		}
		w := &remoteWait{codes: []byte{pushStatusResponse}, prefix: k[:6]}
		if e, fatal := c.sendRemote(append([]byte{cmdSendStatusReq}, k...), w, nil, false); e != nil {
			return RemoteStatus{}, e, fatal
		}
		st, e := decodeStatus(role, w.frame[8:])
		return st, e, false
	})
}

// RemoteTelemetry requests Cayenne LPP telemetry. Chat nodes answer without a
// login (MyMesh.cpp:626-675); other roles require a session.
func (c *Client) RemoteTelemetry(r RemoteRequest) (Telemetry, error) {
	return runOp(c, remoteOpWait, func() (Telemetry, error, bool) {
		k, v, caps, e, fatal := c.remoteTarget(r)
		if e != nil {
			return Telemetry{}, e, fatal
		}
		role := roleName(v.Role)
		var sp *RemoteSession
		if s, ok := c.session(r.Key); ok && s.Role == role {
			sp = &s
		}
		if !remoteCapabilities(caps, role, sp).Telemetry {
			return Telemetry{}, errors.New("telemetry unavailable: login first or unsupported role/version"), false
		}
		// [39, reserved x3, public key] (MyMesh.cpp:1671-1690).
		cmd := append([]byte{cmdSendTelemetryReq, 0, 0, 0}, k...)
		w := &remoteWait{codes: []byte{pushTelemetryResponse}, prefix: k[:6]}
		if e, fatal := c.sendRemote(cmd, w, nil, false); e != nil {
			return Telemetry{}, e, fatal
		}
		return decodeTelemetry(w.frame[8:]), nil, false
	})
}

// ---- Remote CLI allowlist ----

// RemoteSettingSpec describes one allowlisted CLI setting or query, with the
// pinned source lines that define its syntax. Nothing outside this list is sent.
type RemoteSettingSpec struct {
	Name     string   `json:"name"`
	Roles    []string `json:"roles"`
	Writable bool     `json:"writable"`
	Kind     string   `json:"kind"` // query, text, enum, onoff, int, decimal
	Options  []string `json:"options,omitempty"`
	Min      float64  `json:"min,omitempty"`
	Max      float64  `json:"max,omitempty"`
	Step     float64  `json:"step,omitempty"`
	Zero     bool     `json:"zeroAllowed,omitempty"`
	Source   string   `json:"source"`
	get      string
}

var both = []string{RoleRepeater, RoleRoom}

var remoteSpecs = []RemoteSettingSpec{
	{Name: "name", Roles: both, Writable: true, Kind: "text", Max: 31, Source: "CommonCLI.cpp:525-532,729-730"},
	{Name: "advert.interval", Roles: both, Writable: true, Kind: "int", Min: 60, Max: 240, Step: 2, Zero: true, Source: "CommonCLI.cpp:466-475,704-705"},
	{Name: "flood.advert.interval", Roles: both, Writable: true, Kind: "int", Min: 3, Max: 168, Step: 1, Zero: true, Source: "CommonCLI.cpp:456-465,702-703"},
	{Name: "advert.loc", Roles: both, Writable: true, Kind: "enum", Options: []string{"none", "share", "prefs"}, Source: "CommonCLI.cpp:476-491,706-719"},
	{Name: "repeat", Roles: []string{RoleRepeater}, Writable: true, Kind: "onoff", Source: "CommonCLI.cpp:533-536,731-732"},
	{Name: "allow.read.only", Roles: []string{RoleRoom}, Writable: true, Kind: "onoff", Source: "CommonCLI.cpp:452-455,700-701"},
	{Name: "flood.max", Roles: both, Writable: true, Kind: "int", Min: 0, Max: 64, Step: 1, Source: "CommonCLI.cpp:565-573,741-742"},
	{Name: "flood.max.advert", Roles: both, Writable: true, Kind: "int", Min: 0, Max: 64, Step: 1, Source: "CommonCLI.cpp:556-564,737-738"},
	{Name: "flood.max.unscoped", Roles: both, Writable: true, Kind: "int", Min: 0, Max: 64, Step: 1, Source: "CommonCLI.cpp:547-555,739-740"},
	{Name: "owner.info", Roles: both, Writable: true, Kind: "text", Max: 119, Source: "CommonCLI.cpp:574-583,743-752"},
	{Name: "loop.detect", Roles: both, Writable: true, Kind: "enum", Options: []string{"off", "minimal", "moderate", "strict"}, Source: "CommonCLI.cpp:584-603,753-762"},
	{Name: "af", Roles: both, Writable: true, Kind: "decimal", Min: 0, Max: 9, Source: "CommonRadioPrefs.cpp:81-95"},
	{Name: "rxdelay", Roles: both, Writable: true, Kind: "decimal", Min: 0, Max: 20, Source: "CommonRadioPrefs.cpp:164-177"},
	{Name: "txdelay", Roles: both, Writable: true, Kind: "decimal", Min: 0, Max: 2, Source: "CommonRadioPrefs.cpp:217-230"},
	{Name: "direct.txdelay", Roles: both, Writable: true, Kind: "decimal", Min: 0, Max: 2, Source: "CommonRadioPrefs.cpp:232-245"},
	{Name: "agc.reset.interval", Roles: both, Writable: true, Kind: "int", Min: 0, Max: 1020, Step: 4, Source: "CommonRadioPrefs.cpp:179-189"},
	{Name: "path.hash.mode", Roles: both, Writable: true, Kind: "int", Min: 0, Max: 2, Step: 1, Source: "CommonRadioPrefs.cpp:191-205"},
	{Name: "cad", Roles: both, Writable: true, Kind: "onoff", Source: "CommonRadioPrefs.cpp:128-136"},
	{Name: "role", Roles: both, Kind: "query", Source: "CommonCLI.cpp:766-767"},
	{Name: "public.key", Roles: both, Kind: "query", Source: "CommonCLI.cpp:763-765"},
	{Name: "radio", Roles: both, Kind: "query", Source: "CommonRadioPrefs.cpp:48-54"},
	{Name: "freq", Roles: both, Kind: "query", Source: "CommonRadioPrefs.cpp:76-79"},
	{Name: "tx", Roles: both, Kind: "query", Source: "CommonRadioPrefs.cpp:153-156"},
	{Name: "dutycycle", Roles: both, Kind: "query", Source: "CommonRadioPrefs.cpp:97-103"},
	{Name: "ver", Roles: both, Kind: "query", Source: "CommonCLI.cpp:291-292", get: "ver"},
	{Name: "board", Roles: both, Kind: "query", Source: "CommonCLI.cpp:293-294", get: "board"},
	{Name: "clock", Roles: both, Kind: "query", Source: "CommonCLI.cpp:225-228", get: "clock"},
	{Name: "power", Roles: both, Kind: "query", Source: "CommonCLI.cpp:295-307", get: "power"},
	{Name: "neighbors", Roles: []string{RoleRepeater}, Kind: "query", Source: "CommonCLI.cpp:241-242", get: "neighbors"},
}

// RemoteSettings returns the allowlist (copies) for user interfaces.
func RemoteSettings() []RemoteSettingSpec {
	out := make([]RemoteSettingSpec, len(remoteSpecs))
	copy(out, remoteSpecs)
	return out
}
func remoteSpec(name, role string) (RemoteSettingSpec, bool) {
	for _, s := range remoteSpecs {
		if s.Name == name {
			for _, r := range s.Roles {
				if r == role {
					return s, true
				}
			}
		}
	}
	return RemoteSettingSpec{}, false
}

// getCommand is the CLI text that reads a setting; "get X" replies "> value".
func (s RemoteSettingSpec) getCommand() string {
	if s.get != "" {
		return s.get
	}
	return "get " + s.Name
}

// validValue checks a desired value and returns its canonical form.
func (s RemoteSettingSpec) validValue(v string) (string, error) {
	bad := fmt.Errorf("invalid value for %s", s.Name)
	switch s.Kind {
	case "text":
		if v == "" || len(v) > int(s.Max) || !utf8.ValidString(v) || strings.TrimSpace(v) != v {
			return "", bad
		}
		for _, r := range v {
			// Control characters break the line protocol; the name excludes the
			// characters rejected by isValidName (CommonCLI.cpp:22-28).
			if r < 0x20 || r == 0x7f || (s.Name == "name" && strings.ContainsRune(`[]\:,?*`, r)) {
				return "", bad
			}
		}
		return v, nil
	case "enum":
		for _, o := range s.Options {
			if v == o {
				return v, nil
			}
		}
		return "", bad
	case "onoff":
		if v != "on" && v != "off" {
			return "", bad
		}
		return v, nil
	case "int":
		n, ok := parseInt(v)
		if !ok || (!(s.Zero && n == 0) && (float64(n) < s.Min || float64(n) > s.Max || n%int(s.Step) != 0)) {
			return "", bad
		}
		return fmt.Sprint(n), nil
	case "decimal":
		f, ok := parseDecimal(v)
		if !ok || f < s.Min || f > s.Max {
			return "", bad
		}
		return v, nil
	}
	return "", errors.New("setting is read-only")
}

func parseInt(v string) (int, bool) {
	if v == "" || len(v) > 5 || strings.TrimLeft(v, "0123456789") != "" {
		return 0, false
	}
	n := 0
	for _, r := range v {
		n = n*10 + int(r-'0')
	}
	return n, true
}

// parseDecimal accepts up to two integer and three fraction digits.
func parseDecimal(v string) (float64, bool) {
	whole, frac, dot := strings.Cut(v, ".")
	if whole == "" || len(whole) > 2 || (dot && (frac == "" || len(frac) > 3)) {
		return 0, false
	}
	w, ok := parseInt(whole)
	if !ok {
		return 0, false
	}
	f := float64(w)
	if dot {
		n, ok := parseInt(frac)
		if !ok {
			return 0, false
		}
		scale := 1.0
		for range frac {
			scale *= 10
		}
		f += float64(n) / scale
	}
	return f, true
}

// sameValue compares a canonical desired value to a readback.
func (s RemoteSettingSpec) sameValue(want, got string) bool {
	if s.Kind == "decimal" {
		a, ok1 := parseDecimal(want)
		b, ok2 := parseFirmwareFloat(got)
		return ok1 && ok2 && a-b < 0.0005 && b-a < 0.0005
	}
	return want == got
}

// parseFirmwareFloat parses StrHelper::ftoa output (digits, optional sign and point).
func parseFirmwareFloat(v string) (float64, bool) {
	neg := strings.HasPrefix(v, "-")
	v = strings.TrimPrefix(v, "-")
	whole, frac, _ := strings.Cut(v, ".")
	w, ok := parseInt(whole)
	if !ok {
		return 0, false
	}
	f := float64(w)
	if frac != "" {
		if len(frac) > 9 || strings.TrimLeft(frac, "0123456789") != "" {
			return 0, false
		}
		scale := 1.0
		n := 0.0
		for _, r := range frac {
			n = n*10 + float64(r-'0')
			scale *= 10
		}
		f += n / scale
	}
	if neg {
		f = -f
	}
	return f, true
}

// RemoteGetRequest reads one allowlisted setting or query.
type RemoteGetRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Name     string `json:"name"`
}

// RemoteSetRequest changes one writable allowlisted setting. Expected is the
// value the operator saw; it is compared with a fresh read before writing.
type RemoteSetRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Name     string `json:"name"`
	Expected string `json:"expected"`
	Value    string `json:"value"`
	Confirm  bool   `json:"confirm"`
}
type RemoteValue struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// cliCommand builds CMD_SEND_TXT_MSG with TXT_TYPE_CLI_DATA (MyMesh.cpp:1121-1166).
// The companion substitutes its own clock for the timestamp (1139). The "xx|"
// prefix is reflected by the remote CLI (simple_repeater/MyMesh.cpp:1371-1375,
// simple_room_server/MyMesh.cpp:948-952) and correlates the reply.
func cliCommand(key []byte, nonce, text string) ([]byte, error) {
	line := nonce + text
	if len(line) > maxCLIText || !utf8.ValidString(line) || strings.ContainsAny(line, "\x00\r\n") {
		return nil, errors.New("invalid or oversized CLI command")
	}
	p := []byte{2, txtTypeCLIData, 0, 0, 0, 0, 0}
	p = append(p, key[:6]...)
	return append(p, line...), nil
}

func newNonce() (string, error) {
	var b [1]byte
	if _, e := rand.Read(b[:]); e != nil {
		return "", e
	}
	return hex.EncodeToString(b[:]) + "|", nil
}

// remoteCLI sends one allowlisted CLI line and returns the correlated reply.
func (c *Client) remoteCLI(k []byte, text string) (string, error, bool) {
	nonce, e := newNonce()
	if e != nil {
		return "", e, true
	}
	cmd, e := cliCommand(k, nonce, text)
	if e != nil {
		return "", e, false
	}
	w := &remoteWait{prefix: k[:6], nonce: nonce}
	if e, fatal := c.sendRemote(cmd, w, nil, true); e != nil {
		return "", e, fatal
	}
	return w.text, nil, false
}

// cliTarget validates the session, role, version and allowlist entry.
func (c *Client) cliTarget(identity, key, name string) ([]byte, RemoteSettingSpec, error, bool) {
	k, v, caps, e, fatal := c.remoteTarget(RemoteRequest{identity, key})
	if e != nil {
		return nil, RemoteSettingSpec{}, e, fatal
	}
	role := roleName(v.Role)
	s, ok := c.session(key)
	if !ok || s.Role != role {
		return nil, RemoteSettingSpec{}, errors.New("login to this node first"), false
	}
	if rc := remoteCapabilities(caps, role, &s); !rc.CLI {
		return nil, RemoteSettingSpec{}, errors.New("remote CLI unavailable: " + rc.Reason), false
	}
	spec, ok := remoteSpec(name, role)
	if !ok {
		return nil, RemoteSettingSpec{}, errors.New("setting not allowlisted for this node type"), false
	}
	return k, spec, nil, false
}

// readValue performs the get and strips the "> " value marker where the
// command uses it (CommonCLI.cpp:698-848).
func (c *Client) readValue(k []byte, spec RemoteSettingSpec) (string, error, bool) {
	reply, e, fatal := c.remoteCLI(k, spec.getCommand())
	if e != nil {
		return "", e, fatal
	}
	if spec.get != "" {
		if reply == "" || strings.HasPrefix(reply, "Unknown command") {
			return "", errors.New("remote node does not support this query"), false
		}
		return reply, nil, false
	}
	v, ok := strings.CutPrefix(reply, "> ")
	if !ok {
		return "", errors.New("remote node does not support this setting"), false
	}
	return v, nil, false
}

// RemoteGet reads one allowlisted value from a logged-in admin session.
func (c *Client) RemoteGet(r RemoteGetRequest) (RemoteValue, error) {
	return runOp(c, remoteOpWait, func() (RemoteValue, error, bool) {
		k, spec, e, fatal := c.cliTarget(r.Identity, r.Key, r.Name)
		if e != nil {
			return RemoteValue{}, e, fatal
		}
		v, e, fatal := c.readValue(k, spec)
		return RemoteValue{r.Key, r.Name, v}, e, fatal
	})
}

// RemoteSet writes one allowlisted setting after a fresh stale-value check and
// verifies it with a second get.
func (c *Client) RemoteSet(r RemoteSetRequest) (RemoteValue, error) {
	return runOp(c, remoteOpWait, func() (RemoteValue, error, bool) {
		if !r.Confirm {
			return RemoteValue{}, errors.New("explicit confirmation required"), false
		}
		k, spec, e, fatal := c.cliTarget(r.Identity, r.Key, r.Name)
		if e != nil {
			return RemoteValue{}, e, fatal
		}
		if !spec.Writable {
			return RemoteValue{}, errors.New("setting is read-only"), false
		}
		want, e := spec.validValue(r.Value)
		if e != nil {
			return RemoteValue{}, e, false
		}
		cur, e, fatal := c.readValue(k, spec)
		if e != nil {
			return RemoteValue{}, e, fatal
		}
		if cur != r.Expected {
			return RemoteValue{r.Key, r.Name, cur}, errors.New("remote setting changed; refresh before editing"), false
		}
		reply, e, fatal := c.remoteCLI(k, "set "+spec.Name+" "+want)
		if e != nil {
			return RemoteValue{}, e, fatal
		}
		if !strings.HasPrefix(reply, "OK") {
			return RemoteValue{r.Key, r.Name, cur}, errors.New("remote node rejected the setting"), false
		}
		got, e, fatal := c.readValue(k, spec)
		if e != nil {
			return RemoteValue{}, fmt.Errorf("setting accepted but readback failed; verify before retry: %w", e), fatal
		}
		if !spec.sameValue(want, got) {
			return RemoteValue{r.Key, r.Name, got}, errors.New("remote readback mismatch; verify before retry"), false
		}
		return RemoteValue{r.Key, r.Name, got}, nil, false
	})
}
