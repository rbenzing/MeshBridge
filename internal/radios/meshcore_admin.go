package radios

import (
	"errors"

	"github.com/rbenzing/meshbridge/internal/audit"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/session"
)

// MeshCore administration. Local operations hold the entry lock for their
// duration (at most the protocol's 25 s bound), like CoreDeviceSettings.
// Remote-node operations can wait up to ~150 s for a mesh reply, so they only
// check the entry under the lock; holding it would stall the radio list,
// disconnect and removal. The protocol client still serializes them with every
// other command and rechecks the radio identity itself. Writes record an
// audit receipt (audit.go).

func coreLocked[T any](e *Entry, f func(*session.Manager) (T, error)) (T, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		var zero T
		return zero, errors.New("radio removed")
	}
	return f(e.Manager)
}

func coreRemote[T any](e *Entry, f func(*session.Manager) (T, error)) (T, error) {
	e.mu.Lock()
	removed, m := e.removed, e.Manager
	e.mu.Unlock()
	if removed {
		var zero T
		return zero, errors.New("radio removed")
	}
	return f(m)
}

// coreWrite runs a local MeshCore write under the entry lock with a receipt.
func coreWrite[T any](h *Hub, e *Entry, b audit.Begin, f func(*session.Manager) (T, error), describe func(T) audit.Final) (T, error) {
	b.Protocol, b.Risk = "meshcore", "write"
	return coreLocked(e, func(m *session.Manager) (T, error) {
		return audited(h, e, b, func() (T, error) { return f(m) }, describe)
	})
}

// coreRemoteWrite runs a remote-node write with a receipt, without holding
// the entry lock (see coreRemote).
func coreRemoteWrite[T any](h *Hub, e *Entry, b audit.Begin, f func(*session.Manager) (T, error), describe func(T) audit.Final) (T, error) {
	b.Protocol, b.Risk = "meshcore", "write"
	return coreRemote(e, func(m *session.Manager) (T, error) {
		return audited(h, e, b, func() (T, error) { return f(m) }, describe)
	})
}

func (h *Hub) CoreCapabilities(e *Entry) (mc.Capabilities, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Capabilities, error) { return m.CoreCapabilities() })
}
func (h *Hub) CoreTuning(e *Entry, change *mc.TuningChange) (mc.Tuning, error) {
	if change == nil {
		return coreLocked(e, func(m *session.Manager) (mc.Tuning, error) { return m.CoreTuning(nil) })
	}
	c := *change
	var changes []string
	if c.Tuning.RxDelayBaseMilli != c.Expected.RxDelayBaseMilli {
		changes = append(changes, "rxDelayBaseMilli")
	}
	if c.Tuning.AirtimeFactorMilli != c.Expected.AirtimeFactorMilli {
		changes = append(changes, "airtimeFactorMilli")
	}
	return coreWrite(h, e, audit.Begin{Operation: "meshcore.tuning.set", Changes: changes},
		func(m *session.Manager) (mc.Tuning, error) { return m.CoreTuning(&c) },
		func(v mc.Tuning) audit.Final { return audit.Final{Before: c.Expected, After: v} })
}
func (h *Hub) CoreAutoAdd(e *Entry, change *mc.AutoAddChange) (mc.AutoAddConfig, error) {
	if change == nil {
		return coreLocked(e, func(m *session.Manager) (mc.AutoAddConfig, error) { return m.CoreAutoAdd(nil) })
	}
	c := *change
	var changes []string
	if c.Config.Flags != c.Expected.Flags {
		changes = append(changes, "flags")
	}
	if !samePtr(c.Config.MaxHops, c.Expected.MaxHops) {
		changes = append(changes, "maxHops")
	}
	return coreWrite(h, e, audit.Begin{Operation: "meshcore.autoadd.set", Changes: changes},
		func(m *session.Manager) (mc.AutoAddConfig, error) { return m.CoreAutoAdd(&c) },
		func(v mc.AutoAddConfig) audit.Final { return audit.Final{Before: c.Expected, After: v} })
}
func (h *Hub) CoreCustomVars(e *Entry, change *mc.CustomVarChange) ([]mc.CustomVar, error) {
	if change == nil {
		return coreLocked(e, func(m *session.Manager) ([]mc.CustomVar, error) { return m.CoreCustomVars(nil) })
	}
	c := *change
	return coreWrite(h, e, audit.Begin{Operation: "meshcore.customvar.set", Target: c.Name, Changes: []string{"value"}},
		func(m *session.Manager) ([]mc.CustomVar, error) { return m.CoreCustomVars(&c) },
		func(v []mc.CustomVar) audit.Final {
			after, _ := varValue(v, c.Name)
			return audit.Final{Before: c.Expected, After: after}
		})
}
func (h *Hub) CoreRadioOptions(e *Entry, change *mc.RadioOptionsChange) (mc.RadioOptions, error) {
	if change == nil {
		return coreLocked(e, func(m *session.Manager) (mc.RadioOptions, error) { return m.CoreRadioOptions(nil) })
	}
	c := *change
	var changes []string
	if c.ClientRepeat != nil {
		changes = append(changes, "clientRepeat")
	}
	if c.PathHashMode != nil {
		changes = append(changes, "pathHashMode")
	}
	return coreWrite(h, e, audit.Begin{Operation: "meshcore.radio-options.set", Changes: changes},
		func(m *session.Manager) (mc.RadioOptions, error) { return m.CoreRadioOptions(&c) },
		func(v mc.RadioOptions) audit.Final {
			return audit.Final{Before: backupRadioOptions{ClientRepeat: c.ExpectedClientRepeat, PathHashMode: c.ExpectedPathHashMode},
				After: backupRadioOptions{ClientRepeat: v.ClientRepeat, PathHashMode: v.PathHashMode}}
		})
}
func (h *Hub) CoreDiagnostics(e *Entry) (mc.Diagnostics, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Diagnostics, error) { return m.CoreDiagnostics() })
}

// CoreSendAdvert transmits this radio's advertisement (flood or zero-hop).
func (h *Hub) CoreSendAdvert(e *Entry, r mc.AdvertRequest) error {
	t := "zero-hop"
	if r.Flood {
		t = "flood"
	}
	_, err := coreWrite(h, e, audit.Begin{Operation: "meshcore.advert", Target: t},
		func(m *session.Manager) (struct{}, error) { return struct{}{}, m.CoreSendAdvert(r) }, nil)
	return err
}
func (h *Hub) CoreContactDetail(e *Entry, key string) (mc.ContactDetail, error) {
	return coreLocked(e, func(m *session.Manager) (mc.ContactDetail, error) { return m.CoreContactDetail(key) })
}
func (h *Hub) CoreContactOperation(e *Entry, op mc.ContactOperation) (mc.ContactDetail, error) {
	return coreWrite(h, e, audit.Begin{Operation: "meshcore.contact.operation", Target: op.Action, Subject: op.Key},
		func(m *session.Manager) (mc.ContactDetail, error) { return m.CoreContactOperation(op) }, nil)
}
func (h *Hub) CoreExportContact(e *Entry, identity, key string) (string, error) {
	return coreLocked(e, func(m *session.Manager) (string, error) { return m.CoreExportContact(identity, key) })
}
func (h *Hub) CoreRemoteCapabilities(e *Entry, key string) (mc.RemoteCapabilities, error) {
	return coreLocked(e, func(m *session.Manager) (mc.RemoteCapabilities, error) { return m.CoreRemoteCapabilities(key) })
}
func (h *Hub) CoreRemoteSessions(e *Entry) ([]mc.RemoteSession, error) {
	return coreLocked(e, func(m *session.Manager) ([]mc.RemoteSession, error) { return m.CoreRemoteSessions() })
}
func (h *Hub) CoreRemoteLogout(e *Entry, r mc.RemoteRequest) error {
	_, err := coreLocked(e, func(m *session.Manager) (struct{}, error) { return struct{}{}, m.CoreRemoteLogout(r) })
	return err
}
func (h *Hub) CoreRemoteLogin(e *Entry, r mc.RemoteLoginRequest) (mc.RemoteSession, error) {
	return coreRemote(e, func(m *session.Manager) (mc.RemoteSession, error) { return m.CoreRemoteLogin(r) })
}
func (h *Hub) CoreRemoteStatus(e *Entry, r mc.RemoteRequest) (mc.RemoteStatus, error) {
	return coreRemote(e, func(m *session.Manager) (mc.RemoteStatus, error) { return m.CoreRemoteStatus(r) })
}
func (h *Hub) CoreRemoteTelemetry(e *Entry, r mc.RemoteRequest) (mc.Telemetry, error) {
	return coreRemote(e, func(m *session.Manager) (mc.Telemetry, error) { return m.CoreRemoteTelemetry(r) })
}
func (h *Hub) CoreRemoteGet(e *Entry, r mc.RemoteGetRequest) (mc.RemoteValue, error) {
	return coreRemote(e, func(m *session.Manager) (mc.RemoteValue, error) { return m.CoreRemoteGet(r) })
}
func (h *Hub) CoreRemoteSet(e *Entry, r mc.RemoteSetRequest) (mc.RemoteValue, error) {
	b := audit.Begin{Operation: "meshcore.remote.set", Target: r.Name, Subject: r.Key, Changes: []string{"value"},
		Acknowledged: acks("acceptStrandRisk", r.AcceptStrandRisk)}
	return coreRemoteWrite(h, e, b, func(m *session.Manager) (mc.RemoteValue, error) { return m.CoreRemoteSet(r) },
		func(v mc.RemoteValue) audit.Final { return audit.Final{Before: r.Expected, After: v.Value} })
}
func (h *Hub) CoreSelfTelemetry(e *Entry) (mc.Telemetry, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Telemetry, error) { return m.CoreSelfTelemetry() })
}

// CoreRemotePassword changes a remote node's password. The receipt records
// the password kind only, never the password.
func (h *Hub) CoreRemotePassword(e *Entry, r mc.RemotePasswordRequest) error {
	_, err := coreRemoteWrite(h, e, audit.Begin{Operation: "meshcore.remote.password", Target: r.Kind, Subject: r.Key, Changes: []string{"password"}},
		func(m *session.Manager) (struct{}, error) { return struct{}{}, m.CoreRemotePassword(r) }, nil)
	return err
}
