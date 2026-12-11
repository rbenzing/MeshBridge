package meshcore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	matrixDoc   = "../../../docs/MESHCORE-COMMANDS.md"
	matrixBegin = "<!-- BEGIN GENERATED: internal/protocol/meshcore/matrix.go; regenerate with MESHBRIDGE_UPDATE_DOCS=1 go test ./internal/protocol/meshcore -run TestCommandMatrixDoc -->\n"
	matrixEnd   = "<!-- END GENERATED -->"
)

// TestCommandMatrixDoc fails when docs/MESHCORE-COMMANDS.md and matrix.go
// disagree. MESHBRIDGE_UPDATE_DOCS=1 rewrites the generated section.
func TestCommandMatrixDoc(t *testing.T) {
	path := filepath.FromSlash(matrixDoc)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(raw), "\r\n", "\n")
	i, j := strings.Index(doc, matrixBegin), strings.Index(doc, matrixEnd)
	if i < 0 || j < i {
		t.Fatal("generated matrix markers missing from docs/MESHCORE-COMMANDS.md")
	}
	want := RenderCodeMatrix()
	if got := doc[i+len(matrixBegin) : j]; got != want {
		if os.Getenv("MESHBRIDGE_UPDATE_DOCS") == "1" {
			if err = os.WriteFile(path, []byte(doc[:i+len(matrixBegin)]+want+doc[j:]), 0o644); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatal("docs/MESHCORE-COMMANDS.md command matrix is out of date; run MESHBRIDGE_UPDATE_DOCS=1 go test ./internal/protocol/meshcore -run TestCommandMatrixDoc")
	}
}

func TestCommandMatrixShape(t *testing.T) {
	count := map[CodeKind]int{}
	seen := map[CodeKind]map[byte]bool{}
	last := map[CodeKind]int{}
	for _, e := range codeMatrix {
		count[e.Kind]++
		if seen[e.Kind] == nil {
			seen[e.Kind], last[e.Kind] = map[byte]bool{}, -1
		}
		if seen[e.Kind][e.Code] || int(e.Code) <= last[e.Kind] {
			t.Fatalf("%s %d duplicated or out of order", e.Kind, e.Code)
		}
		seen[e.Kind][e.Code], last[e.Kind] = true, int(e.Code)
		if e.Name == "" || e.Source == "" || e.Since < 2 || e.Since > pinnedVersion {
			t.Fatalf("incomplete row %+v", e)
		}
		switch e.Kind {
		case KindCommand:
			if !strings.HasPrefix(e.Name, "CMD_") || e.Risk == "" || e.Status == CodeIgnored {
				t.Fatalf("command row %+v", e)
			}
			if e.Status == CodeImplemented && (e.Enabled < max(e.Since, minVersion) || e.Enabled > pinnedVersion) {
				t.Fatalf("command %d enabled below its first release or the decoder floor", e.Code)
			}
			if e.Status == CodeExcluded && (e.Enabled != 0 || !strings.HasPrefix(e.Notes, "Permanent exclusion")) {
				t.Fatalf("excluded command %d needs a recorded rationale and no enabled version", e.Code)
			}
		default:
			if e.Risk != "" || e.Enabled != 0 {
				t.Fatalf("risk or enabled version on %s %d", e.Kind, e.Code)
			}
		}
	}
	// Every code defined in examples/companion_radio at the pin
	// (docs/evidence/0.8-meshcore-admin/version-archaeology.txt).
	if count[KindCommand] != 59 || count[KindResponse] != 30 || count[KindPush] != 17 {
		t.Fatalf("matrix covers %v; the pin defines 59 commands, 30 responses and 17 pushes", count)
	}
	// The 0.8 review decided every previously excluded command: these stay
	// excluded permanently; 19, 23, 24, 37 and 51 are implemented.
	for _, code := range []byte{18, 25, 33, 34, 35, 50, 52, 54, 55, 57, 62, 63, 64, 65, 66} {
		if e := commandIndex[code]; e.Status != CodeExcluded {
			t.Fatalf("command %d should be a recorded permanent exclusion", code)
		}
	}
	for _, code := range []byte{cmdReboot, cmdExportPrivateKey, cmdImportPrivateKey, cmdSetDevicePIN, cmdFactoryReset} {
		if e := commandIndex[code]; e.Status != CodeImplemented {
			t.Fatalf("command %d should be implemented", code)
		}
	}
}

// The write guard and the capability gates both follow the matrix.
func TestCommandMatrixGates(t *testing.T) {
	for code := 0; code < 256; code++ {
		e, ok := commandIndex[byte(code)]
		for v := byte(0); v <= pinnedVersion+2; v++ {
			err := commandAllowed(byte(code), v)
			want := ok && e.Status == CodeImplemented && (v == 0 || v >= e.Enabled)
			if (err == nil) != want {
				t.Fatalf("command %d at v%d: %v", code, v, err)
			}
		}
	}
	gates := []struct {
		name  string
		get   func(Capabilities) bool
		codes []byte
	}{
		{"advert", func(c Capabilities) bool { return c.Advert }, []byte{cmdSendSelfAdvert}},
		{"tuning", func(c Capabilities) bool { return c.Tuning }, []byte{cmdSetTuningParams, cmdGetTuningParams}},
		{"customVars", func(c Capabilities) bool { return c.CustomVars }, []byte{cmdGetCustomVars, cmdSetCustomVar}},
		{"advertPath", func(c Capabilities) bool { return c.AdvertPath }, []byte{cmdGetAdvertPath}},
		{"stats", func(c Capabilities) bool { return c.Stats }, []byte{cmdGetStats}},
		{"autoAdd", func(c Capabilities) bool { return c.AutoAdd }, []byte{cmdSetAutoAddConfig, cmdGetAutoAddConfig}},
		{"repeatFreqs", func(c Capabilities) bool { return c.RepeatFreqs }, []byte{cmdGetAllowedRepeatFq}},
		{"pathHashMode", func(c Capabilities) bool { return c.PathHashMode }, []byte{cmdSetPathHashMode}},
		{"telemetry", func(c Capabilities) bool { return c.RemoteTelemetry && c.SelfTelemetry }, []byte{cmdSendTelemetryReq}},
		{"reboot", func(c Capabilities) bool { return c.Reboot }, []byte{cmdReboot}},
		{"factoryReset", func(c Capabilities) bool { return c.FactoryReset }, []byte{cmdFactoryReset}},
		{"identityExport", func(c Capabilities) bool { return c.IdentityExport }, []byte{cmdExportPrivateKey}},
		{"identityImport", func(c Capabilities) bool { return c.IdentityImport }, []byte{cmdImportPrivateKey}},
		{"devicePin", func(c Capabilities) bool { return c.DevicePIN }, []byte{cmdSetDevicePIN}},
	}
	for v := byte(0); v <= pinnedVersion+2; v++ {
		caps := CapabilitiesFor(v)
		for _, g := range gates {
			want := knownVersion(v)
			for _, code := range g.codes {
				want = want && v >= commandIndex[code].Enabled
			}
			if g.get(caps) != want {
				t.Fatalf("v%d %s gate %t", v, g.name, g.get(caps))
			}
		}
	}
	// Firmware above the pin gets no administration capability.
	if c := CapabilitiesFor(pinnedVersion + 1); c.Reboot || c.FactoryReset || c.IdentityExport || c.IdentityImport || c.DevicePIN || c.RemoteCLI {
		t.Fatal("capability enabled above the pinned version")
	}
	// Declared operation risk classes match the matrix for local commands.
	for _, op := range AdminOperations() {
		if e := commandIndex[op.Command]; op.Command != 2 && e.Risk != op.Risk {
			t.Fatalf("%s risk %s, matrix %s", op.Name, op.Risk, e.Risk)
		}
		if len(op.Requires) == 0 || op.Requires[0] != "identity" {
			t.Fatalf("%s must re-verify identity", op.Name)
		}
	}
}
