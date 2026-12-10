//go:build windows

package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// DPAPI blob header: dwVersion=1 followed by the CryptProtectData provider GUID
// {df9d8cd0-1501-11d1-8c7a-00c04fc297eb} in its little-endian wire layout.
var dpapiBlobHeader = []byte{
	0x01, 0x00, 0x00, 0x00,
	0xd0, 0x8c, 0x9d, 0xdf, 0x01, 0x15, 0xd1, 0x11, 0x8c, 0x7a, 0x00, 0xc0, 0x4f, 0xc2, 0x97, 0xeb,
}

func TestDPAPIKeyFileIsUserProtectedBlob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.key")
	key, err := LoadKey(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 32 {
		t.Fatalf("key length %d", len(key))
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(onDisk, dpapiBlobHeader) {
		t.Fatalf("key file is not a DPAPI blob: % x", onDisk[:min(len(onDisk), len(dpapiBlobHeader))])
	}
	if bytes.Contains(onDisk, key) {
		t.Fatal("raw key material is present in the key file")
	}
	again, err := LoadKey(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, key) {
		t.Fatal("reloaded key differs")
	}
	// Creating again must never overwrite an existing key.
	third, err := LoadKey(path, true)
	if err != nil || !bytes.Equal(third, key) {
		t.Fatalf("existing key replaced or unreadable: %v", err)
	}
}

func TestDPAPIRejectsMissingTamperedAndPlaintextKeys(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadKey(filepath.Join(dir, "missing.key"), false); err == nil {
		t.Fatal("missing key accepted")
	}

	path := filepath.Join(dir, "store.key")
	if _, err := LoadKey(path, true); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{len(dpapiBlobHeader) + 4, len(blob) / 2, len(blob) - 1} {
		tampered := append([]byte(nil), blob...)
		tampered[offset] ^= 0x01
		p := filepath.Join(dir, "tampered.key")
		if err := os.WriteFile(p, tampered, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadKey(p, false); err == nil {
			t.Fatalf("tampered DPAPI blob accepted (offset %d)", offset)
		}
	}

	truncated := filepath.Join(dir, "truncated.key")
	if err := os.WriteFile(truncated, blob[:len(blob)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKey(truncated, false); err == nil {
		t.Fatal("truncated DPAPI blob accepted")
	}

	plaintext := filepath.Join(dir, "plaintext.key")
	if err := os.WriteFile(plaintext, bytes.Repeat([]byte{0x42}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKey(plaintext, false); err == nil {
		t.Fatal("unprotected plaintext key file accepted")
	}

	if err := os.WriteFile(filepath.Join(dir, "empty.key"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKey(filepath.Join(dir, "empty.key"), false); err == nil {
		t.Fatal("empty key file accepted")
	}
}

// Operator-run cross-account check (see docs/evidence/0.6.21-windows-storage).
// Step 1, as the owning account: MESHBRIDGE_DPAPI_CREATE_KEY=<path> creates and
// reloads a key. Step 2, as a different Windows account that can read the file:
// MESHBRIDGE_DPAPI_FOREIGN_KEY=<path> must fail inside CryptUnprotectData.
func TestDPAPICreateKeyForAccountCheck(t *testing.T) {
	path := os.Getenv("MESHBRIDGE_DPAPI_CREATE_KEY")
	if path == "" {
		t.Skip("set MESHBRIDGE_DPAPI_CREATE_KEY to create a key for the cross-account check")
	}
	key, err := LoadKey(path, true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadKey(path, false)
	if err != nil || !bytes.Equal(key, again) {
		t.Fatalf("owning account cannot reload its key: %v", err)
	}
	t.Log("owning account created and reloaded the DPAPI-protected key")
}

func TestDPAPIForeignAccountKeyRejected(t *testing.T) {
	path := os.Getenv("MESHBRIDGE_DPAPI_FOREIGN_KEY")
	if path == "" {
		t.Skip("set MESHBRIDGE_DPAPI_FOREIGN_KEY to a key protected by a different Windows account")
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err) // must be readable so any rejection comes from DPAPI, not file ACLs
	}
	if !bytes.HasPrefix(blob, dpapiBlobHeader) {
		t.Fatal("not a DPAPI blob")
	}
	if _, err = LoadKey(path, false); err == nil {
		t.Fatal("key protected by another Windows account was unwrapped")
	} else if !strings.Contains(err.Error(), "CryptUnprotectData") {
		t.Fatalf("rejected for an unexpected reason: %v", err)
	} else {
		t.Logf("foreign account rejected: %v", err)
	}
}
