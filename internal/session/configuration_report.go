package session

import (
	"errors"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"time"
)

// ConfigurationReport is a deliberately incomplete, non-restorable inventory.
// Its explicit field allowlist excludes raw frames, channel secrets, endpoint
// addresses, messages, contact positions and installation network fingerprints.
type ConfigurationReport struct {
	Format     string             `json:"format"`
	CapturedAt time.Time          `json:"capturedAt"`
	Protocol   string             `json:"protocol"`
	Scope      string             `json:"scope"`
	Local      uint32             `json:"local,omitempty"`
	Firmware   string             `json:"firmware,omitempty"`
	Model      string             `json:"model,omitempty"`
	Display    *mt.DisplayInfo    `json:"display,omitempty"`
	Channels   []mt.ChannelInfo   `json:"channels,omitempty"`
	Sections   []mt.ConfigSection `json:"sections,omitempty"`
	CoreDevice *mc.Device         `json:"coreDevice,omitempty"`
	CoreSelf   *mc.Self           `json:"coreSelf,omitempty"`
}

func (m *Manager) ConfigurationReport() (ConfigurationReport, error) {
	s := m.Snapshot(0)
	if !s.Connected || !s.Ready {
		return ConfigurationReport{}, errors.New("connect and synchronize before exporting reported settings")
	}
	r := ConfigurationReport{Format: "meshbridge-settings-report-v1", CapturedAt: time.Now().UTC(), Protocol: s.Spec.Protocol, Scope: "Reported session settings only; may be stale, excludes secrets, not a restorable backup"}
	switch s.Spec.Protocol {
	case "meshtastic":
		if s.Local == 0 {
			return ConfigurationReport{}, errors.New("radio identity unavailable")
		}
		r.Local = s.Local
		m.mu.Lock()
		r.Firmware, r.Model = m.mta.firmware, m.mta.model
		m.mu.Unlock()
		r.Display = s.Display
		r.Channels = s.Channels
		r.Sections = s.ConfigSections
	case "meshcore":
		if s.MeshCore == nil || s.MeshCore.Self.Key == "" {
			return ConfigurationReport{}, errors.New("radio identity unavailable")
		}
		dev, self := s.MeshCore.Device, s.MeshCore.Self
		self.Network = ""
		r.CoreDevice = &dev
		r.CoreSelf = &self
	default:
		return ConfigurationReport{}, errors.New("structured settings unavailable for raw console")
	}
	return r, nil
}
