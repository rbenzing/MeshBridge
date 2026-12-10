package session

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"time"
)

type displayPending struct {
	id, local  uint32
	generation uint64
	result     chan displayResult
	write      bool
	variant    uint64
}
type displayResult struct {
	reply *mt.AdminDisplayReply
	err   error
}

func (m *Manager) receiveDisplayLocked(u mt.Update) {
	p := m.displayPending
	if p == nil || p.generation != m.generation || p.local != m.local {
		return
	}
	var r displayResult
	if a := u.AdminDisplay; a != nil && !p.write && a.From == p.local && a.To == p.local && a.RequestID == p.id && (p.variant == 0 || mt.AdminConfigVariant(a.Config) == p.variant) {
		r.reply = a
	} else if u.Type == "routing" && u.RequestID == p.id && u.RoutingFrom == p.local && u.RoutingTo == p.local && u.RoutingChannel == 0 {
		if u.RoutingCode != 0 {
			r.err = fmt.Errorf("local admin rejected: routing error %d", u.RoutingCode)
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
func (m *Manager) displayExchange(g uint64, local uint32, config, key []byte) (*mt.AdminDisplayReply, error) {
	return m.localConfigExchange(g, local, 5, config, key)
}
func (m *Manager) localConfigExchange(g uint64, local uint32, variant uint64, config, key []byte) (*mt.AdminDisplayReply, error) {
	id, e := randomID()
	if e != nil {
		return nil, e
	}
	p := &displayPending{id: id, local: local, generation: g, result: make(chan displayResult, 1), write: config != nil, variant: variant}
	var f []byte
	if p.write {
		f, e = mt.WriteLocalConfigRequest(local, id, variant, config, key)
	} else {
		f, e = mt.ReadLocalConfigRequest(local, id, variant)
	}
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
	timeout := time.NewTimer(5 * time.Second)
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
func (m *Manager) DisplaySettings(edit *mt.DisplayEdit) (mt.DisplaySettings, error) {
	m.displayMu.Lock()
	defer m.displayMu.Unlock()
	m.mu.Lock()
	g, local, nonce, key := m.generation, m.local, m.nonce, m.displayKey
	valid := m.ready && m.link != nil && m.spec.Protocol == "meshtastic"
	m.mu.Unlock()
	if !valid || local == 0 {
		return mt.DisplaySettings{}, errors.New("Meshtastic not synchronized")
	}
	if edit != nil && (!edit.Confirm || edit.Local != local || edit.Revision == "") {
		return mt.DisplaySettings{}, errors.New("fresh local display read and confirmation required")
	}
	revision := func(config []byte) string {
		return networkproof.Digest(key, "mt-display", binary.LittleEndian.AppendUint64(nil, g), binary.LittleEndian.AppendUint32(nil, nonce), binary.LittleEndian.AppendUint32(nil, local), config)
	}
	read := func() (*mt.AdminDisplayReply, mt.DisplaySettings, error) {
		a, e := m.displayExchange(g, local, nil, nil)
		if e != nil {
			return nil, mt.DisplaySettings{}, e
		}
		d, e := mt.ValidateDisplayConfig(a.Config)
		return a, mt.DisplaySettings{Local: local, Revision: revision(a.Config), Display: d}, e
	}
	a, before, e := read()
	if e != nil {
		return before, e
	}
	defer clear(a.Passkey)
	defer clear(a.Config)
	if edit == nil {
		return before, nil
	}
	if subtle.ConstantTimeCompare([]byte(before.Revision), []byte(edit.Revision)) != 1 {
		return before, errors.New("display changed or radio reconnected; refresh before editing")
	}
	cfg, wanted, e := mt.EditDisplayConfig(a.Config, *edit)
	if e != nil {
		return before, e
	}
	defer clear(cfg)
	if _, e = m.displayExchange(g, local, cfg, a.Passkey); e != nil {
		return before, fmt.Errorf("display write unverified; reconnect/read before retrying: %w", e)
	}
	after, actual, e := read()
	if e != nil {
		return before, fmt.Errorf("display write acknowledged but readback failed: %w", e)
	}
	defer clear(after.Passkey)
	defer clear(after.Config)
	if actual.Display != wanted {
		return actual, errors.New("display readback differs from requested settings")
	}
	m.mu.Lock()
	if m.generation == g && m.local == local && m.link != nil && m.ready {
		d := actual.Display
		m.display = &d
	} else {
		e = errors.New("radio disconnected after readback")
	}
	m.mu.Unlock()
	return actual, e
}
