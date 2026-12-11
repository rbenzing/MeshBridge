package meshcore

import (
	"errors"
	"time"
)

// Remote maintenance over an admin CLI session (CMD_SEND_TXT_MSG with
// TXT_TYPE_CLI_DATA). Source files are in src/helpers/ unless named.
//
// Reviewed CommonCLI commands that change node state outside the allowlist:
//   - reboot (CommonCLI.cpp:196-197): implemented, RemoteReboot (disruptive).
//   - clear stats (CommonCLI.cpp:281-283): implemented, RemoteClearStats (write),
//     repeaters and room servers only.
//   - poweroff/shutdown (194-195): excluded. The node stays off until someone
//     restores power on site; nothing over RF can undo it.
//   - erase (288-290): excluded. CommonCLI accepts it only from the serial
//     console (sender_timestamp == 0), so it cannot work remotely.
//   - clkreboot (198-201): excluded. It sets the clock back to 15 May 2024 and
//     reboots; a node clock moved backwards stamps adverts and replies older than
//     ones already seen, and MeshBridge never moves clocks backwards (the local
//     companion refuses it too, examples/companion_radio/MyMesh.cpp:1282).
//   - start ota (221-224): excluded. It starts the board's OTA service (Wi-Fi
//     or BLE DFU) and waits for an image delivered on site; MeshBridge cannot
//     complete or verify it over RF, and the firmware manager owns flashing.
//   - log erase (432-434): excluded. The packet log can only be read from the
//     serial console (435-437), so an erase cannot be verified remotely and
//     destroys on-site diagnostic evidence.

// RemoteRebootRequest restarts a logged-in node. Risk class: disruptive.
// AcceptStrandRisk acknowledges that the node may not come back on the
// companion's current radio settings (a pending `radio` change takes effect).
type RemoteRebootRequest struct {
	Identity         string `json:"identity"`
	Key              string `json:"key"`
	Confirm          bool   `json:"confirm"`
	AcceptStrandRisk bool   `json:"acceptStrandRisk"`
}

// RemoteRebootResult is always unverified: a node that restarts cannot answer
// the request. Dispatched means the companion queued the CLI line for
// transmission (RESP_CODE_SENT); the remote sends no acknowledgement for
// CLI_DATA. Confirm the restart later by logging in again: RemoteStatus
// UptimeSecs restarts from zero.
type RemoteRebootResult struct {
	Key        string    `json:"key"`
	Risk       RiskClass `json:"risk"`
	Dispatched bool      `json:"dispatched"`
	Verified   bool      `json:"verified"`
	Outcome    string    `json:"outcome"`
	// StoredRadio is the node's stored `radio` (freq,bw,sf,cr) read just
	// before the reboot: the modem it uses after restarting
	// (CommonRadioPrefs.cpp:48-74 stores until reboot).
	StoredRadio           string    `json:"storedRadio"`
	RadioMatchesCompanion bool      `json:"radioMatchesCompanion"`
	SessionDropped        bool      `json:"sessionDropped"`
	SentAt                time.Time `json:"sentAt"`
}

// RemoteReboot sends one "reboot" CLI line to a node with an admin session and
// waits one bounded reply window. CommonCLI calls board->reboot() before any
// reply is formed (CommonCLI.cpp:196-197; the reply is sent after
// handleCommand returns, simple_repeater/MyMesh.cpp:873-893), so silence is the
// expected outcome; a correlated reply means the node did not restart. The
// local session for the node is discarded either way on silence. Single
// attempt: MeshBridge never retransmits.
func (c *Client) RemoteReboot(r RemoteRebootRequest) (RemoteRebootResult, error) {
	return runOp(c, remoteOpWait, func() (RemoteRebootResult, error, bool) {
		if !r.Confirm || !r.AcceptStrandRisk {
			return RemoteRebootResult{}, errors.New("remote reboot requires confirm and acceptStrandRisk"), false
		}
		k, radio, e, fatal := c.cliTarget(r.Identity, r.Key, "radio")
		if e != nil {
			return RemoteRebootResult{}, e, fatal
		}
		stored, e, fatal := c.readValue(k, radio)
		if e != nil {
			return RemoteRebootResult{}, e, fatal
		}
		out := RemoteRebootResult{Key: r.Key, Risk: RiskDisruptive, StoredRadio: stored}
		if rf, ok := parseRemoteRadio(stored); ok {
			self := c.Snapshot().Self.RF()
			d := int64(rf.FrequencyKHz) - int64(self.FrequencyKHz)
			out.RadioMatchesCompanion = d >= -1 && d <= 1 && rf.BandwidthHz == self.BandwidthHz && rf.SF == self.SF && rf.CR == self.CR
		}
		out.SentAt = time.Now().UTC()
		_, e, fatal = c.remoteCLI(k, "reboot")
		switch {
		case e == nil:
			return out, errors.New("remote node replied instead of restarting; it was not rebooted"), false
		case !errors.Is(e, errRemoteTimeout):
			return RemoteRebootResult{}, e, fatal
		}
		out.Dispatched, out.SessionDropped = true, true
		out.Outcome = "reboot sent once; the node cannot confirm a restart. Log in again and check its uptime."
		c.mu.Lock()
		delete(c.remote, r.Key)
		c.mu.Unlock()
		return out, nil, false
	})
}

// RemoteClearStatsRequest resets a repeater's or room server's counters.
// Risk class: write (the counters are lost; settings are untouched).
type RemoteClearStatsRequest struct {
	Identity string `json:"identity"`
	Key      string `json:"key"`
	Confirm  bool   `json:"confirm"`
}

// RemoteClearStatsResult: Confirmed means the node returned the exact reply
// CommonCLI writes after clearStats() (CommonCLI.cpp:281-283). The counters
// keep running, so a later RemoteStatus is not an exact readback.
type RemoteClearStatsResult struct {
	Key       string    `json:"key"`
	Risk      RiskClass `json:"risk"`
	Confirmed bool      `json:"confirmed"`
}

const clearStatsReply = "(OK - stats reset)"

// RemoteClearStats sends "clear stats" over an admin session.
func (c *Client) RemoteClearStats(r RemoteClearStatsRequest) (RemoteClearStatsResult, error) {
	return runOp(c, remoteOpWait, func() (RemoteClearStatsResult, error, bool) {
		if !r.Confirm {
			return RemoteClearStatsResult{}, unconfirmed(false), false
		}
		k, _, e, fatal := c.cliTarget(r.Identity, r.Key, "radio")
		if e != nil {
			return RemoteClearStatsResult{}, e, fatal
		}
		// cliTarget verified that the session's role equals the freshly read role.
		if s, _ := c.session(r.Key); s.Role != RoleRepeater && s.Role != RoleRoom {
			return RemoteClearStatsResult{}, errors.New("clearing statistics is supported on repeaters and room servers only"), false
		}
		reply, e, fatal := c.remoteCLI(k, "clear stats")
		if e != nil {
			return RemoteClearStatsResult{}, e, fatal
		}
		if reply != clearStatsReply {
			return RemoteClearStatsResult{}, errors.New("remote node did not confirm clearing its statistics"), false
		}
		return RemoteClearStatsResult{Key: r.Key, Risk: RiskWrite, Confirmed: true}, nil, false
	})
}
