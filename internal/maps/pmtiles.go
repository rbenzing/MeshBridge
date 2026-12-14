package maps

import (
	"bytes"
	"compress/gzip"
	"container/list"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"sync"
)

// Format limits. Values marked "spec" come from the PMTiles v3 specification;
// the others are local safety caps.
const (
	HeaderSize   = 127     // spec §3
	rootDirLimit = 16384   // spec §2/§4: header + root directory within the first 16 KiB
	MaxZoomLevel = 24      // highest zoom accepted in a header
	MaxTileBytes = 4 << 20 // largest single tile served
	// MaxDecodedTileBytes caps a gzip tile decompressed for DecodedHandler.
	MaxDecodedTileBytes = 16 << 20
	maxLeafBytes        = 4 << 20  // largest compressed leaf directory
	maxDirBytes         = 16 << 20 // largest decompressed directory
	maxDirCount         = 1 << 20  // most entries in one directory
	maxMetaBytes        = 1 << 20  // largest metadata, compressed and decompressed
	maxLeafDepth        = 4        // most leaf levels below the root

	maxValidateEntries = 50_000_000 // total entries walked by Validate
	maxValidateDirs    = 1_000_000  // total directories walked by Validate
	leafCacheBytes     = 8 << 20    // decoded leaf directories cached per Reader
	entryBytes         = 24         // in-memory size of Entry, for cache accounting
)

var (
	// ErrInvalid reports an archive that violates the PMTiles v3 spec or a
	// safety limit of this package.
	ErrInvalid = errors.New("maps: invalid PMTiles archive")
	// ErrUnsupported reports a valid archive using a feature this package
	// does not implement (brotli/zstd compression, unknown tile types).
	ErrUnsupported = errors.New("maps: unsupported PMTiles archive")
	// ErrOutOfRange reports tile coordinates outside the archive's zoom
	// range or outside the 2^z x 2^z grid.
	ErrOutOfRange = errors.New("maps: tile coordinates out of range")
)

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func unsupportedf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrUnsupported}, args...)...)
}

// Compression is the spec §3.3 compression enum.
type Compression uint8

// Compression values (spec §3.3).
const (
	CompressionUnknown Compression = 0
	CompressionNone    Compression = 1
	CompressionGzip    Compression = 2
	CompressionBrotli  Compression = 3
	CompressionZstd    Compression = 4
)

// TileType is the spec §3.2 tile type enum.
type TileType uint8

// TileType values (spec §3.2).
const (
	TileTypeUnknown TileType = 0
	TileTypeMVT     TileType = 1
	TileTypePNG     TileType = 2
	TileTypeJPEG    TileType = 3
	TileTypeWebP    TileType = 4
	TileTypeAVIF    TileType = 5
	TileTypeMLT     TileType = 6
)

// Format returns the short format name used in Package.Format.
func (t TileType) Format() string {
	switch t {
	case TileTypeMVT:
		return "mvt"
	case TileTypePNG:
		return "png"
	case TileTypeJPEG:
		return "jpeg"
	case TileTypeWebP:
		return "webp"
	case TileTypeAVIF:
		return "avif"
	}
	return ""
}

// ContentType returns the HTTP media type of tiles of this type.
func (t TileType) ContentType() string {
	switch t {
	case TileTypeMVT:
		return "application/vnd.mapbox-vector-tile"
	case TileTypePNG:
		return "image/png"
	case TileTypeJPEG:
		return "image/jpeg"
	case TileTypeWebP:
		return "image/webp"
	case TileTypeAVIF:
		return "image/avif"
	}
	return "application/octet-stream"
}

// Header is the decoded 127-byte PMTiles v3 header (spec §3). Positions are
// in degrees * 10^7 as stored (spec §3.4).
type Header struct {
	RootOffset, RootLength         uint64
	MetadataOffset, MetadataLength uint64
	LeafOffset, LeafLength         uint64
	TileDataOffset, TileDataLength uint64
	AddressedTiles                 uint64
	TileEntries                    uint64
	TileContents                   uint64
	Clustered                      bool
	InternalCompression            Compression
	TileCompression                Compression
	TileType                       TileType
	MinZoom, MaxZoom               uint8
	MinLonE7, MinLatE7             int32
	MaxLonE7, MaxLatE7             int32
	CenterZoom                     uint8
	CenterLonE7, CenterLatE7       int32
}

// ParseHeader decodes and validates the header against the file size.
func ParseHeader(b []byte, fileSize uint64) (Header, error) {
	if len(b) < HeaderSize || fileSize < HeaderSize {
		return Header{}, invalidf("file is shorter than the %d-byte header", HeaderSize)
	}
	// §3.2 Magic Number and Version.
	if string(b[:7]) != "PMTiles" {
		return Header{}, invalidf("bad magic number")
	}
	if b[7] != 3 {
		return Header{}, unsupportedf("PMTiles version %d (only version 3 is supported)", b[7])
	}
	le := binary.LittleEndian
	u64 := func(off int) uint64 { return le.Uint64(b[off:]) }
	i32 := func(off int) int32 { return int32(le.Uint32(b[off:])) }
	h := Header{
		RootOffset: u64(8), RootLength: u64(16),
		MetadataOffset: u64(24), MetadataLength: u64(32),
		LeafOffset: u64(40), LeafLength: u64(48),
		TileDataOffset: u64(56), TileDataLength: u64(64),
		AddressedTiles: u64(72), TileEntries: u64(80), TileContents: u64(88),
		Clustered:           b[96] == 1,
		InternalCompression: Compression(b[97]),
		TileCompression:     Compression(b[98]),
		TileType:            TileType(b[99]),
		MinZoom:             b[100], MaxZoom: b[101],
		MinLonE7: i32(102), MinLatE7: i32(106),
		MaxLonE7: i32(110), MaxLatE7: i32(114),
		CenterZoom:  b[118],
		CenterLonE7: i32(119), CenterLatE7: i32(123),
	}
	return h, h.validate(fileSize)
}

func (h Header) validate(size uint64) error {
	// §2: every section lies inside the file, after the header.
	sections := []struct {
		name     string
		off, len uint64
	}{
		{"root directory", h.RootOffset, h.RootLength},
		{"metadata", h.MetadataOffset, h.MetadataLength},
		{"leaf directories", h.LeafOffset, h.LeafLength},
		{"tile data", h.TileDataOffset, h.TileDataLength},
	}
	for _, s := range sections {
		end := s.off + s.len
		if end < s.off || end > size {
			return invalidf("%s section (offset %d, length %d) extends beyond the %d-byte file", s.name, s.off, s.len, size)
		}
		if s.len > 0 && s.off < HeaderSize {
			return invalidf("%s section overlaps the header", s.name)
		}
	}
	// §4.2: a directory has at least one entry; §2/§4: root within 16 KiB.
	if h.RootLength == 0 {
		return invalidf("empty root directory")
	}
	if h.RootOffset+h.RootLength > rootDirLimit {
		return invalidf("root directory ends at byte %d, beyond the first %d bytes", h.RootOffset+h.RootLength, rootDirLimit)
	}
	if err := checkCompression("internal", h.InternalCompression); err != nil {
		return err
	}
	if err := checkCompression("tile", h.TileCompression); err != nil {
		return err
	}
	// §3.2 Tile Type.
	switch {
	case h.TileType >= TileTypeMVT && h.TileType <= TileTypeAVIF:
	case h.TileType == TileTypeMLT:
		return unsupportedf("MapLibre Vector Tile (MLT) tiles")
	default:
		return invalidf("unknown tile type %d", h.TileType)
	}
	// §3.2 Min/Max Zoom.
	if h.MinZoom > h.MaxZoom || h.MaxZoom > MaxZoomLevel {
		return invalidf("zoom range %d..%d (must satisfy 0 <= min <= max <= %d)", h.MinZoom, h.MaxZoom, MaxZoomLevel)
	}
	// §3.4 Position: bounds within WGS84 and ordered.
	const lonMax, latMax = 180 * 1e7, 90 * 1e7
	inLon := func(v int32) bool { return v >= -lonMax && v <= lonMax }
	inLat := func(v int32) bool { return v >= -latMax && v <= latMax }
	if !inLon(h.MinLonE7) || !inLon(h.MaxLonE7) || !inLat(h.MinLatE7) || !inLat(h.MaxLatE7) {
		return invalidf("bounds outside [-180,180] x [-90,90]")
	}
	if h.MinLonE7 > h.MaxLonE7 || h.MinLatE7 > h.MaxLatE7 {
		return invalidf("bounds minimum exceeds maximum")
	}
	if h.hasCenter() &&
		(h.CenterLonE7 < h.MinLonE7 || h.CenterLonE7 > h.MaxLonE7 || h.CenterLatE7 < h.MinLatE7 || h.CenterLatE7 > h.MaxLatE7) {
		return invalidf("center position lies outside the bounds")
	}
	return nil
}

func (h Header) hasCenter() bool { return h.CenterLonE7 != 0 || h.CenterLatE7 != 0 }

// checkCompression enforces the spec §3.3 enum, accepting only what the
// standard library can decode.
func checkCompression(what string, c Compression) error {
	switch c {
	case CompressionNone, CompressionGzip:
		return nil
	case CompressionBrotli:
		return unsupportedf("brotli %s compression (no standard-library decoder; re-create the archive with gzip)", what)
	case CompressionZstd:
		return unsupportedf("zstd %s compression (no standard-library decoder; re-create the archive with gzip)", what)
	}
	return invalidf("unknown %s compression %d", what, c)
}

// TileID returns the spec §4.1 tile ID: tiles of all lower zooms followed
// by the position of (x, y) on the zoom-z Hilbert curve. z must be <= 31.
func TileID(z uint8, x, y uint32) uint64 {
	n := uint64(1) << z
	xx, yy := uint64(x), uint64(y)
	var d uint64
	for s := n / 2; s > 0; s /= 2 {
		var rx, ry uint64
		if xx&s != 0 {
			rx = 1
		}
		if yy&s != 0 {
			ry = 1
		}
		d += s * s * ((3 * rx) ^ ry)
		if ry == 0 { // rotate the quadrant
			if rx == 1 {
				xx, yy = n-1-xx, n-1-yy
			}
			xx, yy = yy, xx
		}
	}
	return firstID(z) + d
}

// firstID is the ID of the first tile at zoom z: (4^z - 1) / 3.
func firstID(z uint8) uint64 { return (uint64(1)<<(2*uint64(z)) - 1) / 3 }

// Entry is one directory entry (spec §4.1). RunLength 0 marks a leaf
// directory pointer.
type Entry struct {
	TileID    uint64
	Offset    uint64
	Length    uint32
	RunLength uint32
}

// decodeDirectory parses a decompressed directory (spec §4.2/§4.3). It
// rejects empty directories, entry counts the input cannot hold,
// non-increasing tile IDs, zero lengths, oversized values and trailing bytes.
func decodeDirectory(b []byte) ([]Entry, error) {
	next := func() (uint64, error) {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return 0, invalidf("truncated or overlong varint in directory")
		}
		b = b[n:]
		return v, nil
	}
	count, err := next()
	if err != nil {
		return nil, err
	}
	// Each entry takes at least four one-byte varints, so a forged count
	// cannot force an allocation larger than the input justifies.
	if count == 0 {
		return nil, invalidf("directory has no entries")
	}
	if count > maxDirCount || count > uint64(len(b))/4 {
		return nil, invalidf("directory entry count %d exceeds what %d bytes can hold (cap %d)", count, len(b), maxDirCount)
	}
	entries := make([]Entry, count)
	var last uint64
	for i := range entries {
		delta, err := next()
		if err != nil {
			return nil, err
		}
		if i > 0 && delta == 0 {
			return nil, invalidf("directory tile IDs are not strictly increasing")
		}
		if last+delta < last {
			return nil, invalidf("directory tile ID overflows")
		}
		last += delta
		entries[i].TileID = last
	}
	for i := range entries {
		v, err := next()
		if err != nil {
			return nil, err
		}
		if v > math.MaxUint32 {
			return nil, invalidf("run length %d too large", v)
		}
		entries[i].RunLength = uint32(v)
	}
	for i := range entries {
		v, err := next()
		if err != nil {
			return nil, err
		}
		if v == 0 || v > math.MaxUint32 {
			return nil, invalidf("entry length %d out of range", v)
		}
		entries[i].Length = uint32(v)
	}
	for i := range entries {
		v, err := next()
		if err != nil {
			return nil, err
		}
		switch {
		case v > 0:
			entries[i].Offset = v - 1
		case i == 0:
			return nil, invalidf("first directory entry uses a relative offset")
		default:
			prev := entries[i-1]
			off := prev.Offset + uint64(prev.Length)
			if off < prev.Offset {
				return nil, invalidf("directory offset overflows")
			}
			entries[i].Offset = off
		}
	}
	if len(b) != 0 {
		return nil, invalidf("%d trailing bytes after directory", len(b))
	}
	return entries, nil
}

// checkEntries verifies a decoded directory against the header: tile IDs
// within [lo, hi), runs not overlapping the next entry, leaf pointers inside
// the leaf section and tiles inside the tile data section (spec §4.1).
func checkEntries(entries []Entry, h *Header, lo, hi uint64) error {
	if entries[0].TileID < lo || entries[len(entries)-1].TileID >= hi {
		return invalidf("directory tile IDs outside the range [%d, %d) of its parent", lo, hi)
	}
	for i, e := range entries {
		if e.RunLength == 0 {
			if e.Length > maxLeafBytes {
				return invalidf("leaf directory of %d bytes exceeds the %d-byte cap", e.Length, maxLeafBytes)
			}
			if !within(e.Offset, uint64(e.Length), h.LeafLength) {
				return invalidf("leaf directory pointer (offset %d, length %d) outside the leaf section", e.Offset, e.Length)
			}
			continue
		}
		if e.Length > MaxTileBytes {
			return invalidf("tile of %d bytes exceeds the %d-byte cap", e.Length, MaxTileBytes)
		}
		if !within(e.Offset, uint64(e.Length), h.TileDataLength) {
			return invalidf("tile (offset %d, length %d) outside the tile data section", e.Offset, e.Length)
		}
		end := e.TileID + uint64(e.RunLength) // no overflow: TileID < hi <= 2^50
		if end > hi || (i+1 < len(entries) && end > entries[i+1].TileID) {
			return invalidf("tile run at ID %d overlaps the next entry or exceeds the zoom range", e.TileID)
		}
	}
	return nil
}

func within(off, length, sectionLen uint64) bool {
	end := off + length
	return end >= off && end <= sectionLen
}

// decompress applies the internal compression with a hard output cap; it
// fails instead of truncating when the cap would be exceeded.
func decompress(b []byte, c Compression, limit int) ([]byte, error) {
	if c == CompressionNone {
		if len(b) > limit {
			return nil, invalidf("section of %d bytes exceeds the %d-byte cap", len(b), limit)
		}
		return b, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, invalidf("gzip: %v", err)
	}
	out, err := io.ReadAll(io.LimitReader(zr, int64(limit)+1))
	if err != nil {
		return nil, invalidf("gzip: %v", err)
	}
	if len(out) > limit {
		return nil, invalidf("decompressed section exceeds the %d-byte cap", limit)
	}
	return out, nil
}

// Reader reads tiles from a PMTiles v3 archive. It is safe for concurrent
// use if the underlying io.ReaderAt is (os.File is).
type Reader struct {
	ra    io.ReaderAt
	h     Header
	root  []Entry
	meta  Metadata
	cache leafCache
}

// Open parses and validates the header, root directory and metadata. Leaf
// directories are checked lazily by Tile and exhaustively by Validate.
func Open(ra io.ReaderAt, size int64) (*Reader, error) {
	if size < HeaderSize {
		return nil, invalidf("file is shorter than the %d-byte header", HeaderSize)
	}
	r := &Reader{ra: ra, cache: leafCache{max: leafCacheBytes}}
	buf, err := r.read(0, HeaderSize)
	if err != nil {
		return nil, err
	}
	if r.h, err = ParseHeader(buf, uint64(size)); err != nil {
		return nil, err
	}
	if buf, err = r.read(r.h.RootOffset, r.h.RootLength); err != nil {
		return nil, err
	}
	if r.root, err = r.decodeDir(buf, 0, r.idEnd()); err != nil {
		return nil, fmt.Errorf("root directory: %w", err)
	}
	if r.h.MetadataLength > maxMetaBytes {
		return nil, invalidf("metadata of %d bytes exceeds the %d-byte cap", r.h.MetadataLength, maxMetaBytes)
	}
	var meta []byte // §5: a zero-length metadata section is treated as {}
	if r.h.MetadataLength > 0 {
		if meta, err = r.read(r.h.MetadataOffset, r.h.MetadataLength); err != nil {
			return nil, err
		}
		if meta, err = decompress(meta, r.h.InternalCompression, maxMetaBytes); err != nil {
			return nil, fmt.Errorf("metadata: %w", err)
		}
	}
	if r.meta, err = parseMetadata(meta, r.h); err != nil {
		return nil, err
	}
	return r, nil
}

// Header returns the archive header.
func (r *Reader) Header() Header { return r.h }

// Metadata returns the sanitized archive metadata.
func (r *Reader) Metadata() Metadata { return r.meta }

// idEnd is one past the last tile ID allowed by the header's max zoom.
func (r *Reader) idEnd() uint64 { return firstID(r.h.MaxZoom + 1) }

// read returns length bytes at off; callers have bounded off+length by the
// file size (header validation) and length by a section cap.
func (r *Reader) read(off, length uint64) ([]byte, error) {
	buf := make([]byte, length)
	n, err := r.ra.ReadAt(buf, int64(off))
	if n == len(buf) {
		return buf, nil
	}
	if err == nil || err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return nil, fmt.Errorf("maps: read %d bytes at offset %d: %w", length, off, err)
}

func (r *Reader) decodeDir(raw []byte, lo, hi uint64) ([]Entry, error) {
	b, err := decompress(raw, r.h.InternalCompression, maxDirBytes)
	if err != nil {
		return nil, err
	}
	entries, err := decodeDirectory(b)
	if err != nil {
		return nil, err
	}
	if err := checkEntries(entries, &r.h, lo, hi); err != nil {
		return nil, err
	}
	return entries, nil
}

// readLeaf loads the leaf directory e points to; its IDs must lie in [lo, hi).
func (r *Reader) readLeaf(e Entry, lo, hi uint64) ([]Entry, error) {
	raw, err := r.read(r.h.LeafOffset+e.Offset, uint64(e.Length))
	if err != nil {
		return nil, err
	}
	dir, err := r.decodeDir(raw, lo, hi)
	if err != nil {
		return nil, fmt.Errorf("leaf directory at offset %d: %w", e.Offset, err)
	}
	return dir, nil
}

// find returns the index of the entry covering id, or -1.
func find(dir []Entry, id uint64) int {
	i := sort.Search(len(dir), func(i int) bool { return dir[i].TileID > id }) - 1
	if i < 0 {
		return -1
	}
	if e := dir[i]; e.RunLength == 0 || id-e.TileID < uint64(e.RunLength) {
		return i
	}
	return -1
}

// Tile returns the stored (still tile-compressed) bytes of tile z/x/y.
// A tile absent from the archive yields (nil, false, nil).
func (r *Reader) Tile(z uint8, x, y uint32) ([]byte, bool, error) {
	if z < r.h.MinZoom || z > r.h.MaxZoom {
		return nil, false, fmt.Errorf("%w: zoom %d outside %d..%d", ErrOutOfRange, z, r.h.MinZoom, r.h.MaxZoom)
	}
	if uint64(x) >= 1<<z || uint64(y) >= 1<<z {
		return nil, false, fmt.Errorf("%w: x=%d y=%d at zoom %d", ErrOutOfRange, x, y, z)
	}
	id := TileID(z, x, y)
	dir, lo, hi := r.root, uint64(0), r.idEnd()
	for depth := 0; ; depth++ {
		i := find(dir, id)
		if i < 0 {
			return nil, false, nil
		}
		e := dir[i]
		if e.RunLength > 0 {
			data, err := r.read(r.h.TileDataOffset+e.Offset, uint64(e.Length))
			if err != nil {
				return nil, false, err
			}
			return data, true, nil
		}
		if depth == maxLeafDepth {
			return nil, false, invalidf("leaf directories nested deeper than %d levels", maxLeafDepth)
		}
		if i+1 < len(dir) {
			hi = dir[i+1].TileID
		}
		lo = e.TileID
		key := leafKey{e.Offset, e.Length, lo, hi}
		next, ok := r.cache.get(key)
		if !ok {
			var err error
			if next, err = r.readLeaf(e, lo, hi); err != nil {
				return nil, false, err
			}
			r.cache.put(key, next)
		}
		dir = next
	}
}

// Validate walks the root and every leaf directory, checking every entry,
// so that a broken archive is rejected before it is used. Work is bounded
// by maxLeafDepth, maxValidateDirs and maxValidateEntries.
func (r *Reader) Validate() error {
	var dirs, entries int
	var walk func(dir []Entry, depth int, hi uint64) error
	walk = func(dir []Entry, depth int, hi uint64) error {
		dirs++
		entries += len(dir)
		if dirs > maxValidateDirs || entries > maxValidateEntries {
			return invalidf("archive exceeds %d directories or %d entries", maxValidateDirs, maxValidateEntries)
		}
		for i, e := range dir {
			if e.RunLength > 0 {
				continue
			}
			if depth == maxLeafDepth {
				return invalidf("leaf directories nested deeper than %d levels", maxLeafDepth)
			}
			childHi := hi
			if i+1 < len(dir) {
				childHi = dir[i+1].TileID
			}
			child, err := r.readLeaf(e, e.TileID, childHi)
			if err != nil {
				return err
			}
			if err := walk(child, depth+1, childHi); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(r.root, 0, r.idEnd())
}

// leafCache is a small LRU of decoded leaf directories, bounded by bytes.
type leafKey struct {
	off    uint64
	length uint32
	lo, hi uint64
}

type leafItem struct {
	key leafKey
	dir []Entry
}

type leafCache struct {
	mu   sync.Mutex
	max  int
	used int
	ll   list.List
	m    map[leafKey]*list.Element
}

func (c *leafCache) get(k leafKey) ([]Entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.m[k]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(*leafItem).dir, true
}

func (c *leafCache) put(k leafKey, dir []Entry) {
	size := len(dir) * entryBytes
	if size > c.max {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[leafKey]*list.Element)
	}
	if _, ok := c.m[k]; ok {
		return
	}
	c.m[k] = c.ll.PushFront(&leafItem{k, dir})
	c.used += size
	for c.used > c.max {
		el := c.ll.Back()
		it := el.Value.(*leafItem)
		c.ll.Remove(el)
		delete(c.m, it.key)
		c.used -= len(it.dir) * entryBytes
	}
}
