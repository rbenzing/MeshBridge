package radios

import (
	"errors"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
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
	return e.Manager.DisplaySettings(change)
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
	return e.Manager.LocalConfig(section, change)
}
