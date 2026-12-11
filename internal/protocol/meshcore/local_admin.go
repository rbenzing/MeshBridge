package meshcore

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const localOpWait = 25 * time.Second

// ---- Tuning parameters (CMD_SET_TUNING_PARAMS 21 / CMD_GET_TUNING_PARAMS 43) ----

// Tuning holds rx_delay_base and airtime_factor in the protocol's milli-units.
type Tuning struct {
	RxDelayBaseMilli   uint32 `json:"rxDelayBaseMilli"`
	AirtimeFactorMilli uint32 `json:"airtimeFactorMilli"`
}
type TuningChange struct {
	Identity string `json:"identity"`
	Expected Tuning `json:"expected"`
	Tuning   Tuning `json:"tuning"`
	Confirm  bool   `json:"confirm"`
}

// Firmware sanitises these at boot (MyMesh.cpp:972,975); larger values would
// read back now but silently change after a reboot.
const (
	maxRxDelayBaseMilli   = 20000
	maxAirtimeFactorMilli = 9000
)

// firmwareMilli reproduces the float32 store and readback (MyMesh.cpp:1468-1469,1473).
func firmwareMilli(v uint32) uint32 { return uint32(float32(float32(v)/1000) * 1000) }

func tuningCommand(t Tuning) ([]byte, error) {
	if t.RxDelayBaseMilli > maxRxDelayBaseMilli || t.AirtimeFactorMilli > maxAirtimeFactorMilli {
		return nil, errors.New("rx delay base must be 0-20.000 and airtime factor 0-9.000")
	}
	if firmwareMilli(t.RxDelayBaseMilli) != t.RxDelayBaseMilli || firmwareMilli(t.AirtimeFactorMilli) != t.AirtimeFactorMilli {
		return nil, errors.New("value is not exactly representable by firmware; choose an adjacent value")
	}
	p := []byte{cmdSetTuningParams}
	p = le.AppendUint32(p, t.RxDelayBaseMilli)
	return le.AppendUint32(p, t.AirtimeFactorMilli), nil
}
func decodeTuning(p []byte) (Tuning, error) {
	if len(p) < 9 || p[0] != respTuningParams {
		return Tuning{}, errors.New("invalid tuning parameters response")
	}
	return Tuning{le.Uint32(p[1:5]), le.Uint32(p[5:9])}, nil
}
func (c *Client) readTuning() (Tuning, error) {
	p, e := c.exchange([]byte{cmdGetTuningParams}, respTuningParams)
	if e != nil {
		return Tuning{}, e
	}
	return decodeTuning(p)
}

// Tuning reads (nil) or writes then verifies the tuning parameters.
func (c *Client) Tuning(change *TuningChange) (Tuning, error) {
	return runOp(c, localOpWait, func() (Tuning, error, bool) {
		if !c.Capabilities().Tuning {
			return Tuning{}, errors.New("tuning parameters require companion protocol v7-v14"), false
		}
		if change == nil {
			v, e := c.readTuning()
			return v, e, e != nil
		}
		v := *change
		cmd, e := tuningCommand(v.Tuning)
		if e != nil || !v.Confirm {
			return Tuning{}, errors.Join(e, unconfirmed(v.Confirm)), false
		}
		if _, e, fatal := c.verifyIdentity(v.Identity); e != nil {
			return Tuning{}, e, fatal
		}
		cur, e := c.readTuning()
		if e != nil {
			return Tuning{}, e, true
		}
		if cur != v.Expected {
			return cur, errors.New("tuning parameters changed; refresh before editing"), false
		}
		reply, e := c.exchange(cmd, respOK, respErr)
		if e != nil {
			return Tuning{}, e, true
		}
		if reply[0] != respOK {
			return cur, rejected("tuning change", reply), false
		}
		got, e := c.readTuning()
		if e != nil {
			return Tuning{}, e, true
		}
		if got != v.Tuning {
			return got, errors.New("tuning readback mismatch; refresh before retry"), false
		}
		return got, nil, false
	})
}

func unconfirmed(ok bool) error {
	if ok {
		return nil
	}
	return errors.New("explicit confirmation required")
}

// ---- Auto-add configuration (CMD_SET_AUTOADD_CONFIG 58 / CMD_GET_AUTOADD_CONFIG 59) ----

// AutoAddConfig: Flags bit0 overwrite oldest non-favourite when full, bits1-4
// auto-add chat/repeater/room/sensor (MyMesh.cpp:144-151). MaxHops is v10+.
type AutoAddConfig struct {
	Flags   byte  `json:"flags"`
	MaxHops *byte `json:"maxHops,omitempty"`
}
type AutoAddChange struct {
	Identity string        `json:"identity"`
	Expected AutoAddConfig `json:"expected"`
	Config   AutoAddConfig `json:"config"`
	Confirm  bool          `json:"confirm"`
}

const autoAddFlagMask = 0x1f

func (a AutoAddConfig) equal(b AutoAddConfig) bool {
	return a.Flags == b.Flags && (a.MaxHops == nil) == (b.MaxHops == nil) && (a.MaxHops == nil || *a.MaxHops == *b.MaxHops)
}
func autoAddCommand(version byte, a AutoAddConfig) ([]byte, error) {
	if a.Flags&^autoAddFlagMask != 0 {
		return nil, errors.New("undefined auto-add flag bits")
	}
	if (a.MaxHops != nil) != (version >= 10) {
		return nil, errors.New("auto-add max hops is required for, and only supported by, protocol v10+")
	}
	p := []byte{cmdSetAutoAddConfig, a.Flags}
	if a.MaxHops != nil {
		if *a.MaxHops > 64 { // firmware clamps to 64 (MyMesh.cpp:2017)
			return nil, errors.New("auto-add max hops must be 0-64")
		}
		p = append(p, *a.MaxHops)
	}
	return p, nil
}
func decodeAutoAdd(version byte, p []byte) (AutoAddConfig, error) {
	if len(p) < 2 || p[0] != respAutoAddConfig || (version >= 10 && len(p) < 3) {
		return AutoAddConfig{}, errors.New("invalid auto-add configuration response")
	}
	a := AutoAddConfig{Flags: p[1]}
	if version >= 10 {
		h := p[2]
		a.MaxHops = &h
	}
	return a, nil
}
func (c *Client) readAutoAdd(version byte) (AutoAddConfig, error) {
	p, e := c.exchange([]byte{cmdGetAutoAddConfig}, respAutoAddConfig)
	if e != nil {
		return AutoAddConfig{}, e
	}
	return decodeAutoAdd(version, p)
}

// AutoAdd reads (nil) or writes then verifies the automatic contact policy.
func (c *Client) AutoAdd(change *AutoAddChange) (AutoAddConfig, error) {
	return runOp(c, localOpWait, func() (AutoAddConfig, error, bool) {
		caps := c.Capabilities()
		if !caps.AutoAdd {
			return AutoAddConfig{}, errors.New("auto-add configuration requires companion protocol v9-v14"), false
		}
		if change == nil {
			v, e := c.readAutoAdd(caps.Version)
			return v, e, e != nil
		}
		v := *change
		cmd, e := autoAddCommand(caps.Version, v.Config)
		if e != nil || !v.Confirm {
			return AutoAddConfig{}, errors.Join(e, unconfirmed(v.Confirm)), false
		}
		if _, e, fatal := c.verifyIdentity(v.Identity); e != nil {
			return AutoAddConfig{}, e, fatal
		}
		cur, e := c.readAutoAdd(caps.Version)
		if e != nil {
			return AutoAddConfig{}, e, true
		}
		if !cur.equal(v.Expected) {
			return cur, errors.New("auto-add configuration changed; refresh before editing"), false
		}
		reply, e := c.exchange(cmd, respOK, respErr)
		if e != nil {
			return AutoAddConfig{}, e, true
		}
		if reply[0] != respOK {
			return cur, rejected("auto-add change", reply), false
		}
		got, e := c.readAutoAdd(caps.Version)
		if e != nil {
			return AutoAddConfig{}, e, true
		}
		if !got.equal(v.Config) {
			return got, errors.New("auto-add readback mismatch; refresh before retry"), false
		}
		return got, nil, false
	})
}

// ---- Custom variables (CMD_GET_CUSTOM_VARS 40 / CMD_SET_CUSTOM_VAR 41) ----

type CustomVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type CustomVarChange struct {
	Identity string `json:"identity"`
	Name     string `json:"name"`
	Expected string `json:"expected"`
	Value    string `json:"value"`
	Confirm  bool   `json:"confirm"`
}

// decodeCustomVars parses "name:value,name:value" (MyMesh.cpp:1844-1857).
func decodeCustomVars(p []byte) ([]CustomVar, error) {
	if len(p) < 1 || p[0] != respCustomVars {
		return nil, errors.New("invalid custom variables response")
	}
	out := []CustomVar{}
	if len(p) == 1 {
		return out, nil
	}
	if !utf8.Valid(p[1:]) || bytes.IndexByte(p[1:], 0) >= 0 {
		return nil, errors.New("invalid custom variables encoding")
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(string(p[1:]), ",") {
		name, value, ok := strings.Cut(part, ":")
		if !ok || name == "" || seen[name] {
			return nil, errors.New("unparseable custom variables response")
		}
		seen[name] = true
		out = append(out, CustomVar{name, value})
	}
	return out, nil
}

// customVarText excludes the separators used by the GET encoding, so the
// readback remains unambiguous.
func customVarText(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r > 0x7e || r == ',' || r == ':' {
			return false
		}
	}
	return true
}
func (c *Client) readCustomVars() ([]CustomVar, error) {
	p, e := c.exchange([]byte{cmdGetCustomVars}, respCustomVars)
	if e != nil {
		return nil, e
	}
	return decodeCustomVars(p)
}
func findVar(vars []CustomVar, name string) (string, bool) {
	for _, v := range vars {
		if v.Name == name {
			return v.Value, true
		}
	}
	return "", false
}

// CustomVars reads (nil) or sets one firmware-reported sensor variable.
// Only names the firmware currently reports can be set.
func (c *Client) CustomVars(change *CustomVarChange) ([]CustomVar, error) {
	return runOp(c, localOpWait, func() ([]CustomVar, error, bool) {
		if !c.Capabilities().CustomVars {
			return nil, errors.New("custom variables require companion protocol v5-v14"), false
		}
		if change == nil {
			v, e := c.readCustomVars()
			return v, e, e != nil
		}
		v := *change
		if !customVarText(v.Name, 32) || !customVarText(v.Value, 64) || !v.Confirm {
			return nil, errors.New("invalid or unconfirmed custom variable change"), false
		}
		if _, e, fatal := c.verifyIdentity(v.Identity); e != nil {
			return nil, e, fatal
		}
		cur, e := c.readCustomVars()
		if e != nil {
			return nil, e, true
		}
		old, ok := findVar(cur, v.Name)
		if !ok {
			return cur, errors.New("custom variable not reported by firmware"), false
		}
		if old != v.Expected {
			return cur, errors.New("custom variable changed; refresh before editing"), false
		}
		reply, e := c.exchange(append([]byte{cmdSetCustomVar}, v.Name+":"+v.Value...), respOK, respErr)
		if e != nil {
			return nil, e, true
		}
		if reply[0] != respOK {
			return cur, rejected("custom variable", reply), false
		}
		got, e := c.readCustomVars()
		if e != nil {
			return nil, e, true
		}
		if now, _ := findVar(got, v.Name); now != v.Value {
			return got, errors.New("custom variable readback mismatch; refresh before retry"), false
		}
		return got, nil, false
	})
}

// ---- Client repeat and path hash mode (CMD_SET_RADIO_PARAMS 11, CMD_SET_PATH_HASH_MODE 61) ----

type FrequencyRange struct {
	LowerKHz uint32 `json:"lowerKHz"`
	UpperKHz uint32 `json:"upperKHz"`
}
type RadioOptions struct {
	ClientRepeat      *bool            `json:"clientRepeat,omitempty"`
	PathHashMode      *byte            `json:"pathHashMode,omitempty"`
	RepeatFrequencies []FrequencyRange `json:"repeatFrequencies"`
}
type RadioOptionsChange struct {
	Identity             string `json:"identity"`
	ClientRepeat         *bool  `json:"clientRepeat,omitempty"`
	ExpectedClientRepeat *bool  `json:"expectedClientRepeat,omitempty"`
	PathHashMode         *byte  `json:"pathHashMode,omitempty"`
	ExpectedPathHashMode *byte  `json:"expectedPathHashMode,omitempty"`
	Confirm              bool   `json:"confirm"`
}

// decodeRepeatFrequencies parses RESP_ALLOWED_REPEAT_FREQ (MyMesh.cpp:2027-2035).
func decodeRepeatFrequencies(p []byte) ([]FrequencyRange, error) {
	if len(p) < 1 || p[0] != respAllowedRepeatFreq || (len(p)-1)%8 != 0 {
		return nil, errors.New("invalid allowed repeat frequency response")
	}
	out := []FrequencyRange{}
	for i := 1; i+8 <= len(p); i += 8 {
		r := FrequencyRange{le.Uint32(p[i : i+4]), le.Uint32(p[i+4 : i+8])}
		if r.LowerKHz > r.UpperKHz {
			return nil, errors.New("invalid allowed repeat frequency range")
		}
		out = append(out, r)
	}
	return out, nil
}
func (c *Client) readRadioOptions(caps Capabilities) (RadioOptions, error) {
	d, e := c.freshDevice()
	if e != nil {
		return RadioOptions{}, e
	}
	out := RadioOptions{ClientRepeat: d.ClientRepeat, PathHashMode: d.PathHashMode, RepeatFrequencies: []FrequencyRange{}}
	if caps.RepeatFreqs {
		p, e := c.exchange([]byte{cmdGetAllowedRepeatFq}, respAllowedRepeatFreq)
		if e != nil {
			return RadioOptions{}, e
		}
		if out.RepeatFrequencies, e = decodeRepeatFrequencies(p); e != nil {
			return RadioOptions{}, e
		}
	}
	return out, nil
}
func samePtr[T comparable](a, b *T) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// RadioOptions reads (nil) or changes exactly one of client repeat (v9+) or
// path hash mode (v10+), verified through RESP_CODE_DEVICE_INFO bytes 80/81.
func (c *Client) RadioOptions(change *RadioOptionsChange) (RadioOptions, error) {
	return runOp(c, localOpWait, func() (RadioOptions, error, bool) {
		caps := c.Capabilities()
		if !caps.ClientRepeat {
			return RadioOptions{}, errors.New("radio options require companion protocol v9-v14"), false
		}
		if change == nil {
			v, e := c.readRadioOptions(caps)
			return v, e, e != nil
		}
		v := *change
		repeat, hash := v.ClientRepeat != nil, v.PathHashMode != nil
		if !v.Confirm || repeat == hash || repeat != (v.ExpectedClientRepeat != nil) || hash != (v.ExpectedPathHashMode != nil) {
			return RadioOptions{}, errors.New("confirm exactly one radio option change with its expected value"), false
		}
		if hash && (!caps.PathHashMode || *v.PathHashMode > 2) {
			return RadioOptions{}, errors.New("path hash mode requires protocol v10+ and a value of 0, 1 or 2"), false
		}
		s, e, fatal := c.verifyIdentity(v.Identity)
		if e != nil {
			return RadioOptions{}, e, fatal
		}
		cur, e := c.readRadioOptions(caps)
		if e != nil {
			return RadioOptions{}, e, true
		}
		var cmd []byte
		if repeat {
			if !samePtr(cur.ClientRepeat, v.ExpectedClientRepeat) {
				return cur, errors.New("client repeat changed; refresh before editing"), false
			}
			rf := s.RF()
			if *v.ClientRepeat && !inRanges(rf.FrequencyKHz, cur.RepeatFrequencies) {
				return cur, errors.New("current frequency is not an allowed client repeat frequency"), false
			}
			cmd = modemCommand(rf, *v.ClientRepeat)
		} else {
			if !samePtr(cur.PathHashMode, v.ExpectedPathHashMode) {
				return cur, errors.New("path hash mode changed; refresh before editing"), false
			}
			cmd = []byte{cmdSetPathHashMode, 0, *v.PathHashMode}
		}
		reply, e := c.exchange(cmd, respOK, respErr)
		if e != nil {
			return RadioOptions{}, e, true
		}
		if reply[0] != respOK {
			return cur, rejected("radio option change", reply), false
		}
		got, e := c.readRadioOptions(caps)
		if e != nil {
			return RadioOptions{}, e, true
		}
		after, e := c.freshSelf()
		if e != nil {
			return RadioOptions{}, e, true
		}
		if after.RF() != s.RF() {
			return got, errors.New("modem settings changed unexpectedly; reconnect and verify"), true
		}
		if (repeat && !samePtr(got.ClientRepeat, v.ClientRepeat)) || (hash && !samePtr(got.PathHashMode, v.PathHashMode)) {
			return got, errors.New("radio option readback mismatch; refresh before retry"), false
		}
		return got, nil, false
	})
}
func inRanges(f uint32, rs []FrequencyRange) bool {
	for _, r := range rs {
		if f >= r.LowerKHz && f <= r.UpperKHz {
			return true
		}
	}
	return false
}

// modemCommand re-sends the current modem with an explicit repeat byte; the
// firmware treats an omitted byte as repeat off (MyMesh.cpp:1425-1428).
func modemCommand(rf RFSettings, repeat bool) []byte {
	p := []byte{cmdSetRadioParams}
	p = le.AppendUint32(p, rf.FrequencyKHz)
	p = le.AppendUint32(p, rf.BandwidthHz)
	p = append(p, rf.SF, rf.CR, 0)
	if repeat {
		p[11] = 1
	}
	return p
}

// ---- Read-only diagnostics (CMD_GET_BATT_AND_STORAGE 20, CMD_GET_STATS 56) ----

type CoreStats struct {
	BatteryMV  uint16 `json:"batteryMV"`
	UptimeSecs uint32 `json:"uptimeSecs"`
	ErrFlags   uint16 `json:"errFlags"`
	QueueLen   byte   `json:"queueLen"`
}
type RadioStats struct {
	NoiseFloor int16   `json:"noiseFloor"`
	LastRSSI   int8    `json:"lastRssi"`
	LastSNR    float64 `json:"lastSnr"`
	TxAirSecs  uint32  `json:"txAirSecs"`
	RxAirSecs  uint32  `json:"rxAirSecs"`
}
type PacketStats struct {
	Recv       uint32 `json:"recv"`
	Sent       uint32 `json:"sent"`
	SentFlood  uint32 `json:"sentFlood"`
	SentDirect uint32 `json:"sentDirect"`
	RecvFlood  uint32 `json:"recvFlood"`
	RecvDirect uint32 `json:"recvDirect"`
	RecvErrors uint32 `json:"recvErrors"`
}
type Diagnostics struct {
	BatteryMV      uint16       `json:"batteryMV"`
	StorageUsedKB  *uint32      `json:"storageUsedKB,omitempty"`
	StorageTotalKB *uint32      `json:"storageTotalKB,omitempty"`
	Core           *CoreStats   `json:"core,omitempty"`
	Radio          *RadioStats  `json:"radio,omitempty"`
	Packets        *PacketStats `json:"packets,omitempty"`
}

// decodeBattery parses RESP_CODE_BATT_AND_STORAGE (MyMesh.cpp:1508-1518); the
// storage fields exist from FIRMWARE_VER_CODE 6.
func decodeBattery(storage bool, p []byte, d *Diagnostics) error {
	if len(p) < 3 || p[0] != respBattAndStorage || (storage && len(p) < 11) {
		return errors.New("invalid battery and storage response")
	}
	d.BatteryMV = le.Uint16(p[1:3])
	if storage {
		u, t := le.Uint32(p[3:7]), le.Uint32(p[7:11])
		d.StorageUsedKB, d.StorageTotalKB = &u, &t
	}
	return nil
}

// decodeStats parses RESP_CODE_STATS for the three pinned sub-types (MyMesh.cpp:1905-1955).
func decodeStats(kind byte, p []byte, d *Diagnostics) error {
	need, known := map[byte]int{0: 11, 1: 14, 2: 30}[kind]
	if !known || len(p) < need || p[0] != respStats || p[1] != kind {
		return errors.New("invalid statistics response")
	}
	switch kind {
	case 0:
		d.Core = &CoreStats{le.Uint16(p[2:4]), le.Uint32(p[4:8]), le.Uint16(p[8:10]), p[10]}
	case 1:
		d.Radio = &RadioStats{int16(le.Uint16(p[2:4])), int8(p[4]), float64(int8(p[5])) / 4, le.Uint32(p[6:10]), le.Uint32(p[10:14])}
	case 2:
		var v [7]uint32
		for i := range v {
			v[i] = le.Uint32(p[2+4*i:])
		}
		d.Packets = &PacketStats{v[0], v[1], v[2], v[3], v[4], v[5], v[6]}
	}
	return nil
}

// Diagnostics performs read-only battery, storage and statistics queries.
func (c *Client) Diagnostics() (Diagnostics, error) {
	return runOp(c, localOpWait, func() (Diagnostics, error, bool) {
		caps := c.Capabilities()
		if !caps.Known {
			return Diagnostics{}, errors.New("diagnostics not validated for this protocol version"), false
		}
		var d Diagnostics
		p, e := c.exchange([]byte{cmdGetBattAndStorage}, respBattAndStorage)
		if e == nil {
			e = decodeBattery(caps.Storage, p, &d)
		}
		if e != nil {
			return Diagnostics{}, e, true
		}
		if caps.Stats {
			for kind := byte(0); kind < 3; kind++ {
				p, e := c.exchange([]byte{cmdGetStats, kind}, respStats)
				if e == nil {
					e = decodeStats(kind, p, &d)
				}
				if e != nil {
					return Diagnostics{}, e, true
				}
			}
		}
		c.mu.Lock()
		c.s.BatteryMV = d.BatteryMV
		c.mu.Unlock()
		return d, nil, false
	})
}

// ---- Self advertisement (CMD_SEND_SELF_ADVERT 7) ----

type AdvertRequest struct {
	Identity string `json:"identity"`
	Flood    bool   `json:"flood"`
	Confirm  bool   `json:"confirm"`
}

// SendAdvert transmits the companion's advertisement once, zero-hop or flood
// (MyMesh.cpp:1288-1307). The advert carries coordinates unless the location
// policy is "none". It is a transmission, so there is nothing to read back.
func (c *Client) SendAdvert(r AdvertRequest) error {
	_, err := runOp(c, localOpWait, func() (struct{}, error, bool) {
		if !c.Capabilities().Advert || !r.Confirm {
			return struct{}{}, errors.New("unsupported protocol version or unconfirmed advertisement"), false
		}
		if _, e, fatal := c.verifyIdentity(r.Identity); e != nil {
			return struct{}{}, e, fatal
		}
		flood := byte(0)
		if r.Flood {
			flood = 1
		}
		reply, e := c.exchange([]byte{cmdSendSelfAdvert, flood}, respOK, respErr)
		if e != nil {
			return struct{}{}, e, true
		}
		if reply[0] != respOK {
			return struct{}{}, rejected("advertisement", reply), false
		}
		return struct{}{}, nil, false
	})
	return err
}

// ---- Contacts (GET_CONTACT_BY_KEY 30, GET_ADVERT_PATH 42, RESET_PATH 13, SHARE 16, EXPORT 17) ----

type AdvertPath struct {
	ReceivedAt uint32 `json:"receivedAt"`
	PathLen    byte   `json:"pathLen"`
	Path       string `json:"path"`
}
type ContactDetail struct {
	Contact    Contact     `json:"contact"`
	AdvertPath *AdvertPath `json:"advertPath,omitempty"`
}
type ContactOperation struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Action   string `json:"action"` // "reset-path" or "share"
	Confirm  bool   `json:"confirm"`
}

// pathBytes is mesh::Packet::writePath's length rule (src/Packet.cpp:13-30).
func pathBytes(n byte) (int, bool) {
	size := int(n>>6) + 1
	count := int(n & 63)
	return count * size, size != 4 && count*size <= 64
}
func decodeAdvertPath(p []byte) (AdvertPath, error) {
	if len(p) < 6 || p[0] != respAdvertPath {
		return AdvertPath{}, errors.New("invalid advert path response")
	}
	n, ok := pathBytes(p[5])
	if !ok || len(p) != 6+n {
		return AdvertPath{}, errors.New("invalid advert path encoding")
	}
	return AdvertPath{le.Uint32(p[1:5]), p[5], hex.EncodeToString(p[6:])}, nil
}

// readContact performs CMD_GET_CONTACT_BY_KEY; found=false for ERR_CODE_NOT_FOUND.
func (c *Client) readContact(key []byte) (Contact, bool, error) {
	p, e := c.exchange(append([]byte{cmdGetContactByKey}, key...), respContact, respErr)
	if e != nil {
		return Contact{}, false, e
	}
	if p[0] == respErr {
		if len(p) >= 2 && p[1] == 2 {
			return Contact{}, false, nil
		}
		return Contact{}, false, rejected("contact read", p)
	}
	v, e := contact(p)
	if e == nil && v.Key != hex.EncodeToString(key) {
		e = errors.New("contact response for a different key")
	}
	return v, e == nil, e
}
func (c *Client) contactDetail(caps Capabilities, key []byte) (ContactDetail, error, bool) {
	v, found, e := c.readContact(key)
	if e != nil {
		return ContactDetail{}, e, true
	}
	if !found {
		return ContactDetail{}, errors.New("contact not saved on radio"), false
	}
	out := ContactDetail{Contact: v}
	if caps.AdvertPath {
		p, e := c.exchange(append([]byte{cmdGetAdvertPath, 0}, key...), respAdvertPath, respErr)
		if e != nil {
			return ContactDetail{}, e, true
		}
		if p[0] == respAdvertPath {
			a, e := decodeAdvertPath(p)
			if e != nil {
				return ContactDetail{}, e, true
			}
			out.AdvertPath = &a
		}
	}
	return out, nil, false
}

// ContactDetail freshly reads one saved contact and its last advert path.
func (c *Client) ContactDetail(key string) (ContactDetail, error) {
	return runOp(c, localOpWait, func() (ContactDetail, error, bool) {
		caps := c.Capabilities()
		k, e := decodeKey(key)
		if e != nil || !caps.Contacts {
			return ContactDetail{}, errors.Join(e, errors.New("contact detail unavailable")), false
		}
		return c.contactDetail(caps, k)
	})
}

// ContactOperation resets a saved contact's route (verified: path unknown) or
// re-transmits its stored advertisement zero-hop.
func (c *Client) ContactOperation(op ContactOperation) (ContactDetail, error) {
	return runOp(c, localOpWait, func() (ContactDetail, error, bool) {
		caps := c.Capabilities()
		k, e := decodeKey(op.Key)
		if e != nil || !caps.Contacts || !op.Confirm || (op.Action != "reset-path" && op.Action != "share") {
			return ContactDetail{}, errors.New("invalid or unconfirmed contact operation"), false
		}
		s, e, fatal := c.verifyIdentity(op.Identity)
		if e != nil {
			return ContactDetail{}, e, fatal
		}
		if s.Key == op.Key {
			return ContactDetail{}, errors.New("operation targets this radio"), false
		}
		if _, e, fatal := c.contactDetail(caps, k); e != nil {
			return ContactDetail{}, e, fatal
		}
		code := byte(cmdShareContact)
		if op.Action == "reset-path" {
			code = cmdResetPath
		}
		reply, e := c.exchange(append([]byte{code}, k...), respOK, respErr)
		if e != nil {
			return ContactDetail{}, e, true
		}
		if reply[0] != respOK {
			return ContactDetail{}, rejected("contact "+op.Action, reply), false
		}
		after, e, fatal := c.contactDetail(caps, k)
		if e != nil {
			return ContactDetail{}, e, fatal
		}
		if op.Action == "reset-path" && after.Contact.PathLen != -1 {
			return after, errors.New("path reset readback mismatch"), false
		}
		return after, nil, false
	})
}

// ExportContact returns the stored signed advertisement packet as hex. An empty
// key exports this radio's own advertisement. Adverts are public but may carry
// coordinates.
func (c *Client) ExportContact(identity, key string) (string, error) {
	return runOp(c, localOpWait, func() (string, error, bool) {
		if !c.Capabilities().Contacts {
			return "", errors.New("contact export not validated for this protocol version"), false
		}
		cmd := []byte{cmdExportContact}
		if key != "" {
			k, e := decodeKey(key)
			if e != nil {
				return "", e, false
			}
			cmd = append(cmd, k...)
		}
		if _, e, fatal := c.verifyIdentity(identity); e != nil {
			return "", e, fatal
		}
		reply, e := c.exchange(cmd, respExportContact, respErr)
		if e != nil {
			return "", e, true
		}
		if reply[0] != respExportContact || len(reply) < 2 {
			return "", rejected("contact export", reply), false
		}
		return hex.EncodeToString(reply[1:]), nil, false
	})
}

// ---- Companion self telemetry (CMD_SEND_TELEMETRY_REQ 39 without a key) ----

// SelfTelemetry reads this companion's own sensors. The 4-byte form of
// CMD_SEND_TELEMETRY_REQ is answered at once by PUSH_CODE_TELEMETRY_RESPONSE
// carrying the companion's own key prefix, with every permission bit set, so it
// can include GPS coordinates (MyMesh.cpp:1691-1710). Read-only.
func (c *Client) SelfTelemetry() (Telemetry, error) {
	return runOp(c, localOpWait, func() (Telemetry, error, bool) {
		if !c.Capabilities().SelfTelemetry {
			return Telemetry{}, errors.New("self telemetry requires companion protocol v6-v14"), false
		}
		k, e := decodeKey(c.Snapshot().Self.Key)
		if e != nil {
			return Telemetry{}, e, false
		}
		w := &remoteWait{codes: []byte{pushTelemetryResponse}, prefix: k[:6], acceptErr: true}
		c.wait = w
		defer func() { c.wait = nil }()
		if e = c.write([]byte{cmdSendTelemetryReq, 0, 0, 0}); e != nil {
			return Telemetry{}, e, true
		}
		if e, fatal := c.awaitRemote(remoteTimeoutFloor, false); e != nil {
			// The companion answers synchronously; silence means the reply stream is unreliable.
			return Telemetry{}, e, fatal || !strings.HasPrefix(e.Error(), "radio rejected")
		}
		return decodeTelemetry(w.frame[8:]), nil, false
	})
}
