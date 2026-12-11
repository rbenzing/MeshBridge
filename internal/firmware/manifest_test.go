package firmware_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	fw "github.com/rbenzing/meshbridge/internal/firmware"
	"github.com/rbenzing/meshbridge/internal/firmware/firmwaresim"
)

func manifestJSON(t *testing.T, m *fw.Manifest) []byte {
	t.Helper()
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// mutate decodes doc into a generic map, applies f and re-encodes it.
func mutate(t *testing.T, doc []byte, f func(map[string]any)) []byte {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(doc, &v); err != nil {
		t.Fatal(err)
	}
	f(v)
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func obj(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			v = v.(map[string]any)[k]
		case int:
			v = v.([]any)[k]
		}
	}
	return v
}

func TestParseManifestAcceptsValid(t *testing.T) {
	for _, r := range []release{espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic), espRelease(fw.ChipESP32, fw.ProjectMeshCore), uf2Release(fw.ChipNRF52840), uf2Release(fw.ChipRP2040)} {
		m, err := fw.ParseManifest(bytes.NewReader(manifestJSON(t, r.m)))
		if err != nil {
			t.Fatalf("%s/%s: %v", r.m.Target.Chip, r.m.Project, err)
		}
		a, _ := m.Canonical()
		b, _ := r.m.Canonical()
		if !bytes.Equal(a, b) {
			t.Fatal("canonical form changed across a parse")
		}
	}
}

func TestParseManifestRejectsHostileInput(t *testing.T) {
	good := manifestJSON(t, espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic).m)
	uf2 := manifestJSON(t, uf2Release(fw.ChipNRF52840).m)
	set := func(doc []byte, val any, path ...any) []byte {
		return mutate(t, doc, func(v map[string]any) {
			parent := obj(v, path[:len(path)-1]...)
			switch k := path[len(path)-1].(type) {
			case string:
				parent.(map[string]any)[k] = val
			case int:
				parent.([]any)[k] = val
			}
		})
	}
	del := func(doc []byte, path ...any) []byte {
		return mutate(t, doc, func(v map[string]any) {
			delete(obj(v, path[:len(path)-1]...).(map[string]any), path[len(path)-1].(string))
		})
	}
	for _, doc := range [][]byte{good, uf2} {
		if _, err := fw.ParseManifest(bytes.NewReader(mutate(t, doc, func(map[string]any) {}))); err != nil {
			t.Fatalf("a no-op mutation must stay valid: %v", err)
		}
	}
	deep := strings.Repeat(`{"a":`, 40) + "1" + strings.Repeat("}", 40)
	cases := map[string][]byte{
		"empty":                nil,
		"not json":             []byte("format: x"),
		"trailing data":        append(append([]byte(nil), good...), []byte(" {}")...),
		"two values":           append(append([]byte(nil), good...), good...),
		"unknown field":        set(good, true, "extra"),
		"unknown nested":       set(good, "x", "target", "flashMode"),
		"duplicate key":        bytes.Replace(good, []byte(`"format"`), []byte(`"project": "meshtastic", "format"`), 1),
		"duplicate nested":     bytes.Replace(good, []byte(`"board"`), []byte(`"chip": "esp32", "board"`), 1),
		"deep nesting":         []byte(deep),
		"oversized":            append(append([]byte(nil), good[:len(good)-1]...), []byte(`,"pad":"`+strings.Repeat("x", fw.MaxManifestBytes)+`"}`)...),
		"invalid utf8":         append(append([]byte(nil), good[:20]...), 0xff, 0xfe),
		"wrong format":         set(good, "meshbridge.firmware-manifest/2", "format"),
		"unknown project":      set(good, "reticulum", "project"),
		"version spaces":       set(good, "2.7 beta", "version"),
		"board slash":          set(good, "../heltec", "target", "board"),
		"chip c3":              set(good, "esp32c3", "target", "chip"),
		"chip missing":         del(good, "target", "chip"),
		"string size":          set(good, "12", "files", 0, "size"),
		"negative size":        set(good, -1, "files", 0, "size"),
		"float offset":         set(good, 1.5, "files", 0, "offset"),
		"huge offset":          set(good, 1<<40, "files", 0, "offset"),
		"path traversal":       set(good, "../../evil.bin", "files", 0, "name"),
		"windows path":         set(good, `C:\fw.bin`, "files", 0, "name"),
		"subdir":               set(good, "a/b.bin", "files", 0, "name"),
		"uppercase sha":        set(good, strings.Repeat("A", 64), "files", 0, "sha256"),
		"short sha":            set(good, "abcd", "files", 0, "sha256"),
		"unknown role":         set(good, "bootloader", "files", 0, "role"),
		"duplicate role":       set(good, "app", "files", 1, "role"),
		"app off partition":    set(good, 0x20000, "files", 0, "offset"),
		"app too large":        set(good, 0x330001, "files", 0, "size"),
		"factory not at 0":     set(good, 0x1000, "files", 1, "offset"),
		"unaligned file":       set(good, 0x670800, "files", 3, "offset"),
		"overlapping parts":    set(good, 0x9000, "target", "partitions", 1, "offset"),
		"partition past end":   set(good, 0x800000, "target", "partitions", 5, "offset"),
		"partition kind":       set(good, "ota_99", "target", "partitions", 2, "subtype"),
		"flash not power2":     set(good, 6<<20, "target", "minFlashBytes"),
		"no partitions":        del(good, "target", "partitions"),
		"no identity hw":       del(good, "target", "identity", "hardwareModel"),
		"meshcore model on mt": set(good, "Heltec V3", "target", "identity", "model"),
		"http source":          set(good, "http://example.org/fw", "source", "url"),
		"source not url":       set(good, "javascript:alert(1)", "source", "url"),
		"empty release":        set(good, "", "source", "release"),
		"no files":             set(good, []any{}, "files"),
		"uf2 on esp":           set(good, map[string]any{"familyId": 1, "boardId": "x", "appStart": 0, "appEnd": 1}, "target", "uf2"),
		"uf2 family":           set(uf2, fw.FamilyRP2040, "target", "uf2", "familyId"),
		"uf2 no board":         set(uf2, "", "target", "uf2", "boardId"),
		"uf2 region":           set(uf2, 0x26000, "target", "uf2", "appEnd"),
		"uf2 size":             set(uf2, 1000, "files", 0, "size"),
		"uf2 partitions":       set(uf2, []any{}, "target", "minFlashBytes"),
		"uf2 role":             set(uf2, "app", "files", 0, "role"),
	}
	for name, doc := range cases {
		_, err := fw.ParseManifest(bytes.NewReader(doc))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if code := fw.RefusalCode(err); code != fw.CodeManifestInvalid && code != fw.CodeChipUnsupported {
			t.Errorf("%s: code %q", name, code)
		}
	}
}

func TestSignatureVerification(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	pub, priv, err := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{7}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	keyFile, err := fw.MarshalTrustedKey("release team", pub)
	if err != nil {
		t.Fatal(err)
	}
	key, err := fw.ParseTrustedKey(bytes.NewReader(keyFile))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := fw.SignManifest(r.m, priv)
	if err != nil {
		t.Fatal(err)
	}
	// Whitespace differences do not matter: the signature covers the canonical form.
	reparsed, err := fw.ParseManifest(bytes.NewReader(manifestJSON(t, r.m)))
	if err != nil {
		t.Fatal(err)
	}
	auth, err := fw.Authenticate(reparsed, sig, []fw.TrustedKey{key})
	if err != nil || auth.Status != fw.AuthSigned || auth.KeyID != key.ID || auth.KeyName != "release team" {
		t.Fatalf("%+v %v", auth, err)
	}
	if auth, err := fw.Authenticate(r.m, nil, []fw.TrustedKey{key}); err != nil || auth.Status != fw.AuthIntegrityOnly {
		t.Fatalf("unsigned: %+v %v", auth, err)
	}
	tampered := *r.m
	tampered.Version = "2.7.27"
	_, err = fw.Authenticate(&tampered, sig, []fw.TrustedKey{key})
	wantCode(t, err, fw.CodeSignatureInvalid)
	_, err = fw.Authenticate(r.m, sig, nil)
	wantCode(t, err, fw.CodeSignatureInvalid)
	for name, s := range map[string]string{
		"garbage":       "not json",
		"wrong algo":    strings.Replace(string(sig), "ed25519", "rsa", 1),
		"short sig":     `{"format":"meshbridge.firmware-signature/1","algorithm":"ed25519","keyId":"` + key.ID + `","signature":"AAAA"}`,
		"unknown field": strings.Replace(string(sig), `{`, `{"x":1,`, 1),
		"oversized":     strings.Repeat(" ", 5000) + string(sig),
	} {
		_, err := fw.Authenticate(r.m, []byte(s), []fw.TrustedKey{key})
		if fw.RefusalCode(err) != fw.CodeSignatureInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, s := range map[string]string{
		"format": strings.Replace(string(keyFile), "firmware-key/1", "firmware-key/2", 1),
		"length": `{"format":"meshbridge.firmware-key/1","name":"x","publicKey":"AAAA"}`,
		"name":   `{"format":"meshbridge.firmware-key/1","name":"","publicKey":"` + strings.Repeat("A", 43) + `="}`,
	} {
		if _, err := fw.ParseTrustedKey(strings.NewReader(s)); fw.RefusalCode(err) != fw.CodeTrustedKeyInvalid {
			t.Errorf("key %s: %v", name, err)
		}
	}
}

func TestLoadArtifactsRefusesMismatches(t *testing.T) {
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	dir := t.TempDir()
	for n, b := range r.files {
		if err := os.WriteFile(dir+"/"+n, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fw.LoadArtifacts(r.m, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	name := r.m.Files[0].Name
	bad := append([]byte(nil), r.files[name]...)
	bad[100] ^= 1
	if err := os.WriteFile(dir+"/"+name, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := fw.LoadArtifacts(r.m, os.DirFS(dir))
	wantCode(t, err, fw.CodeArtifactMismatch)
	if strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), os.TempDir()) {
		t.Fatalf("error leaks the folder path: %v", err)
	}
	if err := os.WriteFile(dir+"/"+name, bad[:10], 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = fw.LoadArtifacts(r.m, os.DirFS(dir))
	wantCode(t, err, fw.CodeArtifactMismatch)
	os.Remove(dir + "/" + name)
	_, err = fw.LoadArtifacts(r.m, os.DirFS(dir))
	wantCode(t, err, fw.CodeArtifactMismatch)
	os.Mkdir(dir+"/"+name, 0o700)
	_, err = fw.LoadArtifacts(r.m, os.DirFS(dir))
	wantCode(t, err, fw.CodeArtifactMismatch)
}

const heltecMTJSON = "testdata/firmware-heltec-v3-2.7.26.54e0d8d.mt.json"

// syntheticMT rewrites the real upstream .mt.json so that its flashed files
// point at synthetic content with matching MD5s and sizes.
func syntheticMT(t *testing.T) ([]byte, fstest.MapFS) {
	t.Helper()
	raw, err := os.ReadFile(heltecMTJSON)
	if err != nil {
		t.Fatal(err)
	}
	r := espRelease(fw.ChipESP32S3, fw.ProjectMeshtastic)
	content := map[string][]byte{
		"firmware-heltec-v3-2.7.26.54e0d8d.bin":         r.files["firmware-heltec-v3-2.7.26.54e0d8d.bin"],
		"firmware-heltec-v3-2.7.26.54e0d8d.factory.bin": r.files["firmware-heltec-v3-2.7.26.54e0d8d.factory.bin"],
		"littlefs-heltec-v3-2.7.26.54e0d8d.bin":         r.files["littlefs-heltec-v3-2.7.26.54e0d8d.bin"],
		"mt-esp32s3-ota.bin":                            r.files["mt-esp32s3-ota.bin"],
	}
	files := fstest.MapFS{}
	doc := mutate(t, raw, func(v map[string]any) {
		for _, f := range v["files"].([]any) {
			fm := f.(map[string]any)
			b, ok := content[fm["name"].(string)]
			if !ok {
				continue
			}
			sum := md5.Sum(b)
			fm["md5"] = hex.EncodeToString(sum[:])
			fm["bytes"] = len(b)
			files[fm["name"].(string)] = &fstest.MapFile{Data: b}
		}
	})
	return doc, files
}

func TestImportMeshtasticUpstreamLayout(t *testing.T) {
	doc, files := syntheticMT(t)
	m, err := fw.ImportMeshtastic(fw.MeshtasticImport{MTJSON: doc, MTJSONName: "firmware-heltec-v3-2.7.26.54e0d8d.mt.json", Files: files,
		SourceURL: "https://github.com/meshtastic/firmware/releases/tag/v2.7.26.54e0d8d", Release: "v2.7.26.54e0d8d"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Target.Chip != fw.ChipESP32S3 || m.Target.Board != "heltec-v3" || m.Target.Identity.HardwareModel != 43 ||
		m.Target.Identity.PlatformIOEnv != "heltec-v3" || m.Target.MinFlashBytes != 8<<20 || len(m.Target.Partitions) != 6 {
		t.Fatalf("target %+v", m.Target)
	}
	want := map[string]uint32{fw.RoleApp: 0x10000, fw.RoleFactory: 0, fw.RoleFilesystem: 0x670000, fw.RoleOTALoader: 0x340000}
	if len(m.Files) != len(want) {
		t.Fatalf("files %+v", m.Files)
	}
	for _, f := range m.Files {
		if off, ok := want[f.Role]; !ok || off != f.Offset {
			t.Fatalf("file %+v", f)
		}
		if strings.HasSuffix(f.Name, ".elf") {
			t.Fatal("ELF must not be flashed")
		}
	}
	if !strings.Contains(m.Source.UpstreamIntegrity, "MD5") {
		t.Fatalf("provenance does not say the upstream link is MD5-based: %q", m.Source.UpstreamIntegrity)
	}
	// The real upstream document with the real MD5s refuses synthetic files.
	raw, _ := os.ReadFile(heltecMTJSON)
	_, err = fw.ImportMeshtastic(fw.MeshtasticImport{MTJSON: raw, Files: files, SourceURL: "https://x.example/r", Release: "r"})
	if c := fw.RefusalCode(err); c != fw.CodeUpstreamHashMismatch && c != fw.CodeArtifactMismatch {
		t.Fatalf("real MD5s vs synthetic files: %v", err)
	}
}

func TestImportMeshtasticRefusals(t *testing.T) {
	doc, files := syntheticMT(t)
	imp := func(d []byte, f fstest.MapFS) error {
		_, err := fw.ImportMeshtastic(fw.MeshtasticImport{MTJSON: d, Files: f, SourceURL: "https://x.example/r", Release: "r"})
		return err
	}
	set := func(k string, v any) []byte { return mutate(t, doc, func(m map[string]any) { m[k] = v }) }
	wantCode(t, imp(set("mcu", "esp32c6"), files), fw.CodeChipUnsupported)
	wantCode(t, imp(set("hwModel", 0), files), fw.CodeUpstreamManifest)
	wantCode(t, imp(set("partitionScheme", "4MB"), files), fw.CodeUpstreamManifest)
	wantCode(t, imp(set("part", []any{}), files), fw.CodeUpstreamManifest)
	wantCode(t, imp(append([]byte(nil), bytes.Replace(doc, []byte(`"mcu"`), []byte(`"mcu":"esp32","mcu"`), 1)...), files), fw.CodeUpstreamManifest)
	wantCode(t, imp(append(doc, '{'), files), fw.CodeUpstreamManifest)
	wantCode(t, imp(bytes.Repeat([]byte(" "), fw.MaxManifestBytes+1), files), fw.CodeUpstreamManifest)
	flagged := mutate(t, doc, func(m map[string]any) { obj(m, "part", 0).(map[string]any)["flags"] = "encrypted" })
	wantCode(t, imp(flagged, files), fw.CodeUpstreamManifest)
	missing := fstest.MapFS{}
	for k, v := range files {
		if !strings.HasSuffix(k, "ota.bin") {
			missing[k] = v
		}
	}
	wantCode(t, imp(doc, missing), fw.CodeArtifactMismatch)
	// A UF2 target needs the bootloader Board-ID and application region.
	nrf := mutate(t, doc, func(m map[string]any) {
		m["mcu"] = "nrf52840"
		m["files"] = []any{map[string]any{"name": "firmware-rak4631.uf2", "md5": hex.EncodeToString(md5.New().Sum(nil)), "bytes": 512}}
	})
	uf2 := firmwaresim.UF2(fw.FamilyNRF52840, 0x26000, []byte("x"))
	sum := md5.Sum(uf2)
	nrf = bytes.Replace(nrf, []byte(hex.EncodeToString(md5.New().Sum(nil))), []byte(hex.EncodeToString(sum[:])), 1)
	nrfFiles := fstest.MapFS{"firmware-rak4631.uf2": &fstest.MapFile{Data: uf2}}
	wantCode(t, imp(nrf, nrfFiles), fw.CodeManifestInvalid)
	m, err := fw.ImportMeshtastic(fw.MeshtasticImport{MTJSON: nrf, Files: nrfFiles, SourceURL: "https://x.example/r", Release: "r",
		UF2BoardID: "nRF52840-TestBoard-v1", AppStart: 0x26000, AppEnd: 0xED000})
	if err != nil || m.Files[0].Role != fw.RoleUF2App || m.Target.UF2.FamilyID != fw.FamilyNRF52840 {
		t.Fatalf("%+v %v", m, err)
	}
}
