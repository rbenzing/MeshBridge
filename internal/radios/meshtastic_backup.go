package radios

// Portable, encrypted backup and per-section restore of every readable
// Meshtastic settings section (config.*, module.*, channel.0–7, owner).
// Secret fields are stored only with explicit opt-in and restored only with a
// second opt-in. Restores use the same reboot-verified write path as edits.
// Bundles of the older meshbridge-local-settings-v1 format keep restoring
// through POST /api/settings/restore.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"time"

	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/networkproof"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/vault"
)

const meshtasticBackupFormat = "meshbridge-meshtastic-settings-v2"

type meshtasticBackup struct {
	Format     string                    `json:"format"`
	Local      uint32                    `json:"local"`
	Model      string                    `json:"model"`
	Firmware   string                    `json:"firmware"`
	Simulation bool                      `json:"simulation"`
	Secrets    bool                      `json:"secrets"`
	Sections   map[string]map[string]any `json:"sections"`
}

type MeshtasticBackupRequest struct {
	Passphrase     string `json:"passphrase"`
	IncludeSecrets bool   `json:"includeSecrets"`
}

type MeshtasticRestoreRequest struct {
	Bundle        string `json:"bundle"`
	Passphrase    string `json:"passphrase"`
	Section       string `json:"section"`
	Revision      string `json:"revision"`
	Confirm       bool   `json:"confirm"`
	ConfirmReboot bool   `json:"confirmReboot"`
	AllowSecrets  bool   `json:"allowSecrets"`
}

type FieldChange struct {
	Path    string `json:"path"`
	Current any    `json:"current"`
	Desired any    `json:"desired"`
}
type SkippedField struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type MeshtasticRestoreSection struct {
	Section       string         `json:"section"`
	Changes       []FieldChange  `json:"changes"`
	SecretChanges []string       `json:"secretChanges,omitempty"`
	Skipped       []SkippedField `json:"skipped,omitempty"`
	// Plan says whether restoring every listed change (secret changes
	// included) restarts the radio; the write recomputes it.
	Plan *mt.WritePlan `json:"plan,omitempty"`
}
type MeshtasticRestorePreview struct {
	Local       uint32                        `json:"local"`
	Model       string                        `json:"model"`
	Firmware    string                        `json:"firmware"`
	Secrets     bool                          `json:"secrets"`
	Revision    string                        `json:"revision"`
	Sections    []MeshtasticRestoreSection    `json:"sections"`
	Unsupported []mt.SectionInfo              `json:"unsupported"`
	Applied     string                        `json:"applied,omitempty"`
	Result      *session.MeshtasticEditResult `json:"result,omitempty"`
}

func validPassphrase(p string) error {
	if len(p) < 16 || len(p) > 1024 {
		return errors.New("backup passphrase must contain 16–1024 bytes")
	}
	return nil
}

// readableSections are the sections a backup covers, in schema order.
func readableSections() (readable []string, unsupported []mt.SectionInfo) {
	for _, s := range mt.Sections() {
		if s.Access == mt.AccessUnsupported {
			s.Firmware = nil
			unsupported = append(unsupported, s)
		} else {
			readable = append(readable, s.ID)
		}
	}
	return readable, unsupported
}

func meshtasticIdentity(e *Entry) (meshtasticBackup, error) {
	local, model, firmware, sim, err := e.Manager.MeshtasticIdentity()
	if err != nil {
		return meshtasticBackup{}, err
	}
	return meshtasticBackup{Format: meshtasticBackupFormat, Local: local, Model: model, Firmware: firmware, Simulation: sim}, nil
}

// BackupMeshtastic reads every readable section and seals it with the
// passphrase. Secrets are included only when requested.
func (h *Hub) BackupMeshtastic(e *Entry, r MeshtasticBackupRequest) (SettingsBundle, error) {
	if err := validPassphrase(r.Passphrase); err != nil {
		return SettingsBundle{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return SettingsBundle{}, errors.New("radio removed")
	}
	b, err := meshtasticIdentity(e)
	if err != nil {
		return SettingsBundle{}, err
	}
	b.Secrets = r.IncludeSecrets
	b.Sections = map[string]map[string]any{}
	readable, _ := readableSections()
	for _, id := range readable {
		v, err := e.Manager.MeshtasticSection(id, r.IncludeSecrets)
		if err != nil {
			return SettingsBundle{}, fmt.Errorf("%s: %w", id, err)
		}
		if v.Local != b.Local {
			return SettingsBundle{}, errors.New("radio identity changed during backup")
		}
		values := map[string]any{}
		for _, f := range v.Fields {
			if !f.Redacted {
				values[f.Path] = f.Value
			}
		}
		b.Sections[id] = values
	}
	p, err := json.Marshal(b)
	if err != nil {
		return SettingsBundle{}, err
	}
	defer clear(p)
	if len(p) > vault.MaxSettingsPayload {
		return SettingsBundle{}, errors.New("settings backup exceeds the bundle size limit")
	}
	sealed, err := vault.SealSettings(p, []byte(r.Passphrase))
	if err != nil {
		return SettingsBundle{}, err
	}
	defer clear(sealed)
	return SettingsBundle{Bundle: base64.StdEncoding.EncodeToString(sealed)}, nil
}

func openMeshtasticBundle(r MeshtasticRestoreRequest) (meshtasticBackup, [32]byte, error) {
	var v meshtasticBackup
	if len(r.Bundle) > base64.StdEncoding.EncodedLen(vault.MaxSettingsPayload+52) {
		return v, [32]byte{}, errors.New("settings bundle too large")
	}
	b, err := base64.StdEncoding.Strict().DecodeString(r.Bundle)
	if err != nil {
		return v, [32]byte{}, errors.New("invalid settings bundle encoding")
	}
	defer clear(b)
	p, err := vault.OpenSettings(b, []byte(r.Passphrase))
	if err != nil {
		return v, [32]byte{}, err
	}
	defer clear(p)
	var head struct {
		Format string `json:"format"`
	}
	if json.Unmarshal(p, &head) != nil || head.Format != meshtasticBackupFormat {
		return v, [32]byte{}, errors.New("unsupported settings backup format; older bundles restore through settings/restore")
	}
	d := json.NewDecoder(bytes.NewReader(p))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err = d.Decode(&v); err != nil || d.Decode(new(any)) != io.EOF {
		return v, [32]byte{}, errors.New("invalid Meshtastic settings backup payload")
	}
	readable, _ := readableSections()
	known := map[string]bool{}
	for _, id := range readable {
		known[id] = true
	}
	if v.Local == 0 || len(v.Sections) == 0 {
		return v, [32]byte{}, errors.New("invalid Meshtastic backup scope")
	}
	for id := range v.Sections {
		if !known[id] {
			return v, [32]byte{}, fmt.Errorf("backup contains unsupported section %q", id)
		}
	}
	return v, sha256.Sum256(p), nil
}

// RestoreMeshtastic previews (Section == "") or applies one section of a
// backup. A write needs the preview revision (valid for about two minutes and
// for one write) and Confirm, plus ConfirmReboot when the section's plan
// restarts the radio; secret fields additionally need
// AllowSecrets.
func (h *Hub) RestoreMeshtastic(e *Entry, r MeshtasticRestoreRequest) (MeshtasticRestorePreview, error) {
	if r.Section == "" {
		return h.restoreMeshtastic(e, r) // a preview writes nothing
	}
	b := audit.Begin{Protocol: "meshtastic", Operation: "meshtastic.restore", Target: r.Section, Risk: "write",
		Acknowledged: acks("confirmReboot", r.ConfirmReboot, "allowSecrets", r.AllowSecrets)}
	return audited(h, e, b, func() (MeshtasticRestorePreview, error) { return h.restoreMeshtastic(e, r) }, func(v MeshtasticRestorePreview) audit.Final {
		if v.Result == nil {
			return audit.Final{}
		}
		return meshtasticFinal(*v.Result)
	})
}

func (h *Hub) restoreMeshtastic(e *Entry, r MeshtasticRestoreRequest) (MeshtasticRestorePreview, error) {
	var out MeshtasticRestorePreview
	if r.Section == "" && (r.Confirm || r.ConfirmReboot || r.Revision != "") {
		return out, errors.New("preview cannot confirm a write")
	}
	if r.Section != "" && (!r.Confirm || r.Revision == "") {
		return out, errors.New("preview and explicit confirmation required")
	}
	desired, digest, err := openMeshtasticBundle(r)
	if err != nil {
		return out, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.removed {
		return out, errors.New("radio removed")
	}
	current, err := meshtasticIdentity(e)
	if err != nil {
		return out, err
	}
	if current.Local != desired.Local || current.Model != desired.Model || current.Firmware != desired.Firmware || current.Simulation != desired.Simulation {
		return out, errors.New("backup radio identity, model or firmware differs")
	}
	readable, unsupported := readableSections()
	out = MeshtasticRestorePreview{Local: desired.Local, Model: desired.Model, Firmware: desired.Firmware, Secrets: desired.Secrets, Sections: []MeshtasticRestoreSection{}, Unsupported: unsupported}
	reads := map[string]session.MeshtasticSection{}
	var revisions []byte
	for _, id := range readable {
		want, ok := desired.Sections[id]
		if !ok {
			continue
		}
		cur, err := e.Manager.MeshtasticSection(id, true)
		if err != nil {
			return MeshtasticRestorePreview{}, fmt.Errorf("%s: %w", id, err)
		}
		reads[id] = cur
		revisions = append(revisions, cur.Revision...)
		d, err := diffSection(id, cur, want, desired.Secrets)
		if err != nil {
			return MeshtasticRestorePreview{}, err
		}
		if len(d.Changes)+len(d.SecretChanges)+len(d.Skipped) > 0 {
			out.Sections = append(out.Sections, d)
		}
	}
	if e.backupKey == ([32]byte{}) {
		if _, err = rand.Read(e.backupKey[:]); err != nil {
			return MeshtasticRestorePreview{}, err
		}
	}
	rev := func(bucket int64) string {
		return networkproof.Digest(e.backupKey, "mt-restore-preview", digest[:], revisions, []byte(fmt.Sprint(bucket)))
	}
	bucket := time.Now().Unix() / 120
	out.Revision = rev(bucket)
	if r.Section == "" {
		return out, nil
	}
	if subtle.ConstantTimeCompare([]byte(r.Revision), []byte(rev(bucket))) != 1 && subtle.ConstantTimeCompare([]byte(r.Revision), []byte(rev(bucket-1))) != 1 {
		return out, errors.New("restore preview expired or settings changed; preview again")
	}
	var section *MeshtasticRestoreSection
	for i := range out.Sections {
		if out.Sections[i].Section == r.Section {
			section = &out.Sections[i]
		}
	}
	if section == nil || len(section.Changes)+len(section.SecretChanges) == 0 {
		return out, errors.New("section is unchanged or unsupported")
	}
	if p := section.Plan; p != nil && p.Reboot && !r.ConfirmReboot {
		return out, fmt.Errorf("restoring %s restarts the radio (%s; %s); confirmReboot required", r.Section, p.Reason, p.Citation)
	}
	if len(section.SecretChanges) > 0 && !r.AllowSecrets && len(section.Changes) == 0 {
		return out, errors.New("only secret fields differ; allowSecrets required")
	}
	edit := session.MeshtasticEdit{Local: current.Local, Section: r.Section, Revision: reads[r.Section].Revision, Expected: map[string]any{}, Changes: map[string]any{},
		Confirm: true, ConfirmReboot: r.ConfirmReboot, AllowSecrets: r.AllowSecrets}
	for _, c := range section.Changes {
		edit.Changes[c.Path], edit.Expected[c.Path] = c.Desired, c.Current
	}
	if r.AllowSecrets {
		for _, p := range section.SecretChanges {
			edit.Changes[p] = desired.Sections[r.Section][p]
		}
	}
	clear(e.backupKey[:]) // every write needs a fresh preview
	res, err := h.editMeshtasticLocked(e, edit)
	if err != nil {
		return out, fmt.Errorf("restore of %s: %w", r.Section, err)
	}
	out.Revision, out.Applied, out.Result = "", r.Section, &res
	return out, nil
}

// diffSection compares the live section with the backed-up values.
func diffSection(id string, cur session.MeshtasticSection, want map[string]any, secretsInBackup bool) (MeshtasticRestoreSection, error) {
	d := MeshtasticRestoreSection{Section: id, Changes: []FieldChange{}}
	known := map[string]bool{}
	for _, f := range cur.Fields {
		known[f.Path] = true
		w, ok := want[f.Path]
		if !ok {
			if f.Secret && !secretsInBackup && f.Set {
				d.Skipped = append(d.Skipped, SkippedField{f.Path, "secret not included in the backup"})
			}
			continue
		}
		var same bool
		if f.Access == mt.AccessEditable {
			var err error
			if same, err = mt.SameFieldValue(id, f.Path, f.Value, w); err != nil {
				return d, fmt.Errorf("backup %s.%s: %w", id, f.Path, err)
			}
		} else {
			a, _ := json.Marshal(f.Value)
			b, _ := json.Marshal(w)
			same = bytes.Equal(a, b)
		}
		switch {
		case same:
		case f.Access != mt.AccessEditable:
			d.Skipped = append(d.Skipped, SkippedField{f.Path, string(f.Access) + " field differs; not restored"})
		case f.Secret:
			d.SecretChanges = append(d.SecretChanges, f.Path)
		default:
			d.Changes = append(d.Changes, FieldChange{f.Path, f.Value, w})
		}
	}
	for p := range want {
		if !known[p] {
			return d, fmt.Errorf("backup contains unknown field %s.%s", id, p)
		}
	}
	sort.Slice(d.Skipped, func(i, j int) bool { return d.Skipped[i].Path < d.Skipped[j].Path })
	if changed := append(slices.Clone(d.SecretChanges), changePaths(d.Changes)...); len(changed) > 0 {
		plan, err := mt.PlanChanges(id, changed)
		if err != nil {
			return d, err
		}
		d.Plan = &plan
	}
	return d, nil
}

func changePaths(c []FieldChange) []string {
	out := make([]string, 0, len(c))
	for _, x := range c {
		out = append(out, x.Path)
	}
	return out
}
