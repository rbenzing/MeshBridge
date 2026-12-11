package firmware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
)

// Artifacts holds the release files named by a manifest, read once into
// memory and checked against the manifest's sizes and SHA-256 digests. The
// bytes are never modified; jobs re-hash them before writing.
type Artifacts struct {
	byRole map[string][]byte
}

// LoadArtifacts reads every file listed in m from fsys (typically
// os.DirFS of the folder the operator selected). Reads are bounded by the
// manifest size; a size or digest mismatch, a missing file or a non-regular
// file is a Refusal with CodeArtifactMismatch. Errors name the file, never the
// folder.
func LoadArtifacts(m *Manifest, fsys fs.FS) (*Artifacts, error) {
	if m == nil || fsys == nil {
		return nil, refuse(CodeArtifactMismatch, "manifest and folder are required")
	}
	a := &Artifacts{byRole: map[string][]byte{}}
	for _, f := range m.Files {
		data, err := readArtifact(fsys, f)
		if err != nil {
			return nil, err
		}
		a.byRole[f.Role] = data
	}
	return a, nil
}

func readArtifact(fsys fs.FS, f File) ([]byte, error) {
	data, err := readFileBounded(fsys, f.Name, f.Size)
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != f.SHA256 {
		return nil, refuse(CodeArtifactMismatch, "file %q does not match its SHA-256 in the manifest", f.Name)
	}
	return data, nil
}

// readFileBounded reads exactly size bytes from the regular file name.
func readFileBounded(fsys fs.FS, name string, size int64) ([]byte, error) {
	h, err := fsys.Open(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, refuse(CodeArtifactMismatch, "file %q is missing from the selected folder", name)
		}
		return nil, refuse(CodeArtifactMismatch, "file %q cannot be opened", name)
	}
	defer h.Close()
	st, err := h.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, refuse(CodeArtifactMismatch, "file %q is not a regular file", name)
	}
	if st.Size() != size {
		return nil, refuse(CodeArtifactMismatch, "file %q is %d bytes, the manifest says %d", name, st.Size(), size)
	}
	data, err := io.ReadAll(io.LimitReader(h, size+1))
	if err != nil {
		return nil, refuse(CodeArtifactMismatch, "file %q could not be read", name)
	}
	if int64(len(data)) != size {
		return nil, refuse(CodeArtifactMismatch, "file %q changed size while being read", name)
	}
	return data, nil
}

// NewArtifacts builds an Artifacts value from in-memory files keyed by
// manifest file name, applying the same size and SHA-256 checks as
// LoadArtifacts. Intended for callers that already hold the bytes.
func NewArtifacts(m *Manifest, files map[string][]byte) (*Artifacts, error) {
	if m == nil {
		return nil, refuse(CodeArtifactMismatch, "manifest is required")
	}
	a := &Artifacts{byRole: map[string][]byte{}}
	for _, f := range m.Files {
		data, ok := files[f.Name]
		if !ok {
			return nil, refuse(CodeArtifactMismatch, "file %q is missing", f.Name)
		}
		if int64(len(data)) != f.Size {
			return nil, refuse(CodeArtifactMismatch, "file %q is %d bytes, the manifest says %d", f.Name, len(data), f.Size)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != f.SHA256 {
			return nil, refuse(CodeArtifactMismatch, "file %q does not match its SHA-256 in the manifest", f.Name)
		}
		a.byRole[f.Role] = bytes.Clone(data)
	}
	return a, nil
}

func (a *Artifacts) role(r string) []byte {
	if a == nil {
		return nil
	}
	return a.byRole[r]
}

// verify re-hashes the bytes for each planned write, guarding against an
// Artifacts value that does not belong to the plan.
func (a *Artifacts) verify(writes []Write) error {
	for _, w := range writes {
		data := a.role(w.Role)
		if data == nil {
			return refuse(CodeArtifactSetIncomplete, "no artifact for role %q", w.Role)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != w.SHA256 || int64(len(data)) != w.Size {
			return refuse(CodeArtifactMismatch, "artifact %q does not match the approved plan", w.Name)
		}
	}
	return nil
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
