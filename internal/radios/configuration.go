package radios

import (
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/audit"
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
	var changes []string
	switch {
	case v.Delete:
		changes = []string{"delete"}
	case v.Secret != "":
		changes = []string{"name", "secret"}
	default:
		changes = []string{"name"}
	}
	b := audit.Begin{Protocol: "meshcore", Operation: "meshcore.channel.set", Target: fmt.Sprintf("channel:%d", v.Index), Risk: "write", Changes: changes}
	return audited(h, e, b, func() (mc.ChannelInfo, error) {
		t := target(e.Manager.Snapshot(0))
		if !t.Valid() || t.Protocol != "meshcore" || t.Identity != identity {
			return mc.ChannelInfo{}, errors.New("radio identity changed; refresh before editing")
		}
		v.ExpectedIdentity = identity
		return e.Manager.CoreSetChannel(v)
	}, func(r mc.ChannelInfo) audit.Final {
		r.Revision = ""
		return audit.Final{Before: map[string]string{"name": v.ExpectedName}, After: r}
	})
}

func (h *Hub) CoreDeviceSettings(e *Entry, change *mc.DeviceChange) (mc.DeviceSettings, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return mc.DeviceSettings{}, errors.New("radio removed")
	}
	if change == nil {
		return e.Manager.CoreDeviceSettings(nil)
	}
	c := *change
	b := audit.Begin{Protocol: "meshcore", Operation: "meshcore.device.set", Risk: "write", Changes: deviceChanges(c)}
	return audited(h, e, b, func() (mc.DeviceSettings, error) { return e.Manager.CoreDeviceSettings(&c) }, func(r mc.DeviceSettings) audit.Final {
		r.Clock = 0
		return audit.Final{Before: struct {
			Name     string
			Position *mc.AdvertPosition
			Policy   *mc.DevicePolicy
			RF       *mc.RFSettings
		}{c.ExpectedName, c.ExpectedPosition, c.ExpectedPolicy, c.ExpectedRF}, After: r}
	})
}

// deviceChanges names the parts of a MeshCore device change.
func deviceChanges(c mc.DeviceChange) []string {
	var out []string
	if c.Name != "" {
		out = append(out, "name")
	}
	if c.SyncClock {
		out = append(out, "clock")
	}
	if c.Position != nil {
		out = append(out, "position")
	}
	if c.Policy != nil {
		out = append(out, "policy")
	}
	if c.RF != nil {
		out = append(out, "rf")
	}
	return out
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
	var changes []string
	for _, f := range []struct {
		name string
		set  bool
	}{{"screenOnSeconds", change.ScreenOnSeconds != nil}, {"flip", change.Flip != nil}, {"carouselSeconds", change.CarouselSeconds != nil},
		{"bold", change.Bold != nil}, {"wakeOnMotion", change.WakeOnMotion != nil}} {
		if f.set {
			changes = append(changes, f.name)
		}
	}
	var res session.MeshtasticEditResult
	b := audit.Begin{Protocol: "meshtastic", Operation: "meshtastic.display.set", Target: "display", Risk: "write", Changes: changes,
		Acknowledged: acks("confirmReboot", change.ConfirmReboot)}
	return audited(h, e, b, func() (v mt.DisplaySettings, err error) {
		v, res, err = h.displayWrite(e, change)
		return v, err
	}, func(v mt.DisplaySettings) audit.Final { f := legacyFinal(res); f.After = v.Display; return f })
}

// legacyFinal describes a legacy display or local-config write: its plan.
func legacyFinal(r session.MeshtasticEditResult) audit.Final {
	return audit.Final{Plan: &audit.Plan{Strategy: r.Plan.Strategy, Reboot: r.Plan.Reboot, Rebooted: r.Rebooted, Reason: r.Plan.Reason}}
}

// displayWrite writes a display edit; the caller holds e.mu.
func (h *Hub) displayWrite(e *Entry, change *mt.DisplayEdit) (mt.DisplaySettings, session.MeshtasticEditResult, error) {
	var res session.MeshtasticEditResult
	w, err := e.Manager.WriteDisplay(*change, e.auto)
	if err == nil {
		res, err = h.finish(e, w)
	}
	if err != nil {
		return mt.DisplaySettings{}, res, err
	}
	v, err := e.Manager.DisplaySettings(nil)
	if err != nil {
		err = &refreshError{err}
	}
	return v, res, err
}

// localConfigWrite writes a legacy local-config edit; the caller holds e.mu.
func (h *Hub) localConfigWrite(e *Entry, section string, change *mt.LocalConfigEdit) (mt.LocalConfig, session.MeshtasticEditResult, error) {
	var res session.MeshtasticEditResult
	w, err := e.Manager.WriteLocalConfig(section, *change, e.auto)
	if err == nil {
		res, err = h.finish(e, w)
	}
	if err != nil {
		return mt.LocalConfig{}, res, err
	}
	v, err := e.Manager.LocalConfig(section, nil)
	if err != nil {
		err = &refreshError{err}
	}
	return v, res, err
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
	b := audit.Begin{Protocol: "meshtastic", Operation: "meshtastic.section.set", Target: edit.Section, Risk: "write", Changes: changedKeys(edit.Changes),
		Acknowledged: acks("confirmReboot", edit.ConfirmReboot, "allowSecrets", edit.AllowSecrets)}
	return audited(h, e, b, func() (session.MeshtasticEditResult, error) { return h.editMeshtasticLocked(e, edit) }, meshtasticFinal)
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
	if change == nil {
		return e.Manager.CoreContacts(nil)
	}
	c := *change
	b := audit.Begin{Protocol: "meshcore", Operation: "meshcore.contacts.set", Target: c.Action, Subject: c.Key, Risk: "write"}
	return audited(h, e, b, func() (mc.ContactAdmin, error) { return e.Manager.CoreContacts(&c) }, nil)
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
	var res session.MeshtasticEditResult
	b := audit.Begin{Protocol: "meshtastic", Operation: "meshtastic.config.set", Target: section, Risk: "write", Changes: changedKeys(change.Changes),
		Acknowledged: acks("confirmReboot", change.ConfirmReboot)}
	return audited(h, e, b, func() (v mt.LocalConfig, err error) {
		v, res, err = h.localConfigWrite(e, section, change)
		return v, err
	}, func(v mt.LocalConfig) audit.Final { f := legacyFinal(res); f.After = v.Fields; return f })
}
