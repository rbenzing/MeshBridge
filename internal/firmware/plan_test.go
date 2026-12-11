package firmware_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

func TestPlanIdentityRefusals(t *testing.T) {
	mt := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	mc := espRelease(fw.ChipESP32S3, fw.ProjectMeshCore)
	cases := []struct {
		name string
		r    release
		edit func(*fw.DeviceIdentity)
		code fw.Code
	}{
		{"no identity", mt, func(id *fw.DeviceIdentity) { *id = fw.DeviceIdentity{} }, fw.CodeIdentityMissing},
		{"no capture time", mt, func(id *fw.DeviceIdentity) { id.CapturedAt = time.Time{} }, fw.CodeIdentityMissing},
		{"stale", mt, func(id *fw.DeviceIdentity) { id.CapturedAt = testNow.Add(-16 * time.Minute) }, fw.CodeIdentityStale},
		{"from the future", mt, func(id *fw.DeviceIdentity) { id.CapturedAt = testNow.Add(5 * time.Minute) }, fw.CodeIdentityStale},
		{"cross project", mt, func(id *fw.DeviceIdentity) { id.Project = fw.ProjectMeshCore }, fw.CodeIdentityProject},
		{"no version", mt, func(id *fw.DeviceIdentity) { id.FirmwareVersion = " " }, fw.CodeIdentityMissing},
		{"no hardware model", mt, func(id *fw.DeviceIdentity) { id.HardwareModel = 0 }, fw.CodeIdentityMissing},
		{"other hardware", mt, func(id *fw.DeviceIdentity) { id.HardwareModel = 110 }, fw.CodeIdentityHardware},
		{"no environment", mt, func(id *fw.DeviceIdentity) { id.PlatformIOEnv = "" }, fw.CodeIdentityMissing},
		{"other environment", mt, func(id *fw.DeviceIdentity) { id.PlatformIOEnv = "heltec-v3-tft" }, fw.CodeIdentityEnvironment},
		{"meshcore no model", mc, func(id *fw.DeviceIdentity) { id.Model = "" }, fw.CodeIdentityMissing},
		{"meshcore other model", mc, func(id *fw.DeviceIdentity) { id.Model = "Heltec V4" }, fw.CodeIdentityModel},
	}
	for _, tc := range cases {
		req := planRequest(t, tc.r, fw.KindUpdate)
		tc.edit(&req.Identity)
		_, err := fw.NewPlan(req)
		if fw.RefusalCode(err) != tc.code {
			t.Errorf("%s: got %v, want %s", tc.name, err, tc.code)
		}
	}
	// A NUL-padded MeshCore model, as RESP_CODE_DEVICE_INFO carries it, matches.
	req := planRequest(t, mc, fw.KindUpdate)
	req.Identity.Model = "Heltec V3\x00\x00"
	if _, err := fw.NewPlan(req); err != nil {
		t.Fatal(err)
	}
}

func TestUpdatePlanTouchesOnlyTheApplicationPartition(t *testing.T) {
	for _, chip := range []string{fw.ChipESP32S3, fw.ChipESP32} {
		r := espRelease(chip, fw.ProjectMeshtastic)
		p := mustPlan(t, planRequest(t, r, fw.KindUpdate))
		if p.Kind != fw.KindUpdate || p.Destructive || len(p.Writes) != 1 {
			t.Fatalf("%s: %+v", chip, p)
		}
		w := p.Writes[0]
		app := r.m.Target.Partitions[2]
		if w.Role != fw.RoleApp || w.Offset != app.Offset || uint64(w.Offset)+uint64(w.Size) > uint64(app.Offset)+uint64(app.Size) {
			t.Fatalf("%s: update write %+v outside %+v", chip, w, app)
		}
		if p.Expect.AppPartition != "app0" || p.TotalBytes != w.Size || !strings.HasPrefix(p.DataLoss, "None expected") {
			t.Fatalf("%s: %+v", chip, p)
		}
		for _, name := range []string{"nvs", "otadata", "app1", "spiffs", "coredump"} {
			if !strings.Contains(strings.Join(p.Preserves, "|"), `"`+name+`"`) {
				t.Fatalf("%s: preserves list misses %s: %v", chip, name, p.Preserves)
			}
		}
	}
}

func TestFullInstallPlanIsDestructiveAndExplicit(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	p := mustPlan(t, planRequest(t, r, fw.KindFullInstall))
	if !p.Destructive || len(p.Writes) != 3 || p.Writes[0].Role != fw.RoleFactory || p.Writes[0].Offset != 0 {
		t.Fatalf("%+v", p.Writes)
	}
	if !strings.HasPrefix(p.DataLoss, "DESTRUCTIVE") || !strings.Contains(p.DataLoss, "nvs") || !strings.Contains(p.DataLoss, "spiffs") ||
		!strings.Contains(p.DataLoss, "keys") || !strings.Contains(p.DataLoss, "not a factory reset") {
		t.Fatalf("data-loss statement: %q", p.DataLoss)
	}
	if !strings.Contains(strings.Join(p.Preserves, "|"), "coredump") {
		t.Fatalf("unwritten partitions must be listed: %v", p.Preserves)
	}
}

func TestPlanImageChecks(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	// An ESP32 image in an ESP32-S3 release.
	wrongChip := firmwaresim.ESPImage(0, 3, []byte("app"), true)
	r2 := withFile(r, fw.RoleApp, wrongChip)
	_, err := fw.NewPlan(planRequest(t, r2, fw.KindUpdate))
	wantCode(t, err, fw.CodeImageChip)
	// A 16 MB header on an 8 MB target.
	r3 := withFile(r, fw.RoleApp, firmwaresim.ESPImage(9, 4, []byte("app"), true))
	_, err = fw.NewPlan(planRequest(t, r3, fw.KindUpdate))
	wantCode(t, err, fw.CodeImageFlashSize)
	// Not an image at all.
	r4 := withFile(r, fw.RoleApp, []byte("this is not an ESP image, just text padding......"))
	_, err = fw.NewPlan(planRequest(t, r4, fw.KindUpdate))
	wantCode(t, err, fw.CodeImageInvalid)
	// A factory image whose partition table differs from the manifest.
	parts := firmwaresim.Heltec8MB()
	parts[4].Size = 0x170000
	app := r.files["firmware-heltec-v3-2.7.26.54e0d8d.bin"]
	bad := firmwaresim.FactoryImage(0, firmwaresim.ESPImage(9, 3, []byte("boot"), false), parts, 0x10000, app)
	r5 := withFile(r, fw.RoleFactory, bad)
	_, err = fw.NewPlan(planRequest(t, r5, fw.KindFullInstall))
	wantCode(t, err, fw.CodePartitionTable)
	// An ESP32 factory image with the bootloader at 0 instead of 0x1000.
	e := espRelease(fw.ChipESP32, fw.ProjectMeshtastic)
	misplaced := firmwaresim.FactoryImage(0, firmwaresim.ESPImage(0, 3, []byte("boot"), false), firmwaresim.Heltec8MB(), 0x10000, e.files["firmware-heltec-v3-2.7.26.54e0d8d.bin"])
	_, err = fw.NewPlan(planRequest(t, withFile(e, fw.RoleFactory, misplaced), fw.KindFullInstall))
	wantCode(t, err, fw.CodeImageInvalid)
}

// withFile replaces the artifact for role and updates the manifest entry.
func withFile(r release, role string, data []byte) release {
	m := *r.m
	m.Files = append([]fw.File(nil), r.m.Files...)
	files := map[string][]byte{}
	for k, v := range r.files {
		files[k] = v
	}
	for i, f := range m.Files {
		if f.Role == role {
			m.Files[i].Size = int64(len(data))
			m.Files[i].SHA256 = firmwaresim.SHA256(data)
			files[f.Name] = data
		}
	}
	return release{m: &m, files: files}
}

func TestPlanPortAndResetRules(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	req := planRequest(t, r, fw.KindUpdate)
	p := mustPlan(t, req)
	if p.Reset != fw.ResetAuto || p.ResetSequence != "classic-dtr-rts" || p.Baud != 115200 {
		t.Fatalf("%+v", p)
	}
	req.Port.USBVID, req.Port.USBPID = "303a", "1001"
	if p := mustPlan(t, req); p.ResetSequence != "usb-serial-jtag" {
		t.Fatalf("USB-Serial-JTAG port: %s", p.ResetSequence)
	}
	e := planRequest(t, espRelease(fw.ChipESP32, fw.ProjectMeshtastic), fw.KindUpdate)
	e.Port.USBVID, e.Port.USBPID = "303A", "1001"
	_, err := fw.NewPlan(e)
	wantCode(t, err, fw.CodeChipMismatch)
	req.Port.USBVID, req.Port.USBPID = "10C4", "EA64"
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodeResetUnsupported)
	req.Reset = fw.ResetManual
	if p := mustPlan(t, req); p.ResetSequence != "manual" {
		t.Fatal(p.ResetSequence)
	}
	req.Reset = "magic"
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodePortInvalid)
	req.Reset, req.Baud = fw.ResetManual, 9600
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodePortInvalid)
	req.Baud, req.Port = 0, fw.PortInfo{}
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodePortInvalid)
	req.Port = fw.PortInfo{Address: "COM7"}
	req.Kind = "erase"
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodePlanKindUnsupported)
	req.Kind, req.Authentication = fw.KindUpdate, fw.Authentication{}
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodeSignatureInvalid)
}

func TestUF2PlanRules(t *testing.T) {
	r := uf2Release(fw.ChipNRF52840)
	p := mustPlan(t, planRequest(t, r, ""))
	if p.Method != fw.MethodUF2 || p.Kind != fw.KindUpdate || p.Expect.UF2 == nil || len(p.Writes) != 1 {
		t.Fatalf("%+v", p)
	}
	if !strings.Contains(strings.Join(p.NotVerified, "|"), "acceptance") {
		t.Fatalf("UF2 plan must state the copy is not verified by the device: %v", p.NotVerified)
	}
	_, err := fw.NewPlan(planRequest(t, r, fw.KindFullInstall))
	wantCode(t, err, fw.CodePlanKindUnsupported)
	outside := firmwaresim.UF2(fw.FamilyNRF52840, 0xF4000, []byte("bootloader overwrite attempt"))
	_, err = fw.NewPlan(planRequest(t, withFile(r, fw.RoleUF2App, outside), ""))
	wantCode(t, err, fw.CodeRegionOutsideApp)
	below := firmwaresim.UF2(fw.FamilyNRF52840, 0x1000, []byte("softdevice overwrite attempt"))
	_, err = fw.NewPlan(planRequest(t, withFile(r, fw.RoleUF2App, below), ""))
	wantCode(t, err, fw.CodeRegionOutsideApp)
	rp := firmwaresim.UF2(fw.FamilyRP2040, 0x26000, []byte("wrong family"))
	_, err = fw.NewPlan(planRequest(t, withFile(r, fw.RoleUF2App, rp), ""))
	wantCode(t, err, fw.CodeUF2Family)
	req := planRequest(t, r, "")
	req.Baud = 115200
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodePortInvalid)
	req = planRequest(t, r, "")
	req.Port = fw.PortInfo{Address: "COM3"}
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodePortInvalid)
}

func TestPlanDigestIsDeterministicAndBinding(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	a := mustPlan(t, planRequest(t, r, fw.KindUpdate))
	b := mustPlan(t, planRequest(t, r, fw.KindUpdate))
	if a.Digest() != b.Digest() || !strings.HasPrefix(a.Digest(), "sha256:") || len(a.Digest()) != 71 {
		t.Fatalf("%s vs %s", a.Digest(), b.Digest())
	}
	changes := map[string]func(*fw.Plan){
		"port":     func(p *fw.Plan) { p.Port.Address = "COM8" },
		"kind":     func(p *fw.Plan) { p.Kind = fw.KindFullInstall },
		"baud":     func(p *fw.Plan) { p.Baud = 921600 },
		"offset":   func(p *fw.Plan) { p.Writes[0].Offset = 0x340000 },
		"sha":      func(p *fw.Plan) { p.Writes[0].SHA256 = strings.Repeat("0", 64) },
		"identity": func(p *fw.Plan) { p.Identity.CapturedAt = p.Identity.CapturedAt.Add(time.Second) },
	}
	for name, f := range changes {
		c := mustPlan(t, planRequest(t, r, fw.KindUpdate))
		f(&c)
		if c.Digest() == a.Digest() {
			t.Errorf("%s does not change the digest", name)
		}
	}
	// The plan JSON carries no local folder paths: artifact names only.
	js, _ := json.Marshal(a)
	if strings.Contains(string(js), `\\Users`) || strings.Contains(string(js), "/home/") {
		t.Fatalf("plan JSON leaks a local path: %s", js)
	}
}

func TestPlanRoleAndLayoutRefusals(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	only := func(role string) release {
		m := *r.m
		m.Files = nil
		files := map[string][]byte{}
		for _, f := range r.m.Files {
			if f.Role == role {
				m.Files = append(m.Files, f)
				files[f.Name] = r.files[f.Name]
			}
		}
		return release{m: &m, files: files}
	}
	_, err := fw.NewPlan(planRequest(t, only(fw.RoleFactory), fw.KindUpdate))
	wantCode(t, err, fw.CodeArtifactRoleMissing)
	_, err = fw.NewPlan(planRequest(t, only(fw.RoleApp), fw.KindFullInstall))
	wantCode(t, err, fw.CodeArtifactRoleMissing)
	tiny := withFile(only(fw.RoleFactory), fw.RoleFactory, firmwaresim.ESPImage(9, 3, []byte("too small to hold a table"), false))
	_, err = fw.NewPlan(planRequest(t, tiny, fw.KindFullInstall))
	wantCode(t, err, fw.CodeImageLayout)
	req := planRequest(t, r, fw.KindUpdate)
	req.Artifacts = nil
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodeArtifactSetIncomplete)
	req = planRequest(t, r, fw.KindUpdate)
	req.Manifest = nil
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodeManifestInvalid)
	// Artifacts loaded for another manifest do not satisfy this one.
	req = planRequest(t, r, fw.KindUpdate)
	req.Artifacts = withFile(r, fw.RoleApp, firmwaresim.ESPImage(9, 3, []byte("other"), true)).artifacts(t)
	_, err = fw.NewPlan(req)
	wantCode(t, err, fw.CodeArtifactMismatch)
}
