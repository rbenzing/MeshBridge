package radios

// The unified, versioned capability API (GET /api/capabilities,
// docs/ADMIN-AUDIT.md). It is assembled from the existing sources of truth:
// the Meshtastic section table (mt.Sections, mt.FirmwareEffectOf), MeshCore
// version gates (mc.CapabilitiesFor), MeshCore remote capabilities and the
// remote setting allowlist (mc.RemoteSettings), and the registry of
// privileged operations (RegisterOperation). It keeps no table of its own.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rbenzing/meshbridge/internal/approval"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
)

// CapabilitiesVersion is the version of the capability document layout.
const CapabilitiesVersion = 1

// Capabilities describes what MeshBridge can do with the selected radio now.
type Capabilities struct {
	Version   int              `json:"version"`
	Radio     string           `json:"radio"`
	Protocol  string           `json:"protocol"`
	Connected bool             `json:"connected"`
	Ready     bool             `json:"ready"`
	Firmware  FirmwareSupport  `json:"firmware"`
	Areas     []CapabilityArea `json:"areas"`
}

// FirmwareSupport compares the reported firmware with the validated range.
// Basis says what is compared: the Meshtastic firmware release, or the
// MeshCore companion protocol version code (FIRMWARE_VER_CODE).
type FirmwareSupport struct {
	Reported  string       `json:"reported,omitempty"`
	Code      *int         `json:"code,omitempty"`
	Basis     string       `json:"basis,omitempty"`
	Validated VersionRange `json:"validated"`
	InRange   bool         `json:"inRange"`
	Note      string       `json:"note,omitempty"`
}

// VersionRange is an inclusive range.
type VersionRange struct {
	Min string `json:"min,omitempty"`
	Max string `json:"max,omitempty"`
}

// CapabilityArea groups related items.
type CapabilityArea struct {
	ID    string       `json:"id"`
	Items []Capability `json:"items"`
}

// Capability is one section, setting or operation. Risk is set for items
// that can be written or executed. Reboot is the Meshtastic firmware's
// restart behaviour on set ("always", "never", "when-changed"). Requires
// lists the request flags a write needs beyond confirm (for example
// acceptStrandRisk, typedAcknowledgement). Unavailable explains why an item
// cannot be read or written now.
type Capability struct {
	ID          string        `json:"id"`
	Read        bool          `json:"read"`
	Write       bool          `json:"write"`
	Risk        approval.Risk `json:"risk,omitempty"`
	Reboot      string        `json:"reboot,omitempty"`
	Requires    []string      `json:"requires,omitempty"`
	Unavailable string        `json:"unavailable,omitempty"`
}

const notReady = "radio not connected and synchronized"

// Capabilities reports the capability document for radio e. remoteKey, when
// given, adds the role and session-specific remote administration of that
// MeshCore contact.
func (h *Hub) Capabilities(e *Entry, remoteKey string) (Capabilities, error) {
	e.mu.Lock()
	removed := e.removed
	e.mu.Unlock()
	if removed {
		return Capabilities{}, errors.New("radio removed")
	}
	s := e.Manager.Snapshot(0)
	c := Capabilities{Version: CapabilitiesVersion, Radio: e.ID, Protocol: s.Spec.Protocol, Connected: s.Connected, Ready: s.Ready && s.Connected, Areas: []CapabilityArea{}}
	switch c.Protocol {
	case "meshtastic":
		h.meshtasticCapabilities(e, &c)
	case "meshcore":
		if err := h.meshcoreCapabilities(e, s.MeshCore, remoteKey, &c); err != nil {
			return Capabilities{}, err
		}
	}
	if remoteKey != "" && c.Protocol != "meshcore" {
		return Capabilities{}, errors.New("remote capabilities require a MeshCore radio")
	}
	// Registered operations join an existing area of the same ID.
	for _, a := range h.operationCapabilities(e, c.Protocol) {
		merged := false
		for i := range c.Areas {
			if c.Areas[i].ID == a.ID {
				c.Areas[i].Items, merged = append(c.Areas[i].Items, a.Items...), true
			}
		}
		if !merged {
			c.Areas = append(c.Areas, a)
		}
	}
	return c, nil
}

// meshtasticCapabilities reports firmware support from the session's
// MeshtasticDeviceState (mt.CheckFirmware against mt.ValidatedFirmware): the
// same gate every Meshtastic write and maintenance command applies.
func (h *Hub) meshtasticCapabilities(e *Entry, c *Capabilities) {
	r := mt.ValidatedFirmware()
	c.Firmware = FirmwareSupport{Basis: "firmware-release", Validated: VersionRange{Min: r.Min, Max: r.Max}}
	var st session.MeshtasticDeviceState
	gate := notReady
	if c.Ready {
		var err error
		if st, err = h.MeshtasticDeviceState(e); err == nil {
			c.Firmware.Reported, c.Firmware.InRange, c.Firmware.Note = st.Support.Reported, st.Support.InRange, st.Support.Reason
			gate = ""
			if !st.Support.InRange {
				gate = st.Support.Reason
			}
		} else {
			gate = err.Error()
		}
	}
	areas := map[string]*CapabilityArea{}
	order := []string{"config", "module", "channels", "owner"}
	for _, id := range order {
		areas[id] = &CapabilityArea{ID: id, Items: []Capability{}}
	}
	for _, sec := range mt.Sections() {
		area := "owner"
		switch {
		case strings.HasPrefix(sec.ID, "config."):
			area = "config"
		case strings.HasPrefix(sec.ID, "module."):
			area = "module"
		case strings.HasPrefix(sec.ID, "channel."):
			area = "channels"
		}
		item := Capability{ID: sec.ID}
		switch {
		case sec.Access == mt.AccessUnsupported:
			item.Unavailable = sec.Note
			if item.Unavailable == "" {
				item.Unavailable = "unsupported by MeshBridge"
			}
		case !c.Ready:
			item.Unavailable = notReady
		default:
			item.Read = true
			switch {
			case sec.Access != mt.AccessEditable:
				item.Unavailable = "read-only section"
			case gate != "":
				item.Unavailable = gate
			default:
				item.Write = true
			}
		}
		if sec.Access == mt.AccessEditable {
			item.Risk = approval.Write
			if sec.Firmware != nil {
				item.Reboot = sec.Firmware.RebootWithoutTransaction
				// "when-changed" sections restart only for some changes: the
				// plan route (meshtastic/section/plan) says whether this one does.
				if item.Reboot == "always" {
					item.Requires = []string{"confirmReboot", "autoReconnect"}
				}
			}
		}
		areas[area].Items = append(areas[area].Items, item)
	}
	for _, id := range order {
		c.Areas = append(c.Areas, *areas[id])
	}
	restore := readyItem(c.Ready, Capability{ID: "meshtastic.restore", Read: true, Write: gate == "", Risk: approval.Write, Requires: []string{"previewRevision"}, Unavailable: gate})
	c.Areas = append(c.Areas, CapabilityArea{ID: "backup", Items: []Capability{
		readyItem(c.Ready, Capability{ID: "meshtastic.backup", Read: true}),
		restore,
	}})
	// Write-class maintenance operations (node database, fixed position) use
	// POST meshtastic/operation; the disruptive and destructive ones are
	// registered operations (meshtastic_operations.go) and are listed with the
	// registry below. Both come from st.Operations (mt.Operations()).
	maint := CapabilityArea{ID: "maintenance", Items: []Capability{}}
	for _, op := range mt.Operations() {
		if op.Risk != mt.RiskWrite {
			continue
		}
		item := Capability{ID: "meshtastic." + op.ID, Risk: approval.Write, Requires: []string{"deviceRevision"}, Write: gate == "", Unavailable: gate}
		maint.Items = append(maint.Items, item)
	}
	c.Areas = append(c.Areas, maint)
}

// readyItem clears access that needs a synchronized radio.
func readyItem(ready bool, c Capability) Capability {
	if !ready {
		c.Read, c.Write, c.Unavailable = false, false, notReady
	}
	return c
}

// meshcoreRange is the companion protocol range with Known capabilities,
// derived from mc.CapabilitiesFor (the protocol package's pin).
func meshcoreRange() (int, int) {
	lo, hi := -1, -1
	for v := 0; v <= 255; v++ {
		if mc.CapabilitiesFor(byte(v)).Known {
			if lo < 0 {
				lo = v
			}
			hi = v
		}
	}
	return lo, hi
}

// firstVersion is the lowest protocol version code at which gate holds.
func firstVersion(gate func(mc.Capabilities) bool) int {
	for v := 0; v <= 255; v++ {
		if gate(mc.CapabilitiesFor(byte(v))) {
			return v
		}
	}
	return -1
}

func (h *Hub) meshcoreCapabilities(e *Entry, snap *mc.Snapshot, remoteKey string, c *Capabilities) error {
	lo, hi := meshcoreRange()
	c.Firmware = FirmwareSupport{Basis: "companion-protocol-version", Validated: VersionRange{Min: strconv.Itoa(lo), Max: strconv.Itoa(hi)}}
	var caps mc.Capabilities
	if c.Ready && snap != nil {
		v := int(snap.Device.Version)
		c.Firmware.Reported, c.Firmware.Code = snap.Device.Firmware, &v
		caps = mc.CapabilitiesFor(snap.Device.Version)
		c.Firmware.InRange = caps.Known
		if !caps.Known {
			c.Firmware.Note = "the companion reports a protocol version outside the audited range; version-gated features are disabled"
		}
	}
	gated := func(id string, read, write bool, gate func(mc.Capabilities) bool) Capability {
		item := Capability{ID: id}
		if write {
			item.Risk = approval.Write
		}
		switch {
		case !c.Ready:
			item.Unavailable = notReady
		case gate != nil && !gate(caps):
			item.Unavailable = fmt.Sprintf("requires companion protocol version %d-%d (radio reports %d)", firstVersion(gate), hi, caps.Version)
		default:
			item.Read, item.Write = read, write
		}
		return item
	}
	c.Areas = append(c.Areas, CapabilityArea{ID: "local-admin", Items: []Capability{
		gated("device", true, true, nil),
		gated("channels", true, true, nil),
		gated("contacts", true, true, nil),
		gated("contact-operations", true, true, func(x mc.Capabilities) bool { return x.Contacts }),
		gated("advert", false, true, func(x mc.Capabilities) bool { return x.Advert }),
		gated("tuning", true, true, func(x mc.Capabilities) bool { return x.Tuning }),
		gated("custom-vars", true, true, func(x mc.Capabilities) bool { return x.CustomVars }),
		gated("auto-add", true, true, func(x mc.Capabilities) bool { return x.AutoAdd }),
		gated("client-repeat", true, true, func(x mc.Capabilities) bool { return x.ClientRepeat }),
		gated("path-hash-mode", true, true, func(x mc.Capabilities) bool { return x.PathHashMode }),
		gated("diagnostics", true, false, func(x mc.Capabilities) bool { return x.Known }),
		gated("self-telemetry", true, false, func(x mc.Capabilities) bool { return x.SelfTelemetry }),
	}})
	c.Areas = append(c.Areas, CapabilityArea{ID: "backup", Items: []Capability{
		readyItem(c.Ready, Capability{ID: "settings.backup", Read: true}),
		readyItem(c.Ready, Capability{ID: "settings.restore", Read: true, Write: true, Risk: approval.Write, Requires: []string{"previewRevision"}}),
	}})
	remote := CapabilityArea{ID: "remote-admin", Items: []Capability{
		gated("remote.login", false, true, func(x mc.Capabilities) bool { return x.RemoteLogin }),
		gated("remote.status", true, false, func(x mc.Capabilities) bool { return x.RemoteStatus }),
		gated("remote.telemetry", true, false, func(x mc.Capabilities) bool { return x.RemoteTelemetry }),
		gated("remote.cli", true, true, func(x mc.Capabilities) bool { return x.RemoteCLI }),
	}}
	if remoteKey != "" {
		rc, err := h.CoreRemoteCapabilities(e, remoteKey)
		if err != nil {
			return err
		}
		remote.Items = remoteItems(rc)
	}
	c.Areas = append(c.Areas, remote)
	return nil
}

// remoteItems describes one contact's remote administration: the gates of
// mc.RemoteCapabilities, then every allowlisted setting for its role.
func remoteItems(rc mc.RemoteCapabilities) []Capability {
	why := func(ok bool) string {
		if ok {
			return ""
		}
		if rc.Reason != "" {
			return rc.Reason
		}
		return "not available for this node, role or session"
	}
	items := []Capability{
		{ID: "remote.login", Write: rc.Login, Risk: approval.Write, Unavailable: why(rc.Login)},
		{ID: "remote.logout", Write: rc.Logout, Risk: approval.Write, Unavailable: why(rc.Logout)},
		{ID: "remote.status", Read: rc.Status, Unavailable: why(rc.Status)},
		{ID: "remote.telemetry", Read: rc.Telemetry, Unavailable: why(rc.Telemetry)},
		{ID: "remote.cli", Read: rc.CLI, Write: rc.CLI, Risk: approval.Write, Unavailable: why(rc.CLI)},
	}
	for _, spec := range mc.RemoteSettings() {
		role := false
		for _, r := range spec.Roles {
			role = role || r == rc.Role
		}
		item := Capability{ID: "remote:" + spec.Name}
		switch {
		case !role:
			item.Unavailable = "not supported by the " + rc.Role + " role"
		case !rc.CLI:
			item.Unavailable = why(false)
		default:
			item.Read, item.Write = true, spec.Writable
		}
		if spec.Writable {
			item.Risk = approval.Write
			if spec.StrandRisk {
				item.Requires = []string{"acceptStrandRisk"}
			}
		}
		items = append(items, item)
	}
	return items
}

// operationCapabilities lists the registered privileged operations for the
// radio's protocol, grouped by area.
func (h *Hub) operationCapabilities(e *Entry, protocol string) []CapabilityArea {
	var areas []CapabilityArea
	index := map[string]int{}
	for _, op := range h.Operations() {
		if op.Protocol != protocol {
			continue
		}
		item := Capability{ID: op.ID, Risk: op.Risk}
		if op.Risk == approval.Destructive {
			item.Requires = []string{"approval", "typedAcknowledgement"}
		} else {
			item.Requires = []string{"approval"}
		}
		ctx, _, err := h.operationSession(e, op)
		if err != nil {
			item.Unavailable = err.Error()
		} else if ok, why := op.Available(ctx); !ok {
			item.Unavailable = why
		} else {
			item.Write = true
		}
		i, ok := index[op.Area]
		if !ok {
			i = len(areas)
			index[op.Area] = i
			areas = append(areas, CapabilityArea{ID: op.Area, Items: []Capability{}})
		}
		areas[i].Items = append(areas[i].Items, item)
	}
	return areas
}
