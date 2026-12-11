package maps

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func openStore(t *testing.T, dir string, l Limits) *Store {
	t.Helper()
	s, err := OpenStore(dir, l)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// dirNames lists the store directory, for leak checks.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestStoreImportListDeleteReopen(t *testing.T) {
	src := t.TempDir()
	dir := filepath.Join(t.TempDir(), "maps")
	raster := writeFile(t, src, "My Raster.pmtiles", buildArchive(t, pyramid(0, 3), archiveOpts{}))
	vector := buildArchive(t, pyramid(0, 2), archiveOpts{tileType: TileTypeMVT, tileComp: CompressionGzip, leafSize: 4})

	s := openStore(t, dir, Limits{})
	p1, err := s.Import(raster, "")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if p1.Name != "Test raster" || p1.Kind != "raster" || p1.Format != "png" || p1.MinZoom != 0 || p1.MaxZoom != 3 ||
		p1.Bounds != [4]float64{-180, -85, 180, 85} || !reflect.DeepEqual(p1.Center, []float64{10, 20, 2}) ||
		p1.Attribution != "© Test Imagery" || p1.SizeBytes != int64(len(buildArchive(t, pyramid(0, 3), archiveOpts{}))) ||
		!validID(p1.ID) || p1.ImportedAt.Location().String() != "UTC" {
		t.Fatalf("package = %+v", p1)
	}
	p2, err := s.ImportReader(bytes.NewReader(vector), "  Roads  ")
	if err != nil {
		t.Fatalf("ImportReader: %v", err)
	}
	if p2.Name != "Roads" || p2.Kind != "vector" || p2.Format != "mvt" {
		t.Fatalf("package = %+v", p2)
	}
	if got := s.List(); len(got) != 2 {
		t.Fatalf("List = %+v", got)
	}
	data, found, err := s.Tile(p2.ID, 2, 3, 1)
	if err != nil || !found || !bytes.Equal(gunzip(t, data), tileBytes(2, 3, 1)) {
		t.Fatalf("Tile = %x, %v, %v", data, found, err)
	}
	// The source file is untouched; the store holds its own copy.
	if _, err := os.Stat(raster); err != nil {
		t.Fatal(err)
	}
	before := s.List()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Tile(p1.ID, 0, 0, 0); !errors.Is(err, ErrClosed) {
		t.Fatalf("Tile after Close: %v", err)
	}

	s = openStore(t, dir, Limits{})
	if got := s.List(); !reflect.DeepEqual(got, before) {
		t.Fatalf("after reopen List = %+v, want %+v", got, before)
	}
	if len(s.Problems()) != 0 {
		t.Fatalf("problems: %v", s.Problems())
	}
	if err := s.Delete(p1.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := s.Delete(p1.ID); !errors.Is(err, ErrPackageNotFound) {
		t.Fatalf("second Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, p1.ID+".pmtiles")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted file still present: %v", err)
	}
	s.Close()

	s = openStore(t, dir, Limits{})
	if got := s.List(); len(got) != 1 || got[0].ID != p2.ID {
		t.Fatalf("after delete+reopen List = %+v", got)
	}
	if got := dirNames(t, dir); !reflect.DeepEqual(got, []string{p2.ID + ".pmtiles", "packages.json"}) {
		t.Fatalf("store dir = %v", got)
	}
}

func TestPackageJSONContract(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	p, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"attribution", "bounds", "center", "format", "id", "importedAt", "kind", "maxZoom", "minZoom", "name", "sizeBytes"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v", keys)
	}
	if ts := m["importedAt"].(string); !strings.HasSuffix(ts, "Z") || strings.Contains(ts, ".") {
		t.Fatalf("importedAt = %q, want RFC 3339 UTC seconds", ts)
	}
	p.Center = nil
	b, _ = json.Marshal(p)
	if strings.Contains(string(b), "center") {
		t.Fatalf("center not omitted: %s", b)
	}
}

func TestStoreNames(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	src := t.TempDir()
	noName := buildArchive(t, pyramid(0, 1), archiveOpts{meta: `{"name":"  <b>\n</b> "}`})
	if p, err := s.Import(writeFile(t, src, "valley.pmtiles", noName), ""); err != nil || p.Name != "valley" {
		t.Fatalf("file-name default: %+v, %v", p, err)
	}
	if p, err := s.ImportReader(bytes.NewReader(noName), ""); err != nil || p.Name != defaultName {
		t.Fatalf("reader default: %+v, %v", p, err)
	}
	for _, bad := range []string{"tab\tname", "bell\x07", strings.Repeat("x", 81), "bad \xff utf8"} {
		if _, err := s.ImportReader(bytes.NewReader(noName), bad); !errors.Is(err, ErrBadName) {
			t.Errorf("name %q: err = %v", bad, err)
		}
	}
	if p, err := s.ImportReader(bytes.NewReader(noName), strings.Repeat("é", 80)); err != nil || len([]rune(p.Name)) != 80 {
		t.Fatalf("80-rune name: %v", err)
	}
}

func TestStoreLimits(t *testing.T) {
	small := buildArchive(t, pyramid(0, 1), archiveOpts{})
	n := int64(len(small))

	s := openStore(t, t.TempDir(), Limits{MaxPackageBytes: n - 1})
	if _, err := s.ImportReader(bytes.NewReader(small), ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("package cap: %v", err)
	}
	if _, err := s.Import(writeFile(t, t.TempDir(), "a.pmtiles", small), ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("package cap via Import: %v", err)
	}

	s = openStore(t, t.TempDir(), Limits{MaxTotalBytes: 2*n + n/2})
	for i := 0; i < 2; i++ {
		if _, err := s.ImportReader(bytes.NewReader(small), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ImportReader(bytes.NewReader(small), ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("total cap: %v", err)
	}

	s = openStore(t, t.TempDir(), Limits{MaxPackages: 1})
	if _, err := s.ImportReader(bytes.NewReader(small), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportReader(bytes.NewReader(small), ""); !errors.Is(err, ErrLimit) {
		t.Fatalf("count cap: %v", err)
	}
}

func TestImportRefusesNonRegularFiles(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	src := t.TempDir()
	if _, err := s.Import(src, ""); !errors.Is(err, ErrBadSource) {
		t.Fatalf("directory: %v", err)
	}
	if _, err := s.Import(filepath.Join(src, "missing.pmtiles"), ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	target := writeFile(t, src, "real.pmtiles", buildArchive(t, pyramid(0, 1), archiveOpts{}))
	link := filepath.Join(src, "link.pmtiles")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	if _, err := s.Import(link, ""); !errors.Is(err, ErrBadSource) {
		t.Fatalf("symlink: %v", err)
	}
}

func TestFailedImportLeavesNoFiles(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, Limits{})
	bad := buildArchive(t, pyramid(0, 1), archiveOpts{tileType: TileTypeMVT, meta: `{"name":"no layers"}`})
	if _, err := s.ImportReader(bytes.NewReader(bad), ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	broken := buildArchive(t, pyramid(0, 3), archiveOpts{leafSize: 4})
	broken = broken[:len(broken)-1] // truncated: tile section beyond EOF
	if _, err := s.Import(writeFile(t, t.TempDir(), "b.pmtiles", broken), ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.ImportReader(bytes.NewReader([]byte("not a map")), ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if got := dirNames(t, dir); len(got) != 0 {
		t.Fatalf("store dir after failed imports = %v", got)
	}
}

func TestOpenStoreReportsProblems(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, Limits{})
	good, _ := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "good")
	gone, _ := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "gone")
	corrupt, _ := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "corrupt")
	s.Close()

	if err := os.Remove(filepath.Join(dir, gone.ID+".pmtiles")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, corrupt.ID+".pmtiles", []byte("garbage that is not a PMTiles archive at all"))
	writeFile(t, dir, ".import-123.tmp", []byte("stray"))
	writeFile(t, dir, ".index-456.tmp", []byte("stray"))
	writeFile(t, dir, "0123456789abcdef0123456789abcdef.pmtiles", []byte("orphan"))

	s = openStore(t, dir, Limits{})
	if got := s.List(); len(got) != 1 || got[0].ID != good.ID {
		t.Fatalf("List = %+v", got)
	}
	problems := strings.Join(s.Problems(), "\n")
	for _, want := range []string{gone.ID, corrupt.ID, "0123456789abcdef0123456789abcdef.pmtiles"} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems %q lack %s", problems, want)
		}
	}
	for _, stray := range []string{".import-123.tmp", ".index-456.tmp"} {
		if _, err := os.Stat(filepath.Join(dir, stray)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stray %s not removed", stray)
		}
	}
}

func TestOpenStoreRejectsCorruptOrTamperedIndex(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "packages.json", []byte("{not json"))
	if _, err := OpenStore(dir, Limits{}); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("corrupt index: %v", err)
	}
	// An id that is not 32 lowercase hex characters would escape the
	// directory; it is dropped and reported.
	writeFile(t, dir, "packages.json", []byte(`[{"id":"../../evil","name":"x"}]`))
	s := openStore(t, dir, Limits{})
	if len(s.List()) != 0 || !strings.Contains(strings.Join(s.Problems(), ""), "malformed id") {
		t.Fatalf("List %v problems %v", s.List(), s.Problems())
	}
}

func TestConcurrentTileReads(t *testing.T) {
	s := openStore(t, t.TempDir(), Limits{})
	tiles := pyramid(0, 4)
	p, err := s.ImportReader(bytes.NewReader(buildArchive(t, tiles, archiveOpts{leafSize: 5, leafLevels: 2})), "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.ImportReader(bytes.NewReader(buildArchive(t, pyramid(0, 1), archiveOpts{})), "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 3*len(tiles); i++ {
				tt := tiles[(i*7+g)%len(tiles)]
				data, found, err := s.Tile(p.ID, tt.z, tt.x, tt.y)
				if err != nil || !found || !bytes.Equal(data, tt.data) {
					errs <- errors.New("bad concurrent read")
					return
				}
			}
		}(g)
	}
	// Deleting another package while reads are in flight must not disturb them.
	if err := s.Delete(other.ID); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
