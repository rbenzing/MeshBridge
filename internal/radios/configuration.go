package radios

import (
	"errors"
	"fmt"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
	"time"
)

func (h *Hub) CoreChannel(e *Entry, index byte) (mc.ChannelInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mc.ChannelInfo{}, errors.New("radio removed")
	}
	return e.Manager.CoreChannel(index)
}
func (h *Hub) CoreSetChannel(e *Entry, identity string, v mc.ChannelChange) (mc.ChannelInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mc.ChannelInfo{}, errors.New("radio removed")
	}
	t := target(e.Manager.Snapshot(0))
	if !t.Valid() || t.Protocol != "meshcore" || t.Identity != identity {
		return mc.ChannelInfo{}, errors.New("radio identity changed; refresh before editing")
	}
	v.ExpectedIdentity = identity
	return e.Manager.CoreSetChannel(v)
}

func (h *Hub) CoreDeviceSettings(e *Entry, change *mc.DeviceChange) (mc.DeviceSettings, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mc.DeviceSettings{}, errors.New("radio removed")
	}
	return e.Manager.CoreDeviceSettings(change)
}

func (h *Hub) ConfigurationReport(e *Entry) (session.ConfigurationReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return session.ConfigurationReport{}, errors.New("radio removed")
	}
	return e.Manager.ConfigurationReport()
}

func (h *Hub) DisplaySettings(e *Entry, change *mt.DisplayEdit) (mt.DisplaySettings, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mt.DisplaySettings{}, errors.New("radio removed")
	}
	if change == nil {
		return e.Manager.DisplaySettings(nil)
	}
	return h.displayWrite(e, change)
}

// displayWrite writes a display edit; the caller holds e.mu.
func (h *Hub) displayWrite(e *Entry, change *mt.DisplayEdit) (mt.DisplaySettings, error) {
	w, err := e.Manager.WriteDisplay(*change, e.auto)
	if err == nil {
		_, err = h.finish(e, w)
	}
	if err != nil {
		return mt.DisplaySettings{}, err
	}
	return e.Manager.DisplaySettings(nil)
}

// localConfigWrite writes a legacy local-config edit; the caller holds e.mu.
func (h *Hub) localConfigWrite(e *Entry, section string, change *mt.LocalConfigEdit) (mt.LocalConfig, error) {
	w, err := e.Manager.WriteLocalConfig(section, *change, e.auto)
	if err == nil {
		_, err = h.finish(e, w)
	}
	if err != nil {
		return mt.LocalConfig{}, err
	}
	return e.Manager.LocalConfig(section, nil)
}

// finish completes a write: a direct write is already verified; a
// transactional one waits for the reboot and reconnect, then verifies. The
// caller holds e.mu.
func (h *Hub) finish(e *Entry, w session.MeshtasticWrite) (session.MeshtasticEditResult, error) {
	if w.Result != nil {
		return *w.Result, nil
	}
	if err := h.awaitReboot(e, w.Commit); err != nil {
		return session.MeshtasticEditResult{}, err
	}
	return e.Manager.VerifyMeshtastic(w.Commit)
}

// awaitReboot waits for the radio to reboot after a committed write and for
// the hub's automatic reconnect to restore the session. The caller holds
// e.mu; it is released while waiting because the reconnect needs it.
func (h *Hub) awaitReboot(e *Entry, t *session.MeshtasticCommit) error {
	e.mu.Unlock()
	err := e.Manager.AwaitMeshtasticReboot(t, func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return !e.removed && e.desired && e.auto
	})
	e.mu.Lock()
	if err == nil && e.removed {
		err = fmt.Errorf("%w: radio removed before readback", session.ErrUnverified)
	}
	if err == nil {
		// The reboot was planned and the radio is back: do not let it grow the
		// reconnect back-off for the next planned reboot (the hub loop resets
		// it only when it can take the entry lock between operations).
		e.delay, e.next = time.Second, time.Time{}
	}
	return err
}

// MeshtasticSection reads one settings section (secrets only on request).
func (h *Hub) MeshtasticSection(e *Entry, section string, secrets bool) (session.MeshtasticSection, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return session.MeshtasticSection{}, errors.New("radio removed")
	}
	return e.Manager.MeshtasticSection(section, secrets)
}

// MeshtasticChannels reads all eight channel slots.
func (h *Hub) MeshtasticChannels(e *Entry, secrets bool) ([]session.MeshtasticSection, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return nil, errors.New("radio removed")
	}
	return e.Manager.MeshtasticChannels(secrets)
}

// EditMeshtastic writes a section edit with the planned strategy and
// verifies it (after the reboot and automatic reconnect when transactional).
func (h *Hub) EditMeshtastic(e *Entry, edit session.MeshtasticEdit) (session.MeshtasticEditResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return h.editMeshtasticLocked(e, edit)
}

func (h *Hub) editMeshtasticLocked(e *Entry, edit session.MeshtasticEdit) (session.MeshtasticEditResult, error) {
	if e.removed {
		return session.MeshtasticEditResult{}, errors.New("radio removed")
	}
	w, err := e.Manager.WriteMeshtastic(edit, e.auto)
	if err != nil {
		return session.MeshtasticEditResult{}, err
	}
	return h.finish(e, w)
}

// MeshtasticPlan tells a client, before it writes, whether an edit is
// written directly or in a transaction that restarts the radio. The write
// recomputes the plan from the live settings.
type MeshtasticPlan struct {
	mt.WritePlan
	RequiresConfirmReboot bool `json:"requiresConfirmReboot"`
	AutoReconnect         bool `json:"autoReconnect"`
}

// PlanMeshtastic plans an edit on a fresh read without writing.
func (h *Hub) PlanMeshtastic(e *Entry, edit session.MeshtasticEdit) (MeshtasticPlan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return MeshtasticPlan{}, errors.New("radio removed")
	}
	p, err := e.Manager.PlanMeshtastic(edit)
	return MeshtasticPlan{WritePlan: p, RequiresConfirmReboot: p.Reboot, AutoReconnect: e.auto}, err
}

func (h *Hub) CoreContacts(e *Entry, change *mc.ContactChange) (mc.ContactAdmin, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mc.ContactAdmin{}, errors.New("radio removed")
	}
	return e.Manager.CoreContacts(change)
}

func (h *Hub) LocalConfig(e *Entry, section string, change *mt.LocalConfigEdit) (mt.LocalConfig, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mt.LocalConfig{}, errors.New("radio removed")
	}
	if change == nil {
		return e.Manager.LocalConfig(section, nil)
	}
	return h.localConfigWrite(e, section, change)
}
