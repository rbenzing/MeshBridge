package vault

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryPBKDF2Vector(t *testing.T) {
	// PBKDF2-HMAC-SHA256 known-answer vector: password/salt, 2 rounds.
	want, _ := hex.DecodeString("ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43")
	if !bytes.Equal(deriveRecovery([]byte("password"), []byte("salt"), 2), want) {
		t.Fatal("KDF mismatch")
	}
}
func TestRecoveryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "original.key")
	backup := filepath.Join(dir, "backup.mbkey")
	restore := filepath.Join(dir, "restored.key")
	pass := []byte("test-long-passphrase-9032")
	key, e := LoadKey(path, true)
	if e != nil {
		t.Fatal(e)
	}
	defer clear(key)
	if e = ExportRecovery(path, backup, "chat", pass); e != nil {
		t.Fatal(e)
	}
	if e = ExportRecovery(path, backup, "chat", pass); e == nil {
		t.Fatal("overwrote bundle")
	}
	if e = RestoreRecovery(restore, backup, "profiles", pass); e == nil {
		t.Fatal("wrong purpose accepted")
	}
	if e = RestoreRecovery(restore, backup, "chat", []byte("wrong-long-passphrase")); e == nil {
		t.Fatal("wrong password accepted")
	}
	if _, e = os.Stat(restore); !os.IsNotExist(e) {
		t.Fatal("failed recovery created key")
	}
	if e = RestoreRecovery(restore, backup, "chat", pass); e != nil {
		t.Fatal(e)
	}
	got, e := LoadKey(restore, false)
	if e != nil || !bytes.Equal(got, key) {
		t.Fatal("restored key mismatch", e)
	}
	clear(got)
	if e = RestoreRecovery(restore, backup, "chat", pass); e == nil {
		t.Fatal("existing key overwritten")
	}
	b, e := os.ReadFile(backup)
	if e != nil {
		t.Fatal(e)
	}
	b[len(b)-1] ^= 1
	if e = os.WriteFile(backup, b, 0600); e != nil {
		t.Fatal(e)
	}
	if e = RestoreRecovery(filepath.Join(dir, "tampered.key"), backup, "chat", pass); e == nil {
		t.Fatal("tampered backup accepted")
	}
}
