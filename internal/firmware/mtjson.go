package firmware

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"strconv"
	"strings"
)

// Import of Meshtastic's per-board release manifest (<progname>.mt.json).
//
// Source: meshtastic/firmware tag v2.7.26.54e0d8d (commit
// 54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb), bin/platformio-custom.py lines
// 48-101 (files: name, md5, bytes, and part_name "app0" for <progname>.bin and
// "spiffs" for the LittleFS image) and lines 130-198 (version,
// platformioTarget, mcu, part, hwModel, hwModelSlug, architecture,
// partitionScheme, requiresDfu ...); extra_scripts/esp32_pre.py lines 25-70
// (part: name/type/subtype and offset/size as hex strings from the partition
// CSV); bin/build-esp32.sh lines 23-41 (release files). The upstream release
// for heltec-v3 (firmware-esp32s3-2.7.26.54e0d8d.zip) also lists
// mt-esp32s3-ota.bin with part_name "app1".
//
// Upstream publishes MD5 digests only (no SHA-256, no signatures). The
// importer checks every flashed file's size and MD5 against the .mt.json,
// then records the SHA-256 it computes; from then on the SHA-256 binds the
// bytes. The provenance therefore says the upstream link is MD5-based.

// MeshtasticImport is the input to ImportMeshtastic.
type MeshtasticImport struct {
	MTJSON     []byte // contents of the .mt.json file
	MTJSONName string // its file name, recorded as provenance
	Files      fs.FS  // folder holding the release files
	SourceURL  string // https URL of the upstream release, recorded as text
	Release    string // upstream release identifier, e.g. "v2.7.26.54e0d8d"
	// UF2 targets only: the expected bootloader Board-ID and application
	// region. Upstream .mt.json files do not carry them; they must come from
	// the board's bootloader documentation (see docs/FIRMWARE.md).
	UF2BoardID string
	AppStart   uint32
	AppEnd     uint32
}

type mtFile struct {
	Name     string `json:"name"`
	MD5      string `json:"md5"`
	Bytes    int64  `json:"bytes"`
	PartName string `json:"part_name"`
}

type mtPart struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	SubType string `json:"subtype"`
	Offset  string `json:"offset"`
	Size    string `json:"size"`
	Flags   string `json:"flags"`
}

type mtManifest struct {
	Version          string   `json:"version"`
	PlatformIOTarget string   `json:"platformioTarget"`
	MCU              string   `json:"mcu"`
	Files            []mtFile `json:"files"`
	Part             []mtPart `json:"part"`
	HWModel          int      `json:"hwModel"`
	PartitionScheme  string   `json:"partitionScheme"`
}

func upstream(format string, args ...any) error {
	return refuse(CodeUpstreamManifest, format, args...)
}

// ImportMeshtastic converts an upstream .mt.json and its files into a
// MeshBridge manifest. Unknown upstream fields are ignored (upstream adds
// fields over time) but duplicate keys, wrong types and oversized input are
// refused.
func ImportMeshtastic(in MeshtasticImport) (*Manifest, error) {
	if int64(len(in.MTJSON)) > MaxManifestBytes {
		return nil, upstream(".mt.json is larger than %d bytes", MaxManifestBytes)
	}
	if err := checkDuplicateKeys(in.MTJSON); err != nil {
		return nil, upstream(".mt.json: %v", err)
	}
	var mt mtManifest
	dec := json.NewDecoder(bytes.NewReader(in.MTJSON))
	if err := dec.Decode(&mt); err != nil {
		return nil, upstream(".mt.json: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, upstream(".mt.json has trailing data")
	}
	if mt.HWModel <= 0 {
		return nil, upstream(".mt.json has no hwModel; the board cannot be bound to a hardware model")
	}
	m := &Manifest{
		Format:  ManifestFormat,
		Project: ProjectMeshtastic,
		Version: mt.Version,
		Target: Target{
			Board:    mt.PlatformIOTarget,
			Identity: TargetIdentity{HardwareModel: mt.HWModel, PlatformIOEnv: mt.PlatformIOTarget},
		},
		Source: Source{
			URL:               in.SourceURL,
			Release:           in.Release,
			UpstreamManifest:  in.MTJSONName,
			UpstreamIntegrity: "size and MD5 from the upstream .mt.json; SHA-256 computed by MeshBridge at import",
		},
	}
	switch strings.ToLower(mt.MCU) {
	case "esp32":
		m.Target.Chip = ChipESP32
	case "esp32s3":
		m.Target.Chip = ChipESP32S3
	case "nrf52840":
		m.Target.Chip = ChipNRF52840
	case "rp2040":
		m.Target.Chip = ChipRP2040
	default:
		return nil, refuse(CodeChipUnsupported, ".mt.json mcu %q is not a supported chip family", mt.MCU)
	}
	if m.Target.Method() == MethodESPSerial {
		if err := importESPLayout(m, mt); err != nil {
			return nil, err
		}
	} else {
		m.Target.UF2 = &UF2Target{FamilyID: uf2Family(m.Target.Chip), BoardID: in.UF2BoardID, AppStart: in.AppStart, AppEnd: in.AppEnd}
	}
	for _, f := range mt.Files {
		role, offset, ok, err := mtRole(m, mt, f)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		sum, err := checkUpstreamFile(in.Files, f)
		if err != nil {
			return nil, err
		}
		m.Files = append(m.Files, File{Name: f.Name, Role: role, Offset: offset, Size: f.Bytes, SHA256: sum})
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

func parseHex32(s string) (uint32, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 0, 32)
	return uint32(v), err
}

func importESPLayout(m *Manifest, mt mtManifest) error {
	var end uint64
	for _, p := range mt.Part {
		off, err1 := parseHex32(p.Offset)
		size, err2 := parseHex32(p.Size)
		if err1 != nil || err2 != nil {
			return upstream("partition %q has a malformed offset or size", p.Name)
		}
		if strings.TrimSpace(p.Flags) != "" {
			return upstream("partition %q has flags %q; encrypted or read-only partitions are not supported", p.Name, p.Flags)
		}
		q := Partition{Name: p.Name, Type: p.Type, SubType: p.SubType, Offset: off, Size: size}
		m.Target.Partitions = append(m.Target.Partitions, q)
		if q.end() > end {
			end = q.end()
		}
	}
	if len(m.Target.Partitions) == 0 {
		return upstream(".mt.json for an ESP target has no partition table (part)")
	}
	flash := int64(1 << 20)
	for uint64(flash) < end {
		flash <<= 1
	}
	if s := strings.ToUpper(strings.TrimSpace(mt.PartitionScheme)); s != "" {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "MB"))
		if err != nil || !strings.HasSuffix(s, "MB") || n <= 0 {
			return upstream("unrecognised partitionScheme %q", mt.PartitionScheme)
		}
		if int64(n)<<20 < flash {
			return upstream("partitionScheme %q is smaller than the partition table", mt.PartitionScheme)
		}
		flash = int64(n) << 20
	}
	m.Target.MinFlashBytes = flash
	return nil
}

// mtRole maps an upstream file to a MeshBridge role. Files that are not
// flashed (ELF, hex, DFU zip) are skipped.
func mtRole(m *Manifest, mt mtManifest, f mtFile) (string, uint32, bool, error) {
	if m.Target.Method() == MethodUF2 {
		if strings.HasSuffix(f.Name, ".uf2") && !strings.HasSuffix(f.Name, ".factory.uf2") {
			return RoleUF2App, 0, true, nil
		}
		return "", 0, false, nil
	}
	if strings.HasSuffix(f.Name, ".factory.bin") {
		return RoleFactory, 0, true, nil
	}
	if f.PartName == "" {
		return "", 0, false, nil
	}
	p, ok := partitionNamed(m.Target.Partitions, f.PartName)
	if !ok {
		return "", 0, false, upstream("file %q names partition %q, which is not in the partition table", f.Name, f.PartName)
	}
	switch {
	case p.Type == "app" && p.SubType == "ota_0" && f.Name == "firmware-"+mt.PlatformIOTarget+"-"+mt.Version+".bin":
		return RoleApp, p.Offset, true, nil
	case p.Type == "app":
		return RoleOTALoader, p.Offset, true, nil
	case p.Type == "data":
		return RoleFilesystem, p.Offset, true, nil
	}
	return "", 0, false, upstream("file %q: unsupported partition %q", f.Name, f.PartName)
}

func partitionNamed(parts []Partition, name string) (Partition, bool) {
	for _, p := range parts {
		if p.Name == name {
			return p, true
		}
	}
	return Partition{}, false
}

func checkUpstreamFile(fsys fs.FS, f mtFile) (string, error) {
	if !namePattern.MatchString(f.Name) {
		return "", upstream("file name %q is not a plain file name", f.Name)
	}
	if f.Bytes <= 0 || f.Bytes > uf2MaxFileBytes {
		return "", upstream("file %q has an invalid size", f.Name)
	}
	want, err := hex.DecodeString(f.MD5)
	if err != nil || len(want) != md5.Size {
		return "", upstream("file %q has a malformed md5", f.Name)
	}
	if fsys == nil {
		return "", refuse(CodeArtifactMismatch, "no folder was given for the release files")
	}
	data, err := readFileBounded(fsys, f.Name, f.Bytes)
	if err != nil {
		return "", err
	}
	got := md5.Sum(data)
	if !bytes.Equal(got[:], want) {
		return "", refuse(CodeUpstreamHashMismatch, "file %q does not match the MD5 in the upstream .mt.json", f.Name)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
