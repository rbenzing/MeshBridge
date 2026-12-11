package radios

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/vault"
	"io"
	"maps"
	"strings"
	"time"
	"unicode/utf8"
)

// Supported fields only: never persist raw config, session keys, unrestricted RF settings,
// security settings or unknown firmware fields. Explicitly selected MeshCore
// channel secrets are permitted only inside the authenticated encrypted bundle.
const settingsFormat = "meshbridge-local-settings-v1"

type localSettings struct {
	Format     string                       `json:"format"`
	Protocol   string                       `json:"protocol"`
	Simulation bool                         `json:"simulation"`
	Local      uint32                       `json:"local,omitempty"`
	Identity   string                       `json:"identity,omitempty"`
	Firmware   string                       `json:"firmware,omitempty"`
	Model      string                       `json:"model,omitempty"`
	Version    byte                         `json:"version,omitempty"`
	Extended   map[string]map[string]uint32 `json:"extended,omitempty"`
	Display    *mt.DisplayInfo              `json:"display,omitempty"`
	Name       string                       `json:"name,omitempty"`
	Position   *mc.AdvertPosition           `json:"position,omitempty"`
	Policy     *mc.DevicePolicy             `json:"policy,omitempty"`
	RF         *mc.RFSettings               `json:"rf,omitempty"`
	Channel    *backupChannel               `json:"channel,omitempty"`
	Channels   []backupChannel              `json:"channels,omitempty"`
	// MeshCore settings added in 0.6.21; present only when the companion's
	// protocol version supports reading them back (mc.Capabilities).
	Tuning       *mc.Tuning          `json:"tuning,omitempty"`
	AutoAdd      *mc.AutoAddConfig   `json:"autoAdd,omitempty"`
	RadioOptions *backupRadioOptions `json:"radioOptions,omitempty"`
	CustomVars   []mc.CustomVar      `json:"customVars,omitempty"`
}

// backupRadioOptions excludes the allowed repeat frequencies, which are
// firmware build constants rather than settings.
type backupRadioOptions struct {
	ClientRepeat *bool `json:"clientRepeat,omitempty"`
	PathHashMode *byte `json:"pathHashMode,omitempty"`
}

// validCustomVars mirrors the protocol's GET encoding (no ',' or ':') so the
// generated "custom-var:<name>" section names are unambiguous.
func validCustomVars(vars []mc.CustomVar) bool {
	seen := map[string]bool{}
	for _, v := range vars {
		if v.Name == "" || len(v.Name) > 32 || len(v.Value) > 64 || seen[v.Name] || strings.ContainsAny(v.Name+v.Value, ",:") || !printable(v.Name) || !printable(v.Value) {
			return false
		}
		seen[v.Name] = true
	}
	return true
}
func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}
func samePtr[T comparable](a, b *T) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
func sameAutoAdd(a, b mc.AutoAddConfig) bool {
	return a.Flags == b.Flags && samePtr(a.MaxHops, b.MaxHops)
}
func varValue(vars []mc.CustomVar, name string) (string, bool) {
	for _, v := range vars {
		if v.Name == name {
			return v.Value, true
		}
	}
	return "", false
}

// readCoreExtras reads the 0.6.21 settings the companion can verify.
func readCoreExtras(e *Entry, out *localSettings) error {
	caps, err := e.Manager.CoreCapabilities()
	if err != nil {
		return err
	}
	if caps.Tuning {
		t, err := e.Manager.CoreTuning(nil)
		if err != nil {
			return err
		}
		out.Tuning = &t
	}
	if caps.AutoAdd {
		a, err := e.Manager.CoreAutoAdd(nil)
		if err != nil {
			return err
		}
		out.AutoAdd = &a
	}
	if caps.ClientRepeat {
		o, err := e.Manager.CoreRadioOptions(nil)
		if err != nil {
			return err
		}
		out.RadioOptions = &backupRadioOptions{ClientRepeat: o.ClientRepeat, PathHashMode: o.PathHashMode}
	}
	if caps.CustomVars {
		vars, err := e.Manager.CoreCustomVars(nil)
		if err != nil {
			return err
		}
		if !validCustomVars(vars) {
			return errors.New("custom variables cannot be backed up unambiguously")
		}
		if len(vars) > 0 {
			out.CustomVars = vars
		}
	}
	return nil
}

type backupChannel struct {
	Index         byte   `json:"index"`
	Name          string `json:"name"`
	KeyConfigured bool   `json:"keyConfigured"`
	Secret        string `json:"secret,omitempty"`
}

func (c backupChannel) valid() bool {
	if c.Index >= 64 || len(c.Name) > 32 || !utf8.ValidString(c.Name) || strings.ContainsRune(c.Name, 0) {
		return false
	}
	if c.Name == "" {
		return c.Index != 0 && !c.KeyConfigured && c.Secret == ""
	}
	k, err := hex.DecodeString(c.Secret)
	defer clear(k)
	return c.KeyConfigured && err == nil && len(k) == 16 && hex.EncodeToString(k) == c.Secret && !bytes.Equal(k, make([]byte, 16))
}
func redactedSettings(v localSettings) localSettings {
	if v.Channel != nil {
		ch := *v.Channel
		ch.Secret = ""
		v.Channel = &ch
	}
	if v.Channels != nil {
		v.Channels = append([]backupChannel(nil), v.Channels...)
		for i := range v.Channels {
			v.Channels[i].Secret = ""
		}
	}
	return v
}
func readBackupChannel(e *Entry, v *localSettings, index byte) (string, error) {
	if v.Protocol != "meshcore" || index >= 64 {
		return "", errors.New("channel backup requires a supported MeshCore slot")
	}
	info, key, err := e.Manager.CoreChannelBackup(index, v.Identity)
	defer clear(key[:])
	if err != nil {
		return "", err
	}
	ch := backupChannel{Index: info.Index, Name: info.Name, KeyConfigured: info.KeyConfigured}
	if info.KeyConfigured {
		ch.Secret = hex.EncodeToString(key[:])
	}
	if !ch.valid() {
		return "", errors.New("channel has unsupported name or key configuration")
	}
	v.Channel = &ch
	return info.Revision, nil
}

// An inventory is ordered by slot, including empty secondary slots. Reads are
// sequential; they are not a firmware-side atomic snapshot. The entry lock
// prevents concurrent app operations and each read verifies the radio identity.
func readBackupInventory(e *Entry, v *localSettings, count int) ([]string, error) {
	s := e.Manager.Snapshot(0)
	if v.Protocol != "meshcore" || s.MeshCore == nil || count < 1 || count > 64 || int(s.MeshCore.Device.MaxChannels) != count {
		return nil, errors.New("channel inventory capacity differs or is unsupported")
	}
	deadline := time.Now().Add(20 * time.Second)
	channels := make([]backupChannel, 0, count)
	revisions := make([]string, 0, count)
	for i := 0; i < count; i++ {
		if time.Now().After(deadline) {
			return nil, errors.New("channel inventory read timed out")
		}
		rev, err := readBackupChannel(e, v, byte(i))
		if err != nil {
			return nil, fmt.Errorf("channel slot %d: %w", i, err)
		}
		channels = append(channels, *v.Channel)
		revisions = append(revisions, rev)
		v.Channel = nil
	}
	if time.Now().After(deadline) {
		return nil, errors.New("channel inventory read timed out")
	}
	v.Channels = channels
	return revisions, nil
}

func validInventory(channels []backupChannel) bool {
	if len(channels) < 1 || len(channels) > 64 {
		return false
	}
	for i, ch := range channels {
		if int(ch.Index) != i || !ch.valid() {
			return false
		}
	}
	return true
}

type SettingsBundle struct {
	Bundle string `json:"bundle"`
}
type SettingsBackupRequest struct {
	Passphrase  string `json:"passphrase"`
	Channel     *byte  `json:"channel,omitempty"`
	AllChannels bool   `json:"allChannels,omitempty"`
	Extended    bool   `json:"extended,omitempty"`
}
type SettingsRestoreRequest struct {
	Bundle     string `json:"bundle"`
	Passphrase string `json:"passphrase"`
	Section    string `json:"section"`
	Revision   string `json:"revision"`
	Confirm    bool   `json:"confirm"`
	// ConfirmReboot acknowledges that a Meshtastic settings restore restarts the radio.
	ConfirmReboot bool `json:"confirmReboot,omitempty"`
}
type SettingsPreview struct {
	Current           localSettings `json:"current"`
	Desired           localSettings `json:"desired"`
	Sections          []string      `json:"sections"`
	Revision          string        `json:"revision"`
	Applied           string        `json:"applied,omitempty"`
	ChannelKeyChanged bool          `json:"channelKeyChanged,omitempty"`
	ChangedKeySlots   []int         `json:"changedKeySlots,omitempty"`
}

func readLocal(e *Entry) (localSettings, string, error) {
	s := e.Manager.Snapshot(0)
	out := localSettings{Format: settingsFormat, Protocol: s.Spec.Protocol, Simulation: s.Spec.Kind == "simulator"}
	if e.removed || !s.Ready || !s.Connected {
		return out, "", errors.New("connect and synchronize before managing a backup")
	}
	switch s.Spec.Protocol {
	case "meshtastic":
		v, err := e.Manager.DisplaySettings(nil)
		if err != nil {
			return out, "", err
		}
		out.Local = v.Local
		out.Display = &v.Display
		return out, v.Revision, nil
	case "meshcore":
		if s.MeshCore == nil {
			return out, "", errors.New("missing radio identity")
		}
		v, err := e.Manager.CoreDeviceSettings(nil)
		if err != nil {
			return out, "", err
		}
		if v.Self.Name == "" {
			return out, "", errors.New("radio name missing; cannot create restorable local backup")
		}
		if v.Self.Key == "" || v.Self.Key != s.MeshCore.Self.Key {
			return out, "", errors.New("radio identity changed")
		}
		out.Identity = v.Self.Key
		out.Firmware = s.MeshCore.Device.Firmware
		out.Model = s.MeshCore.Device.Model
		out.Version = s.MeshCore.Device.Version
		out.Name = v.Self.Name
		out.Position = &v.Position
		out.Policy = &v.Self.Policy
		out.RF = &v.RF
		return out, "", readCoreExtras(e, &out)
	default:
		return out, "", errors.New("backup unsupported for raw console")
	}
}

// Extended reads are sequential and may time out on unsupported firmware.
var extendedSections = []string{"device", "position", "power"}

func readExtended(e *Entry, v *localSettings) (map[string]string, error) {
	if v.Protocol != "meshtastic" {
		return nil, errors.New("extended backup requires Meshtastic")
	}
	v.Extended = make(map[string]map[string]uint32, len(extendedSections))
	revisions := make(map[string]string, len(extendedSections))
	for _, section := range extendedSections {
		cfg, err := e.Manager.LocalConfig(section, nil)
		if err != nil {
			return nil, err
		}
		if cfg.Local != v.Local {
			return nil, errors.New("radio identity changed")
		}
		values := map[string]uint32{}
		for _, f := range cfg.Fields {
			if f.Editable {
				values[f.Name] = f.Value
			}
		}
		if err = mt.ValidateLocalBackup(section, values); err != nil {
			return nil, err
		}
		v.Extended[section] = values
		revisions[section] = cfg.Revision
	}
	return revisions, nil
}
func (h *Hub) BackupSettings(e *Entry, r SettingsBackupRequest) (SettingsBundle, error) {
	if len(r.Passphrase) < 16 || len(r.Passphrase) > 1024 {
		return SettingsBundle{}, errors.New("backup passphrase must contain 16–1024 bytes")
	}
	if r.Channel != nil && r.AllChannels {
		return SettingsBundle{}, errors.New("choose a single slot or all channels, not both")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	v, _, err := readLocal(e)
	if err != nil {
		return SettingsBundle{}, err
	}
	if r.Extended {
		if _, err = readExtended(e, &v); err != nil {
			return SettingsBundle{}, err
		}
	}
	if r.Channel != nil {
		if _, err = readBackupChannel(e, &v, *r.Channel); err != nil {
			return SettingsBundle{}, err
		}
	}
	if r.AllChannels {
		s := e.Manager.Snapshot(0)
		if s.MeshCore == nil {
			return SettingsBundle{}, errors.New("channel inventory requires MeshCore")
		}
		if _, err = readBackupInventory(e, &v, int(s.MeshCore.Device.MaxChannels)); err != nil {
			return SettingsBundle{}, err
		}
	}
	p, err := json.Marshal(v)
	if err != nil {
		return SettingsBundle{}, err
	}
	defer clear(p)
	sealed, err := vault.SealSettings(p, []byte(r.Passphrase))
	if err != nil {
		return SettingsBundle{}, err
	}
	defer clear(sealed)
	return SettingsBundle{Bundle: base64.StdEncoding.EncodeToString(sealed)}, nil
}
func decodeLocal(r SettingsRestoreRequest) (localSettings, error) {
	var v localSettings
	if len(r.Bundle) > base64.StdEncoding.EncodedLen(vault.MaxSettingsPayload+52) {
		return v, errors.New("settings bundle too large")
	}
	b, err := base64.StdEncoding.Strict().DecodeString(r.Bundle)
	if err != nil {
		return v, errors.New("invalid settings bundle encoding")
	}
	defer clear(b)
	p, err := vault.OpenSettings(b, []byte(r.Passphrase))
	if err != nil {
		return v, err
	}
	defer clear(p)
	d := json.NewDecoder(bytes.NewReader(p))
	d.DisallowUnknownFields()
	if err = d.Decode(&v); err != nil {
		return v, errors.New("invalid settings backup payload")
	}
	if d.Decode(new(any)) != io.EOF || v.Format != settingsFormat {
		return v, errors.New("unsupported settings backup format")
	}
	switch v.Protocol {
	case "meshtastic":
		if v.Local == 0 || v.Display == nil || v.Identity != "" || v.Position != nil || v.Policy != nil || v.Name != "" || v.Version != 0 || v.Firmware != "" || v.Model != "" || v.Channel != nil || v.Channels != nil || v.RF != nil ||
			v.Tuning != nil || v.AutoAdd != nil || v.RadioOptions != nil || v.CustomVars != nil {
			return v, errors.New("invalid Meshtastic backup scope")
		}
		if v.Extended != nil {
			if len(v.Extended) != len(extendedSections) {
				return v, errors.New("invalid extended backup scope")
			}
			for _, section := range extendedSections {
				if err = mt.ValidateLocalBackup(section, v.Extended[section]); err != nil {
					return v, err
				}
			}
		}
	case "meshcore":
		if v.Extended != nil || v.Local != 0 || v.Display != nil || v.Identity == "" || v.Position == nil || v.Policy == nil || v.Name == "" || (v.Channel != nil && !v.Channel.valid()) || (v.Channels != nil && (v.Channel != nil || !validInventory(v.Channels))) || !validCustomVars(v.CustomVars) {
			return v, errors.New("invalid MeshCore backup scope")
		}
	default:
		return v, errors.New("unsupported settings protocol")
	}
	return v, nil
}

// RestoreSettings previews (Section == "") or applies one section of a
// meshbridge-local-settings-v1 bundle. Each apply attempt gets a receipt.
func (h *Hub) RestoreSettings(e *Entry, r SettingsRestoreRequest) (SettingsPreview, error) {
	p := e.Manager.Snapshot(0).Spec.Protocol
	if r.Section == "" || (p != "meshtastic" && p != "meshcore") {
		// A preview writes nothing; without a mesh session restoreSettings
		// refuses before reading or writing anything.
		return h.restoreSettings(e, r)
	}
	b := audit.Begin{Protocol: p, Operation: "settings.restore", Target: r.Section, Risk: "write", Acknowledged: acks("confirmReboot", r.ConfirmReboot)}
	return audited(h, e, b, func() (SettingsPreview, error) { return h.restoreSettings(e, r) }, nil)
}

func (h *Hub) restoreSettings(e *Entry, r SettingsRestoreRequest) (SettingsPreview, error) {
	var result SettingsPreview
	if r.Section == "" && (r.Confirm || r.Revision != "") {
		return result, errors.New("preview cannot confirm a write")
	}
	if r.Section != "" && (!r.Confirm || r.Revision == "") {
		return result, errors.New("preview and explicit confirmation required")
	}
	desired, err := decodeLocal(r)
	if err != nil {
		return result, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	current, liveRevision, err := readLocal(e)
	if err != nil {
		return result, err
	}
	if current.Protocol != desired.Protocol || current.Simulation != desired.Simulation || current.Local != desired.Local || current.Identity != desired.Identity || current.Model != desired.Model || current.Firmware != desired.Firmware || current.Version != desired.Version {
		return result, errors.New("backup radio identity or firmware differs")
	}
	displayRevision := liveRevision
	var extendedRevisions map[string]string
	if desired.Extended != nil {
		extendedRevisions, err = readExtended(e, &current)
		if err != nil {
			return result, err
		}
		for _, section := range extendedSections {
			liveRevision += ":" + extendedRevisions[section]
		}
	}
	if desired.Channel != nil {
		liveRevision, err = readBackupChannel(e, &current, desired.Channel.Index)
		if err != nil {
			return result, err
		}
	}
	var inventoryRevisions []string
	if desired.Channels != nil {
		inventoryRevisions, err = readBackupInventory(e, &current, len(desired.Channels))
		if err != nil {
			return result, err
		}
		liveRevision = strings.Join(inventoryRevisions, ":")
	}
	// Per-entry key and time-limited preview; new connection resets key below.
	if e.backupKey == ([32]byte{}) {
		if _, err = rand.Read(e.backupKey[:]); err != nil {
			return result, err
		}
	}
	a, _ := json.Marshal(current)
	b, _ := json.Marshal(desired)
	defer clear(a)
	defer clear(b)
	digest := func(bucket int64) string {
		return networkproof.Digest(e.backupKey, "local-settings-preview", a, b, []byte(liveRevision), []byte(fmt.Sprint(bucket)))
	}
	bucket := time.Now().Unix() / 120
	result = SettingsPreview{Current: redactedSettings(current), Desired: redactedSettings(desired), Sections: []string{}, Revision: digest(bucket)}
	if current.Display != nil {
		if displayEditable(*current.Display) != displayEditable(*desired.Display) {
			result.Sections = append(result.Sections, "display")
		}
		for _, section := range extendedSections {
			if desired.Extended != nil && !maps.Equal(current.Extended[section], desired.Extended[section]) {
				result.Sections = append(result.Sections, "mt-"+section)
			}
		}
	} else {
		if current.Name != desired.Name {
			result.Sections = append(result.Sections, "name")
		}
		if *current.Position != *desired.Position {
			result.Sections = append(result.Sections, "position")
		}
		if desired.RF != nil && current.RF != nil {
			modem := *desired.RF
			modem.Power = current.RF.Power
			if modem != *current.RF {
				result.Sections = append(result.Sections, "rf-modem")
			}
			if desired.RF.Power != current.RF.Power {
				result.Sections = append(result.Sections, "rf-power")
			}
		}
		if *current.Policy != *desired.Policy {
			result.Sections = append(result.Sections, "policy")
		}
		// 0.6.21 sections: legacy backups omit them and leave them untouched.
		if desired.Tuning != nil && current.Tuning != nil && *desired.Tuning != *current.Tuning {
			result.Sections = append(result.Sections, "tuning")
		}
		if desired.AutoAdd != nil && current.AutoAdd != nil && !sameAutoAdd(*desired.AutoAdd, *current.AutoAdd) {
			result.Sections = append(result.Sections, "auto-add")
		}
		if d, c := desired.RadioOptions, current.RadioOptions; d != nil && c != nil {
			if d.ClientRepeat != nil && c.ClientRepeat != nil && *d.ClientRepeat != *c.ClientRepeat {
				result.Sections = append(result.Sections, "client-repeat")
			}
			if d.PathHashMode != nil && c.PathHashMode != nil && *d.PathHashMode != *c.PathHashMode {
				result.Sections = append(result.Sections, "path-hash-mode")
			}
		}
		// Only variables the firmware still reports can be restored.
		for _, v := range desired.CustomVars {
			if now, ok := varValue(current.CustomVars, v.Name); ok && now != v.Value {
				result.Sections = append(result.Sections, "custom-var:"+v.Name)
			}
		}
		for i, ch := range desired.Channels {
			if current.Channels[i] != ch {
				result.Sections = append(result.Sections, fmt.Sprintf("channel:%d", i))
				if current.Channels[i].Secret != ch.Secret {
					result.ChannelKeyChanged = true
					result.ChangedKeySlots = append(result.ChangedKeySlots, i)
				}
			}
		}
		if desired.Channel != nil && *current.Channel != *desired.Channel {
			result.Sections = append(result.Sections, "channel")
			result.ChannelKeyChanged = current.Channel.Secret != desired.Channel.Secret
		}
	}
	if r.Section == "" {
		return result, nil
	}
	if subtle.ConstantTimeCompare([]byte(r.Revision), []byte(digest(bucket))) != 1 && subtle.ConstantTimeCompare([]byte(r.Revision), []byte(digest(bucket-1))) != 1 {
		return result, errors.New("restore preview expired or settings changed; preview again")
	}
	allowed := false
	for _, s := range result.Sections {
		if s == r.Section {
			allowed = true
		}
	}
	if !allowed {
		return result, errors.New("section is unchanged or unsupported")
	}
	clear(e.backupKey[:])
	if r.Section == "display" {
		d := desired.Display
		_, _, err = h.displayWrite(e, &mt.DisplayEdit{Local: current.Local, Revision: displayRevision, Confirm: true, ConfirmReboot: r.ConfirmReboot, ScreenOnSeconds: &d.ScreenOnSeconds, Flip: &d.Flip, CarouselSeconds: &d.CarouselSeconds, Bold: &d.Bold, WakeOnMotion: &d.WakeOnMotion})
	} else if strings.HasPrefix(r.Section, "mt-") {
		section := strings.TrimPrefix(r.Section, "mt-")
		changes := map[string]uint32{}
		for name, value := range desired.Extended[section] {
			if current.Extended[section][name] != value {
				changes[name] = value
			}
		}
		_, _, err = h.localConfigWrite(e, section, &mt.LocalConfigEdit{Local: current.Local, Section: section, Revision: extendedRevisions[section], Confirm: true, ConfirmReboot: r.ConfirmReboot, Changes: changes})
	} else if strings.HasPrefix(r.Section, "channel:") {
		// Only exact section names generated above are allowed. Restore just one
		// slot, then force a fresh full inventory preview before the next write.
		for i, d := range desired.Channels {
			if r.Section != fmt.Sprintf("channel:%d", i) {
				continue
			}
			_, err = e.Manager.CoreSetChannel(mc.ChannelChange{Index: d.Index, Name: d.Name, Secret: d.Secret, Delete: d.Name == "", Confirm: true, ExpectedName: current.Channels[i].Name, Revision: inventoryRevisions[i], ExpectedIdentity: current.Identity})
			break
		}
	} else if name, ok := strings.CutPrefix(r.Section, "custom-var:"); ok {
		value, _ := varValue(desired.CustomVars, name)
		expected, _ := varValue(current.CustomVars, name)
		_, err = e.Manager.CoreCustomVars(&mc.CustomVarChange{Identity: current.Identity, Name: name, Expected: expected, Value: value, Confirm: true})
	} else if r.Section == "tuning" {
		_, err = e.Manager.CoreTuning(&mc.TuningChange{Identity: current.Identity, Expected: *current.Tuning, Tuning: *desired.Tuning, Confirm: true})
	} else if r.Section == "auto-add" {
		_, err = e.Manager.CoreAutoAdd(&mc.AutoAddChange{Identity: current.Identity, Expected: *current.AutoAdd, Config: *desired.AutoAdd, Confirm: true})
	} else if r.Section == "client-repeat" {
		o := mc.RadioOptionsChange{Identity: current.Identity, ClientRepeat: desired.RadioOptions.ClientRepeat, ExpectedClientRepeat: current.RadioOptions.ClientRepeat, Confirm: true}
		_, err = e.Manager.CoreRadioOptions(&o)
	} else if r.Section == "path-hash-mode" {
		o := mc.RadioOptionsChange{Identity: current.Identity, PathHashMode: desired.RadioOptions.PathHashMode, ExpectedPathHashMode: current.RadioOptions.PathHashMode, Confirm: true}
		_, err = e.Manager.CoreRadioOptions(&o)
	} else if r.Section == "channel" {
		d := desired.Channel
		_, err = e.Manager.CoreSetChannel(mc.ChannelChange{Index: d.Index, Name: d.Name, Secret: d.Secret, Delete: d.Name == "", Confirm: true, ExpectedName: current.Channel.Name, Revision: liveRevision, ExpectedIdentity: current.Identity})
	} else {
		c := mc.DeviceChange{Identity: current.Identity, ExpectedName: current.Name, Confirm: true}
		switch r.Section {
		case "name":
			c.Name = desired.Name
		case "position":
			c.Position = desired.Position
			c.ExpectedPosition = current.Position
		case "rf-modem", "rf-power":
			next := *current.RF
			if r.Section == "rf-modem" {
				next = *desired.RF
				next.Power = current.RF.Power
			} else {
				next.Power = desired.RF.Power
			}
			c.RF = &next
			c.ExpectedRF = current.RF
		case "policy":
			c.Policy = desired.Policy
			c.ExpectedPolicy = current.Policy
		}
		_, err = e.Manager.CoreDeviceSettings(&c)
	}
	if err != nil {
		return result, fmt.Errorf("restore not verified; read live settings before retrying: %w", err)
	}
	// Require a fresh preview for every further write, even after a reverted state.
	clear(e.backupKey[:])
	result.Revision = ""
	result.Applied = r.Section
	return result, nil
}
func displayEditable(d mt.DisplayInfo) mt.DisplayInfo { d.Units = 0; d.OLED = 0; d.Mode = 0; return d }
