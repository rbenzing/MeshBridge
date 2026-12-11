package firmware_test

import (
	"bytes"
	"testing"
	"testing/fstest"
	"time"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

// release is a synthetic firmware release used across tests.
type release struct {
	m     *fw.Manifest
	files map[string][]byte
}

func (r release) fs() fstest.MapFS {
	out := fstest.MapFS{}
	for n, b := range r.files {
		out[n] = &fstest.MapFile{Data: b}
	}
	return out
}

func (r release) artifacts(t *testing.T) *fw.Artifacts {
	t.Helper()
	a, err := fw.LoadArtifacts(r.m, r.fs())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// espRelease builds a Meshtastic (or MeshCore) release for an 8 MB ESP32-S3
// or ESP32 board with the heltec-v3 partition table.
func espRelease(chip, project string) release {
	id := uint16(9)
	boot := uint32(0)
	if chip == fw.ChipESP32 {
		id, boot = 0, 0x1000
	}
	app := firmwaresim.ESPImage(id, 3, bytes.Repeat([]byte("meshbridge-app-"), 300), true)
	bootloader := firmwaresim.ESPImage(id, 3, []byte("second-stage-bootloader"), false)
	parts := firmwaresim.Heltec8MB()
	factory := firmwaresim.FactoryImage(boot, bootloader, parts, 0x10000, app)
	ota := firmwaresim.ESPImage(id, 3, bytes.Repeat([]byte("ota-loader"), 50), false)
	lfs := bytes.Repeat([]byte{0x5A}, 8192)
	files := map[string][]byte{
		"firmware-heltec-v3-2.7.26.54e0d8d.bin":         app,
		"firmware-heltec-v3-2.7.26.54e0d8d.factory.bin": factory,
		"mt-esp32s3-ota.bin":                            ota,
		"littlefs-heltec-v3-2.7.26.54e0d8d.bin":         lfs,
	}
	m := &fw.Manifest{
		Format:  fw.ManifestFormat,
		Project: project,
		Version: "2.7.26.54e0d8d",
		Target: fw.Target{
			Board: "heltec-v3", Chip: chip, MinFlashBytes: 8 << 20, Partitions: parts,
		},
		Files: []fw.File{
			{Name: "firmware-heltec-v3-2.7.26.54e0d8d.bin", Role: fw.RoleApp, Offset: 0x10000, Size: int64(len(app)), SHA256: firmwaresim.SHA256(app)},
			{Name: "firmware-heltec-v3-2.7.26.54e0d8d.factory.bin", Role: fw.RoleFactory, Offset: 0, Size: int64(len(factory)), SHA256: firmwaresim.SHA256(factory)},
			{Name: "mt-esp32s3-ota.bin", Role: fw.RoleOTALoader, Offset: 0x340000, Size: int64(len(ota)), SHA256: firmwaresim.SHA256(ota)},
			{Name: "littlefs-heltec-v3-2.7.26.54e0d8d.bin", Role: fw.RoleFilesystem, Offset: 0x670000, Size: int64(len(lfs)), SHA256: firmwaresim.SHA256(lfs)},
		},
		Source: fw.Source{URL: "https://github.com/meshtastic/firmware/releases/tag/v2.7.26.54e0d8d", Release: "v2.7.26.54e0d8d"},
	}
	if project == fw.ProjectMeshtastic {
		m.Target.Identity = fw.TargetIdentity{HardwareModel: 43, PlatformIOEnv: "heltec-v3"}
	} else {
		m.Target.Identity = fw.TargetIdentity{Model: "Heltec V3"}
		m.Version = "v1.19.0"
	}
	return release{m: m, files: files}
}

func uf2Release(chip string) release {
	family, start, end, board := uint32(fw.FamilyNRF52840), uint32(0x26000), uint32(0xED000), "nRF52840-TestBoard-v1"
	if chip == fw.ChipRP2040 {
		family, start, end, board = fw.FamilyRP2040, 0x10000000, 0x10200000, "RPI-RP2"
	}
	data := firmwaresim.UF2(family, start, bytes.Repeat([]byte("uf2-application-"), 200))
	m := &fw.Manifest{
		Format: fw.ManifestFormat, Project: fw.ProjectMeshtastic, Version: "2.7.26.54e0d8d",
		Target: fw.Target{Board: "rak4631", Chip: chip, Identity: fw.TargetIdentity{HardwareModel: 9, PlatformIOEnv: "rak4631"},
			UF2: &fw.UF2Target{FamilyID: family, BoardID: board, AppStart: start, AppEnd: end}},
		Files:  []fw.File{{Name: "firmware-rak4631-2.7.26.54e0d8d.uf2", Role: fw.RoleUF2App, Size: int64(len(data)), SHA256: firmwaresim.SHA256(data)}},
		Source: fw.Source{URL: "https://github.com/meshtastic/firmware/releases/tag/v2.7.26.54e0d8d", Release: "v2.7.26.54e0d8d"},
	}
	return release{m: m, files: map[string][]byte{m.Files[0].Name: data}}
}

var testNow = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func identity(m *fw.Manifest) fw.DeviceIdentity {
	id := fw.DeviceIdentity{Project: m.Project, FirmwareVersion: "2.7.15.567b8ea", CapturedAt: testNow.Add(-time.Minute)}
	if m.Project == fw.ProjectMeshtastic {
		id.HardwareModel = m.Target.Identity.HardwareModel
		id.PlatformIOEnv = m.Target.Identity.PlatformIOEnv
	} else {
		id.Model = m.Target.Identity.Model
		id.FirmwareVersion = "v1.18.0"
	}
	return id
}

func planRequest(t *testing.T, r release, kind fw.Kind) fw.PlanRequest {
	t.Helper()
	req := fw.PlanRequest{
		Manifest: r.m, Authentication: fw.Authentication{Status: fw.AuthIntegrityOnly}, Artifacts: r.artifacts(t),
		Kind: kind, Identity: identity(r.m), Now: testNow,
	}
	if r.m.Target.Method() == fw.MethodESPSerial {
		req.Port = fw.PortInfo{Address: "COM7", USBVID: "10C4", USBPID: "EA60"}
	} else {
		req.Port = fw.PortInfo{Volume: `E:\`}
	}
	return req
}

func mustPlan(t *testing.T, req fw.PlanRequest) fw.Plan {
	t.Helper()
	p, err := fw.NewPlan(req)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func wantCode(t *testing.T, err error, code fw.Code) {
	t.Helper()
	if got := fw.RefusalCode(err); got != code {
		t.Fatalf("got code %q (%v), want %q", got, err, code)
	}
}
