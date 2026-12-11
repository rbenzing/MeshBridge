package session

import (
	"errors"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// LocalConfig reads (edit == nil) or edits the legacy device/position/power
// view. An edit commits through the reboot-verified path. Never expose raw
// config or session keys.
func (m *Manager) LocalConfig(section string, edit *mt.LocalConfigEdit) (mt.LocalConfig, error) {
	if edit == nil {
		return m.readLocalConfig(section)
	}
	t, e := m.CommitLocalConfig(section, *edit)
	if e != nil {
		return mt.LocalConfig{}, e
	}
	if e = m.AwaitMeshtasticReboot(t, nil); e != nil {
		return mt.LocalConfig{}, e
	}
	return m.VerifyLocalConfig(section, t)
}

func legacySection(section string) (string, error) {
	if _, e := mt.LocalConfigVariant(section); e != nil {
		return "", e
	}
	return "config." + section, nil
}

func (m *Manager) readLocalConfig(section string) (mt.LocalConfig, error) {
	id, e := legacySection(section)
	if e != nil {
		return mt.LocalConfig{}, e
	}
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	s, e := m.adminState()
	if e != nil {
		return mt.LocalConfig{}, e
	}
	a, _, e := m.readSection(s, id, false)
	if e != nil {
		return mt.LocalConfig{}, e
	}
	defer clear(a.Config)
	defer clear(a.Passkey)
	fields, e := mt.DecodeLocalConfig(section, a.Config)
	if e != nil {
		return mt.LocalConfig{}, e
	}
	return mt.LocalConfig{Local: s.local, Section: section, Revision: s.revision("mt-local-"+section, a.Config), Fields: fields}, nil
}

// CommitLocalConfig is the first step of a legacy local-config edit.
func (m *Manager) CommitLocalConfig(section string, edit mt.LocalConfigEdit) (*MeshtasticCommit, error) {
	id, changes, e := mt.LocalConfigChanges(section, edit)
	if e != nil {
		return nil, e
	}
	if edit.Section != section {
		return nil, errors.New("fresh local configuration and confirmation required")
	}
	g, e := m.legacyEdit(id, "mt-local-"+section, edit.Local, edit.Revision, edit.Confirm, edit.ConfirmReboot, changes)
	if e != nil {
		return nil, e
	}
	return m.CommitMeshtastic(g)
}

// VerifyLocalConfig verifies a local-config commit and returns a fresh read.
func (m *Manager) VerifyLocalConfig(section string, t *MeshtasticCommit) (mt.LocalConfig, error) {
	if _, e := m.VerifyMeshtastic(t); e != nil {
		return mt.LocalConfig{}, e
	}
	return m.readLocalConfig(section)
}
