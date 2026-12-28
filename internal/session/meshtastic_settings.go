package session

// Meshtastic settings administration for the connected (local) radio.
//
// Each write is planned from the firmware v2.7.26 table (mt.PlanWrite) on
// the live payload:
//   - direct: the set would not reboot the radio (channels, security,
//     statusmessage, or only non-reboot fields of device/power/display/lora).
//     set → ACK → immediate readback in the same session.
//   - transaction: the set would reboot anyway. begin_edit_settings → set →
//     commit_edit_settings; commit always reboots (mt.CommitCitation), so the
//     write needs ConfirmReboot and automatic reconnect, and is verified only
//     after the radio is back with a higher reboot count and a matching read.
// Nothing is retried. Callers that hold a lock which the reconnect needs (the
// radio hub's entry lock) split a transactional write into WriteMeshtastic,
// AwaitMeshtasticReboot and VerifyMeshtastic.

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/networkproof"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"github.com/rbenzing/meshbridge/internal/transport"
)

const (
	adminTimeout = 5 * time.Second
	// A radio that has not dropped the link this long after commit (serial
	// adapters can survive the reboot) is resynchronised by closing the link.
	rebootGrace = mt.FirmwareRebootDelaySeconds*time.Second + 5*time.Second
	// DefaultRebootWait bounds the wait for the radio to come back.
	DefaultRebootWait = 90 * time.Second
)

type meshtasticAdmin struct {
	rebootCount     uint32 // MyNodeInfo.reboot_count of rebootGen
	rebootGen       uint64
	firmware, model string
	pending         bool // a committed write awaits its reboot and verification
	rebootWait      time.Duration
	// txOpen: an interrupted write may have left the firmware edit transaction
	// open; writes are blocked until the reboot count exceeds txRebootCount.
	txOpen        bool
	txRebootCount uint32
	// firmwareGen is the generation whose DeviceMetadata set firmware/model.
	firmwareGen uint64
	// syncNodes are the NodeInfo records of the latest configuration sync of
	// syncGen (reset by MyNodeInfo, which starts every sync); syncStarted is
	// when the current sync was requested (meshtastic_maintenance.go resync).
	syncNodes   map[uint32]*pb.NodeInfo
	syncGen     uint64
	syncStarted time.Time
	// Remote admin timing (meshtastic_remote.go); 0 selects the defaults.
	remoteTimeout, remoteSettle time.Duration
}

// ErrUnverified prefixes every error after which the radio may hold the new
// settings: the write was sent but could not be verified.
var ErrUnverified = errors.New("written, unverified")

// SetMeshtasticRebootWait changes how long a write waits for the radio to
// reboot and reconnect (default DefaultRebootWait).
func (m *Manager) SetMeshtasticRebootWait(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mta.rebootWait = d
}

// observeMeshtasticLocked records reboot count and firmware metadata.
func (m *Manager) observeMeshtasticLocked(u mt.Update) {
	switch u.Type {
	case "local":
		m.mta.rebootCount, m.mta.rebootGen = u.RebootCount, m.generation
		if m.mta.txOpen && u.RebootCount > m.mta.txRebootCount {
			m.mta.txOpen = false // the restart closed the firmware transaction
		}
	case "config-13":
		m.mta.firmware, m.mta.model, m.mta.firmwareGen = u.Firmware, u.HardwareModel, m.generation
	}
	if u.Type == "local" {
		m.mta.syncNodes, m.mta.syncGen = map[uint32]*pb.NodeInfo{}, m.generation
	} else if u.NodeInfo != nil && !m.ready && m.mta.syncGen == m.generation && len(m.mta.syncNodes) < maxNodes {
		m.mta.syncNodes[u.NodeInfo.GetNum()] = u.NodeInfo
	}
}

// firmwareSupport reports the write gate for generation g: the version must
// come from this session's DeviceMetadata.
func (m *Manager) firmwareSupport(g uint64) mt.FirmwareSupport {
	m.mu.Lock()
	f := m.mta.firmware
	if m.mta.firmwareGen != g {
		f = ""
	}
	m.mu.Unlock()
	return mt.CheckFirmware(f)
}

// writeGate refuses writes and maintenance commands to firmware outside the
// validated range (AGENTS.md: no write commands to unknown firmware).
func (m *Manager) writeGate(g uint64) error {
	if f := m.firmwareSupport(g); !f.InRange {
		return errors.New(f.Reason)
	}
	return nil
}

// MeshtasticSection is a fresh, redacted (unless requested) section read.
type MeshtasticSection struct {
	Local    uint32 `json:"local"`
	Revision string `json:"revision"`
	mt.SectionView
	Firmware *mt.FirmwareEffect `json:"firmware,omitempty"`
}

type adminSnapshot struct {
	g            uint64
	local, nonce uint32
	key          [32]byte
	kind         string
}

func (m *Manager) adminState() (adminSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := adminSnapshot{m.generation, m.local, m.nonce, m.displayKey, m.spec.Kind}
	if !m.ready || m.link == nil || m.spec.Protocol != "meshtastic" || m.local == 0 {
		return s, errNotSynchronized
	}
	if m.mta.pending {
		return s, errors.New("a committed settings write is waiting for the radio to reboot; try again after it reconnects")
	}
	return s, nil
}

func (s adminSnapshot) revision(label string, payload []byte) string {
	return networkproof.Digest(s.key, label, binary.LittleEndian.AppendUint64(nil, s.g), binary.LittleEndian.AppendUint32(nil, s.nonce), binary.LittleEndian.AppendUint32(nil, s.local), payload)
}

// readSection performs one correlated read; the caller holds displayMu and
// must clear the returned reply's Config and Passkey.
func (m *Manager) readSection(s adminSnapshot, section string, secrets bool) (*mt.AdminDisplayReply, MeshtasticSection, error) {
	a, e := m.adminExchange(s.g, s.local, section, func(id uint32) ([]byte, error) { return mt.ReadSectionRequest(s.local, id, section) })
	if e != nil {
		return nil, MeshtasticSection{}, e
	}
	v, e := mt.DecodeSection(section, a.Config, mt.ViewOptions{IncludeSecrets: secrets})
	if e != nil {
		clear(a.Config)
		clear(a.Passkey)
		return nil, MeshtasticSection{}, e
	}
	out := MeshtasticSection{Local: s.local, Revision: s.revision("mt-section-"+section, a.Config), SectionView: v}
	if fe, err := mt.FirmwareEffectOf(section); err == nil {
		out.Firmware = &fe
	}
	return a, out, nil
}

// MeshtasticSection reads one settings section of the local radio. Secrets
// are redacted unless includeSecrets is set (explicit opt-in).
func (m *Manager) MeshtasticSection(section string, includeSecrets bool) (MeshtasticSection, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil {
		return MeshtasticSection{}, e
	}
	a, v, e := m.readSection(s, section, includeSecrets)
	if a != nil {
		clear(a.Config)
		clear(a.Passkey)
	}
	return v, e
}

// MeshtasticChannels reads all eight channel slots.
func (m *Manager) MeshtasticChannels(includeSecrets bool) ([]MeshtasticSection, error) {
	out := make([]MeshtasticSection, 0, 8)
	for i := 0; i < 8; i++ {
		v, e := m.MeshtasticSection("channel."+strconv.Itoa(i), includeSecrets)
		if e != nil {
			return nil, fmt.Errorf("channel %d: %w", i, e)
		}
		out = append(out, v)
	}
	return out, nil
}

// MeshtasticEdit changes one section. Revision comes from a fresh read in
// this session; Expected holds the values the user saw for every changed
// non-secret field (stale protection); Confirm is the explicit operator
// confirmation; ConfirmReboot is required when the plan reboots the radio;
// AllowSecrets is required to change secret fields.
type MeshtasticEdit struct {
	Local         uint32         `json:"local"`
	Section       string         `json:"section"`
	Revision      string         `json:"revision"`
	Expected      map[string]any `json:"expected"`
	Changes       map[string]any `json:"changes"`
	Confirm       bool           `json:"confirm"`
	ConfirmReboot bool           `json:"confirmReboot"`
	AllowSecrets  bool           `json:"allowSecrets"`
}

// MeshtasticCommit is a committed transactional write that still needs its
// reboot wait and verification.
type MeshtasticCommit struct {
	// op is a maintenance operation (meshtastic_maintenance.go); "" for a
	// settings write.
	op          string
	args        mt.OperationArgs
	started     time.Time
	section     string
	local       uint32
	generation  uint64
	rebootCount uint32
	committed   time.Time
	want        mt.SectionView // with secrets; never exported
	before      MeshtasticSection
	plan        mt.WritePlan
}

// MeshtasticEditResult reports a verified write.
type MeshtasticEditResult struct {
	Section  string            `json:"section"`
	Status   string            `json:"status"`
	Rebooted bool              `json:"rebooted"`
	Plan     mt.WritePlan      `json:"plan"`
	Before   MeshtasticSection `json:"before"`
	After    MeshtasticSection `json:"after"`
}

// MeshtasticWrite is the outcome of WriteMeshtastic: a direct write is
// already verified (Result); a transactional one (Commit) must be completed
// with AwaitMeshtasticReboot and VerifyMeshtastic.
type MeshtasticWrite struct {
	Result *MeshtasticEditResult
	Commit *MeshtasticCommit
}

func networkSection(section string) bool {
	return section == "config.lora" || strings.HasPrefix(section, "channel.")
}

// invalidateNetwork discards the network proof material of a radio-network
// section before its set is sent, in session generation g. Once the set may
// have reached the radio the old proof is stale whatever the outcome (lost
// acknowledgement, failed or mismatched readback, rejected commit); only a
// verified readback or a fresh synchronization restores a proof.
func (m *Manager) invalidateNetwork(g uint64, section string) {
	if !networkSection(section) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation != g {
		return
	}
	if section == "config.lora" {
		m.networkLoRa = ""
	} else if i, err := strconv.Atoi(strings.TrimPrefix(section, "channel.")); err == nil && m.networkSlots != nil {
		m.networkSlots[uint8(i)] = ""
	}
	m.network = ""
}

// prepared is a validated edit on a fresh read; the caller holds displayMu.
type prepared struct {
	s      adminSnapshot
	reply  *mt.AdminDisplayReply
	before MeshtasticSection
	out    []byte
	want   mt.SectionView
	plan   mt.WritePlan
}

func (p *prepared) clear() {
	if p.reply != nil {
		clear(p.reply.Config)
		clear(p.reply.Passkey)
	}
	clear(p.out)
}

// prepare reads the section, applies the changes and plans the write. With
// strict set it also enforces confirmation, identity, revision and expected
// values (a write); without, only the changes are validated (a plan).
func (m *Manager) prepare(edit MeshtasticEdit, strict bool) (*prepared, error) {
	if _, e := mt.FirmwareEffectOf(edit.Section); e != nil {
		return nil, e
	}
	if len(edit.Changes) == 0 {
		return nil, errors.New("no changes requested")
	}
	if strict && (!edit.Confirm || edit.Revision == "") {
		return nil, errors.New("fresh read, changes and explicit confirmation required")
	}
	s, e := m.adminState()
	if e != nil {
		return nil, e
	}
	if edit.Local != s.local {
		return nil, errors.New("radio identity changed; refresh before editing")
	}
	a, before, e := m.readSection(s, edit.Section, true)
	if e != nil {
		return nil, e
	}
	p := &prepared{s: s, reply: a, before: before}
	fail := func(e error) (*prepared, error) { p.clear(); return nil, e }
	if strict {
		if subtle.ConstantTimeCompare([]byte(before.Revision), []byte(edit.Revision)) != 1 {
			return fail(errors.New("settings changed or radio reconnected; refresh before editing"))
		}
		if e = checkExpected(edit, before.SectionView); e != nil {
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
	// Computed here from the live payload, never taken from the client.
	if p.plan, e = mt.PlanWrite(edit.Section, a.Config, p.out); e != nil {
		return fail(e)
	}
	return p, nil
}

// PlanMeshtastic reports how an edit would be written — directly, or in a
// transaction that reboots the radio — without writing anything.
func (m *Manager) PlanMeshtastic(edit MeshtasticEdit) (mt.WritePlan, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	p, e := m.prepare(edit, false)
	if e != nil {
		return mt.WritePlan{}, e
	}
	defer p.clear()
	return p.plan, nil
}

// WriteMeshtastic validates the edit against a fresh read and writes it with
// the strategy the firmware table dictates. Direct writes (no reboot) are
// verified by an immediate readback. Transactional writes need ConfirmReboot
// and canReconnect (the caller's automatic reconnect) and return a commit to
// await and verify.
func (m *Manager) WriteMeshtastic(edit MeshtasticEdit, canReconnect bool) (MeshtasticWrite, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	if e := m.transactionBlocked(); e != nil {
		return MeshtasticWrite{}, e
	}
	if s, e := m.adminState(); e != nil {
		return MeshtasticWrite{}, e
	} else if e = m.writeGate(s.g); e != nil {
		return MeshtasticWrite{}, e
	}
	p, e := m.prepare(edit, true)
	if e != nil {
		return MeshtasticWrite{}, e
	}
	defer p.clear()
	if !p.plan.Reboot {
		r, e := m.writeDirect(edit, p)
		return MeshtasticWrite{Result: r}, e
	}
	if !edit.ConfirmReboot {
		return MeshtasticWrite{}, fmt.Errorf("this change restarts the radio (%s); confirmReboot required", p.plan.Reason)
	}
	if !canReconnect {
		return MeshtasticWrite{}, errors.New("this change restarts the radio; connect with automatic reconnect so it can be verified")
	}
	if p.plan.BluetoothDropOnSet && transport.IsBLE(p.s.kind) {
		return MeshtasticWrite{}, fmt.Errorf("%s: firmware turns Bluetooth off when this section is set, so the change could not be committed over Bluetooth; use USB or TCP", edit.Section)
	}
	t, e := m.writeTransaction(edit, p)
	return MeshtasticWrite{Commit: t}, e
}

// writeDirect sends the set alone (firmware saves it without rebooting) and
// verifies it with an immediate readback in the same session.
func (m *Manager) writeDirect(edit MeshtasticEdit, p *prepared) (*MeshtasticEditResult, error) {
	s := p.s
	m.invalidateNetwork(s.g, edit.Section)
	if _, e := m.adminExchange(s.g, s.local, "", func(id uint32) ([]byte, error) {
		return mt.WriteSectionRequest(s.local, id, edit.Section, p.out, p.reply.Passkey)
	}); e != nil {
		var nak routingError
		if errors.As(e, &nak) {
			return nil, fmt.Errorf("not written: %w", e)
		}
		return nil, fmt.Errorf("%w: outcome of the set unknown (%v); read the settings before retrying", ErrUnverified, e)
	}
	a, after, e := m.readSection(s, edit.Section, true)
	if e != nil {
		return nil, fmt.Errorf("%w: readback failed: %v", ErrUnverified, e)
	}
	defer clear(a.Config)
	defer clear(a.Passkey)
	if same, path := mt.SameView(after.SectionView, p.want); !same {
		return nil, fmt.Errorf("written, but the radio reports a different %s; read the settings before retrying", path)
	}
	// Apply the verified readback as the radio's own report, so channel
	// inventory, display and network proof follow the change at once.
	if frame, err := mt.ReportedFromRadio(edit.Section, a.Config); err == nil {
		m.mu.Lock()
		if m.generation == s.g {
			m.updateLocked(frame)
		}
		m.mu.Unlock()
	}
	return &MeshtasticEditResult{Section: edit.Section, Status: "verified", Plan: p.plan, Before: redacted(p.before), After: redacted(after)}, nil
}

// writeTransaction runs begin, set and commit. An interrupted transaction
// stays open in firmware until commit or a restart (AdminModule.cpp:330-339;
// hasOpenEditTransaction has no other writer), during which direct sets are
// neither saved nor rebooted; further writes are then blocked until the radio
// reports a restart.
func (m *Manager) writeTransaction(edit MeshtasticEdit, p *prepared) (*MeshtasticCommit, error) {
	s := p.s
	send := func(build func(id uint32) ([]byte, error)) error {
		_, err := m.adminExchange(s.g, s.local, "", build)
		return err
	}
	begin := func(id uint32) ([]byte, error) { return mt.BeginEditRequest(s.local, id, p.reply.Passkey) }
	commit := func(id uint32) ([]byte, error) { return mt.CommitEditRequest(s.local, id, p.reply.Passkey) }
	var nak routingError
	if e := send(begin); e != nil {
		if errors.As(e, &nak) {
			return nil, fmt.Errorf("not written: begin_edit_settings: %w", e)
		}
		m.blockTransaction()
		return nil, fmt.Errorf("not written: begin_edit_settings unacknowledged (%v); %s", e, blockedText)
	}
	// Radio-network settings change: invalidate network proofs before the set.
	m.invalidateNetwork(s.g, edit.Section)
	if e := send(func(id uint32) ([]byte, error) {
		return mt.WriteSectionRequest(s.local, id, edit.Section, p.out, p.reply.Passkey)
	}); e != nil {
		if errors.As(e, &nak) && send(commit) == nil {
			// Nothing was applied; the confirmed commit closes the transaction
			// and restarts the radio without changing settings.
			m.blockTransaction()
			return nil, fmt.Errorf("not written: set rejected (%w); the edit transaction was closed with commit_edit_settings, which restarts the radio without changes", e)
		}
		m.blockTransaction()
		return nil, fmt.Errorf("not committed: set failed (%v); %s", e, blockedText)
	}
	m.mu.Lock()
	if m.generation == s.g {
		m.mta.pending = true
	}
	rc := m.mta.rebootCount
	if m.mta.rebootGen != s.g {
		rc = 0
	}
	m.mu.Unlock()
	t := &MeshtasticCommit{section: edit.Section, local: s.local, generation: s.g, rebootCount: rc, committed: time.Now(), want: p.want, before: redacted(p.before), plan: p.plan}
	if e := send(commit); errors.As(e, &nak) {
		m.mu.Lock()
		m.mta.pending = false
		m.mu.Unlock()
		m.blockTransaction()
		return nil, fmt.Errorf("set applied to the running configuration but the commit was rejected (%w); %s", e, blockedText)
	}
	// A missing commit ACK is expected over Bluetooth: firmware turns
	// Bluetooth off before acknowledging. Verification decides.
	return t, nil
}

const blockedText = "the firmware edit transaction may still be open (only commit_edit_settings or a restart closes it); settings writes to this radio are blocked until it restarts"

// blockTransaction blocks writes until the radio reports a higher reboot count.
func (m *Manager) blockTransaction() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mta.txOpen, m.mta.txRebootCount = true, m.mta.rebootCount
}

func (m *Manager) transactionBlocked() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mta.txOpen {
		return errors.New(blockedText)
	}
	return nil
}

func redacted(v MeshtasticSection) MeshtasticSection {
	v.Fields = slices.Clone(v.Fields)
	for i := range v.Fields {
		if v.Fields[i].Secret {
			v.Fields[i].Value, v.Fields[i].Redacted = nil, true
		}
	}
	return v
}

func checkExpected(edit MeshtasticEdit, current mt.SectionView) error {
	fields := map[string]mt.FieldValue{}
	for _, f := range current.Fields {
		fields[f.Path] = f
	}
	for path := range edit.Changes {
		f, ok := fields[path]
		if !ok {
			return fmt.Errorf("unknown field %q", path)
		}
		if _, ok := edit.Expected[path]; !ok && !f.Secret {
			return fmt.Errorf("expected current value of %s required", path)
		}
	}
	for path, want := range edit.Expected {
		f, ok := fields[path]
		if !ok {
			return fmt.Errorf("unknown field %q", path)
		}
		same, e := mt.SameFieldValue(edit.Section, path, f.Value, want)
		if e != nil {
			return fmt.Errorf("expected %s: %w", path, e)
		}
		if !same {
			return fmt.Errorf("%s changed since it was read; refresh before editing", path)
		}
	}
	return nil
}

// AwaitMeshtasticReboot waits until the radio that took the commit is back in
// a new, synchronized session with a higher reboot count. The reconnect is
// done by the caller's reconnect logic (the radio hub); alive reports whether
// that is still wanted. Must be called without locks the reconnect needs.
func (m *Manager) AwaitMeshtasticReboot(t *MeshtasticCommit, alive func() bool) error {
	m.mu.Lock()
	wait := m.mta.rebootWait
	m.mu.Unlock()
	if wait == 0 {
		wait = DefaultRebootWait
	}
	fail := func(reason string) error {
		m.mu.Lock()
		m.mta.pending = false
		m.mu.Unlock()
		what := "the settings were committed and may be active; read them"
		if t.op != "" {
			what = "the " + t.op + " command was sent and may have taken effect; check the radio"
		}
		return fmt.Errorf("%w: radio rebooting/unreachable (%s); %s after the radio reconnects and do not retry blindly", ErrUnverified, reason, what)
	}
	graceOver := false
	for {
		m.mu.Lock()
		g, ready, local, linked := m.generation, m.ready, m.local, m.link != nil
		rc, rcGen := m.mta.rebootCount, m.mta.rebootGen
		m.mu.Unlock()
		if g != t.generation && ready && local != 0 {
			// A factory reset may change the node number and, on ESP32 with
			// factory_reset_device, restarts the reboot counter (NVS erased).
			reset := t.op == mt.OpFactoryResetConfig || t.op == mt.OpFactoryResetDevice
			if local != t.local && !reset {
				return fail(fmt.Sprintf("a different radio %08x connected", local))
			}
			if rcGen == g && (rc > t.rebootCount || (reset && rc != t.rebootCount)) {
				return nil
			}
		}
		elapsed := time.Since(t.committed)
		if !graceOver && elapsed > rebootGrace {
			// The link survived (or reconnected before the reboot): resync.
			// Only this once: a later link is a reconnect after the reboot and
			// needs time to synchronize.
			graceOver = true
			if linked {
				m.closeGeneration(g)
			}
		}
		if elapsed > wait {
			return fail("no reconnect within " + wait.String())
		}
		if alive != nil && !alive() {
			return fail("reconnect cancelled or not enabled")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// VerifyMeshtastic reads the section in the new session and compares it with
// the requested settings.
func (m *Manager) VerifyMeshtastic(t *MeshtasticCommit) (MeshtasticEditResult, error) {
	m.mu.Lock()
	m.mta.pending = false
	m.mu.Unlock()
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil || s.local != t.local {
		return MeshtasticEditResult{}, fmt.Errorf("%w: readback impossible: %v", ErrUnverified, e)
	}
	a, after, e := m.readSection(s, t.section, true)
	if e != nil {
		return MeshtasticEditResult{}, fmt.Errorf("%w: readback failed: %v", ErrUnverified, e)
	}
	clear(a.Config)
	clear(a.Passkey)
	if same, path := mt.SameView(after.SectionView, t.want); !same {
		return MeshtasticEditResult{}, fmt.Errorf("written and committed, but the radio reports a different %s; read the settings before retrying", path)
	}
	return MeshtasticEditResult{Section: t.section, Status: "verified", Rebooted: true, Plan: t.plan, Before: t.before, After: redacted(after)}, nil
}

// EditMeshtastic writes an edit and, for a transactional write, waits for the
// reboot and verifies it. Use it only when the caller reconnects the radio and
// holds no lock the reconnect needs.
func (m *Manager) EditMeshtastic(edit MeshtasticEdit) (MeshtasticEditResult, error) {
	w, e := m.WriteMeshtastic(edit, true)
	if e != nil {
		return MeshtasticEditResult{}, e
	}
	return m.finishWrite(w)
}

func (m *Manager) finishWrite(w MeshtasticWrite) (MeshtasticEditResult, error) {
	if w.Result != nil {
		return *w.Result, nil
	}
	if e := m.AwaitMeshtasticReboot(w.Commit, nil); e != nil {
		return MeshtasticEditResult{}, e
	}
	return m.VerifyMeshtastic(w.Commit)
}

// MeshtasticIdentity reports the identity used by backups: node number,
// hardware model (DeviceMetadata) and firmware version.
func (m *Manager) MeshtasticIdentity() (local uint32, model, firmware string, simulated bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ready || m.spec.Protocol != "meshtastic" || m.local == 0 {
		return 0, "", "", false, errNotSynchronized
	}
	return m.local, m.mta.model, m.mta.firmware, m.spec.Kind == "simulator", nil
}
