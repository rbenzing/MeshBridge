package meshcore

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Local device maintenance (CMD_REBOOT 19, CMD_FACTORY_RESET 51,
// CMD_SET_DEVICE_PIN 37) and the reconnect checks that follow them. Line
// numbers refer to examples/companion_radio/MyMesh.cpp at the pin unless named.

const (
	cmdReboot       = 19
	cmdSetDevicePIN = 37
	cmdFactoryReset = 51
)

// RiskClass is the approval class of a command or administration operation.
type RiskClass string

const (
	RiskRead        RiskClass = "read"        // no persistent change (message retrieval dequeues)
	RiskWrite       RiskClass = "write"       // persistent setting, verified by readback where the firmware allows
	RiskTransmit    RiskClass = "transmit"    // RF transmission or session action with no readable state
	RiskSecret      RiskClass = "secret"      // returns or carries secret material
	RiskDisruptive  RiskClass = "disruptive"  // interrupts service and ends the session (reboot)
	RiskDestructive RiskClass = "destructive" // irreversible loss of data or identity
)

// Operation names used in results and reconnect expectations.
const (
	OpReboot         = "reboot"
	OpFactoryReset   = "factory-reset"
	OpIdentityExport = "identity-export"
	OpIdentityImport = "identity-import"
	OpDevicePIN      = "device-pin"
	OpRemoteReboot   = "remote-reboot"
	OpRemoteClear    = "remote-clear-stats"
)

// AdminOperation describes one 0.8 administration operation for an approval
// layer: its risk class and the explicit inputs the protocol client requires.
type AdminOperation struct {
	Name     string    `json:"name"`
	Command  byte      `json:"command"`
	Risk     RiskClass `json:"risk"`
	Requires []string  `json:"requires"`
}

// AdminOperations lists the maintenance, identity and remote operations added
// in 0.8 with their risk class. Every one also re-verifies the radio identity.
func AdminOperations() []AdminOperation {
	return []AdminOperation{
		{OpReboot, cmdReboot, RiskDisruptive, []string{"identity", "confirm"}},
		{OpFactoryReset, cmdFactoryReset, RiskDestructive, []string{"identity", "confirm", "acceptDataLoss"}},
		{OpIdentityExport, cmdExportPrivateKey, RiskSecret, []string{"identity", "confirm"}},
		{OpIdentityImport, cmdImportPrivateKey, RiskDestructive, []string{"identity", "key", "confirm", "acceptIdentityReplace"}},
		{OpDevicePIN, cmdSetDevicePIN, RiskWrite, []string{"identity", "pin or resetToDefault", "confirm"}},
		{OpRemoteReboot, 2, RiskDisruptive, []string{"identity", "key", "admin session", "confirm", "acceptStrandRisk"}},
		{OpRemoteClear, 2, RiskWrite, []string{"identity", "key", "admin session", "confirm"}},
	}
}

// Reply windows after a command the firmware does not answer. A valid reboot
// never replies (1503-1507); the only possible reply is an error for an
// unrecognised command, which is immediate. Factory reset formats storage
// first, and firmware before companion-v1.12.0 then replies OK (or ERR 5), so
// its window covers a slow flash format. Tests shorten both.
var (
	rebootSettle = 2 * time.Second
	resetSettle  = 15 * time.Second
)

// ReconnectExpectation is what the next session must find after a maintenance
// operation ended this one. Pass it to CheckReconnect on the new session.
type ReconnectExpectation struct {
	Operation string `json:"operation"`
	// Identity is the public key the radio must report. After a factory reset
	// it is the previous identity, which the radio is expected to lose.
	Identity          string `json:"identity"`
	IdentityMayChange bool   `json:"identityMayChange"`
}

// MaintenanceResult reports a reboot or factory reset. The device cannot
// confirm completion after it restarts, so Verified is false until
// CheckReconnect on a new session succeeds.
type MaintenanceResult struct {
	Operation string    `json:"operation"`
	Risk      RiskClass `json:"risk"`
	// Identity is the public key verified immediately before the command.
	Identity string `json:"identity"`
	Sent     bool   `json:"sent"`
	// Acknowledged: the firmware replied OK (factory reset before companion-v1.12.0 only).
	Acknowledged bool                 `json:"acknowledged"`
	LinkDropped  bool                 `json:"linkDropped"`
	Verified     bool                 `json:"verified"`
	SessionEnded bool                 `json:"sessionEnded"`
	Outcome      string               `json:"outcome"`
	Reconnect    ReconnectExpectation `json:"reconnect"`
	At           time.Time            `json:"at"`
}

// RebootRequest restarts the companion. Risk class: disruptive.
type RebootRequest struct {
	Identity string `json:"identity"`
	Confirm  bool   `json:"confirm"`
}

// FactoryResetRequest erases the companion. Risk class: destructive.
// AcceptDataLoss acknowledges that identity, contacts, channels and settings
// are erased (export the identity key first to restore it afterwards).
type FactoryResetRequest struct {
	Identity       string `json:"identity"`
	Confirm        bool   `json:"confirm"`
	AcceptDataLoss bool   `json:"acceptDataLoss"`
}

// endSession records why the session is about to end; the worker then marks it
// terminal (no Ready, no network proof) and closes the link.
func (c *Client) endSession(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.s.Error == "" {
		c.s.Error = reason
	}
}

// fire writes a command that normally gets no reply and watches the link for
// up to settle. It returns the first non-push reply (nil for silence) and
// whether the link dropped, which is the expected effect of a restart.
func (c *Client) fire(cmd []byte, settle time.Duration) (reply []byte, dropped bool, err error) {
	if err = c.write(cmd); err != nil {
		return nil, false, err
	}
	t := time.NewTimer(settle)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return nil, false, errClosed
		case <-c.readErr:
			// The reader queues every frame before reporting the error, so a
			// reply sent just before the restart (factory reset OK on older
			// firmware) is still waiting here and takes precedence.
			for {
				select {
				case p := <-c.frames:
					if p[0] >= 0x80 {
						c.push(p)
						continue
					}
					return p, true, nil
				default:
					return nil, true, nil
				}
			}
		case <-t.C:
			return nil, false, nil
		case p := <-c.frames:
			if p[0] >= 0x80 {
				c.push(p)
				continue
			}
			return p, false, nil
		}
	}
}

// Reboot restarts the companion after re-verifying its identity
// (CMD_REBOOT [19, "reboot"], 1503-1507: pending contacts are saved, then
// board.reboot(); no reply). The session always ends; reconnect and call
// CheckReconnect with the result's Reconnect, which requires the same identity.
func (c *Client) Reboot(r RebootRequest) (MaintenanceResult, error) {
	return runOp(c, localOpWait, func() (MaintenanceResult, error, bool) {
		if !c.Capabilities().Reboot {
			return MaintenanceResult{}, errors.New("reboot not validated for this companion protocol version"), false
		}
		if !r.Confirm {
			return MaintenanceResult{}, unconfirmed(false), false
		}
		s, e, fatal := c.verifyIdentity(r.Identity)
		if e != nil {
			return MaintenanceResult{}, e, fatal
		}
		out := MaintenanceResult{Operation: OpReboot, Risk: RiskDisruptive, Identity: s.Key, At: time.Now().UTC(),
			Reconnect: ReconnectExpectation{Operation: OpReboot, Identity: s.Key}}
		reply, dropped, e := c.fire(append([]byte{cmdReboot}, "reboot"...), rebootSettle)
		if e != nil {
			c.endSession("reboot command may not have been delivered; reconnect and verify")
			return out, fmt.Errorf("reboot command may not have been delivered: %w", e), true
		}
		out.Sent, out.LinkDropped = true, dropped
		if reply != nil {
			if reply[0] == respErr {
				return MaintenanceResult{}, rejected("reboot", reply), false
			}
			c.endSession("unexpected reply to reboot; reconnect")
			return out, fmt.Errorf("unexpected MeshCore response code %d to reboot; reconnect and verify", reply[0]), true
		}
		out.SessionEnded = true
		out.Outcome = "reboot sent; the radio does not confirm a restart. Reconnect and check the identity."
		c.endSession("radio rebooting on operator request; reconnect")
		return out, nil, true
	})
}

// FactoryReset erases the companion after re-verifying its identity
// (CMD_FACTORY_RESET [51, "reset"], 1956-1968): from companion-v1.12.0 every
// host interface is disabled first, so no reply arrives; DataStore::formatFileSystem
// erases the whole filesystem (examples/companion_radio/DataStore.cpp:166-182,
// plus NVS on ESP32), then the radio reboots after 1 s. Older firmware
// (v7 to companion-v1.11.0) replies OK or ERR 5 after formatting. On the next
// boot the radio creates a new random identity (935-943) and default settings.
// The network proof is discarded before sending; the session always ends.
func (c *Client) FactoryReset(r FactoryResetRequest) (MaintenanceResult, error) {
	return runOp(c, localOpWait, func() (MaintenanceResult, error, bool) {
		if !c.Capabilities().FactoryReset {
			return MaintenanceResult{}, errors.New("factory reset requires companion protocol v7-v14"), false
		}
		if !r.Confirm || !r.AcceptDataLoss {
			return MaintenanceResult{}, errors.New("factory reset requires confirm and acceptDataLoss"), false
		}
		s, e, fatal := c.verifyIdentity(r.Identity)
		if e != nil {
			return MaintenanceResult{}, e, fatal
		}
		out := MaintenanceResult{Operation: OpFactoryReset, Risk: RiskDestructive, Identity: s.Key, At: time.Now().UTC(),
			Reconnect: ReconnectExpectation{Operation: OpFactoryReset, Identity: s.Key, IdentityMayChange: true}}
		c.mu.Lock()
		clear(c.networkSlots)
		c.s.Self.Network = ""
		c.mu.Unlock()
		reply, dropped, e := c.fire(append([]byte{cmdFactoryReset}, "reset"...), resetSettle)
		if e != nil {
			c.endSession("factory reset may not have been delivered; reconnect and verify")
			return out, fmt.Errorf("factory reset command may not have been delivered: %w", e), true
		}
		out.Sent, out.LinkDropped, out.SessionEnded = true, dropped, true
		if reply == nil || reply[0] != respErr || len(reply) < 2 || reply[1] != 1 {
			c.mu.Lock()
			clear(c.remote) // the radio may have lost its identity and contacts
			c.mu.Unlock()
		}
		switch {
		case reply == nil:
			out.Outcome = "factory reset sent; current firmware disables its host interfaces before erasing, so no confirmation is possible. Reconnect: the radio is expected to report a new identity."
		case reply[0] == respOK:
			out.Acknowledged = true
			out.Outcome = "radio confirmed the erase and is rebooting. Reconnect: the radio is expected to report a new identity."
		case reply[0] == respErr && len(reply) >= 2 && reply[1] == 1:
			// ERR_CODE_UNSUPPORTED_CMD: the command was not recognised, nothing erased.
			out.Sent, out.SessionEnded = false, false
			return out, rejected("factory reset", reply), false
		default:
			out.Outcome = "radio reported a failure after starting the erase; storage state is unknown. Reconnect and inspect before any write."
			c.endSession("factory reset failed; reconnect and verify")
			return out, rejected("factory reset", reply), true
		}
		c.endSession("radio erased and rebooting on operator request; reconnect")
		return out, nil, true
	})
}

// ReconnectCheck is the result of CheckReconnect on a new session.
type ReconnectCheck struct {
	Operation        string `json:"operation"`
	PreviousIdentity string `json:"previousIdentity"`
	Identity         string `json:"identity"`
	IdentityChanged  bool   `json:"identityChanged"`
	// Fresh: the radio must be treated as a new device (factory reset).
	Fresh bool `json:"fresh"`
}

// CheckReconnect re-verifies the radio identity on a new, synchronized session
// after a maintenance operation ended the previous one. After a reboot or an
// identity import the radio must report exactly the expected public key; after
// a factory reset any identity is accepted and the radio is reported as fresh.
// It only reads (CMD_APP_START); MeshBridge performs no automatic writes after
// a reconnect.
func (c *Client) CheckReconnect(x ReconnectExpectation) (ReconnectCheck, error) {
	return runOp(c, localOpWait, func() (ReconnectCheck, error, bool) {
		switch x.Operation {
		case OpReboot, OpFactoryReset, OpIdentityImport:
		default:
			return ReconnectCheck{}, errors.New("unknown maintenance operation"), false
		}
		if x.Identity == "" || x.IdentityMayChange != (x.Operation == OpFactoryReset) {
			return ReconnectCheck{}, errors.New("invalid reconnect expectation"), false
		}
		s, e := c.freshSelf()
		if e != nil {
			return ReconnectCheck{}, e, true
		}
		out := ReconnectCheck{Operation: x.Operation, PreviousIdentity: x.Identity, Identity: s.Key, IdentityChanged: s.Key != x.Identity, Fresh: x.IdentityMayChange}
		if out.IdentityChanged && !x.IdentityMayChange {
			return out, errors.New("radio identity differs from the expected identity after " + x.Operation + "; do not write until the device is identified"), false
		}
		// A factory reset always creates a new random identity (MyMesh.cpp:935-943):
		// an unchanged key means the erase most likely did not happen.
		if x.IdentityMayChange && !out.IdentityChanged {
			out.Fresh = false
			return out, errors.New("radio still reports its previous identity: the factory reset was probably not performed; check the device before any write"), false
		}
		return out, nil, false
	})
}

// ---- BLE pairing PIN (CMD_SET_DEVICE_PIN 37) ----

// DevicePINRequest sets the BLE pairing PIN: six digits 100000-999999, or
// ResetToDefault (stored 0: the build's BLE_PIN_CODE, or a random PIN shown on
// the display each boot when the build default is 123456 and a display exists;
// examples/companion_radio/main.cpp:192-206). Risk class: write. The PIN is
// redacted by String, GoString and MarshalJSON and never returned or logged.
type DevicePINRequest struct {
	Identity       string `json:"identity"`
	PIN            string `json:"pin"`
	ResetToDefault bool   `json:"resetToDefault"`
	Confirm        bool   `json:"confirm"`
}

func (r DevicePINRequest) String() string {
	return fmt.Sprintf("{Identity:%s PIN:[redacted] ResetToDefault:%t Confirm:%t}", r.Identity, r.ResetToDefault, r.Confirm)
}
func (r DevicePINRequest) GoString() string { return r.String() }

// Format applies to every verb, so %d or %x cannot print the PIN.
func (r DevicePINRequest) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(r.String())) }
func (r DevicePINRequest) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Identity       string `json:"identity"`
		ResetToDefault bool   `json:"resetToDefault"`
		Confirm        bool   `json:"confirm"`
	}{r.Identity, r.ResetToDefault, r.Confirm})
}

// DevicePINResult never contains the PIN.
type DevicePINResult struct {
	Risk     RiskClass `json:"risk"`
	Verified bool      `json:"verified"`
	Default  bool      `json:"default"`
	Pending  string    `json:"pending"`
}

// pinPending: the BLE interface reads the PIN at boot (examples/companion_radio/main.cpp:192-219).
const pinPending = "stored now; Bluetooth uses it from the next restart"

// pinValue validates the requested PIN like the firmware (1836-1837); older
// firmware (before companion-v1.6.0) stores any value, so the check is local.
func pinValue(r DevicePINRequest) (uint32, error) {
	if r.ResetToDefault {
		if r.PIN != "" {
			return 0, errors.New("give either a PIN or resetToDefault")
		}
		return 0, nil
	}
	if len(r.PIN) != 6 {
		return 0, errors.New("BLE PIN must be six digits, 100000-999999")
	}
	var v uint32
	for i := 0; i < len(r.PIN); i++ {
		d := r.PIN[i]
		if d < '0' || d > '9' {
			return 0, errors.New("BLE PIN must be six digits, 100000-999999")
		}
		v = v*10 + uint32(d-'0')
	}
	if v < 100000 {
		return 0, errors.New("BLE PIN must be six digits, 100000-999999")
	}
	return v, nil
}

// SetDevicePIN stores the BLE pairing PIN ([37, pin u32 LE], 1830-1843). The
// write is verified against RESP_CODE_DEVICE_INFO bytes 4-7, which report the
// stored PIN (1053): the bytes are compared in memory, never decoded into a
// MeshBridge value, and cleared. The new PIN applies from the next boot.
func (c *Client) SetDevicePIN(r DevicePINRequest) (DevicePINResult, error) {
	return runOp(c, localOpWait, func() (DevicePINResult, error, bool) {
		if !c.Capabilities().DevicePIN {
			return DevicePINResult{}, errors.New("BLE PIN not validated for this companion protocol version"), false
		}
		if !r.Confirm {
			return DevicePINResult{}, unconfirmed(false), false
		}
		pin, e := pinValue(r)
		if e != nil {
			return DevicePINResult{}, e, false
		}
		want := le.AppendUint32(nil, pin)
		defer clear(want)
		if _, e, fatal := c.verifyIdentity(r.Identity); e != nil {
			return DevicePINResult{}, e, fatal
		}
		cmd := append([]byte{cmdSetDevicePIN}, want...)
		defer clear(cmd)
		reply, e := c.exchange(cmd, respOK, respErr)
		if e != nil {
			return DevicePINResult{}, e, true
		}
		if reply[0] != respOK {
			return DevicePINResult{}, rejected("BLE PIN", reply), false
		}
		out := DevicePINResult{Risk: RiskWrite, Default: r.ResetToDefault, Pending: pinPending}
		p, _, e := c.deviceQuery()
		if e != nil {
			return out, fmt.Errorf("BLE PIN accepted but not verified: %w", e), true
		}
		defer clear(p)
		if subtle.ConstantTimeCompare(p[4:8], want) != 1 {
			return out, errors.New("BLE PIN readback mismatch; set it again before relying on it"), false
		}
		out.Verified = true
		return out, nil, false
	})
}
