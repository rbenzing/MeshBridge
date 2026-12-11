package session

import (
	"errors"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
)

// MeshCore administration wrappers. Validation, confirmation, identity, stale
// value and readback checks live in the protocol client, which serializes every
// operation with messaging. Nothing here logs or records request contents.

func coreCall[T any](m *Manager, f func(*mc.Client) (T, error)) (T, error) {
	m.mu.Lock()
	c := m.core
	m.mu.Unlock()
	if c == nil {
		var zero T
		return zero, errors.New("MeshCore not connected")
	}
	return f(c)
}

func (m *Manager) CoreCapabilities() (mc.Capabilities, error) {
	return coreCall(m, func(c *mc.Client) (mc.Capabilities, error) {
		if !c.Snapshot().Ready {
			return mc.Capabilities{}, errors.New("MeshCore not synchronized")
		}
		return c.Capabilities(), nil
	})
}
func (m *Manager) CoreTuning(change *mc.TuningChange) (mc.Tuning, error) {
	return coreCall(m, func(c *mc.Client) (mc.Tuning, error) { return c.Tuning(change) })
}
func (m *Manager) CoreAutoAdd(change *mc.AutoAddChange) (mc.AutoAddConfig, error) {
	return coreCall(m, func(c *mc.Client) (mc.AutoAddConfig, error) { return c.AutoAdd(change) })
}
func (m *Manager) CoreCustomVars(change *mc.CustomVarChange) ([]mc.CustomVar, error) {
	return coreCall(m, func(c *mc.Client) ([]mc.CustomVar, error) { return c.CustomVars(change) })
}
func (m *Manager) CoreRadioOptions(change *mc.RadioOptionsChange) (mc.RadioOptions, error) {
	return coreCall(m, func(c *mc.Client) (mc.RadioOptions, error) { return c.RadioOptions(change) })
}
func (m *Manager) CoreDiagnostics() (mc.Diagnostics, error) {
	return coreCall(m, func(c *mc.Client) (mc.Diagnostics, error) { return c.Diagnostics() })
}
func (m *Manager) CoreSendAdvert(r mc.AdvertRequest) error {
	_, err := coreCall(m, func(c *mc.Client) (struct{}, error) { return struct{}{}, c.SendAdvert(r) })
	return err
}
func (m *Manager) CoreContactDetail(key string) (mc.ContactDetail, error) {
	return coreCall(m, func(c *mc.Client) (mc.ContactDetail, error) { return c.ContactDetail(key) })
}
func (m *Manager) CoreContactOperation(op mc.ContactOperation) (mc.ContactDetail, error) {
	return coreCall(m, func(c *mc.Client) (mc.ContactDetail, error) { return c.ContactOperation(op) })
}
func (m *Manager) CoreExportContact(identity, key string) (string, error) {
	return coreCall(m, func(c *mc.Client) (string, error) { return c.ExportContact(identity, key) })
}
func (m *Manager) CoreRemoteCapabilities(key string) (mc.RemoteCapabilities, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteCapabilities, error) { return c.RemoteCapabilities(key) })
}
func (m *Manager) CoreRemoteSessions() ([]mc.RemoteSession, error) {
	return coreCall(m, func(c *mc.Client) ([]mc.RemoteSession, error) { return c.RemoteSessions(), nil })
}

// CoreRemoteLogin passes the password straight to the protocol client, which
// clears its own byte copies; it is never stored or recorded as an event here.
func (m *Manager) CoreRemoteLogin(r mc.RemoteLoginRequest) (mc.RemoteSession, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteSession, error) { return c.RemoteLogin(r) })
}
func (m *Manager) CoreRemoteLogout(r mc.RemoteRequest) error {
	_, err := coreCall(m, func(c *mc.Client) (struct{}, error) { return struct{}{}, c.RemoteLogout(r) })
	return err
}
func (m *Manager) CoreRemoteStatus(r mc.RemoteRequest) (mc.RemoteStatus, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteStatus, error) { return c.RemoteStatus(r) })
}
func (m *Manager) CoreRemoteTelemetry(r mc.RemoteRequest) (mc.Telemetry, error) {
	return coreCall(m, func(c *mc.Client) (mc.Telemetry, error) { return c.RemoteTelemetry(r) })
}
func (m *Manager) CoreRemoteGet(r mc.RemoteGetRequest) (mc.RemoteValue, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteValue, error) { return c.RemoteGet(r) })
}
func (m *Manager) CoreRemoteSet(r mc.RemoteSetRequest) (mc.RemoteValue, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteValue, error) { return c.RemoteSet(r) })
}
func (m *Manager) CoreSelfTelemetry() (mc.Telemetry, error) {
	return coreCall(m, func(c *mc.Client) (mc.Telemetry, error) { return c.SelfTelemetry() })
}

// CoreRemotePassword passes the new password straight to the protocol client;
// it is never stored or recorded as an event here.
func (m *Manager) CoreRemotePassword(r mc.RemotePasswordRequest) error {
	_, err := coreCall(m, func(c *mc.Client) (struct{}, error) { return struct{}{}, c.RemotePassword(r) })
	return err
}
