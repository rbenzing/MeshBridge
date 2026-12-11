package session

import (
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
)

// MeshCore maintenance, identity key and remote maintenance wrappers (0.8).
// The protocol client re-verifies identity, checks the explicit confirmation
// inputs, serializes every command on its worker and ends the session after a
// reboot, factory reset or identity import. Each operation's risk class is in
// mc.AdminOperations and in its result. Events recorded here never contain a
// PIN, password or key.

// CoreReboot restarts the companion; the session ends. Reconnect, then call
// CoreCheckReconnect with the result's Reconnect.
func (m *Manager) CoreReboot(r mc.RebootRequest) (mc.MaintenanceResult, error) {
	v, err := coreCall(m, func(c *mc.Client) (mc.MaintenanceResult, error) { return c.Reboot(r) })
	if v.Sent {
		m.coreEvent("MeshCore reboot sent on operator request; reconnect and verify identity")
	}
	return v, err
}

// CoreFactoryReset erases the companion; the session ends and the next
// session must treat the radio as a new device.
func (m *Manager) CoreFactoryReset(r mc.FactoryResetRequest) (mc.MaintenanceResult, error) {
	v, err := coreCall(m, func(c *mc.Client) (mc.MaintenanceResult, error) { return c.FactoryReset(r) })
	if v.Sent {
		m.coreEvent("MeshCore factory reset sent on operator request; the radio is expected to return with a new identity")
	}
	return v, err
}

// CoreCheckReconnect re-verifies the identity on the new session after
// CoreReboot, CoreFactoryReset or CoreImportIdentityKey.
func (m *Manager) CoreCheckReconnect(x mc.ReconnectExpectation) (mc.ReconnectCheck, error) {
	return coreCall(m, func(c *mc.Client) (mc.ReconnectCheck, error) { return c.CheckReconnect(x) })
}

// CoreExportIdentityKey returns the companion's private key only inside the
// opaque mc.IdentityKey; seal it with IdentityKey.Seal before storing it.
func (m *Manager) CoreExportIdentityKey(r mc.IdentityExportRequest) (mc.IdentityKey, error) {
	return coreCall(m, func(c *mc.Client) (mc.IdentityKey, error) { return c.ExportIdentityKey(r) })
}

// CoreImportIdentityKey replaces the companion's identity; the session ends.
func (m *Manager) CoreImportIdentityKey(r mc.IdentityImportRequest) (mc.IdentityImportResult, error) {
	v, err := coreCall(m, func(c *mc.Client) (mc.IdentityImportResult, error) { return c.ImportIdentityKey(r) })
	if v.SessionEnded {
		m.coreEvent("MeshCore identity key imported on operator request; reconnect and verify identity")
	}
	return v, err
}

// CoreSetDevicePIN stores the BLE pairing PIN; the PIN is never returned.
func (m *Manager) CoreSetDevicePIN(r mc.DevicePINRequest) (mc.DevicePINResult, error) {
	v, err := coreCall(m, func(c *mc.Client) (mc.DevicePINResult, error) { return c.SetDevicePIN(r) })
	if err == nil {
		m.coreEvent("MeshCore BLE pairing PIN changed; applies from the next boot")
	}
	return v, err
}

// CoreRemoteReboot restarts a logged-in remote node; the result is unverified.
func (m *Manager) CoreRemoteReboot(r mc.RemoteRebootRequest) (mc.RemoteRebootResult, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteRebootResult, error) { return c.RemoteReboot(r) })
}

// CoreRemoteClearStats resets a logged-in repeater's or room server's counters.
func (m *Manager) CoreRemoteClearStats(r mc.RemoteClearStatsRequest) (mc.RemoteClearStatsResult, error) {
	return coreCall(m, func(c *mc.Client) (mc.RemoteClearStatsResult, error) { return c.RemoteClearStats(r) })
}

func (m *Manager) coreEvent(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.eventLocked("system", text, nil)
}
