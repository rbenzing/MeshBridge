package maps

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Store limit defaults, used for zero Limits fields.
const (
	DefaultMaxPackageBytes int64 = 4 << 30
	DefaultMaxTotalBytes   int64 = 16 << 30
	DefaultMaxPackages           = 32
)

const (
	indexFile     = "packages.json"
	importPattern = ".import-*.tmp"
	indexPattern  = ".index-*.tmp"
	packageExt    = ".pmtiles"
	defaultName   = "Map package"
)

var (
	// ErrPackageNotFound reports an unknown package id.
	ErrPackageNotFound = errors.New("maps: package not found")
	// ErrLimit reports an import refused by a Store limit.
	ErrLimit = errors.New("maps: store limit exceeded")
	// ErrBadSource reports an import source that is not a regular file.
	ErrBadSource = errors.New("maps: import source is not a regular file")
	// ErrBadName reports an unusable display name.
	ErrBadName = errors.New("maps: invalid package name")
	// ErrClosed reports use of a closed Store.
	ErrClosed = errors.New("maps: store is closed")
)

// Limits bounds what a Store accepts. Zero fields take the defaults.
type Limits struct {
	MaxPackageBytes int64 // largest single package file
	MaxTotalBytes   int64 // sum of all package files
	MaxPackages     int   // number of packages
}

func (l Limits) withDefaults() Limits {
	if l.MaxPackageBytes <= 0 {
		l.MaxPackageBytes = DefaultMaxPackageBytes
	}
	if l.MaxTotalBytes <= 0 {
		l.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if l.MaxPackages <= 0 {
		l.MaxPackages = DefaultMaxPackages
	}
	return l
}

// Package describes an imported map package. Its JSON form is a public API
// contract: field names must not change.
type Package struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`   // "raster" or "vector"
	Format      string     `json:"format"` // "png", "jpeg", "webp", "avif" or "mvt"
	MinZoom     int        `json:"minZoom"`
	MaxZoom     int        `json:"maxZoom"`
	Bounds      [4]float64 `json:"bounds"`           // west, south, east, north
	Center      []float64  `json:"center,omitempty"` // lon, lat, zoom
	Attribution string     `json:"attribution"`      // plain text; "" when not provided
	SizeBytes   int64      `json:"sizeBytes"`
	ImportedAt  time.Time  `json:"importedAt"` // UTC, whole seconds (RFC 3339)
}

// describe derives a Package from a validated archive; only id, name and
// import time come from elsewhere.
func describe(id, name string, r *Reader, size int64, importedAt time.Time) Package {
	h := r.Header()
	p := Package{
		ID:          id,
		Name:        name,
		Kind:        "raster",
		Format:      h.TileType.Format(),
		MinZoom:     int(h.MinZoom),
		MaxZoom:     int(h.MaxZoom),
		Bounds:      [4]float64{e7(h.MinLonE7), e7(h.MinLatE7), e7(h.MaxLonE7), e7(h.MaxLatE7)},
		Attribution: r.Metadata().Attribution,
		SizeBytes:   size,
		ImportedAt:  importedAt,
	}
	if h.TileType == TileTypeMVT {
		p.Kind = "vector"
	}
	if h.hasCenter() {
		p.Center = []float64{e7(h.CenterLonE7), e7(h.CenterLatE7), float64(h.CenterZoom)}
	}
	return p
}

func e7(v int32) float64 { return float64(v) / 1e7 }

type openPackage struct {
	pkg    Package
	file   *os.File
	reader *Reader
}

// Store keeps map packages as <id>.pmtiles files plus a packages.json index
// in one directory. It is safe for concurrent use.
type Store struct {
	dir    string
	limits Limits

	mu       sync.RWMutex
	pkgs     map[string]*openPackage
	problems []string
	closed   bool
}

// OpenStore opens (creating with mode 0700 if needed) the package directory
// dir. Index entries whose file is missing or fails header validation are
// dropped and reported by Problems; stray temporary files are removed. A
// corrupt index is an error rather than being silently replaced.
func OpenStore(dir string, limits Limits) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("maps: create store directory: %w", err)
	}
	s := &Store{dir: dir, limits: limits.withDefaults(), pkgs: make(map[string]*openPackage)}
	s.removeStrayTemps()
	data, err := os.ReadFile(filepath.Join(dir, indexFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("maps: read index: %w", err)
	}
	var records []Package
	if err == nil {
		if err := json.Unmarshal(data, &records); err != nil {
			return nil, fmt.Errorf("maps: index %s is corrupt: %w", filepath.Join(dir, indexFile), err)
		}
	}
	for _, rec := range records {
		if err := s.load(rec); err != nil {
			s.problems = append(s.problems, fmt.Sprintf("package %q (%q) dropped: %v", rec.ID, rec.Name, err))
		}
	}
	s.reportOrphans()
	return s, nil
}

// load reopens one index record, trusting only its id, name and import time.
func (s *Store) load(rec Package) error {
	if !validID(rec.ID) {
		return errors.New("malformed id")
	}
	if _, dup := s.pkgs[rec.ID]; dup {
		return errors.New("duplicate id")
	}
	name, err := cleanName(rec.Name)
	if err != nil {
		return err
	}
	op, err := openPackageFile(s.path(rec.ID))
	if err != nil {
		return err
	}
	op.pkg = describe(rec.ID, name, op.reader, op.pkg.SizeBytes, rec.ImportedAt.UTC())
	s.pkgs[rec.ID] = op
	return nil
}

// openPackageFile opens and header-validates a package file.
func openPackageFile(path string) (*openPackage, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, ErrBadSource
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fi, err = f.Stat()
	if err == nil {
		var r *Reader
		if r, err = Open(f, fi.Size()); err == nil {
			return &openPackage{pkg: Package{SizeBytes: fi.Size()}, file: f, reader: r}, nil
		}
	}
	f.Close()
	return nil, err
}

func (s *Store) removeStrayTemps() {
	for _, pattern := range []string{importPattern, indexPattern} {
		matches, _ := filepath.Glob(filepath.Join(s.dir, pattern))
		for _, m := range matches {
			if err := os.Remove(m); err != nil {
				s.problems = append(s.problems, fmt.Sprintf("could not remove stray temporary file %s: %v", filepath.Base(m), err))
			}
		}
	}
}

// reportOrphans lists package files that the index does not reference. They
// are left in place: the index is authoritative, but deleting user data on
// open would be irreversible.
func (s *Store) reportOrphans() {
	matches, _ := filepath.Glob(filepath.Join(s.dir, "*"+packageExt))
	for _, m := range matches {
		id := strings.TrimSuffix(filepath.Base(m), packageExt)
		if _, ok := s.pkgs[id]; !ok {
			s.problems = append(s.problems, fmt.Sprintf("file %s is not in the index and is not served", filepath.Base(m)))
		}
	}
}

// Problems returns the issues found when the store was opened.
func (s *Store) Problems() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.problems...)
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+packageExt) }

// Import copies the regular file at path into the store, validates the copy
// and adds it. Symlinks, directories and other non-regular files are
// refused. name may be empty to use the package's own name.
func (s *Store) Import(path, name string) (Package, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return Package{}, fmt.Errorf("maps: import: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return Package{}, fmt.Errorf("%w: %s (%s)", ErrBadSource, path, fi.Mode().Type())
	}
	if fi.Size() > s.limits.MaxPackageBytes {
		return Package{}, fmt.Errorf("%w: file is %d bytes, the cap is %d", ErrLimit, fi.Size(), s.limits.MaxPackageBytes)
	}
	src, err := os.Open(path)
	if err != nil {
		return Package{}, fmt.Errorf("maps: import: %w", err)
	}
	defer src.Close()
	// Re-check the opened handle in case the path changed after Lstat.
	if fi, err = src.Stat(); err != nil || !fi.Mode().IsRegular() {
		return Package{}, fmt.Errorf("%w: %s", ErrBadSource, path)
	}
	fallback := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return s.importFrom(src, name, fallback)
}

// ImportReader stores a package streamed from r (e.g. a browser upload)
// through the same bounded copy and validation as Import.
func (s *Store) ImportReader(r io.Reader, name string) (Package, error) {
	return s.importFrom(r, name, defaultName)
}

func (s *Store) importFrom(src io.Reader, name, fallbackName string) (pkg Package, err error) {
	if name = strings.TrimSpace(name); name != "" {
		if name, err = cleanName(name); err != nil {
			return Package{}, err
		}
	}
	budget, err := s.importBudget()
	if err != nil {
		return Package{}, err
	}
	tmp, err := os.CreateTemp(s.dir, importPattern)
	if err != nil {
		return Package{}, fmt.Errorf("maps: import: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmp != nil {
			tmp.Close()
		}
		if err != nil {
			os.Remove(tmpPath)
		}
	}()
	n, err := io.Copy(tmp, io.LimitReader(src, budget+1))
	if err != nil {
		return Package{}, fmt.Errorf("maps: import copy: %w", err)
	}
	if n > budget {
		return Package{}, fmt.Errorf("%w: package exceeds the %d bytes available", ErrLimit, budget)
	}
	if err = tmp.Sync(); err != nil {
		return Package{}, fmt.Errorf("maps: import sync: %w", err)
	}
	// Validate the copy, never the source.
	r, err := Open(tmp, n)
	if err == nil {
		err = r.Validate()
	}
	if err != nil {
		return Package{}, err
	}
	if name == "" {
		name = firstName(r.Metadata().Name, fallbackName)
	}
	if err = tmp.Close(); err != nil { // Windows cannot rename an open file
		return Package{}, fmt.Errorf("maps: import: %w", err)
	}
	tmp = nil
	return s.commit(tmpPath, name, n)
}

// importBudget is the most bytes the next import may use.
func (s *Store) importBudget() (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return 0, ErrClosed
	}
	if len(s.pkgs) >= s.limits.MaxPackages {
		return 0, fmt.Errorf("%w: already %d packages (cap %d)", ErrLimit, len(s.pkgs), s.limits.MaxPackages)
	}
	budget := min(s.limits.MaxPackageBytes, s.limits.MaxTotalBytes-s.totalLocked())
	if budget <= 0 {
		return 0, fmt.Errorf("%w: total size cap of %d bytes reached", ErrLimit, s.limits.MaxTotalBytes)
	}
	return budget, nil
}

func (s *Store) totalLocked() int64 {
	var total int64
	for _, op := range s.pkgs {
		total += op.pkg.SizeBytes
	}
	return total
}

// commit moves a validated temp file into place and records it in the index.
func (s *Store) commit(tmpPath, name string, size int64) (Package, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Package{}, ErrClosed
	}
	// Limits again: another import may have committed meanwhile.
	if len(s.pkgs) >= s.limits.MaxPackages || s.totalLocked()+size > s.limits.MaxTotalBytes {
		return Package{}, fmt.Errorf("%w: store is full", ErrLimit)
	}
	id, err := newID()
	if err != nil {
		return Package{}, err
	}
	final := s.path(id)
	if err := os.Rename(tmpPath, final); err != nil {
		return Package{}, fmt.Errorf("maps: import: %w", err)
	}
	op, err := openPackageFile(final)
	if err != nil {
		os.Remove(final)
		return Package{}, fmt.Errorf("maps: reopen imported package: %w", err)
	}
	op.pkg = describe(id, name, op.reader, size, time.Now().UTC().Truncate(time.Second))
	s.pkgs[id] = op
	if err := s.writeIndexLocked(); err != nil {
		delete(s.pkgs, id)
		op.file.Close()
		os.Remove(final)
		return Package{}, err
	}
	return op.pkg, nil
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("maps: generate id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// cleanName validates a user-supplied display name: trimmed, 1-80 runes of
// valid UTF-8 without control characters.
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	switch {
	case !utf8.ValidString(name):
		return "", fmt.Errorf("%w: not valid UTF-8", ErrBadName)
	case n == 0 || n > maxNameRunes:
		return "", fmt.Errorf("%w: must be 1 to %d characters", ErrBadName, maxNameRunes)
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return "", fmt.Errorf("%w: contains control characters", ErrBadName)
	}
	return name, nil
}

// firstName returns the first candidate that sanitizes to a usable name.
func firstName(candidates ...string) string {
	for _, c := range candidates {
		if name, err := cleanName(plainText(c, maxNameRunes)); err == nil {
			return name
		}
	}
	return defaultName
}

// writeIndexLocked atomically replaces packages.json (temp file, fsync,
// rename).
func (s *Store) writeIndexLocked() error {
	data, err := json.MarshalIndent(s.listLocked(), "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, indexPattern)
	if err != nil {
		return fmt.Errorf("maps: write index: %w", err)
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(s.dir, indexFile))
	}
	if err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("maps: write index: %w", err)
	}
	syncDir(s.dir)
	return nil
}

// syncDir makes a rename durable on POSIX systems; Windows has no directory
// fsync and NTFS journals the rename itself.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// List returns all packages ordered by import time, then id.
func (s *Store) List() []Package {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listLocked()
}

func (s *Store) listLocked() []Package {
	list := make([]Package, 0, len(s.pkgs))
	for _, op := range s.pkgs {
		list = append(list, op.pkg)
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].ImportedAt.Equal(list[j].ImportedAt) {
			return list[i].ImportedAt.Before(list[j].ImportedAt)
		}
		return list[i].ID < list[j].ID
	})
	return list
}

// Delete removes a package: its handle is closed first (Windows cannot
// delete an open file), the index is updated, then the file is removed.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	op, ok := s.pkgs[id]
	if !ok {
		return ErrPackageNotFound
	}
	op.file.Close()
	delete(s.pkgs, id)
	if err := s.writeIndexLocked(); err != nil {
		// Restore the package so the store stays consistent with the index.
		if reopened, rerr := openPackageFile(s.path(id)); rerr == nil {
			reopened.pkg = op.pkg
			s.pkgs[id] = reopened
		}
		return err
	}
	if err := os.Remove(s.path(id)); err != nil {
		return fmt.Errorf("maps: package removed from the index but its file remains: %w", err)
	}
	return nil
}

// Close closes every package file. The Store cannot be used afterwards.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var errs []error
	for _, op := range s.pkgs {
		errs = append(errs, op.file.Close())
	}
	return errors.Join(errs...)
}

// withPackage runs fn on an open package under the read lock, so Delete and
// Close wait for in-flight reads instead of closing the file under them.
func (s *Store) withPackage(id string, fn func(*openPackage) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrClosed
	}
	op, ok := s.pkgs[id]
	if !ok {
		return ErrPackageNotFound
	}
	return fn(op)
}

// Tile returns the stored bytes of tile z/x/y of package id, still in the
// package's tile compression. A tile absent from the package yields
// (nil, false, nil).
func (s *Store) Tile(id string, z uint8, x, y uint32) (data []byte, found bool, err error) {
	err = s.withPackage(id, func(op *openPackage) error {
		data, found, err = op.reader.Tile(z, x, y)
		return err
	})
	return data, found, err
}

// Style returns a MapLibre style that draws the packages ids together. Its
// only sources are what tileURL returns for each of them, a template such as
// http://host/api/maps/tile/<id>/{z}/{x}/{y}.
func (s *Store) Style(ids []string, tileURL func(id string) string) ([]byte, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return nil, ErrPackageNotFound
	}
	var parts []stylePart
	for _, id := range ids {
		if err := s.withPackage(id, func(op *openPackage) error {
			parts = append(parts, stylePart{op.pkg, op.reader.Metadata(), tileURL(id)})
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return buildStyle(parts)
}
