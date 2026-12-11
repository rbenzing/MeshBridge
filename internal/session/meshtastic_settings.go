package session

// Meshtastic settings administration for the connected (local) radio.
//
// Every write follows the firmware v2.7.26 transaction protocol:
// fresh read (session passkey, stale/identity checks) → begin_edit_settings →
// set_* → commit_edit_settings. Commit always reboots the radio
// (mt.CommitCitation), so a write needs explicit reboot confirmation, ends in
// a disconnect, and is reported as verified only after the radio is back in a
// new session, reports a higher reboot count and a fresh read matches the
// requested settings. Nothing is retried. Callers that hold a lock which the
// reconnect needs (the radio hub's entry lock) split the write into
// CommitMeshtastic, AwaitMeshtasticReboot and VerifyMeshtastic.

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
	case "config-13":
		m.mta.firmware, m.mta.model = u.Firmware, u.HardwareModel
	}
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
		return s, errors.New("Meshtastic not synchronized")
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
// non-secret field (stale protection); Confirm and ConfirmReboot are explicit
// operator confirmations; AllowSecrets is required to change secret fields.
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

// MeshtasticCommit is a committed write that still needs verification.
type MeshtasticCommit struct {
	section     string
	local       uint32
	generation  uint64
	rebootCount uint32
	committed   time.Time
	want        mt.SectionView // with secrets; never exported
	before      MeshtasticSection
}

// MeshtasticEditResult reports a verified write.
type MeshtasticEditResult struct {
	Section  string            `json:"section"`
	Status   string            `json:"status"`
	Rebooted bool              `json:"rebooted"`
	Before   MeshtasticSection `json:"before"`
	After    MeshtasticSection `json:"after"`
}

func networkSection(section string) bool {
	return section == "config.lora" || strings.HasPrefix(section, "channel.")
}

// CommitMeshtastic validates the edit against a fresh read and runs the
// begin/set/commit transaction. On success the radio is rebooting; call
// AwaitMeshtasticReboot and VerifyMeshtastic.
func (m *Manager) CommitMeshtastic(edit MeshtasticEdit) (*MeshtasticCommit, error) {
	effect, e := mt.FirmwareEffectOf(edit.Section)
	if e != nil {
		return nil, e
	}
	if !edit.Confirm || edit.Revision == "" || len(edit.Changes) == 0 {
		return nil, errors.New("fresh read, changes and explicit confirmation required")
	}
	if !edit.ConfirmReboot {
		return nil, errors.New("saving Meshtastic settings restarts the radio (commit_edit_settings); confirmReboot required")
	}
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil {
		return nil, e
	}
	if edit.Local != s.local {
		return nil, errors.New("radio identity changed; refresh before editing")
	}
	if effect.BluetoothDropOnSet && transport.IsBLE(s.kind) {
		return nil, fmt.Errorf("%s: firmware turns Bluetooth off when this section is set (%s), so the change could not be committed over Bluetooth; use USB or TCP", edit.Section, effect.Citation)
	}
	a, before, e := m.readSection(s, edit.Section, true)
	if e != nil {
		return nil, e
	}
	defer clear(a.Config)
	defer clear(a.Passkey)
	if subtle.ConstantTimeCompare([]byte(before.Revision), []byte(edit.Revision)) != 1 {
		return nil, errors.New("settings changed or radio reconnected; refresh before editing")
	}
	if e = checkExpected(edit, before.SectionView); e != nil {
		return nil, e
	}
	out, _, e := mt.EditSection(edit.Section, a.Config, edit.Changes, mt.EditOptions{AllowSecrets: edit.AllowSecrets})
	if e != nil {
		return nil, e
	}
	defer clear(out)
	want, e := mt.DecodeSection(edit.Section, out, mt.ViewOptions{IncludeSecrets: true})
	if e != nil {
		return nil, e
	}
	if same, _ := mt.SameView(want, before.SectionView); same {
		return nil, errors.New("requested values equal the current settings; nothing to write")
	}
	write := func(step string, build func(id uint32) ([]byte, error)) error {
		_, err := m.adminExchange(s.g, s.local, "", build)
		if err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
		return nil
	}
	if e = write("begin_edit_settings", func(id uint32) ([]byte, error) { return mt.BeginEditRequest(s.local, id, a.Passkey) }); e != nil {
		return nil, fmt.Errorf("not written: %w", e)
	}
	if e = write("set", func(id uint32) ([]byte, error) {
		return mt.WriteSectionRequest(s.local, id, edit.Section, out, a.Passkey)
	}); e != nil {
		return nil, fmt.Errorf("not committed (outcome of the set unknown); the firmware edit transaction stays open until the radio restarts; read before retrying: %w", e)
	}
	m.mu.Lock()
	if m.generation == s.g {
		m.mta.pending = true
		if networkSection(edit.Section) {
			// Radio-network settings change: invalidate network proofs now.
			m.networkLoRa, m.network = "", ""
		}
	}
	rc := m.mta.rebootCount
	if m.mta.rebootGen != s.g {
		rc = 0
	}
	m.mu.Unlock()
	t := &MeshtasticCommit{section: edit.Section, local: s.local, generation: s.g, rebootCount: rc, committed: time.Now(), want: want, before: redacted(before)}
	e = write("commit_edit_settings", func(id uint32) ([]byte, error) { return mt.CommitEditRequest(s.local, id, a.Passkey) })
	var nak routingError
	if errors.As(e, &nak) {
		m.mu.Lock()
		m.mta.pending = false
		m.mu.Unlock()
		return nil, fmt.Errorf("set applied to the running configuration but the commit was rejected; it is lost when the radio restarts: %w", e)
	}
	// A missing commit ACK is expected over Bluetooth: firmware turns
	// Bluetooth off before acknowledging. Verification decides.
	return t, nil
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
		return fmt.Errorf("%w: radio rebooting/unreachable (%s); the settings were committed and may be active; read them after the radio reconnects and do not retry blindly", ErrUnverified, reason)
	}
	forced := map[uint64]bool{}
	for {
		m.mu.Lock()
		g, ready, local, linked := m.generation, m.ready, m.local, m.link != nil
		rc, rcGen := m.mta.rebootCount, m.mta.rebootGen
		m.mu.Unlock()
		if g != t.generation && ready && local != 0 {
			if local != t.local {
				return fail(fmt.Sprintf("a different radio %08x connected", local))
			}
			if rcGen == g && rc > t.rebootCount {
				return nil
			}
		}
		elapsed := time.Since(t.committed)
		if linked && elapsed > rebootGrace && !forced[g] {
			// The link survived (or reconnected before the reboot): resync.
			forced[g] = true
			m.closeGeneration(g)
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
	return MeshtasticEditResult{Section: t.section, Status: "verified", Rebooted: true, Before: t.before, After: redacted(after)}, nil
}

// EditMeshtastic runs commit, reboot wait and verification. Use it only when
// nothing holds a lock the reconnect needs.
func (m *Manager) EditMeshtastic(edit MeshtasticEdit) (MeshtasticEditResult, error) {
	t, e := m.CommitMeshtastic(edit)
	if e != nil {
		return MeshtasticEditResult{}, e
	}
	if e = m.AwaitMeshtasticReboot(t, nil); e != nil {
		return MeshtasticEditResult{}, e
	}
	return m.VerifyMeshtastic(t)
}

// MeshtasticIdentity reports the identity used by backups: node number,
// hardware model (DeviceMetadata) and firmware version.
func (m *Manager) MeshtasticIdentity() (local uint32, model, firmware string, simulated bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ready || m.spec.Protocol != "meshtastic" || m.local == 0 {
		return 0, "", "", false, errors.New("Meshtastic not synchronized")
	}
	return m.local, m.mta.model, m.mta.firmware, m.spec.Kind == "simulator", nil
}
