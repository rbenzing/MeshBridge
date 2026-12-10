package session

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"slices"
)

// Share the display exchange lock: a single correlated admin transaction may
// be in flight for the local radio. Never expose raw config or session keys.
func (m *Manager) LocalConfig(section string, edit *mt.LocalConfigEdit) (mt.LocalConfig, error) {
	variant, e := mt.LocalConfigVariant(section)
	if e != nil {
		return mt.LocalConfig{}, e
	}
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	m.mu.Lock()
	g, local, nonce, key := m.generation, m.local, m.nonce, m.displayKey
	valid := m.ready && m.link != nil && m.spec.Protocol == "meshtastic"
	m.mu.Unlock()
	if !valid || local == 0 {
		return mt.LocalConfig{}, errors.New("Meshtastic not synchronized")
	}
	if edit != nil && (!edit.Confirm || edit.Local != local || edit.Section != section || edit.Revision == "") {
		return mt.LocalConfig{}, errors.New("fresh local configuration and confirmation required")
	}
	read := func() (*mt.AdminDisplayReply, mt.LocalConfig, error) {
		a, e := m.localConfigExchange(g, local, variant, nil, nil)
		if e != nil {
			return nil, mt.LocalConfig{}, e
		}
		fields, e := mt.DecodeLocalConfig(section, a.Config)
		if e != nil {
			clear(a.Config)
			clear(a.Passkey)
			return nil, mt.LocalConfig{}, e
		}
		rev := networkproof.Digest(key, "mt-local-"+section, binary.LittleEndian.AppendUint64(nil, g), binary.LittleEndian.AppendUint32(nil, nonce), binary.LittleEndian.AppendUint32(nil, local), a.Config)
		return a, mt.LocalConfig{Local: local, Section: section, Revision: rev, Fields: fields}, nil
	}
	a, before, e := read()
	if e != nil {
		return before, e
	}
	defer clear(a.Config)
	defer clear(a.Passkey)
	if edit == nil {
		return before, nil
	}
	if subtle.ConstantTimeCompare([]byte(before.Revision), []byte(edit.Revision)) != 1 {
		return before, errors.New("configuration changed or radio reconnected; refresh before editing")
	}
	cfg, wanted, e := mt.EditLocalConfig(section, a.Config, *edit)
	if e != nil {
		return before, e
	}
	defer clear(cfg)
	if _, e = m.localConfigExchange(g, local, variant, cfg, a.Passkey); e != nil {
		return before, fmt.Errorf("configuration write unverified; reconnect/read before retrying: %w", e)
	}
	after, actual, e := read()
	if e != nil {
		return before, fmt.Errorf("configuration write acknowledged but readback failed: %w", e)
	}
	defer clear(after.Config)
	defer clear(after.Passkey)
	if !slices.Equal(wanted, actual.Fields) {
		return actual, errors.New("configuration readback differs from requested settings")
	}
	m.mu.Lock()
	valid = m.generation == g && m.local == local && m.ready && m.link != nil
	m.mu.Unlock()
	if !valid {
		return actual, errors.New("radio disconnected after readback")
	}
	return actual, nil
}
