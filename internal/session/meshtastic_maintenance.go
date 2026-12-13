package session

// Meshtastic device maintenance for the connected (local) radio: reboot,
// shutdown, factory resets, node database commands and the fixed position
// (mt.Operations has the firmware behaviour and citations).
//
// Safety contract, as for settings writes (meshtastic_settings.go): the
// operator's node number must match the connected radio; Confirm is required
// and disruptive/destructive operations also need Acknowledge equal to their
// risk class; Revision binds the command to a fresh MeshtasticDeviceState of
// this session; the firmware must be in the validated range; one admin
// exchange at a time with a bounded timeout and no retransmission; the
// outcome is verified (after the restart for rebooting operations) and is
// ErrUnverified when it cannot be determined.
//
// After the command:
//   - reboot: AwaitMeshtasticReboot (higher reboot count, same node) then
//     VerifyMeshtasticOperation re-synchronises and checks identity.
//   - shutdown: the session disconnects; Result.StopReconnect tells the
//     caller not to reconnect automatically (the radio is off).
//   - factory resets: network proofs are discarded before sending; after the
//     restart the radio is a new device (node number may change, it reports
//     region UNSET and must be set up again); nothing is written
//     automatically.
//   - node database reset: verified by the node list after the restart.
//   - node and fixed-position commands (no restart): verified by a fresh
//     configuration synchronisation (and config.position for the fixed
//     position).

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// resyncTimeout bounds a configuration re-synchronisation.
const resyncTimeout = 20 * time.Second

// MeshtasticDeviceState is the fresh state maintenance commands are bound to,
// and the capability record of the connected radio.
type MeshtasticDeviceState struct {
	Local       uint32             `json:"local"`
	Firmware    string             `json:"firmware"`
	Model       string             `json:"model"`
	RebootCount uint32             `json:"rebootCount"`
	Support     mt.FirmwareSupport `json:"support"`
	// Revision binds a MeshtasticCommand to this state; it changes with every
	// reconnect, resynchronisation and reboot.
	Revision   string             `json:"revision"`
	Operations []mt.OperationInfo `json:"operations"`
	Regions    []mt.RegionInfo    `json:"regions"`
}

func (s adminSnapshot) deviceRevision(firmware, model string, rebootCount uint32) string {
	return s.revision("mt-device", binary.LittleEndian.AppendUint32([]byte(firmware+"\x00"+model+"\x00"), rebootCount))
}

// deviceState reads the identity of the current session; the caller holds displayMu.
func (m *Manager) deviceState() (adminSnapshot, MeshtasticDeviceState, error) {
	s, e := m.adminState()
	if e != nil {
		return s, MeshtasticDeviceState{}, e
	}
	m.mu.Lock()
	firmware, model, fg := m.mta.firmware, m.mta.model, m.mta.firmwareGen
	rc := m.mta.rebootCount
	if m.mta.rebootGen != s.g {
		rc = 0
	}
	m.mu.Unlock()
	if fg != s.g {
		firmware, model = "", ""
	}
	return s, MeshtasticDeviceState{Local: s.local, Firmware: firmware, Model: model, RebootCount: rc, Support: mt.CheckFirmware(firmware),
		Revision: s.deviceRevision(firmware, model, rc), Operations: mt.Operations(), Regions: mt.Regions()}, nil
}

// MeshtasticDeviceState reports the connected radio's identity, firmware
// support (validated range and whether writes are allowed) and the
// operations MeshBridge implements. Reads work whatever the firmware.
func (m *Manager) MeshtasticDeviceState() (MeshtasticDeviceState, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	_, st, e := m.deviceState()
	return st, e
}

// MeshtasticCommand is the operator's confirmed request for a maintenance
// operation.
type MeshtasticCommand struct {
	// Local is the node number the operator saw; it must match the radio.
	Local uint32 `json:"local"`
	// Revision comes from MeshtasticDeviceState in this session.
	Revision string `json:"revision"`
	Confirm  bool   `json:"confirm"`
	// Acknowledge must equal the operation's risk class ("disruptive" or
	// "destructive") for those classes.
	Acknowledge mt.Risk `json:"acknowledge,omitempty"`
	// Node is the target of the node database commands.
	Node uint32 `json:"node,omitempty"`
	// KeepFavorites keeps favourite nodes on nodedb-reset.
	KeepFavorites bool `json:"keepFavorites,omitempty"`
	// Position is the set-fixed-position input (location data; never logged).
	Position *mt.FixedPosition `json:"position,omitempty"`
}

// MeshtasticOperationResult is the recordable outcome of a maintenance
// operation. It contains no secrets and no coordinates.
type MeshtasticOperationResult struct {
	Operation string  `json:"operation"`
	Risk      mt.Risk `json:"risk"`
	// Status is "verified" or, for shutdown (nothing to read back),
	// "acknowledged".
	Status string `json:"status"`
	Local  uint32 `json:"local"`
	// NewLocal is the node number after a factory reset (may differ).
	NewLocal uint32 `json:"newLocal,omitempty"`
	Node     uint32 `json:"node,omitempty"`
	Rebooted bool   `json:"rebooted,omitempty"`
	// SessionEnded: the session disconnected (shutdown).
	SessionEnded bool `json:"sessionEnded,omitempty"`
	// StopReconnect: the caller must not reconnect automatically.
	StopReconnect bool `json:"stopReconnect,omitempty"`
	// NewDevice: treat the radio as a new device (factory reset): network
	// proof invalidated, region UNSET, nothing written automatically.
	NewDevice          bool      `json:"newDevice,omitempty"`
	NetworkInvalidated bool      `json:"networkInvalidated,omitempty"`
	Firmware           string    `json:"firmware,omitempty"`
	Detail             string    `json:"detail"`
	Citation           string    `json:"-"` // firmware source reference; never sent to the UI
	Started            time.Time `json:"started"`
	Finished           time.Time `json:"finished"`
}

// MeshtasticOperationStart is the outcome of MeshtasticOperation: Result for
// an operation that is already verified (or acknowledged), Pending for one
// that restarts the radio and must be completed with AwaitMeshtasticReboot
// and VerifyMeshtasticOperation.
type MeshtasticOperationStart struct {
	Result  *MeshtasticOperationResult
	Pending *MeshtasticCommit
}

func (m *Manager) checkCommand(op mt.OperationInfo, c MeshtasticCommand, canReconnect bool) (adminSnapshot, MeshtasticDeviceState, error) {
	if !c.Confirm || c.Revision == "" {
		return adminSnapshot{}, MeshtasticDeviceState{}, errors.New("fresh device state and explicit confirmation required")
	}
	if (op.Risk == mt.RiskDisruptive || op.Risk == mt.RiskDestructive) && c.Acknowledge != op.Risk {
		return adminSnapshot{}, MeshtasticDeviceState{}, fmt.Errorf("%s is %s: acknowledge %q required", op.ID, op.Risk, op.Risk)
	}
	if e := m.transactionBlocked(); e != nil {
		return adminSnapshot{}, MeshtasticDeviceState{}, e
	}
	s, st, e := m.deviceState()
	if e != nil {
		return s, st, e
	}
	if c.Local != s.local {
		return s, st, errors.New("radio identity changed; refresh before sending commands")
	}
	if subtle.ConstantTimeCompare([]byte(c.Revision), []byte(st.Revision)) != 1 {
		return s, st, errors.New("radio state changed or radio reconnected; refresh before sending commands")
	}
	if !st.Support.InRange {
		return s, st, errors.New(st.Support.Reason)
	}
	if op.Reboots && !canReconnect {
		return s, st, fmt.Errorf("%s restarts the radio; connect with automatic reconnect so it can be verified", op.ID)
	}
	return s, st, nil
}

func (c MeshtasticCommand) args() mt.OperationArgs {
	return mt.OperationArgs{Seconds: mt.FirmwareRebootDelaySeconds, Node: c.Node, KeepFavorites: c.KeepFavorites, Position: c.Position}
}

// MeshtasticOperation validates and sends one maintenance operation (see the
// file comment for the contract and what follows each operation).
func (m *Manager) MeshtasticOperation(op string, c MeshtasticCommand, canReconnect bool) (MeshtasticOperationStart, error) {
	info, e := mt.OperationOf(op)
	if e != nil {
		return MeshtasticOperationStart{}, e
	}
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, _, e := m.checkCommand(info, c, canReconnect)
	if e != nil {
		return MeshtasticOperationStart{}, e
	}
	args := c.args()
	if _, e = mt.OperationMessage(op, s.local, args, nil); e != nil { // validate before anything changes
		return MeshtasticOperationStart{}, e
	}
	res := &MeshtasticOperationResult{Operation: op, Risk: info.Risk, Local: s.local, Node: c.Node, Citation: info.Citation, Started: time.Now().UTC()}
	if info.InvalidatesNetwork {
		m.invalidateAllNetwork(s.g)
		res.NetworkInvalidated = true
	}
	m.mu.Lock()
	rc := m.mta.rebootCount
	if m.mta.rebootGen != s.g {
		rc = 0
	}
	if info.Reboots && m.generation == s.g {
		m.mta.pending = true
	}
	m.mu.Unlock()
	t := &MeshtasticCommit{op: op, args: args, local: s.local, generation: s.g, rebootCount: rc, committed: time.Now(), started: res.Started}
	_, e = m.adminExchange(s.g, s.local, "", func(id uint32) ([]byte, error) { return mt.OperationRequest(s.local, id, op, args, nil) })
	var nak routingError
	if errors.As(e, &nak) {
		if info.Reboots {
			m.clearPending()
		}
		return MeshtasticOperationStart{}, fmt.Errorf("not executed: %s: %w", op, e)
	}
	switch {
	case info.Reboots:
		// A missing acknowledgement (expected over Bluetooth when firmware
		// disables it first) is not retried: the restart and verification decide.
		return MeshtasticOperationStart{Pending: t}, nil
	case e != nil:
		return MeshtasticOperationStart{}, fmt.Errorf("%w: %s: outcome unknown (%v); read the radio state before retrying", ErrUnverified, op, e)
	case info.EndsSession:
		_ = m.Disconnect()
		res.Status, res.SessionEnded, res.StopReconnect = "acknowledged", true, true
		res.Detail = fmt.Sprintf("the radio acknowledged the shutdown and powers off in %d s; it cannot be read back. The session was closed; do not reconnect automatically", mt.FirmwareRebootDelaySeconds)
		res.Finished = time.Now().UTC()
		return MeshtasticOperationStart{Result: res}, nil
	}
	if e = m.verifyNodeCommand(s, op, args, res); e != nil {
		return MeshtasticOperationStart{}, e
	}
	return MeshtasticOperationStart{Result: res}, nil
}

func (m *Manager) clearPending() {
	m.mu.Lock()
	m.mta.pending = false
	m.mu.Unlock()
}

// invalidateAllNetwork discards every network proof of generation g (before
// a command that changes RF and channel identity, such as a factory reset).
func (m *Manager) invalidateAllNetwork(g uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation != g {
		return
	}
	m.networkLoRa, m.network = "", ""
	for k := range m.networkSlots {
		m.networkSlots[k] = ""
	}
}

// resync requests the configuration again on the same link (want_config_id
// with a fresh nonce, PhoneAPI.cpp:185-189) and returns the NodeInfo records
// it reported. Outstanding revisions become stale (the nonce changes). The
// caller holds displayMu.
func (m *Manager) resync(g uint64) (map[uint32]*pb.NodeInfo, error) {
	nonce, e := randomID()
	if e != nil {
		return nil, e
	}
	m.mu.Lock()
	if m.generation != g || m.link == nil || !m.ready {
		m.mu.Unlock()
		return nil, errors.New("local radio changed or disconnected")
	}
	m.nonce, m.ready = nonce, false
	m.mta.syncStarted, m.mta.syncGen = time.Now(), g
	m.mu.Unlock()
	f, e := mt.Frame(mt.ConfigRequest(nonce))
	if e == nil {
		e = m.write(g, f, true)
	}
	if e != nil {
		m.closeLost(g)
		return nil, fmt.Errorf("resynchronisation failed: %w", e)
	}
	deadline := time.Now().Add(resyncTimeout)
	for {
		m.mu.Lock()
		valid, ready := m.generation == g && m.link != nil, m.ready
		var nodes map[uint32]*pb.NodeInfo
		if ready && m.mta.syncGen == g {
			nodes = make(map[uint32]*pb.NodeInfo, len(m.mta.syncNodes))
			for k, v := range m.mta.syncNodes {
				nodes[k] = v
			}
		}
		m.mu.Unlock()
		switch {
		case !valid:
			return nil, errors.New("radio disconnected during resynchronisation")
		case ready:
			return nodes, nil
		case time.Now().After(deadline):
			m.closeGeneration(g)
			return nil, errors.New("resynchronisation timed out; the link was closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// verifyNodeCommand verifies a node-database or fixed-position command (no
// restart) by a fresh synchronisation and, for the fixed position, a read of
// config.position. The caller holds displayMu.
func (m *Manager) verifyNodeCommand(s adminSnapshot, op string, a mt.OperationArgs, res *MeshtasticOperationResult) error {
	unverified := func(format string, v ...any) error {
		return fmt.Errorf("%w: %s acknowledged, but %s; read the radio state before retrying", ErrUnverified, op, fmt.Sprintf(format, v...))
	}
	if op == mt.OpSetFixedPosition || op == mt.OpRemoveFixedPosition {
		reply, v, e := m.readSection(s, "config.position", false)
		if e != nil {
			return unverified("config.position could not be read (%v)", e)
		}
		clear(reply.Config)
		clear(reply.Passkey)
		if want := op == mt.OpSetFixedPosition; sectionField(v.SectionView, "fixed_position") != want {
			return unverified("position.fixed_position is not %t", want)
		}
	}
	nodes, e := m.resync(s.g)
	if e != nil {
		return unverified("the node database could not be re-read (%v)", e)
	}
	n := nodes[a.Node]
	switch op {
	case mt.OpRemoveNode:
		if n != nil {
			return unverified("the radio still lists node %08x", a.Node)
		}
		m.mu.Lock()
		if m.generation == s.g {
			delete(m.nodes, a.Node)
		}
		m.mu.Unlock()
		res.Detail = fmt.Sprintf("node %08x is no longer in the radio's node database (it reappears if heard again)", a.Node)
	case mt.OpSetFavoriteNode, mt.OpRemoveFavoriteNode:
		want := op == mt.OpSetFavoriteNode
		if n == nil || n.GetIsFavorite() != want {
			return unverified("node %08x is not reported with is_favorite = %t (firmware ignores unknown nodes)", a.Node, want)
		}
		res.Detail = fmt.Sprintf("node %08x is_favorite = %t", a.Node, want)
	case mt.OpSetIgnoredNode, mt.OpRemoveIgnoredNode:
		want := op == mt.OpSetIgnoredNode
		if n == nil || n.GetIsIgnored() != want {
			return unverified("node %08x is not reported with is_ignored = %t (firmware ignores unknown nodes)", a.Node, want)
		}
		res.Detail = fmt.Sprintf("node %08x is_ignored = %t", a.Node, want)
	case mt.OpSetFixedPosition:
		if !mt.PositionMatches(nodes[s.local].GetPosition(), *a.Position) {
			return unverified("the local node does not report the requested position")
		}
		res.Detail = "position.fixed_position is set and the local node reports the requested coordinates"
	case mt.OpRemoveFixedPosition:
		if mt.HasCoordinates(nodes[s.local].GetPosition()) {
			return unverified("the local node still reports coordinates")
		}
		res.Detail = "position.fixed_position is cleared and the local node reports no coordinates"
	}
	res.Status, res.Finished = "verified", time.Now().UTC()
	return nil
}

func sectionField(v mt.SectionView, path string) any {
	for _, f := range v.Fields {
		if f.Path == path {
			return f.Value
		}
	}
	return nil
}

// VerifyMeshtasticOperation completes a restarting operation after
// AwaitMeshtasticReboot: it checks the new session and the operation's
// effect. Errors after the command was sent wrap ErrUnverified.
func (m *Manager) VerifyMeshtasticOperation(t *MeshtasticCommit) (MeshtasticOperationResult, error) {
	m.clearPending()
	info, e := mt.OperationOf(t.op)
	if e != nil {
		return MeshtasticOperationResult{}, errors.New("not a maintenance operation")
	}
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, st, e := m.deviceState()
	if e != nil {
		return MeshtasticOperationResult{}, fmt.Errorf("%w: %s: the radio is not synchronised (%v)", ErrUnverified, t.op, e)
	}
	res := MeshtasticOperationResult{Operation: t.op, Risk: info.Risk, Local: t.local, Rebooted: true, Firmware: st.Firmware, Citation: info.Citation,
		Started: t.started, NetworkInvalidated: info.InvalidatesNetwork, NewDevice: info.NewDevice}
	unverified := func(format string, v ...any) error {
		return fmt.Errorf("%w: %s: the radio restarted, but %s", ErrUnverified, t.op, fmt.Sprintf(format, v...))
	}
	switch t.op {
	case mt.OpReboot:
		if s.local != t.local {
			return res, unverified("a different node %08x answered", s.local)
		}
		res.Detail = fmt.Sprintf("the radio restarted (reboot count %d) and synchronised", st.RebootCount)
	case mt.OpFactoryResetConfig, mt.OpFactoryResetDevice:
		res.NewLocal = s.local
		reply, v, e := m.readSection(s, "config.lora", false)
		if e != nil {
			return res, unverified("config.lora could not be read (%v)", e)
		}
		clear(reply.Config)
		clear(reply.Passkey)
		if region := sectionField(v.SectionView, "region"); region != "UNSET" {
			return res, unverified("it reports region %v instead of the factory value UNSET", region)
		}
		res.Detail = fmt.Sprintf("the radio came back in factory state (region UNSET, node %08x); treat it as a new device and set it up again", s.local)
	case mt.OpNodeDBReset:
		if s.local != t.local {
			return res, unverified("a different node %08x answered", s.local)
		}
		// Firmware keeps favourites when asked and always for CLIENT_BASE,
		// ROUTER and ROUTER_LATE (AdminModule.cpp:317-320).
		keep := t.args.KeepFavorites
		if !keep {
			reply, v, e := m.readSection(s, "config.device", false)
			if e != nil {
				return res, unverified("config.device could not be read (%v)", e)
			}
			clear(reply.Config)
			clear(reply.Passkey)
			role := sectionField(v.SectionView, "role")
			keep = role == "CLIENT_BASE" || role == "ROUTER" || role == "ROUTER_LATE"
		}
		m.mu.Lock()
		var extra []string
		if m.mta.syncGen == s.g {
			for num, n := range m.mta.syncNodes {
				if num != s.local && !(keep && n.GetIsFavorite()) {
					extra = append(extra, fmt.Sprintf("%08x", num))
				}
			}
		}
		m.mu.Unlock()
		if len(extra) > 0 {
			return res, unverified("it lists %d other node(s) (%s); they may have been heard since the restart", len(extra), strings.Join(extra, ", "))
		}
		res.Detail = "the node database holds only the local node"
		if keep {
			res.Detail += " and favourites"
		}
	}
	res.Status, res.Finished = "verified", time.Now().UTC()
	return res, nil
}

// RunMeshtasticOperation runs an operation to completion, including the
// restart wait. Use it only when the caller reconnects the radio
// automatically and holds no lock the reconnect needs.
func (m *Manager) RunMeshtasticOperation(op string, c MeshtasticCommand) (MeshtasticOperationResult, error) {
	start, e := m.MeshtasticOperation(op, c, true)
	if e != nil {
		return MeshtasticOperationResult{}, e
	}
	if start.Result != nil {
		return *start.Result, nil
	}
	if e = m.AwaitMeshtasticReboot(start.Pending, nil); e != nil {
		return MeshtasticOperationResult{}, e
	}
	return m.VerifyMeshtasticOperation(start.Pending)
}
