package application

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/storage"
	"github.com/rbenzing/meshbridge/internal/transport"
	"github.com/rbenzing/meshbridge/internal/vault"
)

func fileDigest(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

// Cross-version check: an installation made before the audit store existed
// (chat, profiles and observations only) opens unchanged; the audit store
// and its key are created on first open. A newer audit schema fails closed.
func TestAuditStoreCrossVersion(t *testing.T) {
	d := t.TempDir()
	hp, pp := filepath.Join(d, "messages.json"), filepath.Join(d, "profiles.json")
	a, err := Open(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.profiles.Save(radios.Profile{Name: "kept", Spec: transport.Spec{Kind: "simulator", Protocol: "meshtastic"}}); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	ap := auditPath(hp)
	// Make it an installation of the previous version: no audit files.
	for _, f := range []string{ap, ap + ".key"} {
		if err = os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	keys, _ := KeyFiles(hp, pp)
	before := map[string][32]byte{}
	for _, k := range keys {
		if k.Purpose != "audit" {
			before[k.Path] = fileDigest(t, k.Path)
		}
	}
	if a, err = Open(hp, pp); err != nil {
		t.Fatal("previous installation refused:", err)
	}
	if len(a.profiles.List()) != 1 {
		t.Fatal("existing profiles lost")
	}
	if r, err := a.audit.Verify(); err != nil || !r.OK || r.Entries != 0 {
		t.Fatal(r, err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	for path, sum := range before {
		if fileDigest(t, path) != sum {
			t.Fatal("existing key file changed:", path)
		}
	}
	if _, err = os.Stat(ap + ".key"); err != nil {
		t.Fatal("audit key not created:", err)
	}
	// A database written by a newer MeshBridge is refused, not misread, and
	// the application does not start without its receipts.
	db, err := storage.OpenDatabase(ap)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Transaction(func(tx *storage.Tx) error {
		return tx.Exec(`UPDATE audit_schema SET version=?`, int64(audit.SchemaVersion+1))
	}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = Open(hp, pp); err == nil || !strings.Contains(err.Error(), "newer MeshBridge") {
		t.Fatal("newer audit schema accepted:", err)
	}
	// The refused open released every store: the previous stores reopen.
	h, err := chat.OpenSQLite(hp)
	if err != nil {
		t.Fatal("history left locked:", err)
	}
	h.Close()
}

// Export the audit key, lose it, restore it, and read the receipts.
func TestAuditKeyRecoveryRoundTrip(t *testing.T) {
	d := t.TempDir()
	hp, pp := filepath.Join(d, "messages.json"), filepath.Join(d, "profiles.json")
	a, err := Open(hp, pp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.audit.SetRetention(audit.Retention{ReceiptDays: 30, MaxReceipts: 1000, DeviceDays: 30}); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	key, err := KeyFileFor("audit", hp, pp)
	if err != nil || key != auditPath(hp)+".key" {
		t.Fatal(key, err)
	}
	bundle := filepath.Join(t.TempDir(), "audit.mbkey")
	pass := []byte("correct horse battery staple 42")
	if err = vault.ExportRecovery(key, bundle, "audit", pass); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(hp, pp); err == nil {
		t.Fatal("opened without the audit key")
	}
	if _, e := os.Stat(key); !os.IsNotExist(e) {
		t.Fatal("a replacement key was created for an existing audit database")
	}
	if err = vault.RestoreRecovery(key, bundle, "observations", pass); err == nil {
		t.Fatal("bundle restored under the wrong purpose")
	}
	if err = vault.RestoreRecovery(key, bundle, "audit", pass); err != nil {
		t.Fatal(err)
	}
	if a, err = Open(hp, pp); err != nil {
		t.Fatal("restored key rejected:", err)
	}
	defer a.Close()
	p, err := a.audit.List(audit.Query{})
	if err != nil || len(p.Receipts) != 1 || p.Receipts[0].Operation != "audit.retention" {
		t.Fatal("receipts not readable after restore:", p, err)
	}
	if r, err := a.audit.Verify(); err != nil || !r.OK {
		t.Fatal(r, err)
	}
}

func TestAuditPathCollision(t *testing.T) {
	d := t.TempDir()
	if _, _, err := Paths(filepath.Join(d, "audit.sqlite3"), filepath.Join(d, "profiles.json")); err == nil {
		t.Fatal("history file colliding with the audit database accepted")
	}
}

// The desktop bridge exposes the administration routes; a write made
// through it produces a receipt listed through it.
func TestBridgeAdministrationRoutes(t *testing.T) {
	for _, path := range []string{"capabilities", "audit/receipts", "audit/verify", "audit/devices", "audit/firmware", "audit/retention"} {
		if routes[path] != "GET" {
			t.Fatal("GET route not bridged:", path)
		}
	}
	for _, path := range []string{"audit/export", "audit/retention/set", "audit/delete", "admin/plan", "admin/execute"} {
		if routes[path] != "POST" {
			t.Fatal("POST route not bridged:", path)
		}
	}
	h := meshtasticBridge(t, "bridge-admin-audit", true)
	var lora session.MeshtasticSection
	h.call("meshtastic/section?section=config.lora", nil, &lora)
	h.call("meshtastic/section/set", session.MeshtasticEdit{Local: lora.Local, Section: "config.lora", Revision: lora.Revision, Confirm: true,
		Expected: map[string]any{"hop_limit": 3}, Changes: map[string]any{"hop_limit": 4}}, nil)
	var page audit.Page
	h.call("audit/receipts?current=1", nil, &page)
	if len(page.Receipts) != 1 || page.Receipts[0].Outcome != audit.Verified || page.Receipts[0].AppVersion != Version || page.Receipts[0].Identity != "" {
		t.Fatalf("%+v", page)
	}
	var c radios.Capabilities
	h.call("capabilities", nil, &c)
	if c.Protocol != "meshtastic" || c.Radio != "default" {
		t.Fatalf("%+v", c)
	}
	var r audit.Retention
	h.call("audit/retention/set", audit.Retention{ReceiptDays: 60, MaxReceipts: 2000, DeviceDays: 60}, &r)
	h.call("audit/retention", nil, &r)
	if r.ReceiptDays != 60 {
		t.Fatal(r)
	}
	var rep audit.VerifyReport
	h.call("audit/verify", nil, &rep)
	if !rep.OK {
		t.Fatalf("%+v", rep)
	}
	var x audit.Export
	h.call("audit/export", audit.ExportRequest{Format: "csv"}, &x)
	if !strings.Contains(x.Content, "meshtastic.section.set") {
		t.Fatal(x.Content)
	}
	h.rejected("audit/delete", map[string]any{"all": true}, "confirmation")
	h.rejected("admin/plan", map[string]any{"operation": "meshtastic.none"}, "unknown operation")
}

// Desktop save dialogs know the audit exports and the sealed identity key.
func TestAdministrationExportKinds(t *testing.T) {
	for kind, want := range map[string]string{"audit-json": "*.json", "audit-csv": "*.csv", "meshcore-identity": "*.mbid"} {
		contents := "x"
		if kind == "meshcore-identity" {
			contents = "TUJDRkcwMDE="
		}
		if _, pattern, err := ExportFormat(kind, contents); err != nil || pattern != want {
			t.Fatal(kind, pattern, err)
		}
	}
	for _, bad := range []string{"", "not base64!", strings.Repeat("A", 5000)} {
		if _, _, err := ExportFormat("meshcore-identity", bad); err == nil {
			t.Fatalf("identity export %q accepted", bad)
		}
	}
}
