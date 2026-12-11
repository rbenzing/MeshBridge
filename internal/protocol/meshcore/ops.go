package meshcore

import (
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Pinned upstream: meshcore-dev/MeshCore a2921870ce519bc05db29e1a8aa6d717ba19624c
// (tags companion-v1.19.0, repeater-v1.19.0, room-server-v1.19.0), whose
// companion reports FIRMWARE_VER_CODE 14 (examples/companion_radio/MyMesh.h:7).
// See docs/MESHCORE-COMMANDS.md for the command matrix and line citations.
const (
	minVersion    = 3  // MeshBridge decodes only V3 message frames.
	pinnedVersion = 14 // newest FIRMWARE_VER_CODE audited at the pin
)

// knownVersion reports whether a companion FIRMWARE_VER_CODE was audited.
// Newer firmware may change layouts, so its capabilities are disabled, not guessed.
func knownVersion(v byte) bool { return v >= minVersion && v <= pinnedVersion }

// Companion command, response and push codes used beyond the original subset
// (examples/companion_radio/MyMesh.cpp:9-133 at the pin).
const (
	cmdSendSelfAdvert     = 7
	cmdSetRadioParams     = 11
	cmdResetPath          = 13
	cmdShareContact       = 16
	cmdExportContact      = 17
	cmdGetBattAndStorage  = 20
	cmdSetTuningParams    = 21
	cmdDeviceQuery        = 22
	cmdSendLogin          = 26
	cmdSendStatusReq      = 27
	cmdHasConnection      = 28
	cmdLogout             = 29
	cmdGetContactByKey    = 30
	cmdSendTelemetryReq   = 39
	cmdGetCustomVars      = 40
	cmdSetCustomVar       = 41
	cmdGetAdvertPath      = 42
	cmdGetTuningParams    = 43
	cmdGetStats           = 56
	cmdSetAutoAddConfig   = 58
	cmdGetAutoAddConfig   = 59
	cmdGetAllowedRepeatFq = 60
	cmdSetPathHashMode    = 61

	respOK                = 0
	respErr               = 1
	respContact           = 3
	respSent              = 6
	respExportContact     = 11
	respBattAndStorage    = 12
	respDeviceInfo        = 13
	respCustomVars        = 21
	respAdvertPath        = 22
	respTuningParams      = 23
	respStats             = 24
	respAutoAddConfig     = 25
	respAllowedRepeatFreq = 26
	respChannelDataRecv   = 27

	pushLoginSuccess      = 0x85
	pushLoginFail         = 0x86
	pushStatusResponse    = 0x87
	pushTelemetryResponse = 0x8B

	txtTypeCLIData = 1 // src/helpers/TxtDataHelpers.h:7
)

// errorCodes are the RESP_CODE_ERR detail bytes (MyMesh.cpp:135-140).
var errorCodes = map[byte]string{1: "unsupported command", 2: "not found", 3: "table full", 4: "bad state", 5: "file I/O error", 6: "illegal argument"}

// rejected describes a RESP_CODE_ERR frame without echoing request data.
func rejected(what string, p []byte) error {
	if len(p) >= 2 {
		if s, ok := errorCodes[p[1]]; ok {
			return fmt.Errorf("radio rejected %s (%s)", what, s)
		}
	}
	return fmt.Errorf("radio rejected %s", what)
}

// Capabilities lists the administration features enabled for a companion's
// reported FIRMWARE_VER_CODE. A feature is enabled only from the first version
// code at which every companion release carries it (see the version table in
// docs/MESHCORE-COMMANDS.md); shared codes such as 8 are treated conservatively.
type Capabilities struct {
	Version         byte `json:"version"`
	Known           bool `json:"known"`
	Advert          bool `json:"advert"`
	Contacts        bool `json:"contacts"`
	Tuning          bool `json:"tuning"`
	CustomVars      bool `json:"customVars"`
	AdvertPath      bool `json:"advertPath"`
	Storage         bool `json:"storage"`
	TelemetryEnv    bool `json:"telemetryEnv"`
	Stats           bool `json:"stats"`
	AutoAdd         bool `json:"autoAdd"`
	AutoAddMaxHops  bool `json:"autoAddMaxHops"`
	RepeatFreqs     bool `json:"repeatFrequencies"`
	ClientRepeat    bool `json:"clientRepeat"`
	PathHashMode    bool `json:"pathHashMode"`
	RemoteLogin     bool `json:"remoteLogin"`
	RemoteStatus    bool `json:"remoteStatus"`
	RemoteTelemetry bool `json:"remoteTelemetry"`
	RemoteCLI       bool `json:"remoteCli"`
	SelfTelemetry   bool `json:"selfTelemetry"`
	// 0.8 maintenance and identity operations (maintenance.go, identity_key.go).
	Reboot         bool `json:"reboot"`
	FactoryReset   bool `json:"factoryReset"`
	IdentityExport bool `json:"identityExport"`
	IdentityImport bool `json:"identityImport"`
	DevicePIN      bool `json:"devicePin"`
}

// CapabilitiesFor derives the command gates from the command matrix
// (matrix.go: each command's Enabled version); the remaining gates are
// response-layout versions.
func CapabilitiesFor(v byte) Capabilities {
	c := Capabilities{Version: v, Known: knownVersion(v)}
	if !c.Known {
		return c
	}
	on := func(codes ...byte) bool {
		for _, code := range codes {
			if !commandEnabled(code, v) {
				return false
			}
		}
		return true
	}
	c.Advert, c.Contacts = on(cmdSendSelfAdvert), on(cmdGetContactByKey)
	c.RemoteLogin, c.RemoteStatus, c.RemoteCLI = on(cmdSendLogin), on(cmdSendStatusReq), on(2)
	c.CustomVars = on(cmdGetCustomVars, cmdSetCustomVar)
	c.AdvertPath = on(cmdGetAdvertPath)
	// Layout gates: storage in RESP_CODE_BATT_AND_STORAGE and the environment
	// telemetry bits of CMD_SET_OTHER_PARAMS first ship in v6 releases.
	c.Storage, c.TelemetryEnv = v >= 6, v >= 6
	// Remote and self (4-byte) telemetry requests first ship in companion-v1.7.0.
	c.RemoteTelemetry, c.SelfTelemetry = on(cmdSendTelemetryReq), on(cmdSendTelemetryReq)
	c.Tuning = on(cmdSetTuningParams, cmdGetTuningParams)
	c.Stats, c.AutoAdd, c.RepeatFreqs = on(cmdGetStats), on(cmdSetAutoAddConfig, cmdGetAutoAddConfig), on(cmdGetAllowedRepeatFq)
	// DEVICE_INFO byte 80 and the repeat byte of CMD_SET_RADIO_PARAMS are v9+.
	c.ClientRepeat = v >= 9
	c.AutoAddMaxHops, c.PathHashMode = v >= 10, on(cmdSetPathHashMode)
	c.Reboot, c.FactoryReset = on(cmdReboot), on(cmdFactoryReset)
	c.IdentityExport, c.IdentityImport, c.DevicePIN = on(cmdExportPrivateKey), on(cmdImportPrivateKey), on(cmdSetDevicePIN)
	return c
}

// Capabilities reports the gates for the connected companion.
func (c *Client) Capabilities() Capabilities { return CapabilitiesFor(c.Snapshot().Device.Version) }

type opRequest struct {
	fn     func() (any, error, bool)
	result chan opResult
}
type opResult struct {
	v   any
	err error
}

// runOp executes fn on the session worker, serialized with messaging and every
// other command. fn returns (value, error, fatal); a fatal error closes the
// session because the companion's reply stream can no longer be trusted. If the
// worker does not answer within wait, the session is closed so a late reply is
// never attributed to a later request.
func runOp[T any](c *Client, wait time.Duration, fn func() (T, error, bool)) (T, error) {
	var zero T
	if !c.Snapshot().Ready {
		return zero, errors.New("MeshCore not synchronized")
	}
	r := opRequest{fn: func() (any, error, bool) { v, e, f := fn(); return v, e, f }, result: make(chan opResult, 1)}
	select {
	case c.ops <- r:
	case <-c.done:
		return zero, errClosed
	case <-c.stop:
		return zero, errClosed
	case <-time.After(2 * time.Second):
		return zero, errors.New("radio busy; try again")
	}
	select {
	case v := <-r.result:
		t, _ := v.v.(T)
		return t, v.err
	case <-c.done:
		// The worker delivers a result before it closes done, so an operation
		// that ended the session (reboot, factory reset, identity import) still
		// reports its outcome.
		select {
		case v := <-r.result:
			t, _ := v.v.(T)
			return t, v.err
		default:
		}
		return zero, errors.New("operation interrupted; refresh before retrying")
	case <-time.After(wait):
		_ = c.Close()
		return zero, errors.New("operation outcome uncertain; reconnect and verify")
	}
}

// verifyIdentity rereads SELF_INFO and requires the expected public key.
func (c *Client) verifyIdentity(identity string) (Self, error, bool) {
	if identity == "" {
		return Self{}, errors.New("radio identity required"), false
	}
	s, e := c.freshSelf()
	if e != nil {
		return Self{}, e, true
	}
	if s.Key != identity {
		return Self{}, errors.New("radio identity changed; refresh before editing"), false
	}
	return s, nil, false
}

// freshDevice rereads RESP_CODE_DEVICE_INFO. A different model, firmware or
// version means another device answered: the session is unusable.
func (c *Client) freshDevice() (Device, error) {
	p, d, e := c.deviceQuery()
	clear(p) // bytes 4-7 are the BLE PIN
	return d, e
}

// deviceQuery is freshDevice returning the raw frame as well, for the PIN
// comparison in SetDevicePIN. Callers must clear the frame.
func (c *Client) deviceQuery() ([]byte, Device, error) {
	p, e := c.exchange([]byte{cmdDeviceQuery, minVersion}, respDeviceInfo)
	if e != nil {
		return nil, Device{}, e
	}
	d, e := device(p)
	if e != nil {
		clear(p)
		return nil, Device{}, e
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.s.Device
	if d.Version != old.Version || d.Model != old.Model || d.Firmware != old.Firmware || d.MaxChannels != old.MaxChannels {
		clear(p)
		return nil, Device{}, errors.New("radio firmware changed; reconnect")
	}
	c.s.Device = d
	return p, d, nil
}

// decodeKey validates a full 32-byte public key in hex.
func decodeKey(key string) ([]byte, error) {
	k, e := hex.DecodeString(key)
	if e != nil || len(k) != 32 {
		return nil, errors.New("full 32-byte public key required")
	}
	return k, nil
}
