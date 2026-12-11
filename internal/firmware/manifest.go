package firmware

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// ManifestFormat identifies version 1 of the MeshBridge firmware manifest.
const ManifestFormat = "meshbridge.firmware-manifest/1"

// MaxManifestBytes bounds a manifest (and an imported upstream manifest).
const MaxManifestBytes = 64 << 10

// Projects.
const (
	ProjectMeshtastic = "meshtastic"
	ProjectMeshCore   = "meshcore"
)

// Chip families. Only these four are accepted; anything else is refused.
const (
	ChipESP32    = "esp32"
	ChipESP32S3  = "esp32s3"
	ChipNRF52840 = "nrf52840"
	ChipRP2040   = "rp2040"
)

// Installation methods, derived from the chip family.
const (
	MethodESPSerial = "esp-rom-serial"
	MethodUF2       = "uf2-volume"
)

// File roles.
const (
	RoleApp        = "app"        // ESP application image written to an app partition
	RoleFactory    = "factory"    // ESP merged image (bootloader, partition table, app) written at 0
	RoleFilesystem = "filesystem" // ESP data partition image (for example LittleFS)
	RoleOTALoader  = "ota-loader" // ESP secondary app partition image (Meshtastic's OTA loader)
	RoleUF2App     = "uf2-app"    // UF2 application image
)

const (
	maxFiles         = 8
	maxPartitions    = 95 // (0xC00 / 32) - 1 entry for the MD5 record
	maxESPFileBytes  = 16 << 20
	espSectorSize    = 0x1000
	espAppAlignment  = 0x10000
	romMaxFlashBytes = 16 << 20
)

// Manifest describes one firmware release for one exact target. All numbers
// are decimal JSON integers. See docs/FIRMWARE.md for the field reference.
type Manifest struct {
	Format  string `json:"format"`
	Project string `json:"project"`
	Version string `json:"version"`
	Target  Target `json:"target"`
	Files   []File `json:"files"`
	Source  Source `json:"source"`
}

// Target is the exact hardware a manifest is built for.
type Target struct {
	Board         string         `json:"board"` // upstream build target, e.g. the PlatformIO environment
	Chip          string         `json:"chip"`
	MinFlashBytes int64          `json:"minFlashBytes,omitempty"` // ESP only
	Identity      TargetIdentity `json:"identity"`
	Partitions    []Partition    `json:"partitions,omitempty"` // ESP only: the partition table the release uses
	UF2           *UF2Target     `json:"uf2,omitempty"`        // UF2 only
}

// TargetIdentity is what the running firmware must report before flashing.
// Meshtastic targets set HardwareModel and PlatformIOEnv; MeshCore targets set
// Model. See DeviceIdentity for the source fields.
type TargetIdentity struct {
	HardwareModel int    `json:"hardwareModel,omitempty"`
	PlatformIOEnv string `json:"platformioEnv,omitempty"`
	Model         string `json:"model,omitempty"`
}

// UF2Target binds a UF2 release to a bootloader and an application region.
type UF2Target struct {
	FamilyID uint32 `json:"familyId"`
	BoardID  string `json:"boardId"`  // INFO_UF2.TXT "Board-ID:" value of the expected bootloader
	AppStart uint32 `json:"appStart"` // first byte the application may occupy
	AppEnd   uint32 `json:"appEnd"`   // exclusive end of the application region
}

// File is one artifact in the release.
type File struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Offset uint32 `json:"offset"` // flash offset (ESP); 0 for UF2
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"` // lowercase hex
}

// Source records provenance as text. MeshBridge never fetches these URLs.
type Source struct {
	URL               string `json:"url"`
	Release           string `json:"release"`
	UpstreamManifest  string `json:"upstreamManifest,omitempty"`
	UpstreamIntegrity string `json:"upstreamIntegrity,omitempty"` // what upstream published, e.g. "md5 in .mt.json"
}

var (
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)
	boardPattern   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)
	namePattern    = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,127}$`)
	sha256Pattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	partNamePat    = regexp.MustCompile(`^[0-9A-Za-z_.-]{1,15}$`)
)

// Method returns the installation method for the target's chip family.
func (t Target) Method() string {
	switch t.Chip {
	case ChipESP32, ChipESP32S3:
		return MethodESPSerial
	case ChipNRF52840, ChipRP2040:
		return MethodUF2
	}
	return ""
}

// ParseManifest reads and validates a manifest. Parsing is strict: unknown or
// duplicate fields, trailing data, wrong types and oversized input are
// errors, returned as a *Refusal with CodeManifestInvalid.
func ParseManifest(r io.Reader) (*Manifest, error) {
	data, err := readBounded(r, MaxManifestBytes)
	if err != nil {
		return nil, refuse(CodeManifestInvalid, "%v", err)
	}
	var m Manifest
	if err := strictUnmarshal(data, &m); err != nil {
		return nil, refuse(CodeManifestInvalid, "%v", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

func readBounded(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("larger than %d bytes", max)
	}
	if !utf8.Valid(data) {
		return nil, errors.New("not valid UTF-8")
	}
	return data, nil
}

// strictUnmarshal decodes exactly one JSON value into v, rejecting unknown and
// duplicate object keys and trailing data.
func strictUnmarshal(data []byte, v any) error {
	if err := checkDuplicateKeys(data); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("trailing data after the JSON value")
	}
	return nil
}

const maxJSONDepth = 16

func checkDuplicateKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	type frame struct {
		obj    bool
		keys   map[string]bool
		expect bool // next token in an object is a key
	}
	var stack []*frame
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("decode: %w", err)
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.obj && top.expect {
			if d, ok := tok.(json.Delim); ok && d == '}' {
				stack = stack[:len(stack)-1]
				if len(stack) > 0 && stack[len(stack)-1].obj {
					stack[len(stack)-1].expect = true
				}
				continue
			}
			k, _ := tok.(string)
			if top.keys[k] {
				return fmt.Errorf("duplicate key %q", k)
			}
			top.keys[k] = true
			top.expect = false
			continue
		}
		switch d := tok.(type) {
		case json.Delim:
			switch d {
			case '{', '[':
				if len(stack) >= maxJSONDepth {
					return errors.New("JSON nested too deeply")
				}
				stack = append(stack, &frame{obj: d == '{', keys: map[string]bool{}, expect: d == '{'})
				continue
			case '}', ']':
				stack = stack[:len(stack)-1]
			}
		}
		if len(stack) > 0 && stack[len(stack)-1].obj {
			stack[len(stack)-1].expect = true
		}
	}
}

func invalid(format string, args ...any) error { return refuse(CodeManifestInvalid, format, args...) }

func printableText(s string, max int) bool {
	if s == "" || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7F {
			return false
		}
	}
	return strings.TrimSpace(s) == s
}

// Validate checks every rule in docs/FIRMWARE.md "Manifest rules".
func (m *Manifest) Validate() error {
	if m.Format != ManifestFormat {
		return invalid("format must be %q", ManifestFormat)
	}
	if m.Project != ProjectMeshtastic && m.Project != ProjectMeshCore {
		return invalid("project must be %q or %q", ProjectMeshtastic, ProjectMeshCore)
	}
	if !versionPattern.MatchString(m.Version) {
		return invalid("version must be 1-64 characters of [0-9A-Za-z._+-]")
	}
	t := m.Target
	if !boardPattern.MatchString(t.Board) {
		return invalid("target.board must be 1-64 characters of [0-9A-Za-z._-]")
	}
	method := t.Method()
	if method == "" {
		return refuse(CodeChipUnsupported, "chip family %q is not supported (supported: esp32, esp32s3, nrf52840, rp2040)", t.Chip)
	}
	if err := validateIdentity(m.Project, t.Identity); err != nil {
		return err
	}
	if err := m.validateSource(); err != nil {
		return err
	}
	if len(m.Files) == 0 || len(m.Files) > maxFiles {
		return invalid("files must list 1-%d artifacts", maxFiles)
	}
	names := map[string]bool{}
	roles := map[string]bool{}
	for i, f := range m.Files {
		if !namePattern.MatchString(f.Name) {
			return invalid("files[%d].name must be a plain file name of [0-9A-Za-z._+-]", i)
		}
		if names[strings.ToLower(f.Name)] {
			return invalid("files[%d].name repeats an earlier file name", i)
		}
		names[strings.ToLower(f.Name)] = true
		if roles[f.Role] {
			return invalid("files[%d].role %q appears more than once", i, f.Role)
		}
		roles[f.Role] = true
		if !sha256Pattern.MatchString(f.SHA256) {
			return invalid("files[%d].sha256 must be 64 lowercase hex digits", i)
		}
		if f.Size <= 0 {
			return invalid("files[%d].size must be positive", i)
		}
	}
	if method == MethodESPSerial {
		return m.validateESP()
	}
	return m.validateUF2()
}

func validateIdentity(project string, id TargetIdentity) error {
	switch project {
	case ProjectMeshtastic:
		if id.HardwareModel <= 0 || id.HardwareModel > 0xFFFF {
			return invalid("target.identity.hardwareModel must be a Meshtastic HardwareModel value above 0 (UNSET)")
		}
		if !boardPattern.MatchString(id.PlatformIOEnv) {
			return invalid("target.identity.platformioEnv must be 1-64 characters of [0-9A-Za-z._-]")
		}
		if id.Model != "" {
			return invalid("target.identity.model is MeshCore-only")
		}
	case ProjectMeshCore:
		if !printableText(id.Model, 40) {
			return invalid("target.identity.model must be 1-40 printable characters without surrounding spaces")
		}
		if id.HardwareModel != 0 || id.PlatformIOEnv != "" {
			return invalid("target.identity.hardwareModel and platformioEnv are Meshtastic-only")
		}
	}
	return nil
}

func (m *Manifest) validateSource() error {
	s := m.Source
	if !printableText(s.URL, 512) || !strings.HasPrefix(s.URL, "https://") || strings.ContainsAny(s.URL, " \"<>\\") {
		return invalid("source.url must be an https:// URL of at most 512 characters")
	}
	if !printableText(s.Release, 128) {
		return invalid("source.release must be 1-128 printable characters")
	}
	if s.UpstreamManifest != "" && !namePattern.MatchString(s.UpstreamManifest) {
		return invalid("source.upstreamManifest must be a plain file name")
	}
	if s.UpstreamIntegrity != "" && !printableText(s.UpstreamIntegrity, 128) {
		return invalid("source.upstreamIntegrity must be at most 128 printable characters")
	}
	return nil
}

func (m *Manifest) validateESP() error {
	t := m.Target
	if t.UF2 != nil {
		return invalid("target.uf2 is only valid for UF2 chip families")
	}
	if t.MinFlashBytes < 1<<20 || t.MinFlashBytes > 128<<20 || t.MinFlashBytes&(t.MinFlashBytes-1) != 0 {
		return invalid("target.minFlashBytes must be a power of two between 1 MiB and 128 MiB")
	}
	if len(t.Partitions) == 0 || len(t.Partitions) > maxPartitions {
		return invalid("target.partitions must list 1-%d partitions", maxPartitions)
	}
	seen := map[string]bool{}
	parts := append([]Partition(nil), t.Partitions...)
	sort.Slice(parts, func(i, j int) bool { return parts[i].Offset < parts[j].Offset })
	for i, p := range parts {
		if !partNamePat.MatchString(p.Name) || seen[p.Name] {
			return invalid("partition names must be unique, 1-15 characters of [0-9A-Za-z_.-]")
		}
		seen[p.Name] = true
		if !validPartitionKind(p) {
			return invalid("partition %q has an unknown type/subtype %s/%s", p.Name, p.Type, p.SubType)
		}
		align := uint32(espSectorSize)
		if p.Type == "app" {
			align = espAppAlignment
		}
		if p.Offset < PartitionTableOffset+espSectorSize || p.Offset%align != 0 || p.Size == 0 || p.Size%espSectorSize != 0 {
			return invalid("partition %q offset/size must be aligned (app 0x10000, data 0x1000) and after the partition table", p.Name)
		}
		if p.end() > uint64(t.MinFlashBytes) {
			return invalid("partition %q ends beyond minFlashBytes", p.Name)
		}
		if i > 0 && uint64(p.Offset) < parts[i-1].end() {
			return invalid("partitions %q and %q overlap", parts[i-1].Name, p.Name)
		}
	}
	var app, factory bool
	used := map[string]bool{}
	for _, f := range m.Files {
		if f.Size > maxESPFileBytes {
			return invalid("file %q is larger than %d bytes", f.Name, maxESPFileBytes)
		}
		if f.Offset%espSectorSize != 0 || uint64(f.Offset)+uint64(f.Size) > uint64(t.MinFlashBytes) {
			return invalid("file %q must start on a 4 KiB boundary and fit in minFlashBytes", f.Name)
		}
		switch f.Role {
		case RoleApp, RoleOTALoader:
			p, ok := partitionAt(t.Partitions, f.Offset)
			if !ok || !p.isApp() || uint64(f.Size) > uint64(p.Size) {
				return invalid("file %q (%s) must start at an application partition and fit in it", f.Name, f.Role)
			}
			if used[p.Name] {
				return invalid("two files target partition %q", p.Name)
			}
			used[p.Name] = true
			app = app || f.Role == RoleApp
		case RoleFilesystem:
			p, ok := partitionAt(t.Partitions, f.Offset)
			if !ok || p.Type != "data" || (p.SubType != "spiffs" && p.SubType != "fat") || uint64(f.Size) > uint64(p.Size) {
				return invalid("file %q (filesystem) must start at a spiffs or fat data partition and fit in it", f.Name)
			}
		case RoleFactory:
			if f.Offset != 0 {
				return invalid("file %q (factory) must be written at offset 0", f.Name)
			}
			factory = true
		default:
			return invalid("file %q has role %q, which is not valid for ESP targets", f.Name, f.Role)
		}
	}
	if !app && !factory {
		return invalid("an ESP manifest needs an app or a factory file")
	}
	if !factory && (m.hasRole(RoleFilesystem) || m.hasRole(RoleOTALoader)) {
		return invalid("filesystem and ota-loader files are only written by a full install, which needs a factory file")
	}
	return nil
}

func validPartitionKind(p Partition) bool {
	switch p.Type {
	case "app":
		if p.SubType == "factory" || p.SubType == "test" {
			return true
		}
		var n int
		if _, err := fmt.Sscanf(p.SubType, "ota_%d", &n); err == nil && n >= 0 && n < partSubOTACount && p.SubType == fmt.Sprintf("ota_%d", n) {
			return true
		}
	case "data":
		for _, s := range subtypeNames[partTypeData] {
			if p.SubType == s {
				return true
			}
		}
	}
	return false
}

func partitionAt(parts []Partition, offset uint32) (Partition, bool) {
	for _, p := range parts {
		if p.Offset == offset {
			return p, true
		}
	}
	return Partition{}, false
}

func (m *Manifest) hasRole(role string) bool {
	_, ok := m.file(role)
	return ok
}

func (m *Manifest) file(role string) (File, bool) {
	for _, f := range m.Files {
		if f.Role == role {
			return f, true
		}
	}
	return File{}, false
}

// uf2Family is the UF2 family ID MeshBridge requires for a chip.
func uf2Family(chip string) uint32 {
	switch chip {
	case ChipNRF52840:
		return FamilyNRF52840
	case ChipRP2040:
		return FamilyRP2040
	}
	return 0
}

func (m *Manifest) validateUF2() error {
	t := m.Target
	if t.MinFlashBytes != 0 || len(t.Partitions) != 0 {
		return invalid("minFlashBytes and partitions are ESP-only fields")
	}
	u := t.UF2
	if u == nil {
		return invalid("target.uf2 is required for %s", t.Chip)
	}
	if u.FamilyID != uf2Family(t.Chip) {
		return invalid("target.uf2.familyId %#x is not the UF2 family of %s (%#x)", u.FamilyID, t.Chip, uf2Family(t.Chip))
	}
	if !printableText(u.BoardID, 64) {
		return invalid("target.uf2.boardId must be 1-64 printable characters")
	}
	if u.AppEnd <= u.AppStart {
		return invalid("target.uf2.appEnd must be above appStart")
	}
	if len(m.Files) != 1 || m.Files[0].Role != RoleUF2App || m.Files[0].Offset != 0 {
		return invalid("a UF2 manifest lists exactly one file with role %q and offset 0", RoleUF2App)
	}
	if m.Files[0].Size%uf2BlockSize != 0 || m.Files[0].Size > uf2MaxFileBytes {
		return invalid("the UF2 file size must be a multiple of 512 and at most %d bytes", uf2MaxFileBytes)
	}
	return nil
}

// Canonical returns the canonical encoding that signatures cover: the
// manifest re-encoded as compact JSON with fields in declaration order, empty
// optional fields omitted and no HTML escaping.
func (m *Manifest) Canonical() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// sha256Hex decodes a validated hex digest.
func sha256Bytes(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}
