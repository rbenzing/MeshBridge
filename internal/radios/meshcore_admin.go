package radios

import (
	"errors"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/session"
)

// MeshCore administration. Local operations hold the entry lock for their
// duration (at most the protocol's 25 s bound), like CoreDeviceSettings.
// Remote-node operations can wait up to ~150 s for a mesh reply, so they only
// check the entry under the lock; holding it would stall the radio list,
// disconnect and removal. The protocol client still serializes them with every
// other command and rechecks the radio identity itself.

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

func (h *Hub) CoreCapabilities(e *Entry) (mc.Capabilities, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Capabilities, error) { return m.CoreCapabilities() })
}
func (h *Hub) CoreTuning(e *Entry, change *mc.TuningChange) (mc.Tuning, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Tuning, error) { return m.CoreTuning(change) })
}
func (h *Hub) CoreAutoAdd(e *Entry, change *mc.AutoAddChange) (mc.AutoAddConfig, error) {
	return coreLocked(e, func(m *session.Manager) (mc.AutoAddConfig, error) { return m.CoreAutoAdd(change) })
}
func (h *Hub) CoreCustomVars(e *Entry, change *mc.CustomVarChange) ([]mc.CustomVar, error) {
	return coreLocked(e, func(m *session.Manager) ([]mc.CustomVar, error) { return m.CoreCustomVars(change) })
}
func (h *Hub) CoreRadioOptions(e *Entry, change *mc.RadioOptionsChange) (mc.RadioOptions, error) {
	return coreLocked(e, func(m *session.Manager) (mc.RadioOptions, error) { return m.CoreRadioOptions(change) })
}
func (h *Hub) CoreDiagnostics(e *Entry) (mc.Diagnostics, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Diagnostics, error) { return m.CoreDiagnostics() })
}
func (h *Hub) CoreSendAdvert(e *Entry, r mc.AdvertRequest) error {
	_, err := coreLocked(e, func(m *session.Manager) (struct{}, error) { return struct{}{}, m.CoreSendAdvert(r) })
	return err
}
func (h *Hub) CoreContactDetail(e *Entry, key string) (mc.ContactDetail, error) {
	return coreLocked(e, func(m *session.Manager) (mc.ContactDetail, error) { return m.CoreContactDetail(key) })
}
func (h *Hub) CoreContactOperation(e *Entry, op mc.ContactOperation) (mc.ContactDetail, error) {
	return coreLocked(e, func(m *session.Manager) (mc.ContactDetail, error) { return m.CoreContactOperation(op) })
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
	return coreRemote(e, func(m *session.Manager) (mc.RemoteValue, error) { return m.CoreRemoteSet(r) })
}
func (h *Hub) CoreSelfTelemetry(e *Entry) (mc.Telemetry, error) {
	return coreLocked(e, func(m *session.Manager) (mc.Telemetry, error) { return m.CoreSelfTelemetry() })
}
func (h *Hub) CoreRemotePassword(e *Entry, r mc.RemotePasswordRequest) error {
	_, err := coreRemote(e, func(m *session.Manager) (struct{}, error) { return struct{}{}, m.CoreRemotePassword(r) })
	return err
}
