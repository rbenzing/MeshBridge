package session

// Remote administration of another Meshtastic node over the mesh, relayed by
// the connected radio with PKI-encrypted admin messages (firmware facts and
// citations in internal/protocol/meshtastic/remote.go).
//
// Contract: the target is named explicitly by node number and the public key
// the operator confirmed, which must equal the key the local radio stores for
// it (the radio refuses PKI otherwise); the remote firmware version is read
// first and writes are refused outside the validated range; one exchange at a
// time, a single attempt per request with a bounded timeout and no
// retransmission; every write is verified by a second read; when no answer
// arrives after a write was sent the error wraps ErrUnverified. Changes that
// can cut the node off (StrandRisk) need ConfirmStrandRisk. Session passkeys
// are used only within one operation and never returned or logged. Remote
// writes never use edit transactions: a set that firmware answers with a
// restart is saved first (AdminModule.cpp:1364-1374), so the second read
// follows the restart window.

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

const (
	// DefaultRemoteTimeout bounds one remote admin exchange (mesh round trip).
	DefaultRemoteTimeout = 60 * time.Second
	// DefaultRemoteSettle is the wait after a remote restart before the second
	// read: DEFAULT_REBOOT_SECONDS plus boot time.
	DefaultRemoteSettle = mt.FirmwareRebootDelaySeconds*time.Second + 30*time.Second
)

// SetMeshtasticRemoteTiming changes the remote exchange timeout and the
// restart settle time (defaults DefaultRemoteTimeout, DefaultRemoteSettle).
func (m *Manager) SetMeshtasticRemoteTiming(timeout, settle time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mta.remoteTimeout, m.mta.remoteSettle = timeout, settle
}

func (m *Manager) remoteTiming() (time.Duration, time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, s := m.mta.remoteTimeout, m.mta.remoteSettle
	if t == 0 {
		t = DefaultRemoteTimeout
	}
	if s == 0 {
		s = DefaultRemoteSettle
	}
	return t, s
}

// remoteResultLocked matches a reply to a pending remote exchange.
func remoteResultLocked(p *displayPending, u mt.Update, r *displayResult) bool {
	if a := u.AdminDisplay; a != nil {
		if p.write || a.From != p.remote || a.To != p.local || a.RequestID != p.id || a.Section != p.section {
			return false
		}
		r.reply = a
		return true
	}
	if u.Type != "routing" || u.RequestID != p.id || u.RoutingTo != p.local {
		return false
	}
	switch {
	case u.RoutingFrom == p.remote && u.RoutingCode != 0:
		r.err = remoteRoutingError(u.RoutingCode)
	case u.RoutingFrom == p.remote:
		return p.write // the target's own ACK (AdminModule.cpp:558-561)
	case u.RoutingFrom == p.local && u.RoutingCode != 0:
		r.err = relayError(u.RoutingCode)
	default:
		return false // implicit relay ACK: not an answer from the target
	}
	return true
}

// notSent reports local router failures raised before transmission
// (Router.cpp:630-695): the request never left the radio.
func notSent(e error) bool {
	var re relayError
	if !errors.As(e, &re) {
		return false
	}
	switch pb.Routing_Error(re) {
	case pb.Routing_PKI_FAILED, pb.Routing_PKI_SEND_FAIL_PUBLIC_KEY, pb.Routing_NO_CHANNEL, pb.Routing_TOO_LARGE:
		return true
	}
	return false
}

// remoteTarget checks the target against the local session; the caller holds displayMu.
func (m *Manager) remoteTarget(t mt.RemoteTarget) (adminSnapshot, error) {
	s, e := m.adminState()
	if e != nil {
		return s, e
	}
	if e = t.Validate(s.local); e != nil {
		return s, e
	}
	m.mu.Lock()
	var n *pb.NodeInfo
	if m.mta.syncGen == s.g {
		n = m.mta.syncNodes[t.Node]
	}
	m.mu.Unlock()
	switch key := n.GetUser().GetPublicKey(); {
	case n == nil:
		return s, fmt.Errorf("node %08x is not in the radio's node database; it cannot be administered", t.Node)
	case len(key) != 32:
		return s, fmt.Errorf("the radio has no public key for node %08x, so it cannot administer it remotely", t.Node) // PKI admin: Router.cpp:661-665
	case subtle.ConstantTimeCompare(key, t.PublicKey) != 1:
		return s, fmt.Errorf("the confirmed public key differs from the key the radio stores for node %08x; confirm the node identity again", t.Node)
	}
	return s, nil
}

func nodeBytes(t mt.RemoteTarget) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, t.Node), t.PublicKey...)
}

// remoteMetadata reads the target's DeviceMetadata (and a session passkey the
// caller must clear).
func (m *Manager) remoteMetadata(s adminSnapshot, t mt.RemoteTarget) (mt.RemoteMetadata, []byte, error) {
	timeout, _ := m.remoteTiming()
	a, e := m.exchange(s.g, s.local, t.Node, mt.MetadataSection, timeout, func(id uint32) ([]byte, error) { return mt.RemoteMetadataRequest(s.local, id, t) })
	if e != nil {
		return mt.RemoteMetadata{}, nil, e
	}
	md, e := mt.DecodeMetadata(a.Config)
	if e != nil {
		clear(a.Passkey)
		return mt.RemoteMetadata{}, nil, e
	}
	return md, a.Passkey, nil
}

// remoteRead reads one section of the target; the caller clears the reply.
func (m *Manager) remoteRead(s adminSnapshot, t mt.RemoteTarget, section string) (*mt.AdminDisplayReply, MeshtasticSection, error) {
	timeout, _ := m.remoteTiming()
	a, e := m.exchange(s.g, s.local, t.Node, section, timeout, func(id uint32) ([]byte, error) { return mt.RemoteReadSectionRequest(s.local, id, t, section) })
	if e != nil {
		return nil, MeshtasticSection{}, e
	}
	v, e := mt.DecodeSection(section, a.Config, mt.ViewOptions{IncludeSecrets: true})
	if e != nil {
		clear(a.Config)
		clear(a.Passkey)
		return nil, MeshtasticSection{}, e
	}
	out := MeshtasticSection{Local: s.local, Revision: s.revision("mt-remote-"+section, append(nodeBytes(t), a.Config...)), SectionView: v}
	if fe, err := mt.FirmwareEffectOf(section); err == nil {
		out.Firmware = &fe
	}
	return a, out, nil
}

// MeshtasticRemoteState is a remote node's firmware and the write gate.
type MeshtasticRemoteState struct {
	Node     uint32             `json:"node"`
	Firmware string             `json:"firmware"`
	Model    string             `json:"model"`
	Support  mt.FirmwareSupport `json:"support"`
}

// MeshtasticRemoteState reads the remote node's DeviceMetadata (risk: read).
func (m *Manager) MeshtasticRemoteState(t mt.RemoteTarget) (MeshtasticRemoteState, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.remoteTarget(t)
	if e != nil {
		return MeshtasticRemoteState{}, e
	}
	md, key, e := m.remoteMetadata(s, t)
	clear(key)
	if e != nil {
		return MeshtasticRemoteState{}, e
	}
	return MeshtasticRemoteState{Node: t.Node, Firmware: md.Firmware, Model: md.Model, Support: mt.CheckFirmware(md.Firmware)}, nil
}

// MeshtasticRemoteSection reads one settings section of a remote node (risk:
// read). Secrets are always redacted for remote nodes.
func (m *Manager) MeshtasticRemoteSection(t mt.RemoteTarget, section string) (MeshtasticSection, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.remoteTarget(t)
	if e != nil {
		return MeshtasticSection{}, e
	}
	a, v, e := m.remoteRead(s, t, section)
	if e != nil {
		return MeshtasticSection{}, e
	}
	clear(a.Config)
	clear(a.Passkey)
	return redacted(v), nil
}

// MeshtasticRemoteEdit changes one section of a remote node. Revision and
// Expected come from MeshtasticRemoteSection in this session.
type MeshtasticRemoteEdit struct {
	Local    uint32          `json:"local"`
	Target   mt.RemoteTarget `json:"target"`
	Section  string          `json:"section"`
	Revision string          `json:"revision"`
	Expected map[string]any  `json:"expected"`
	Changes  map[string]any  `json:"changes"`
	Confirm  bool            `json:"confirm"`
	// ConfirmReboot: the set makes the remote node restart.
	ConfirmReboot bool `json:"confirmReboot"`
	// ConfirmStrandRisk: the change can cut the node off (mt.StrandRisk).
	ConfirmStrandRisk bool `json:"confirmStrandRisk"`
	AllowSecrets      bool `json:"allowSecrets"`
}

// MeshtasticRemotePlan is how a remote edit would be written.
type MeshtasticRemotePlan struct {
	mt.WritePlan
	StrandRisk   bool   `json:"strandRisk"`
	StrandReason string `json:"strandReason,omitempty"`
}

// MeshtasticRemoteResult is the recordable outcome of a remote write or reboot.
type MeshtasticRemoteResult struct {
	Node      uint32  `json:"node"`
	Operation string  `json:"operation"` // "write" or "reboot"
	Section   string  `json:"section,omitempty"`
	Risk      mt.Risk `json:"risk"`
	// Status is "verified" (write read back) or "reachable" (reboot: the node
	// answered after the restart window; a remote restart cannot be proven).
	Status   string                `json:"status"`
	Plan     *MeshtasticRemotePlan `json:"plan,omitempty"`
	Rebooted bool                  `json:"rebooted,omitempty"` // a restart was expected
	Firmware string                `json:"firmware"`
	Before   *MeshtasticSection    `json:"before,omitempty"`
	After    *MeshtasticSection    `json:"after,omitempty"`
	Detail   string                `json:"detail"`
	Started  time.Time             `json:"started"`
	Finished time.Time             `json:"finished"`
}

type remotePrepared struct {
	s      adminSnapshot
	reply  *mt.AdminDisplayReply
	before MeshtasticSection
	out    []byte
	want   mt.SectionView
	plan   MeshtasticRemotePlan
	meta   mt.RemoteMetadata
}

func (p *remotePrepared) clear() {
	if p.reply != nil {
		clear(p.reply.Config)
		clear(p.reply.Passkey)
	}
	clear(p.out)
}

// prepareRemote gates, reads and plans a remote edit; strict also enforces
// confirmation, revision and expected values. The caller holds displayMu.
func (m *Manager) prepareRemote(edit MeshtasticRemoteEdit, strict bool) (*remotePrepared, error) {
	if _, e := mt.FirmwareEffectOf(edit.Section); e != nil {
		return nil, e
	}
	if len(edit.Changes) == 0 {
		return nil, errors.New("no changes requested")
	}
	if strict && (!edit.Confirm || edit.Revision == "") {
		return nil, errors.New("fresh remote read, changes and explicit confirmation required")
	}
	s, e := m.remoteTarget(edit.Target)
	if e != nil {
		return nil, e
	}
	if edit.Local != s.local {
		return nil, errors.New("radio identity changed; refresh before editing")
	}
	if e = m.writeGate(s.g); e != nil {
		return nil, e
	}
	md, key, e := m.remoteMetadata(s, edit.Target)
	clear(key)
	if e != nil {
		return nil, fmt.Errorf("remote firmware check: %w", e)
	}
	if f := mt.CheckFirmware(md.Firmware); !f.InRange {
		return nil, fmt.Errorf("node %08x: %s", edit.Target.Node, f.Reason)
	}
	a, before, e := m.remoteRead(s, edit.Target, edit.Section)
	if e != nil {
		return nil, e
	}
	p := &remotePrepared{s: s, reply: a, before: before, meta: md}
	fail := func(e error) (*remotePrepared, error) { p.clear(); return nil, e }
	if strict {
		if subtle.ConstantTimeCompare([]byte(before.Revision), []byte(edit.Revision)) != 1 {
			return fail(errors.New("remote settings changed or radio reconnected; refresh before editing"))
		}
		if e = checkExpected(MeshtasticEdit{Section: edit.Section, Expected: edit.Expected, Changes: edit.Changes}, before.SectionView); e != nil {
			return fail(e)
		}
	}
	if p.out, _, e = mt.EditSection(edit.Section, a.Config, edit.Changes, mt.EditOptions{AllowSecrets: edit.AllowSecrets}); e != nil {
		return fail(e)
	}
	if p.want, e = mt.DecodeSection(edit.Section, p.out, mt.ViewOptions{IncludeSecrets: true}); e != nil {
		return fail(e)
	}
	if same, _ := mt.SameView(p.want, before.SectionView); same {
		return fail(errors.New("requested values equal the current settings; nothing to write"))
	}
	plan, e := mt.PlanWrite(edit.Section, a.Config, p.out)
	if e != nil {
		return fail(e)
	}
	plan.Strategy = "remote"
	if plan.Reboot {
		plan.Reason += "; the remote node saves the change and restarts"
	}
	var changed []string
	for i, f := range p.want.Fields {
		if same, _ := mt.SameView(mt.SectionView{Fields: []mt.FieldValue{f}}, mt.SectionView{Fields: []mt.FieldValue{before.Fields[i]}}); !same {
			changed = append(changed, f.Path)
		}
	}
	p.plan = MeshtasticRemotePlan{WritePlan: plan}
	p.plan.StrandRisk, p.plan.StrandReason = mt.StrandRisk(edit.Section, changed)
	return p, nil
}

// PlanMeshtasticRemote reports how a remote edit would be written (reads only).
func (m *Manager) PlanMeshtasticRemote(edit MeshtasticRemoteEdit) (MeshtasticRemotePlan, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	p, e := m.prepareRemote(edit, false)
	if e != nil {
		return MeshtasticRemotePlan{}, e
	}
	defer p.clear()
	return p.plan, nil
}

// waitRemote waits d unless the local session ends; the caller holds displayMu.
func (m *Manager) waitRemote(g uint64, d time.Duration) error {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		m.mu.Lock()
		ok := m.generation == g && m.link != nil
		m.mu.Unlock()
		if !ok {
			return errors.New("local radio disconnected")
		}
	}
	return nil
}

// WriteMeshtasticRemote writes one section of a remote node (risk: write)
// and verifies it with a second read (after the restart window when the set
// restarts the node).
func (m *Manager) WriteMeshtasticRemote(edit MeshtasticRemoteEdit) (MeshtasticRemoteResult, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	started := time.Now().UTC()
	p, e := m.prepareRemote(edit, true)
	if e != nil {
		return MeshtasticRemoteResult{}, e
	}
	defer p.clear()
	if p.plan.StrandRisk && !edit.ConfirmStrandRisk {
		return MeshtasticRemoteResult{}, fmt.Errorf("this change can cut node %08x off (%s); confirmStrandRisk required", edit.Target.Node, p.plan.StrandReason)
	}
	if p.plan.Reboot && !edit.ConfirmReboot {
		return MeshtasticRemoteResult{}, fmt.Errorf("this change restarts node %08x (%s); confirmReboot required", edit.Target.Node, p.plan.Reason)
	}
	s, t := p.s, edit.Target
	timeout, settle := m.remoteTiming()
	if _, e = m.exchange(s.g, s.local, t.Node, "", timeout, func(id uint32) ([]byte, error) {
		return mt.RemoteWriteSectionRequest(s.local, id, t, edit.Section, p.out, p.reply.Passkey)
	}); e != nil {
		var nak remoteRoutingError
		if errors.As(e, &nak) || notSent(e) {
			return MeshtasticRemoteResult{}, fmt.Errorf("not written: %w", e)
		}
		return MeshtasticRemoteResult{}, fmt.Errorf("%w: node %08x: outcome of the set unknown (%v); read its settings before retrying", ErrUnverified, t.Node, e)
	}
	if p.plan.Reboot {
		if e = m.waitRemote(s.g, settle); e != nil {
			return MeshtasticRemoteResult{}, fmt.Errorf("%w: written; %v before the readback", ErrUnverified, e)
		}
	}
	a, after, e := m.remoteRead(s, t, edit.Section)
	if e != nil {
		return MeshtasticRemoteResult{}, fmt.Errorf("%w: written, but the second read failed: %v", ErrUnverified, e)
	}
	clear(a.Config)
	clear(a.Passkey)
	if same, path := mt.SameView(after.SectionView, p.want); !same {
		return MeshtasticRemoteResult{}, fmt.Errorf("written, but node %08x reports a different %s; read its settings before retrying", t.Node, path)
	}
	before, afterR := redacted(p.before), redacted(after)
	plan := p.plan
	return MeshtasticRemoteResult{Node: t.Node, Operation: "write", Section: edit.Section, Risk: mt.RiskWrite, Status: "verified", Plan: &plan,
		Rebooted: plan.Reboot, Firmware: p.meta.Firmware, Before: &before, After: &afterR, Detail: "the second read matches the requested settings",
		Started: started, Finished: time.Now().UTC()}, nil
}

// MeshtasticRemoteCommand is the confirmed request to reboot a remote node.
type MeshtasticRemoteCommand struct {
	Local       uint32          `json:"local"`
	Target      mt.RemoteTarget `json:"target"`
	Confirm     bool            `json:"confirm"`
	Acknowledge mt.Risk         `json:"acknowledge"` // must be "disruptive"
}

// RebootMeshtasticRemote restarts a remote node (risk: disruptive) and reads
// it again after the restart window. Admin exposes no remote uptime or reboot
// counter, so the result proves only that the command was acknowledged and
// the node answers afterwards (Status "reachable").
func (m *Manager) RebootMeshtasticRemote(c MeshtasticRemoteCommand) (MeshtasticRemoteResult, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	started := time.Now().UTC()
	if !c.Confirm || c.Acknowledge != mt.RiskDisruptive {
		return MeshtasticRemoteResult{}, errors.New(`explicit confirmation and acknowledge "disruptive" required`)
	}
	s, e := m.remoteTarget(c.Target)
	if e != nil {
		return MeshtasticRemoteResult{}, e
	}
	if c.Local != s.local {
		return MeshtasticRemoteResult{}, errors.New("radio identity changed; refresh before sending commands")
	}
	if e = m.writeGate(s.g); e != nil {
		return MeshtasticRemoteResult{}, e
	}
	md, key, e := m.remoteMetadata(s, c.Target)
	defer clear(key)
	if e != nil {
		return MeshtasticRemoteResult{}, fmt.Errorf("remote firmware check: %w", e)
	}
	if f := mt.CheckFirmware(md.Firmware); !f.InRange {
		return MeshtasticRemoteResult{}, fmt.Errorf("node %08x: %s", c.Target.Node, f.Reason)
	}
	timeout, settle := m.remoteTiming()
	if _, e = m.exchange(s.g, s.local, c.Target.Node, "", timeout, func(id uint32) ([]byte, error) {
		return mt.RemoteOperationRequest(s.local, id, c.Target, mt.OpReboot, mt.OperationArgs{Seconds: mt.FirmwareRebootDelaySeconds}, key)
	}); e != nil {
		var nak remoteRoutingError
		if errors.As(e, &nak) || notSent(e) {
			return MeshtasticRemoteResult{}, fmt.Errorf("not executed: %w", e)
		}
		return MeshtasticRemoteResult{}, fmt.Errorf("%w: node %08x: reboot outcome unknown (%v)", ErrUnverified, c.Target.Node, e)
	}
	if e = m.waitRemote(s.g, settle); e != nil {
		return MeshtasticRemoteResult{}, fmt.Errorf("%w: reboot acknowledged; %v before the readback", ErrUnverified, e)
	}
	md2, key2, e := m.remoteMetadata(s, c.Target)
	clear(key2)
	if e != nil {
		return MeshtasticRemoteResult{}, fmt.Errorf("%w: reboot acknowledged, but node %08x did not answer afterwards: %v", ErrUnverified, c.Target.Node, e)
	}
	return MeshtasticRemoteResult{Node: c.Target.Node, Operation: "reboot", Risk: mt.RiskDisruptive, Status: "reachable", Rebooted: true, Firmware: md2.Firmware,
		Detail:  "the node acknowledged the reboot and answered after the restart window; admin exposes no remote reboot counter, so the restart itself is not proven",
		Started: started, Finished: time.Now().UTC()}, nil
}
