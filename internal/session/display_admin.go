package session

import (
	"crypto/subtle"
	"errors"
	"fmt"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"time"
)

// displayPending is the single correlated local admin exchange in flight.
// Reads match only a reply for the same request id, radio and section; writes
// match only the routing ACK/NAK for the request id.
type displayPending struct {
	id, local  uint32
	generation uint64
	result     chan displayResult
	write      bool
	section    string
}
type displayResult struct {
	reply *mt.AdminDisplayReply
	err   error
}

// routingError is a firmware NAK for an admin request.
type routingError uint64

func (r routingError) Error() string {
	return fmt.Sprintf("local admin rejected: routing error %d", uint64(r))
}

func (m *Manager) receiveDisplayLocked(u mt.Update) {
	m.observeMeshtasticLocked(u)
	p := m.displayPending
	if p == nil || p.generation != m.generation || p.local != m.local {
		return
	}
	var r displayResult
	if a := u.AdminDisplay; a != nil && !p.write && a.From == p.local && a.To == p.local && a.RequestID == p.id && a.Section == p.section {
		r.reply = a
	} else if u.Type == "routing" && u.RequestID == p.id && u.RoutingFrom == p.local && u.RoutingTo == p.local && u.RoutingChannel == 0 {
		if u.RoutingCode != 0 {
			r.err = routingError(u.RoutingCode)
		} else if !p.write {
			return
		}
	} else {
		return
	}
	select {
	case p.result <- r:
	default:
	}
}

// adminExchange sends one correlated local admin request built for a random
// request id. section != "" makes it a read awaiting that section's reply;
// otherwise it is a write awaiting the routing ACK.
func (m *Manager) adminExchange(g uint64, local uint32, section string, build func(id uint32) ([]byte, error)) (*mt.AdminDisplayReply, error) {
	id, e := randomID()
	if e != nil {
		return nil, e
	}
	p := &displayPending{id: id, local: local, generation: g, result: make(chan displayResult, 1), write: section == "", section: section}
	f, e := build(id)
	if e != nil {
		return nil, e
	}
	defer clear(f)
	m.mu.Lock()
	if m.generation != g || m.link == nil || !m.ready || m.local != local || m.spec.Protocol != "meshtastic" {
		m.mu.Unlock()
		return nil, errors.New("local radio changed or disconnected")
	}
	m.displayPending = p
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.displayPending == p {
			m.displayPending = nil
		}
		m.mu.Unlock()
	}()
	if e = m.write(g, f, true); e != nil {
		return nil, e
	}
	timeout := time.NewTimer(adminTimeout)
	defer timeout.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case r := <-p.result:
			return r.reply, r.err
		case <-timeout.C:
			return nil, errors.New("local admin response timed out")
		case <-tick.C:
			m.mu.Lock()
			valid := m.generation == g && m.link != nil && m.ready && m.local == local
			m.mu.Unlock()
			if !valid {
				return nil, errors.New("local admin interrupted")
			}
		}
	}
}

// DisplaySettings reads (edit == nil) or edits the display settings. An edit
// commits through the reboot-verified path (see meshtastic_settings.go).
func (m *Manager) DisplaySettings(edit *mt.DisplayEdit) (mt.DisplaySettings, error) {
	if edit == nil {
		return m.readDisplay()
	}
	t, e := m.CommitDisplay(*edit)
	if e != nil {
		return mt.DisplaySettings{}, e
	}
	if e = m.AwaitMeshtasticReboot(t, nil); e != nil {
		return mt.DisplaySettings{}, e
	}
	return m.VerifyDisplay(t)
}

func (m *Manager) readDisplay() (mt.DisplaySettings, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil {
		return mt.DisplaySettings{}, e
	}
	a, _, e := m.readSection(s, "config.display", false)
	if e != nil {
		return mt.DisplaySettings{}, e
	}
	defer clear(a.Passkey)
	defer clear(a.Config)
	d, e := mt.ValidateDisplayConfig(a.Config)
	if e != nil {
		return mt.DisplaySettings{}, e
	}
	m.mu.Lock()
	if m.generation == s.g {
		m.display = &d
	}
	m.mu.Unlock()
	return mt.DisplaySettings{Local: s.local, Revision: s.revision("mt-display", a.Config), Display: d}, nil
}

// legacyEdit converts a legacy edit into a generic one after checking the
// legacy revision on a fresh read.
func (m *Manager) legacyEdit(section, label string, local uint32, revision string, confirm, confirmReboot bool, changes map[string]any) (MeshtasticEdit, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil {
		return MeshtasticEdit{}, e
	}
	if !confirm || local != s.local || revision == "" {
		return MeshtasticEdit{}, errors.New("fresh local settings read and confirmation required")
	}
	a, v, e := m.readSection(s, section, false)
	if e != nil {
		return MeshtasticEdit{}, e
	}
	defer clear(a.Passkey)
	defer clear(a.Config)
	if subtle.ConstantTimeCompare([]byte(s.revision(label, a.Config)), []byte(revision)) != 1 {
		return MeshtasticEdit{}, errors.New("settings changed or radio reconnected; refresh before editing")
	}
	expected := map[string]any{}
	for _, f := range v.Fields {
		if _, ok := changes[f.Path]; ok {
			expected[f.Path] = f.Value
		}
	}
	return MeshtasticEdit{Local: local, Section: section, Revision: v.Revision, Expected: expected, Changes: changes, Confirm: confirm, ConfirmReboot: confirmReboot}, nil
}

// CommitDisplay is the first step of a display edit (see CommitMeshtastic).
func (m *Manager) CommitDisplay(edit mt.DisplayEdit) (*MeshtasticCommit, error) {
	changes, e := mt.DisplayChanges(edit)
	if e != nil {
		return nil, e
	}
	g, e := m.legacyEdit("config.display", "mt-display", edit.Local, edit.Revision, edit.Confirm, edit.ConfirmReboot, changes)
	if e != nil {
		return nil, e
	}
	return m.CommitMeshtastic(g)
}

// VerifyDisplay verifies a display commit and returns the fresh settings.
func (m *Manager) VerifyDisplay(t *MeshtasticCommit) (mt.DisplaySettings, error) {
	if _, e := m.VerifyMeshtastic(t); e != nil {
		return mt.DisplaySettings{}, e
	}
	return m.readDisplay()
}
