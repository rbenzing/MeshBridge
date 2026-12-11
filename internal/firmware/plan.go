package firmware

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rbenzing/meshbridge/internal/transport"
)

// PlanFormat identifies version 1 of the plan encoding that Digest covers.
const PlanFormat = "meshbridge.firmware-plan/1"

// Kind is the plan kind.
type Kind string

const (
	// KindUpdate writes only the application image. Settings, keys and file
	// system partitions are not written. This is the default.
	KindUpdate Kind = "update"
	// KindFullInstall writes the factory image and any filesystem and OTA
	// loader images. It is destructive.
	KindFullInstall Kind = "full-install"
)

// PortInfo describes where the job will run. For ESP plans Address is the
// serial port (COM5, /dev/ttyUSB0) and USBVID/USBPID come from
// transport.Device. For UF2 plans Volume is the mounted bootloader volume
// (drive root such as "E:\" or a mount point).
type PortInfo struct {
	Address string `json:"address,omitempty"`
	USBVID  string `json:"usbVid,omitempty"`
	USBPID  string `json:"usbPid,omitempty"`
	Volume  string `json:"volume,omitempty"`
}

// PlanRequest is everything NewPlan needs. It performs no I/O.
type PlanRequest struct {
	Manifest       *Manifest
	Authentication Authentication // from Authenticate
	Artifacts      *Artifacts
	Kind           Kind // "" means KindUpdate
	Identity       DeviceIdentity
	Port           PortInfo
	Reset          ResetMode // ESP only; "" means ResetAuto
	Baud           int       // ESP only; 0 means 115200
	Now            time.Time // used only for the identity age check
	MaxIdentityAge time.Duration
}

// Write is one region the job writes.
type Write struct {
	Role   string `json:"role"`
	Name   string `json:"name"`
	Offset uint32 `json:"offset"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	MD5    string `json:"md5,omitempty"` // ESP: expected ROM read-back digest
	Region string `json:"region"`        // human description of what the region holds
}

// Expectations are the checks the job repeats against the device itself.
type Expectations struct {
	MinFlashBytes int64       `json:"minFlashBytes,omitempty"`
	Partitions    []Partition `json:"partitions,omitempty"`
	AppPartition  string      `json:"appPartition,omitempty"` // update: must be the partition the device boots
	UF2           *UF2Target  `json:"uf2,omitempty"`
}

// Plan is a pure, deterministic description of one firmware job. The approval
// package binds operator approval to Digest(); Manager.Start refuses a plan
// whose digest differs from the approved one.
type Plan struct {
	Format         string         `json:"format"`
	Kind           Kind           `json:"kind"`
	Method         string         `json:"method"`
	Destructive    bool           `json:"destructive"`
	Project        string         `json:"project"`
	Version        string         `json:"version"`
	Board          string         `json:"board"`
	Chip           string         `json:"chip"`
	Identity       DeviceIdentity `json:"identity"`
	Port           PortInfo       `json:"port"`
	Reset          ResetMode      `json:"reset,omitempty"`
	ResetSequence  string         `json:"resetSequence,omitempty"`
	Baud           int            `json:"baud,omitempty"`
	Writes         []Write        `json:"writes"`
	TotalBytes     int64          `json:"totalBytes"`
	Expect         Expectations   `json:"expect"`
	Authentication Authentication `json:"authentication"`
	ManifestSHA256 string         `json:"manifestSha256"`
	Source         Source         `json:"source"`
	Overwrites     []string       `json:"overwrites"`
	Preserves      []string       `json:"preserves"`
	DataLoss       string         `json:"dataLoss"`
	NotVerified    []string       `json:"notVerified"`
}

// Digest returns "sha256:" and the hex SHA-256 of the plan's canonical JSON
// (compact, fields in declaration order, no HTML escaping).
func (p Plan) Digest() string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return ""
	}
	sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

var notVerifiedHardware = "MeshBridge's firmware engine has been tested only against simulators; flashing real hardware has not yet been verified"

// NewPlan validates a request against the manifest, the artifacts and the
// captured identity and returns the plan. It is pure: the same request yields
// the same plan and digest. Any unknown, missing or mismatched element is a
// Refusal; there is no override.
func NewPlan(req PlanRequest) (Plan, error) {
	m := req.Manifest
	if m == nil {
		return Plan{}, refuse(CodeManifestInvalid, "no manifest")
	}
	if err := m.Validate(); err != nil {
		return Plan{}, err
	}
	if req.Authentication.Status != AuthIntegrityOnly && req.Authentication.Status != AuthSigned {
		return Plan{}, refuse(CodeSignatureInvalid, "manifest authentication status is missing; call Authenticate first")
	}
	if req.Artifacts == nil {
		return Plan{}, refuse(CodeArtifactSetIncomplete, "no artifacts loaded")
	}
	for _, f := range m.Files {
		if err := req.Artifacts.verify([]Write{{Role: f.Role, Name: f.Name, Size: f.Size, SHA256: f.SHA256}}); err != nil {
			return Plan{}, err
		}
	}
	maxAge := req.MaxIdentityAge
	if maxAge <= 0 {
		maxAge = DefaultMaxIdentityAge
	}
	if err := matchIdentity(m, req.Identity, req.Now, maxAge); err != nil {
		return Plan{}, err
	}
	kind := req.Kind
	if kind == "" {
		kind = KindUpdate
	}
	if kind != KindUpdate && kind != KindFullInstall {
		return Plan{}, refuse(CodePlanKindUnsupported, "unknown plan kind %q", kind)
	}
	canon, err := m.Canonical()
	if err != nil {
		return Plan{}, refuse(CodeManifestInvalid, "%v", err)
	}
	sum := sha256.Sum256(canon)
	p := Plan{
		Format:         PlanFormat,
		Kind:           kind,
		Method:         m.Target.Method(),
		Destructive:    kind == KindFullInstall,
		Project:        m.Project,
		Version:        m.Version,
		Board:          m.Target.Board,
		Chip:           m.Target.Chip,
		Identity:       req.Identity,
		Port:           req.Port,
		Authentication: req.Authentication,
		ManifestSHA256: hex.EncodeToString(sum[:]),
		Source:         m.Source,
	}
	if p.Method == MethodESPSerial {
		err = planESP(&p, m, req)
	} else {
		err = planUF2(&p, m, req)
	}
	if err != nil {
		return Plan{}, err
	}
	for _, w := range p.Writes {
		p.TotalBytes += w.Size
	}
	if req.Authentication.Status == AuthIntegrityOnly {
		p.NotVerified = append(p.NotVerified, "the manifest is not signed: artifact SHA-256 digests prove the files match the manifest, not who produced it")
	}
	p.NotVerified = append(p.NotVerified, notVerifiedHardware)
	return p, nil
}

func planESP(p *Plan, m *Manifest, req PlanRequest) error {
	if strings.TrimSpace(req.Port.Address) == "" || req.Port.Volume != "" {
		return refuse(CodePortInvalid, "ESP plans need a serial port and no volume")
	}
	chip, _ := espChipFor(m.Target.Chip)
	mode := req.Reset
	if mode == "" {
		mode = ResetAuto
	}
	switch mode {
	case ResetManual:
		p.ResetSequence = string(resetNone)
	case ResetAuto:
		switch {
		case isFlowControlBridge(req.Port):
			return refuse(CodeResetUnsupported, "this USB-UART bridge (SiLabs CP2102C) uses hardware flow control that MeshBridge's automatic reset does not support; use the manual reset mode")
		case isUSBSerialJTAG(req.Port):
			if m.Target.Chip != ChipESP32S3 {
				return refuse(CodeChipMismatch, "the port is an Espressif USB-Serial-JTAG interface, which %s does not have", m.Target.Chip)
			}
			p.ResetSequence = string(resetUSBJTAG)
		default:
			p.ResetSequence = string(resetClassic)
		}
	default:
		return refuse(CodePortInvalid, "unknown reset mode %q", mode)
	}
	p.Reset = mode
	baud := req.Baud
	if baud == 0 {
		baud = 115200
	}
	if !transport.ValidControlBaud(baud) {
		return refuse(CodePortInvalid, "unsupported baud rate %d", baud)
	}
	p.Baud = baud
	p.Expect.MinFlashBytes = m.Target.MinFlashBytes
	p.Expect.Partitions = append([]Partition(nil), m.Target.Partitions...)

	if p.Kind == KindUpdate {
		f, ok := m.file(RoleApp)
		if !ok {
			return refuse(CodeArtifactRoleMissing, "the manifest has no app image, so only a full install is possible")
		}
		data := req.Artifacts.role(RoleApp)
		if err := checkESPImage(data, chip, m.Target.MinFlashBytes, f.Name); err != nil {
			return err
		}
		part, _ := partitionAt(m.Target.Partitions, f.Offset)
		if part.Type != "app" || uint64(f.Offset)+uint64(f.Size) > part.end() {
			return refuse(CodeRegionOutsideApp, "the app image does not fit the application partition")
		}
		p.Expect.AppPartition = part.Name
		p.Writes = []Write{espWrite(f, data, fmt.Sprintf("application partition %s", part.Name))}
		p.Overwrites = []string{fmt.Sprintf("application partition %q at %#x (%s of %s)", part.Name, f.Offset, fmtBytes(f.Size), fmtBytes(int64(part.Size)))}
		p.Preserves = []string{"bootloader and partition table (below 0x9000)"}
		for _, q := range m.Target.Partitions {
			if q.Name != part.Name {
				p.Preserves = append(p.Preserves, fmt.Sprintf("partition %q (%s/%s at %#x)", q.Name, q.Type, q.SubType, q.Offset))
			}
		}
		p.DataLoss = "None expected: only the application partition is erased and written. Settings, keys and file systems in other partitions are not written. The job refuses unless the device's own partition table matches the manifest and the device boots from this partition."
		return nil
	}

	f, ok := m.file(RoleFactory)
	if !ok {
		return refuse(CodeArtifactRoleMissing, "the manifest has no factory image, so a full install is not possible")
	}
	factory := req.Artifacts.role(RoleFactory)
	if err := checkFactoryImage(factory, chip, m); err != nil {
		return err
	}
	p.Writes = []Write{espWrite(f, factory, "bootloader, partition table, NVS, OTA data and application (merged factory image)")}
	for _, role := range []string{RoleOTALoader, RoleFilesystem} {
		g, ok := m.file(role)
		if !ok {
			continue
		}
		data := req.Artifacts.role(role)
		part, _ := partitionAt(m.Target.Partitions, g.Offset)
		if role == RoleOTALoader {
			if err := checkESPImage(data, chip, m.Target.MinFlashBytes, g.Name); err != nil {
				return err
			}
		}
		p.Writes = append(p.Writes, espWrite(g, data, fmt.Sprintf("partition %s (%s/%s)", part.Name, part.Type, part.SubType)))
	}
	sort.Slice(p.Writes, func(i, j int) bool { return p.Writes[i].Offset < p.Writes[j].Offset })
	for i := 1; i < len(p.Writes); i++ {
		prev := p.Writes[i-1]
		if uint64(prev.Offset)+uint64(prev.Size) > uint64(p.Writes[i].Offset) {
			return refuse(CodeImageLayout, "files %q and %q overlap", prev.Name, p.Writes[i].Name)
		}
	}
	written := func(q Partition) bool {
		for _, w := range p.Writes {
			if uint64(w.Offset) < q.end() && uint64(w.Offset)+uint64(w.Size) > uint64(q.Offset) {
				return true
			}
		}
		return false
	}
	p.Overwrites = []string{"bootloader and partition table"}
	var lost []string
	for _, q := range m.Target.Partitions {
		desc := fmt.Sprintf("partition %q (%s/%s at %#x)", q.Name, q.Type, q.SubType, q.Offset)
		if written(q) {
			p.Overwrites = append(p.Overwrites, desc)
			if q.Type == "data" {
				lost = append(lost, q.Name)
			}
		} else {
			p.Preserves = append(p.Preserves, desc+" keeps its old bytes, which the new firmware may not be able to use")
		}
	}
	p.DataLoss = "DESTRUCTIVE: the regions listed under overwrites are erased and rewritten. "
	if len(lost) > 0 {
		p.DataLoss += fmt.Sprintf("Data in %s is lost, including any settings, channel keys, node database and identity keys stored there. ", strings.Join(lost, ", "))
	}
	p.DataLoss += "MeshBridge does not erase the whole chip (the ROM loader has no chip-erase command), so this is not a factory reset of unwritten regions. Back up settings and keys first."
	return nil
}

func espWrite(f File, data []byte, region string) Write {
	sum := md5.Sum(data)
	return Write{Role: f.Role, Name: f.Name, Offset: f.Offset, Size: f.Size, SHA256: f.SHA256, MD5: hex.EncodeToString(sum[:]), Region: region}
}

// checkESPImage validates an application image against the chip and flash.
func checkESPImage(data []byte, chip espChip, minFlash int64, name string) error {
	img, err := parseESPImage(data, chip.family)
	if err != nil {
		return refuse(CodeImageInvalid, "%s: %v", name, err)
	}
	if img.ChipID != chip.imageChipID {
		return refuse(CodeImageChip, "%s is built for chip ID %d, the target %s is chip ID %d", name, img.ChipID, chip.family, chip.imageChipID)
	}
	if img.FlashSize == 0 || img.FlashSize > minFlash {
		return refuse(CodeImageFlashSize, "%s declares flash size code %d, which does not fit the target's %s", name, img.FlashSizeRaw, fmtBytes(minFlash))
	}
	if img.Length > len(data) {
		return refuse(CodeImageInvalid, "%s is truncated", name)
	}
	return nil
}

// checkFactoryImage validates a merged image written at offset 0: the
// bootloader at the chip's bootloader offset, the partition table at 0x8000
// (which must equal the manifest's) and the application in the first
// application partition the image covers.
func checkFactoryImage(data []byte, chip espChip, m *Manifest) error {
	if int64(len(data)) <= int64(PartitionTableOffset)+partitionTableMaxLen {
		return refuse(CodeImageLayout, "the factory image is too small to hold a partition table")
	}
	if err := checkESPImage(data[chip.bootloaderOffset:], chip, m.Target.MinFlashBytes, "factory image bootloader"); err != nil {
		return err
	}
	table, err := parsePartitionTable(data[PartitionTableOffset : PartitionTableOffset+partitionTableMaxLen])
	if err != nil {
		return refuse(CodeImageLayout, "factory image partition table: %v", err)
	}
	if !samePartitions(table, m.Target.Partitions) {
		return refuse(CodePartitionTable, "the factory image's partition table differs from the manifest's")
	}
	var app *Partition
	for i := range table {
		q := table[i]
		if q.isApp() && int64(q.Offset) < int64(len(data)) && (app == nil || q.Offset < app.Offset) {
			app = &table[i]
		}
	}
	if app == nil {
		return refuse(CodeImageLayout, "the factory image contains no application")
	}
	if err := checkESPImage(data[app.Offset:], chip, m.Target.MinFlashBytes, "factory image application"); err != nil {
		return err
	}
	if uint64(len(data)) > app.end() {
		return refuse(CodeImageLayout, "the factory image extends past application partition %q", app.Name)
	}
	return nil
}

func samePartitions(a, b []Partition) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(p Partition) string {
		return fmt.Sprintf("%s|%s|%s|%d|%d", p.Name, p.Type, p.SubType, p.Offset, p.Size)
	}
	set := map[string]int{}
	for _, p := range a {
		set[key(p)]++
	}
	for _, p := range b {
		set[key(p)]--
	}
	for _, n := range set {
		if n != 0 {
			return false
		}
	}
	return true
}

func planUF2(p *Plan, m *Manifest, req PlanRequest) error {
	if strings.TrimSpace(req.Port.Volume) == "" {
		return refuse(CodePortInvalid, "UF2 plans need the bootloader volume")
	}
	if req.Reset != "" || req.Baud != 0 {
		return refuse(CodePortInvalid, "reset mode and baud rate apply to ESP serial plans only")
	}
	if p.Kind != KindUpdate {
		return refuse(CodePlanKindUnsupported, "UF2 targets support only the update kind; bootloader, SoftDevice or full-flash images are refused")
	}
	f, _ := m.file(RoleUF2App)
	data := req.Artifacts.role(RoleUF2App)
	info, err := parseUF2(data)
	if err != nil {
		return refuse(CodeUF2Invalid, "%s: %v", f.Name, err)
	}
	u := m.Target.UF2
	if info.Family != u.FamilyID {
		return refuse(CodeUF2Family, "%s is for UF2 family %#x, the target is %#x", f.Name, info.Family, u.FamilyID)
	}
	if info.FirstAddress < u.AppStart || info.EndAddress > u.AppEnd {
		return refuse(CodeRegionOutsideApp, "%s writes %#x-%#x, outside the application region %#x-%#x", f.Name, info.FirstAddress, info.EndAddress, u.AppStart, u.AppEnd)
	}
	ut := *u
	p.Expect.UF2 = &ut
	p.Writes = []Write{{Role: f.Role, Name: f.Name, Size: f.Size, SHA256: f.SHA256, Region: fmt.Sprintf("application flash %#x-%#x (%d UF2 blocks)", info.FirstAddress, info.EndAddress, info.Blocks)}}
	p.Overwrites = []string{fmt.Sprintf("application flash %#x-%#x", info.FirstAddress, info.EndAddress)}
	p.Preserves = []string{fmt.Sprintf("all flash outside %#x-%#x, including the bootloader and any settings file system there", u.AppStart, u.AppEnd)}
	p.DataLoss = "None expected: the UF2 image only covers the application region. Whether the device keeps its settings depends on the firmware's own storage layout, which MeshBridge cannot inspect through a UF2 bootloader."
	p.NotVerified = append(p.NotVerified,
		"the bootloader's acceptance of the image: a UF2 volume does not expose flash contents to the host",
		"the exact board: the bootloader's INFO_UF2.TXT Board-ID is checked, but an RP2040 boot ROM reports only RPI-RP2 for every board")
	return nil
}
