package application

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
)

// developerReference matches text that belongs in code comments and docs, never
// in the UI: firmware source locations ("AdminModule.cpp:638"), C++ scoped
// identifiers ("Channels::ensureLicensedOperation") and repository doc paths.
var developerReference = regexp.MustCompile(`\b\w+\.(?:cpp|cc|c|h|hpp|ino|py|go|ts|js):\d|\w::\w|\bdocs/[\w.-]+\.md\b`)

// TestUserFacingTextHasNoDeveloperReferences serialises every static table the
// bridge sends to the UIs, as the UIs receive it, and requires that none of it
// carries a developer reference. Firmware citations stay in Go fields tagged
// json:"-" for the generated docs (docs/MESHTASTIC-CONFIG-MATRIX.md,
// docs/MESHCORE-COMMANDS.md).
func TestUserFacingTextHasNoDeveloperReferences(t *testing.T) {
	payloads := map[string]any{
		"meshtastic sections and field metadata": meshtastic.Sections(),
		"meshtastic regions":                     meshtastic.Regions(),
		"meshtastic maintenance operations":      meshtastic.Operations(),
		"meshtastic validated firmware":          meshtastic.ValidatedFirmware(),
		"meshcore remote settings":               meshcore.RemoteSettings(),
		"meshcore admin operations":              meshcore.AdminOperations(),
	}
	for _, version := range []string{"2.7.26.54e0d8d", "2.6.0", "2.8.0", "not-a-version"} {
		payloads["meshtastic firmware check "+version] = meshtastic.CheckFirmware(version)
	}
	sections := meshtastic.Sections()
	if len(sections) == 0 {
		t.Fatal("no Meshtastic sections: the check would be vacuous")
	}
	effects := 0
	for _, s := range sections {
		e, err := meshtastic.FirmwareEffectOf(s.ID)
		if err != nil {
			continue // read-only and unsupported sections have no write behaviour
		}
		effects++
		payloads["meshtastic firmware effect "+s.ID] = e
		for i, changed := range [][]string{nil, e.RebootFields} {
			if p, err := meshtastic.PlanChanges(s.ID, changed); err == nil {
				payloads[fmt.Sprintf("meshtastic write plan %s #%d", s.ID, i)] = p
			}
		}
	}
	if effects == 0 {
		t.Fatal("no Meshtastic firmware effects: the plan checks would be vacuous")
	}
	for name, v := range payloads {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m := developerReference.FindAllString(string(raw), 3); m != nil {
			t.Errorf("%s shows developer references to users: %q", name, m)
		}
	}
}

// TestDeveloperReferencePattern pins the pattern against the kinds of text it
// must catch and ordinary UI wording it must leave alone.
func TestDeveloperReferencePattern(t *testing.T) {
	for _, s := range []string{"set (AdminModule.cpp:638, 695-709)", "MeshRadio.h:56-79", "Channels::ensureLicensedOperation", "see docs/MESHTASTIC-ADMIN.md", "src/Mesh.cpp:42-65"} {
		if !developerReference.MatchString(s) {
			t.Errorf("not caught: %q", s)
		}
	}
	for _, s := range []string{"dBm; 0 = region maximum", "4/5–4/8", "stored now; applies when the node next restarts", "firmware v2.7.26", "COM14", "10:30"} {
		if developerReference.MatchString(s) {
			t.Errorf("false positive: %q", s)
		}
	}
}
