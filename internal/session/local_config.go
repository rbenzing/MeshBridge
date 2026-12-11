package session

import (
	"errors"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// LocalConfig reads (edit == nil) or edits the legacy device/position/power
// view with the write strategy of meshtastic_settings.go; an edit returns a
// fresh read after verification. Never expose raw config or session keys.
func (m *Manager) LocalConfig(section string, edit *mt.LocalConfigEdit) (mt.LocalConfig, error) {
	if edit == nil {
		return m.readLocalConfig(section)
	}
	w, e := m.WriteLocalConfig(section, *edit, true)
	if e == nil {
		_, e = m.finishWrite(w)
	}
	if e != nil {
		return mt.LocalConfig{}, e
	}
	return m.readLocalConfig(section)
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

// WriteLocalConfig writes a legacy local-config edit (see WriteMeshtastic).
func (m *Manager) WriteLocalConfig(section string, edit mt.LocalConfigEdit, canReconnect bool) (MeshtasticWrite, error) {
	id, changes, e := mt.LocalConfigChanges(section, edit)
	if e != nil {
		return MeshtasticWrite{}, e
	}
	if edit.Section != section {
		return MeshtasticWrite{}, errors.New("fresh local configuration and confirmation required")
	}
	g, e := m.legacyEdit(id, "mt-local-"+section, edit.Local, edit.Revision, edit.Confirm, edit.ConfirmReboot, changes)
	if e != nil {
		return MeshtasticWrite{}, e
	}
	return m.WriteMeshtastic(g, canReconnect)
}
