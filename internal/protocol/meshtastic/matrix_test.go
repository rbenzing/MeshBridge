package meshtastic

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
)

const matrixHeader = `# Meshtastic configuration matrix

Generated from the pinned schema (meshtastic/protobufs v2.7.26, commit
da60cee584c6dc1efbb4a3809b98666505179b85) and the MeshBridge policy in
` + "`internal/protocol/meshtastic/settings_rules.go`" + ` by
` + "`MESHBRIDGE_UPDATE_DOCS=1 go test ./internal/protocol/meshtastic -run TestConfigMatrixDoc`" + `.
Do not edit by hand; the test fails when this file and the code disagree, and
when a schema field has no policy.

Scope: protocol layer only. Session, UI and backup integration is a separate
ticket. Firmware behaviour notes refer to firmware v2.7.26
(` + "`src/modules/AdminModule.cpp`" + `); none of this has been validated on a physical
radio yet.

## Legend

- **Readable**: ` + "`yes`" + ` — decoded and returned by ` + "`DecodeSection`" + `; ` + "`redacted`" + ` — secret,
  returned only as ` + "`set: true/false`" + ` unless ` + "`ViewOptions.IncludeSecrets`" + ` (backup opt-in).
- **MeshBridge**: ` + "`editable`" + ` — ` + "`EditSection`" + ` accepts validated changes;
  ` + "`read-only`" + ` — reported but never changed (firmware-managed, deprecated or
  informational); ` + "`unsupported`" + ` — reported but edits are refused because they
  cannot be validated safely (reason in Notes).
- **Secret**: editing requires ` + "`EditOptions.AllowSecrets`" + ` (explicit operator opt-in).
- **Bounds**: integers must also fit the field type; enums accept only values
  defined in the pinned schema and not marked deprecated. String limits are
  UTF-8 bytes without NUL ("nanopb" = firmware buffer size from the vendored
  ` + "`.options`" + ` files, which include the NUL terminator).
- Every edit preserves unedited fields and unknown fields (newer firmware) at
  every nesting level; payloads with ambiguous encodings (duplicate fields,
  several oneof members, wrong wire types, out-of-range varints) are rejected.

## Write protocol (session layer, internal/session/meshtastic_settings.go)

1. Fresh read of the section (` + "`ReadSectionRequest`" + `); the correlated reply
   (` + "`Update.AdminDisplay`" + `, matched on request id, radio and section) carries the
   payload and an 8-byte session passkey (firmware renews it after 150 s and
   rejects it after 300 s). Revision, local node number and the expected values
   of every changed non-secret field must match this read.
2. The server plans the write from the live payload and the firmware table
   (` + "`mt.PlanWrite`" + `, "Firmware" column below); clients can preview it with
   ` + "`POST /api/meshtastic/section/plan`" + ` but never supply it.
   - **direct**: the section never reboots, or none of its reboot fields
     changes. ` + "`WriteSectionRequest`" + ` → routing ACK → immediate readback in the
     same session. No reboot, no reboot confirmation.
   - **transaction**: the set would reboot anyway. ` + "`BeginEditRequest`" + ` → set →
     ` + "`CommitEditRequest`" + `, each acknowledged; commit always reboots in firmware
     v2.7.26 (` + "`mt.CommitCitation`" + `, DEFAULT_REBOOT_SECONDS = 7 s), so the write
     needs ` + "`confirmReboot`" + ` and automatic reconnect, and it is verified only after
     the reconnect, a higher reboot count and a matching read. Otherwise the
     result is "written, unverified"; nothing is retried.
3. LoRa and channel writes refresh (direct) or invalidate (transaction) the
   network proof at once.
4. mqtt and serial module sets turn Bluetooth off even inside a transaction
   (AdminModule.cpp:934, 947), so they are refused over Bluetooth links.
5. Only commit_edit_settings or a restart closes a firmware edit transaction
   (AdminModule.cpp:330-339; no other writer of hasOpenEditTransaction). If a
   set after begin is rejected, MeshBridge closes the transaction with the
   (already confirmed) commit, which restarts the radio without changes; if
   begin or set goes unanswered, writes to that radio are blocked until it
   reports a restart.

Locally connected clients (from = 0) are not passkey-checked by firmware
v2.7.26; MeshBridge always echoes the passkey, which remote admin requires.
`

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}

func renderConfigMatrix() string {
	var b strings.Builder
	b.WriteString(matrixHeader)
	type count struct{ editable, readOnly, unsupported, secret int }
	var rows []string
	var total count
	summary := []string{"| Section | Section status | Editable | Read-only | Unsupported | Secret | Firmware v2.7.26 reboot after a set without transaction (AdminModule.cpp) |", "|---|---|---|---|---|---|---|"}
	for _, s := range sectionsOrder {
		if s.kind == kindChannel && s.index != 0 {
			continue // eight identical slots, rendered once
		}
		id := s.id
		if s.kind == kindChannel {
			id = "channel.N (N = 0–7)"
		}
		var c count
		var table []string
		walkLeaves(s.message(), "", func(path string, chain []protoreflect.FieldDescriptor) {
			r := s.rule(path)
			readable, secret := "yes", ""
			if r.secret {
				readable, secret = "redacted", "yes"
				c.secret++
			}
			switch r.access {
			case AccessEditable:
				c.editable++
			case AccessReadOnly:
				c.readOnly++
			default:
				c.unsupported++
			}
			fd := chain[len(chain)-1]
			bounds := r.bounds()
			if fd.Kind() == protoreflect.EnumKind && r.access == AccessEditable {
				var names []string
				for i := 0; i < fd.Enum().Values().Len(); i++ {
					if v := fd.Enum().Values().Get(i); !deprecated(v.Options()) && r.allowsEnum(v.Number()) {
						names = append(names, string(v.Name()))
					}
				}
				bounds = strings.Join(names, ", ")
			}
			table = append(table, fmt.Sprintf("| `%s` | %d | %s | %s | %s | %s | %s | %s |", path, fd.Number(), typeName(fd), readable, r.access, secret, cell(bounds), cell(r.note)))
		})
		total.editable += c.editable
		total.readOnly += c.readOnly
		total.unsupported += c.unsupported
		total.secret += c.secret
		reboot := "n/a"
		if fe, err := FirmwareEffectOf(s.id); err == nil {
			reboot = fe.RebootWithoutTransaction
			if fe.RebootFields != nil {
				reboot += " (" + strings.Join(fe.RebootFields, ", ") + ")"
			}
			if fe.BluetoothDropOnSet {
				reboot += "; Bluetooth off on set"
			}
			reboot += "; " + fe.Citation
		}
		summary = append(summary, fmt.Sprintf("| [%s](#%s) | %s | %d | %d | %d | %d | %s |", id, anchor(id), s.access, c.editable, c.readOnly, c.unsupported, c.secret, reboot))
		rows = append(rows, fmt.Sprintf("\n## %s\n", id))
		msg := s.message()
		switch s.kind {
		case kindConfig:
			rows = append(rows, fmt.Sprintf("`%s` (Config field %d; admin `get_config_request` %d).", msg.FullName(), s.member.Number(), s.request))
		case kindModule:
			rows = append(rows, fmt.Sprintf("`%s` (ModuleConfig field %d; admin `get_module_config_request` %d).", msg.FullName(), s.member.Number(), s.request))
		case kindChannel:
			rows = append(rows, "`meshtastic.Channel`; read with `get_channel_request = N + 1`, written with `set_channel`. Firmware demotes the previous primary when a channel is set to PRIMARY.")
		default:
			rows = append(rows, "`meshtastic.User`; read with `get_owner_request`, written with `set_owner`. Firmware applies non-empty names only.")
		}
		if s.access != AccessEditable {
			rows = append(rows, fmt.Sprintf("\n**Section %s:** %s\n", s.access, s.note))
		}
		if len(table) == 0 {
			rows = append(rows, "\nNo fields.")
			continue
		}
		rows = append(rows, "\n| Field | # | Type | Readable | MeshBridge | Secret | Bounds | Notes |", "|---|---|---|---|---|---|---|---|")
		rows = append(rows, table...)
	}
	fmt.Fprintf(&b, "\n## Summary\n\n%d sections (channel slots counted once), %d fields: %d editable, %d read-only, %d unsupported; %d secret.\n\n",
		len(summary)-2, total.editable+total.readOnly+total.unsupported, total.editable, total.readOnly, total.unsupported, total.secret)
	b.WriteString(strings.Join(summary, "\n"))
	b.WriteString("\n")
	b.WriteString(strings.Join(rows, "\n"))
	b.WriteString("\n")
	return b.String()
}

func anchor(id string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			out.WriteRune(r)
		case r == ' ':
			out.WriteRune('-')
		}
	}
	return out.String()
}

func TestConfigMatrixDoc(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "MESHTASTIC-CONFIG-MATRIX.md")
	want := []byte(renderConfigMatrix())
	if os.Getenv("MESHBRIDGE_UPDATE_DOCS") == "1" {
		if e := os.WriteFile(path, want, 0o644); e != nil {
			t.Fatal(e)
		}
	}
	got, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Fatalf("%s is out of date (%v); regenerate with MESHBRIDGE_UPDATE_DOCS=1", path, e)
	}
}
