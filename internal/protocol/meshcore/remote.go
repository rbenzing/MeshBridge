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

// errRemoteTimeout is the non-fatal end of a wait with no correlated reply.
var errRemoteTimeout = errors.New("no response from remote node before timeout")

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
// simple_repeater/MyMesh.cpp:54 = 2, simple_room_server/MyMesh.cpp:15 = 1,
// simple_sensor/SensorMesh.cpp:52 = 1).
var knownRemoteLevel = map[string]byte{RoleRepeater: 2, RoleRoom: 1, RoleSensor: 1}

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
	Key       string `json:"key"`
	Role      string `json:"role"`
	Login     bool   `json:"login"`
	Status    bool   `json:"status"`
	Telemetry bool   `json:"telemetry"`
	CLI       bool   `json:"cli"`
	Logout    bool   `json:"logout"`
	// Reboot and ClearStats (0.8) need the same admin CLI session.
	Reboot     bool           `json:"reboot"`
	ClearStats bool           `json:"clearStats"`
	Reason     string         `json:"reason,omitempty"`
	Session    *RemoteSession `json:"session,omitempty"`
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
	}
	// Repeater, room server and sensor all dispatch admin CLI_DATA to CommonCLI
	// (simple_repeater/MyMesh.cpp:830,1421; simple_room_server/MyMesh.cpp:476-482;
	// simple_sensor/SensorMesh.cpp:731,757-768,608).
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
	r.Reboot = r.CLI
	// SensorMesh::clearStats is a no-op (simple_sensor/SensorMesh.h:78) although
	// CommonCLI still replies "(OK - stats reset)", so sensors are excluded.
	r.ClearStats = r.CLI && (role == RoleRepeater || role == RoleRoom)
	if role == RoleSensor && r.Reason == "" {
		// SensorMesh::handleRequest answers telemetry, min/max/avg, ACL and
		// subscriptions only; REQ_TYPE_GET_STATUS gets no reply (SensorMesh.cpp:205-319, 707-708).
		r.Reason = "sensor firmware does not answer status requests"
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
	// acceptErr: a RESP_CODE_ERR reply ends the wait as a rejection (requests
	// answered directly by a push, not via RESP_CODE_SENT).
	acceptErr bool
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
			return errRemoteTimeout, false
		case <-poll.C:
			if cli {
				if e := c.drain(); e != nil {
					return e, true
				}
			}
		case p := <-c.frames:
			if p[0] == respErr && c.wait.acceptErr {
				return rejected("request", p), false
			}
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
	Kind     string   `json:"kind"` // query, text, enum, onoff, int, decimal, coordinate, radio
	Options  []string `json:"options,omitempty"`
	Min      float64  `json:"min,omitempty"`
	Max      float64  `json:"max,omitempty"`
	Step     float64  `json:"step,omitempty"`
	Zero     bool     `json:"zeroAllowed,omitempty"`
	// StrandRisk settings can make the node unreachable over RF; a set needs
	// RemoteSetRequest.AcceptStrandRisk. Pending describes a deferred effect.
	StrandRisk bool   `json:"strandRisk,omitempty"`
	Pending    string `json:"pending,omitempty"`
	Source     string `json:"-"` // firmware source reference for the command matrix; never sent to the UI
	get        string
}

// Repeater, room server and sensor share CommonCLI (see remoteCapabilities).
var both = []string{RoleRepeater, RoleRoom, RoleSensor}

// radioPending: the setting takes effect at the next boot (CommonRadioPrefs.cpp:69).
const radioPending = "stored now; applies when the node next restarts, for example after a remote reboot"

var remoteSpecs = []RemoteSettingSpec{
	{Name: "name", Roles: both, Writable: true, Kind: "text", Max: 31, Source: "CommonCLI.cpp:525-532,729-730"},
	{Name: "advert.interval", Roles: both, Writable: true, Kind: "int", Min: 60, Max: 240, Step: 2, Zero: true, Source: "CommonCLI.cpp:466-475,704-705"},
	{Name: "flood.advert.interval", Roles: both, Writable: true, Kind: "int", Min: 3, Max: 168, Step: 1, Zero: true, Source: "CommonCLI.cpp:456-465,702-703"},
	{Name: "advert.loc", Roles: both, Writable: true, Kind: "enum", Options: []string{"none", "share", "prefs"}, Source: "CommonCLI.cpp:476-491,706-719"},
	{Name: "repeat", Roles: []string{RoleRepeater, RoleSensor}, Writable: true, Kind: "onoff", Source: "CommonCLI.cpp:533-536,731-732"},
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
	{Name: "lat", Roles: both, Writable: true, Kind: "coordinate", Max: 90, Source: "CommonCLI.cpp:537-541,733-734"},
	{Name: "lon", Roles: both, Writable: true, Kind: "coordinate", Max: 180, Source: "CommonCLI.cpp:542-546,735-736"},
	{Name: "radio", Roles: both, Writable: true, Kind: "radio", StrandRisk: true, Pending: radioPending, Source: "CommonRadioPrefs.cpp:48-74"},
	{Name: "freq", Roles: both, Kind: "query", Source: "CommonRadioPrefs.cpp:76-79"},
	{Name: "tx", Roles: both, Writable: true, Kind: "int", Min: -9, Max: 22, Step: 1, StrandRisk: true, Source: "CommonRadioPrefs.cpp:153-162"},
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
		n, ok := parseInt(strings.TrimPrefix(v, "-"))
		if strings.HasPrefix(v, "-") {
			n, ok = -n, ok && s.Min < 0 && n != 0
		}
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
	case "coordinate":
		f, ok := parseCoordinate(v)
		if !ok || f < -s.Max || f > s.Max {
			return "", bad
		}
		return v, nil
	case "radio":
		rf, ok := parseRemoteRadio(v)
		if !ok || remoteModemCheck(rf) != nil {
			return "", bad
		}
		return v, nil
	}
	return "", errors.New("setting is read-only")
}

// parseCoordinate accepts a signed decimal with up to three integer and six
// fraction digits (the precision MeshBridge uses for advertised positions).
func parseCoordinate(v string) (float64, bool) {
	neg := strings.HasPrefix(v, "-")
	whole, frac, dot := strings.Cut(strings.TrimPrefix(v, "-"), ".")
	if _, digits := parseInt(whole); !digits || len(whole) > 3 || (dot && (frac == "" || len(frac) > 6)) {
		return 0, false
	}
	f, ok := parseFirmwareFloat(strings.TrimPrefix(v, "-"))
	if !ok {
		return 0, false
	}
	if neg {
		f = -f
	}
	return f, true
}

// parseRemoteRadio parses "freq MHz,bandwidth kHz,sf,cr" as written by "get radio"
// (ftoa/ftoa3, CommonRadioPrefs.cpp:48-54) and read by "set radio" (55-74,
// comma separated per Utils.h:82).
func parseRemoteRadio(v string) (RFSettings, bool) {
	parts := strings.Split(v, ",")
	if len(parts) != 4 {
		return RFSettings{}, false
	}
	f, ok1 := parseFirmwareFloat(parts[0])
	bw, ok2 := parseFirmwareFloat(parts[1])
	sf, ok3 := parseInt(parts[2])
	cr, ok4 := parseInt(parts[3])
	if !ok1 || !ok2 || !ok3 || !ok4 || sf > 255 || cr > 255 || f <= 0 || f > 2500 || bw <= 0 || bw > 500 {
		return RFSettings{}, false
	}
	return RFSettings{FrequencyKHz: uint32(f*1000 + 0.5), BandwidthHz: uint32(bw*1000 + 0.5), SF: byte(sf), CR: byte(cr)}, true
}

// remoteModemCheck applies MeshBridge's conservative local modem limits
// (rf.go) to a remote node: a supported band, standard bandwidth, SF 7-12, CR 5-8.
func remoteModemCheck(r RFSettings) error {
	if rfBand(r) == 0 {
		return errors.New("unsupported band")
	}
	switch r.BandwidthHz {
	case 62500, 125000, 250000, 500000:
	default:
		return errors.New("unsupported bandwidth")
	}
	if r.SF < 7 || r.SF > 12 || r.CR < 5 || r.CR > 8 {
		return errors.New("unsupported spreading factor or coding rate")
	}
	return nil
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
	switch s.Kind {
	case "decimal":
		a, ok1 := parseDecimal(want)
		b, ok2 := parseFirmwareFloat(got)
		return ok1 && ok2 && a-b < 0.0005 && b-a < 0.0005
	case "coordinate":
		// Stored as double, printed via float ftoa with 7 truncated digits
		// (CommonCLI.cpp:733-736, TxtDataHelpers.cpp:54-135): allow float32 error.
		a, ok1 := parseCoordinate(want)
		b, ok2 := parseFirmwareFloat(got)
		return ok1 && ok2 && a-b < 3e-5 && b-a < 3e-5
	case "radio":
		a, ok1 := parseRemoteRadio(want)
		b, ok2 := parseRemoteRadio(got)
		return ok1 && ok2 && a.SF == b.SF && a.CR == b.CR && a.BandwidthHz == b.BandwidthHz &&
			a.FrequencyKHz-b.FrequencyKHz+1 <= 2 // within 1 kHz of float32 rounding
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
	// AcceptStrandRisk is the operator's explicit acknowledgement for settings
	// marked StrandRisk (remote radio and TX power).
	AcceptStrandRisk bool `json:"acceptStrandRisk,omitempty"`
}
type RemoteValue struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Pending string `json:"pending,omitempty"`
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
	defer clear(cmd) // may carry a password (RemotePassword)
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
		return RemoteValue{Key: r.Key, Name: r.Name, Value: v}, e, fatal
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
		if spec.StrandRisk && !r.AcceptStrandRisk {
			return RemoteValue{}, errors.New("this change can make the node unreachable over RF; explicit strand-risk acknowledgement required"), false
		}
		want, e := spec.validValue(r.Value)
		if e != nil {
			return RemoteValue{}, e, false
		}
		cur, e, fatal := c.readValue(k, spec)
		if e != nil {
			return RemoteValue{}, e, fatal
		}
		value := func(v string) RemoteValue { return RemoteValue{Key: r.Key, Name: r.Name, Value: v} }
		if cur != r.Expected {
			return value(cur), errors.New("remote setting changed; refresh before editing"), false
		}
		if spec.Kind == "radio" {
			// Value check against what the node reports: stay in its current band.
			now, ok := parseRemoteRadio(cur)
			next, _ := parseRemoteRadio(want)
			if !ok || rfBand(now) == 0 || rfBand(now) != rfBand(next) {
				return value(cur), errors.New("remote radio change must stay within the node's current supported band"), false
			}
			if now.modemEqual(next) {
				return value(cur), errors.New("remote radio settings unchanged"), false
			}
		}
		reply, e, fatal := c.remoteCLI(k, "set "+spec.Name+" "+want)
		if e != nil {
			return RemoteValue{}, e, fatal
		}
		if !strings.HasPrefix(reply, "OK") {
			return value(cur), errors.New("remote node rejected the setting"), false
		}
		got, e, fatal := c.readValue(k, spec)
		if e != nil {
			return RemoteValue{}, fmt.Errorf("setting accepted but readback failed; verify before retry: %w", e), fatal
		}
		if !spec.sameValue(want, got) {
			return value(got), errors.New("remote readback mismatch; verify before retry"), false
		}
		out := value(got)
		out.Pending = spec.Pending
		return out, nil, false
	})
}

// RemotePasswordRequest changes one of a node's login passwords. The password
// is never logged, persisted, returned or read back from the node; String,
// GoString and MarshalJSON redact it.
type RemotePasswordRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Kind     string `json:"kind"` // admin, guest or read-only
	Password string `json:"password"`
	Confirm  bool   `json:"confirm"`
}

func (r RemotePasswordRequest) String() string {
	return fmt.Sprintf("{Identity:%s Key:%s Kind:%s Password:[redacted] Confirm:%t}", r.Identity, r.Key, r.Kind, r.Confirm)
}
func (r RemotePasswordRequest) GoString() string { return r.String() }
func (r RemotePasswordRequest) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Identity string `json:"identity"`
		Key      string `json:"key"`
		Kind     string `json:"kind"`
		Confirm  bool   `json:"confirm"`
	}{r.Identity, r.Key, r.Kind, r.Confirm})
}

// passwordKinds maps a password kind to the roles whose login handler uses it:
// admin (all: repeater MyMesh.cpp:115, room 347, sensor SensorMesh.cpp:447);
// guest (repeater 119, room 350 as read-write, sensor 451 with blank = disabled);
// read-only (repeater 117, sensor 449; the room server has none).
var passwordKinds = map[string][]string{
	"admin":     {RoleRepeater, RoleRoom, RoleSensor},
	"guest":     {RoleRepeater, RoleRoom, RoleSensor},
	"read-only": {RoleRepeater, RoleSensor},
}

// passwordCommand builds the CLI line (CommonCLI.cpp:269-280, 492-511). Only a
// read-only password may be empty (it disables read-only logins, 504-508); an
// empty guest password would admit blank logins on repeaters (MyMesh.cpp:119).
func passwordCommand(kind string, pw []byte) (string, error) {
	if len(pw) > maxPasswordBytes || !utf8.Valid(pw) || (len(pw) == 0 && kind != "read-only") || strings.TrimSpace(string(pw)) != string(pw) {
		return "", errors.New("password must be 1-15 UTF-8 bytes without surrounding spaces (read-only may be empty to disable)")
	}
	for _, r := range string(pw) {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("password must not contain control characters")
		}
	}
	switch kind {
	case "admin":
		return "password " + string(pw), nil
	case "guest":
		return "set guest.password " + string(pw), nil
	case "read-only":
		if len(pw) == 0 {
			return "set ro.password", nil
		}
		return "set ro.password " + string(pw), nil
	}
	return "", errors.New("unknown password kind")
}

// RemotePassword sets a password over a current admin session. Verification
// never reads a password back (get guest.password/ro.password would disclose
// it, CommonCLI.cpp:720-723): the admin change is confirmed by the firmware's
// echo "password now: <new>" (278-279), compared in memory and discarded; the
// guest and read-only changes are confirmed by the "OK" reply (500, 510).
func (c *Client) RemotePassword(r RemotePasswordRequest) error {
	pw := []byte(r.Password)
	_, err := runOp(c, remoteOpWait, func() (struct{}, error, bool) {
		defer clear(pw)
		roles, ok := passwordKinds[r.Kind]
		if !r.Confirm || !ok {
			return struct{}{}, errors.New("unconfirmed or unknown password change"), false
		}
		k, v, caps, e, fatal := c.remoteTarget(RemoteRequest{r.Identity, r.Key})
		if e != nil {
			return struct{}{}, e, fatal
		}
		role := roleName(v.Role)
		s, ok := c.session(r.Key)
		if !ok || s.Role != role {
			return struct{}{}, errors.New("login to this node first"), false
		}
		if rc := remoteCapabilities(caps, role, &s); !rc.CLI {
			return struct{}{}, errors.New("remote CLI unavailable: " + rc.Reason), false
		}
		allowed := false
		for _, x := range roles {
			allowed = allowed || x == role
		}
		if !allowed {
			return struct{}{}, errors.New("this password kind is not used by this node type"), false
		}
		line, e := passwordCommand(r.Kind, pw)
		if e != nil {
			return struct{}{}, e, false
		}
		reply, e, fatal := c.remoteCLI(k, line)
		if e != nil {
			return struct{}{}, e, fatal
		}
		if strings.HasPrefix(reply, "Error") {
			return struct{}{}, errors.New("remote node rejected the password (it must differ from the node's other passwords)"), false
		}
		if r.Kind == "admin" {
			if reply != "password now: "+string(pw) {
				return struct{}{}, errors.New("remote node did not confirm the admin password; log in again to verify"), false
			}
		} else if reply != "OK" {
			return struct{}{}, errors.New("remote node rejected the password (it must differ from the node's other passwords)"), false
		}
		return struct{}{}, nil, false
	})
	return err
}
