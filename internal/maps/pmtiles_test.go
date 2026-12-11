package maps

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
	"testing"
)

func openBytes(b []byte) (*Reader, error) { return Open(bytes.NewReader(b), int64(len(b))) }

func mustOpen(t *testing.T, b []byte) *Reader {
	t.Helper()
	r, err := openBytes(b)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// refTileID is an independent formulation of the Hilbert tile ID, after
// the go-pmtiles reference (rotation by the current quadrant size and an
// accumulated zoom offset).
func refTileID(z uint8, x, y uint32) uint64 {
	var acc uint64
	for i := uint8(0); i < z; i++ {
		acc += uint64(1) << (2 * i)
	}
	for a := int(z) - 1; a >= 0; a-- {
		s := uint32(1) << a
		rx, ry := s&x, s&y
		acc += uint64((3*rx)^ry) << a
		if ry == 0 {
			if rx != 0 {
				x, y = s-1-x, s-1-y
			}
			x, y = y, x
		}
	}
	return acc
}

func TestTileIDSpecVectors(t *testing.T) {
	// Spec §4.1 table.
	vectors := []struct {
		z    uint8
		x, y uint32
		id   uint64
	}{
		{0, 0, 0, 0}, {1, 0, 0, 1}, {1, 0, 1, 2}, {1, 1, 1, 3}, {1, 1, 0, 4}, {2, 0, 0, 5},
		{12, 3423, 1763, 19078479},
		// Last tile of a level is (2^z - 1, 0); the next level starts right after.
		{24, 1<<24 - 1, 0, firstID(25) - 1},
		{24, 0, 0, firstID(24)},
	}
	for _, v := range vectors {
		if got := TileID(v.z, v.x, v.y); got != v.id {
			t.Errorf("TileID(%d,%d,%d) = %d, want %d", v.z, v.x, v.y, got, v.id)
		}
	}
}

func TestTileIDMatchesReferenceAndIsBijective(t *testing.T) {
	for z := uint8(0); z <= 7; z++ {
		seen := make(map[uint64]bool)
		for x := uint32(0); x < 1<<z; x++ {
			for y := uint32(0); y < 1<<z; y++ {
				id := TileID(z, x, y)
				if ref := refTileID(z, x, y); id != ref {
					t.Fatalf("TileID(%d,%d,%d) = %d, reference %d", z, x, y, id, ref)
				}
				if id < firstID(z) || id >= firstID(z+1) || seen[id] {
					t.Fatalf("TileID(%d,%d,%d) = %d is outside its level or repeated", z, x, y, id)
				}
				seen[id] = true
			}
		}
	}
	for _, c := range [][3]uint32{{18, 123456, 98765}, {24, 9876543, 1234567}, {24, 1<<24 - 1, 1<<24 - 1}} {
		if a, b := TileID(uint8(c[0]), c[1], c[2]), refTileID(uint8(c[0]), c[1], c[2]); a != b {
			t.Errorf("TileID%v = %d, reference %d", c, a, b)
		}
	}
}

// runTiles returns n tiles at zoom 4 with consecutive IDs and equal data,
// which the writer stores as a single run-length entry.
func runTiles(n int) []testTile {
	byID := make(map[uint64][2]uint32)
	for x := uint32(0); x < 16; x++ {
		for y := uint32(0); y < 16; y++ {
			byID[TileID(4, x, y)] = [2]uint32{x, y}
		}
	}
	var tiles []testTile
	for i := 0; i < n; i++ {
		xy := byID[firstID(4)+10+uint64(i)]
		tiles = append(tiles, testTile{4, xy[0], xy[1], []byte("ocean")})
	}
	return tiles
}

func TestRoundTrip(t *testing.T) {
	tiles := append(pyramid(0, 3), runTiles(20)...)
	cases := []struct {
		name string
		opts archiveOpts
	}{
		{"raster root only", archiveOpts{}},
		{"raster uncompressed internals", archiveOpts{internal: CompressionNone}},
		{"raster one leaf level", archiveOpts{leafSize: 7}},
		{"vector gzip tiles two leaf levels", archiveOpts{tileType: TileTypeMVT, tileComp: CompressionGzip, leafSize: 3, leafLevels: 2}},
		{"jpeg four leaf levels", archiveOpts{tileType: TileTypeJPEG, leafSize: 2, leafLevels: 4}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := buildLayout(t, tiles, c.opts)
			r := mustOpen(t, l.bytes())
			if err := r.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			h := r.Header()
			if h.MinZoom != 0 || h.MaxZoom != 4 {
				t.Fatalf("zoom %d..%d", h.MinZoom, h.MaxZoom)
			}
			for _, tt := range tiles {
				data, found, err := r.Tile(tt.z, tt.x, tt.y)
				if err != nil || !found {
					t.Fatalf("Tile(%d,%d,%d) = found %v, err %v", tt.z, tt.x, tt.y, found, err)
				}
				if c.opts.tileComp == CompressionGzip {
					data = gunzip(t, data)
				}
				if !bytes.Equal(data, tt.data) {
					t.Fatalf("Tile(%d,%d,%d) = %x, want %x", tt.z, tt.x, tt.y, data, tt.data)
				}
			}
			// A zoom-4 tile outside the run is absent: (nil, false, nil).
			data, found, err := r.Tile(4, 15, 0)
			if data != nil || found || err != nil {
				t.Fatalf("missing tile = %v, %v, %v", data, found, err)
			}
		})
	}
}

func TestRunLengthIsEncoded(t *testing.T) {
	l := buildLayout(t, runTiles(20), archiveOpts{})
	r := mustOpen(t, l.bytes())
	if len(r.root) != 1 || r.root[0].RunLength != 20 {
		t.Fatalf("root = %+v, want one entry with run length 20", r.root)
	}
}

func TestTileOutOfRange(t *testing.T) {
	r := mustOpen(t, buildArchive(t, pyramid(1, 3), archiveOpts{}))
	for _, c := range [][3]uint32{{0, 0, 0}, {4, 0, 0}, {2, 4, 0}, {2, 0, 4}, {3, 1 << 31, 0}} {
		if _, _, err := r.Tile(uint8(c[0]), c[1], c[2]); !errors.Is(err, ErrOutOfRange) {
			t.Errorf("Tile%v err = %v, want ErrOutOfRange", c, err)
		}
	}
}

func TestMetadataParsing(t *testing.T) {
	r := mustOpen(t, buildArchive(t, pyramid(0, 3), archiveOpts{tileType: TileTypeMVT}))
	m := r.Metadata()
	if m.Name != "Test vector" || m.Attribution != "© OpenStreetMap contributors" {
		t.Fatalf("metadata = %+v", m)
	}
	want := []VectorLayer{{ID: "water", Fields: []string{"name"}, MinZoom: 0, MaxZoom: 3}, {ID: "roads", MinZoom: 1, MaxZoom: 3}}
	if len(m.VectorLayers) != 2 {
		t.Fatalf("layers = %+v", m.VectorLayers)
	}
	for i, w := range want {
		g := m.VectorLayers[i]
		if g.ID != w.ID || g.MinZoom != w.MinZoom || g.MaxZoom != w.MaxZoom || strings.Join(g.Fields, ",") != strings.Join(w.Fields, ",") {
			t.Errorf("layer %d = %+v, want %+v", i, g, w)
		}
	}
}

func TestPlainTextSanitizesAttribution(t *testing.T) {
	cases := map[string]string{
		`<script>alert(1)</script><a href="x" onclick="steal()">© OSM</a>`: "alert(1)© OSM",
		"A &amp; B\n\t<b>bold</b>  \x00\x1b end":                           "A & B bold end",
		`&lt;img src=x onerror=alert(1)&gt;`:                               "<img src=x onerror=alert(1)>", // literal text, escaped later
		"<a\nhref='x'>multi\nline</a>":                                     "multi line",
		"bad utf8 \xff":                                                    "bad utf8 �",
	}
	for in, want := range cases {
		if got := plainText(in, maxAttributionRunes); got != want {
			t.Errorf("plainText(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("é", 2000)
	if got := plainText(long, maxAttributionRunes); len([]rune(got)) != maxAttributionRunes {
		t.Errorf("cap: got %d runes", len([]rune(got)))
	}
}

// Header field offsets (spec §3.1).
const (
	offRootOff, offRootLen = 8, 16
	offMetaOff, offMetaLen = 24, 32
	offLeafOff, offLeafLen = 40, 48
	offTileOff, offTileLen = 56, 64
)

func putU64(b []byte, off int, v uint64) []byte {
	binary.LittleEndian.PutUint64(b[off:], v)
	return b
}

func putI32(b []byte, off int, v int32) []byte {
	binary.LittleEndian.PutUint32(b[off:], uint32(v))
	return b
}

func setByte(b []byte, off int, v byte) []byte {
	b[off] = v
	return b
}

func uvarints(vs ...uint64) []byte {
	var b []byte
	for _, v := range vs {
		b = binary.AppendUvarint(b, v)
	}
	return b
}

func TestOpenRejects(t *testing.T) {
	base := func() layout { return buildLayout(t, pyramid(0, 2), archiveOpts{}) }
	file := func() []byte { return base().bytes() }
	withRoot := func(entries []Entry) []byte {
		l := base()
		l.root = gz(t, encodeDirectory(entries))
		return l.bytes()
	}
	withRawRoot := func(raw []byte) []byte {
		l := base()
		l.root = gz(t, raw)
		return l.bytes()
	}
	withMeta := func(tt TileType, meta []byte) []byte {
		l := buildLayout(t, pyramid(0, 2), archiveOpts{tileType: tt})
		l.meta = meta
		return l.bytes()
	}
	bigTile := func() []byte {
		b := buildArchive(t, []testTile{{0, 0, 0, make([]byte, 20000)}}, archiveOpts{})
		return putU64(b, offRootOff, rootDirLimit-10)
	}
	zeros64M := gz(t, make([]byte, 64<<20))

	cases := []struct {
		name string
		file []byte
		want error
		msg  string
	}{
		{"bad magic", setByte(file(), 0, 'X'), ErrInvalid, "magic"},
		{"wrong version", setByte(file(), 7, 2), ErrUnsupported, "version 2"},
		{"truncated header", file()[:100], ErrInvalid, "shorter"},
		{"empty file", nil, ErrInvalid, "shorter"},
		{"truncated file", func() []byte { b := file(); return b[:len(b)-1] }(), ErrInvalid, "beyond"},
		{"metadata beyond EOF", putU64(file(), offMetaLen, 1<<40), ErrInvalid, "metadata section"},
		{"offset+length overflow", putU64(file(), offTileOff, math.MaxUint64-2), ErrInvalid, "tile data section"},
		{"leaf offset+length overflow", putU64(putU64(file(), offLeafOff, math.MaxUint64), offLeafLen, 2), ErrInvalid, "leaf directories section"},
		{"section overlaps header", putU64(file(), offMetaOff, 0), ErrInvalid, "overlaps the header"},
		{"empty root", putU64(file(), offRootLen, 0), ErrInvalid, "empty root"},
		{"root beyond 16 KiB", bigTile(), ErrInvalid, "16384"},
		{"internal brotli", setByte(file(), 97, 3), ErrUnsupported, "brotli internal"},
		{"internal zstd", setByte(file(), 97, 4), ErrUnsupported, "zstd internal"},
		{"internal unknown", setByte(file(), 97, 0), ErrInvalid, "unknown internal compression"},
		{"internal out of enum", setByte(file(), 97, 9), ErrInvalid, "unknown internal compression"},
		{"tile brotli", setByte(file(), 98, 3), ErrUnsupported, "brotli tile"},
		{"tile zstd", setByte(file(), 98, 4), ErrUnsupported, "zstd tile"},
		{"tile compression unknown", setByte(file(), 98, 0), ErrInvalid, "unknown tile compression"},
		{"tile type unknown", setByte(file(), 99, 0), ErrInvalid, "unknown tile type"},
		{"tile type MLT", setByte(file(), 99, 6), ErrUnsupported, "MLT"},
		{"tile type out of enum", setByte(file(), 99, 200), ErrInvalid, "unknown tile type"},
		{"min zoom above max", setByte(file(), 100, 3), ErrInvalid, "zoom range"},
		{"max zoom above 24", setByte(file(), 101, 25), ErrInvalid, "zoom range"},
		{"lon below -180", putI32(file(), 102, -1800000001), ErrInvalid, "bounds outside"},
		{"lat above 90", putI32(file(), 114, 900000001), ErrInvalid, "bounds outside"},
		{"int32 extreme bound", putI32(file(), 106, math.MinInt32), ErrInvalid, "bounds outside"},
		{"min lon above max lon", putI32(putI32(file(), 102, 50e7), 110, 40e7), ErrInvalid, "minimum exceeds"},
		{"center outside bounds", putI32(putI32(file(), 106, 0), 123, -10e7), ErrInvalid, "center"},
		{"metadata not an object", withMeta(TileTypePNG, gz(t, []byte(`[1,2]`))), ErrInvalid, "JSON object"},
		{"metadata null", withMeta(TileTypePNG, gz(t, []byte(`null`))), ErrInvalid, "JSON object"},
		{"metadata garbage", withMeta(TileTypePNG, gz(t, []byte(`{"name":`))), ErrInvalid, "JSON object"},
		{"metadata not gzip", withMeta(TileTypePNG, []byte(`{}`)), ErrInvalid, "gzip"},
		{"metadata decompression bomb", withMeta(TileTypePNG, zeros64M), ErrInvalid, "exceeds"},
		{"metadata too long", withMeta(TileTypePNG, make([]byte, maxMetaBytes+1)), ErrInvalid, "metadata of"},
		{"vector without vector_layers", withMeta(TileTypeMVT, gz(t, []byte(`{"name":"x"}`))), ErrInvalid, "vector_layers"},
		{"vector with unsafe layer ids", withMeta(TileTypeMVT, gz(t, []byte(`{"vector_layers":[{"id":""},{"id":"a\u0001b"},{"fields":{}},7]}`))), ErrInvalid, "vector_layers"},
		{"vector with empty metadata", withMeta(TileTypeMVT, nil), ErrInvalid, "vector_layers"},
		{"directory count zero", withRawRoot(uvarints(0)), ErrInvalid, "no entries"},
		{"forged huge entry count", withRawRoot(uvarints(1<<40, 1, 1, 1, 1)), ErrInvalid, "entry count"},
		{"entry count beyond data", withRawRoot(append(uvarints(1000), make([]byte, 100)...)), ErrInvalid, "entry count"},
		{"truncated varint", withRawRoot([]byte{0x80}), ErrInvalid, "varint"},
		{"non-increasing ids", withRoot([]Entry{{1, 0, 1, 1}, {1, 1, 1, 1}}), ErrInvalid, "strictly increasing"},
		{"tile id overflow", withRawRoot(uvarints(2, math.MaxUint64, 2, 1, 1, 1, 1, 1, 1)), ErrInvalid, "overflows"},
		{"zero length", withRoot([]Entry{{0, 0, 0, 1}}), ErrInvalid, "length 0"},
		{"run length too large", withRawRoot(uvarints(1, 0, 1<<33, 1, 1)), ErrInvalid, "run length"},
		{"first offset relative", withRawRoot(uvarints(1, 0, 1, 1, 0)), ErrInvalid, "relative offset"},
		{"trailing bytes", withRawRoot(append(encodeDirectory([]Entry{{0, 0, 1, 1}}), 0)), ErrInvalid, "trailing"},
		{"root not gzip", func() []byte { l := base(); l.root = encodeDirectory([]Entry{{0, 0, 1, 1}}); return l.bytes() }(), ErrInvalid, "gzip"},
		{"leaf pointer outside section", withRoot([]Entry{{0, 1000, 10, 0}}), ErrInvalid, "leaf section"},
		{"tile beyond tile section", withRoot([]Entry{{0, 5, 1000, 1}}), ErrInvalid, "tile data section"},
		{"tile larger than cap", withRoot([]Entry{{0, 0, MaxTileBytes + 1, 1}}), ErrInvalid, "cap"},
		{"overlapping runs", withRoot([]Entry{{0, 0, 1, 3}, {1, 0, 1, 1}}), ErrInvalid, "overlaps"},
		{"tile id beyond max zoom", withRoot([]Entry{{0, 0, 1, 1}, {firstID(3), 0, 1, 1}}), ErrInvalid, "outside the range"},
		{"run beyond max zoom", withRoot([]Entry{{firstID(3) - 1, 0, 1, 2}}), ErrInvalid, "exceeds the zoom range"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := openBytes(c.file)
			if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.msg) {
				t.Fatalf("err = %v, want %v containing %q", err, c.want, c.msg)
			}
		})
	}
}

func TestDecompressBomb(t *testing.T) {
	_, err := decompress(gz(t, make([]byte, 64<<20)), CompressionGzip, maxDirBytes)
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("err = %v", err)
	}
	// Exactly at the cap is accepted.
	out, err := decompress(gz(t, make([]byte, 1024)), CompressionGzip, 1024)
	if err != nil || len(out) != 1024 {
		t.Fatalf("at cap: %d bytes, %v", len(out), err)
	}
}

// leafLayout builds an archive with internal compression none whose root
// and leaf section are given verbatim.
func leafLayout(t *testing.T, root []Entry, leaves []byte) []byte {
	l := buildLayout(t, pyramid(0, 2), archiveOpts{internal: CompressionNone})
	l.root = encodeDirectory(root)
	l.leaves = leaves
	return l.bytes()
}

func TestValidateRejectsLeaves(t *testing.T) {
	selfLeaf := encodeDirectory([]Entry{{0, 0, 5, 0}}) // points at itself
	if len(selfLeaf) != 5 {
		t.Fatalf("self leaf is %d bytes", len(selfLeaf))
	}
	bomb := gz(t, make([]byte, 64<<20))
	bombFile := func() []byte {
		l := buildLayout(t, pyramid(0, 2), archiveOpts{})
		l.root = gz(t, encodeDirectory([]Entry{{0, 0, uint32(len(bomb)), 0}}))
		l.leaves = bomb
		return l.bytes()
	}
	deep := buildArchive(t, pyramid(0, 5), archiveOpts{leafSize: 2, leafLevels: 5})
	outOfRange := encodeDirectory([]Entry{{1, 0, 1, 1}})

	cases := []struct {
		name string
		file []byte
		z    uint8
		x, y uint32
		msg  string
	}{
		{"leaf cycle", leafLayout(t, []Entry{{0, 0, 5, 0}}, selfLeaf), 0, 0, 0, "deeper than 4"},
		{"leaf depth 5", deep, 5, 31, 31, "deeper than 4"},
		{"leaf decompression bomb", bombFile(), 0, 0, 0, "exceeds"},
		{"leaf ids before parent range", leafLayout(t, []Entry{{0, 0, 1, 1}, {2, 0, uint32(len(outOfRange)), 0}}, outOfRange), 1, 0, 1, "outside the range"},
		{"leaf not decodable", leafLayout(t, []Entry{{0, 0, 3, 0}}, []byte{1, 2, 3}), 0, 0, 0, "entry count"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := mustOpen(t, c.file)
			if err := r.Validate(); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.msg) {
				t.Fatalf("Validate err = %v, want %q", err, c.msg)
			}
			if _, _, err := r.Tile(c.z, c.x, c.y); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Tile err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestLeafCacheIsBounded(t *testing.T) {
	c := leafCache{max: 10 * entryBytes}
	for i := 0; i < 5; i++ {
		c.put(leafKey{off: uint64(i)}, make([]Entry, 3))
	}
	if c.used > c.max || c.ll.Len() != 3 {
		t.Fatalf("used %d of %d with %d items", c.used, c.max, c.ll.Len())
	}
	if _, ok := c.get(leafKey{off: 0}); ok {
		t.Fatal("oldest entry was not evicted")
	}
	if _, ok := c.get(leafKey{off: 4}); !ok {
		t.Fatal("newest entry missing")
	}
	c.put(leafKey{off: 99}, make([]Entry, 11)) // larger than the cache: not stored
	if _, ok := c.get(leafKey{off: 99}); ok {
		t.Fatal("oversized directory was cached")
	}
}
