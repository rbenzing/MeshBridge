package maps

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"sort"
	"testing"
)

// This file is a minimal PMTiles v3 writer used only by tests. It follows
// spec appendix A.1 for directories and §3 for the header.

type testTile struct {
	z    uint8
	x, y uint32
	data []byte
}

type archiveOpts struct {
	tileType   TileType    // default PNG
	tileComp   Compression // default none
	internal   Compression // default gzip
	leafSize   int         // entries per leaf directory; 0 = root only
	leafLevels int         // leaf levels to build when leafSize > 0 (default 1)
	meta       string      // metadata JSON; default chosen by tile type
}

const testVectorMeta = `{"name":"Test vector","attribution":"<a href=\"https://www.openstreetmap.org/copyright\">&copy; OpenStreetMap contributors</a>","vector_layers":[{"id":"water","fields":{"name":"String"}},{"id":"roads","minzoom":1,"maxzoom":3}]}`

const testRasterMeta = `{"name":"Test raster","attribution":"&copy; Test Imagery"}`

func gz(t testing.TB, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func compressAs(t testing.TB, b []byte, c Compression) []byte {
	if c == CompressionGzip {
		return gz(t, b)
	}
	return b
}

// encodeDirectory serializes entries per spec appendix A.1 (uncompressed).
func encodeDirectory(entries []Entry) []byte {
	var b []byte
	b = binary.AppendUvarint(b, uint64(len(entries)))
	var last uint64
	for _, e := range entries {
		b = binary.AppendUvarint(b, e.TileID-last)
		last = e.TileID
	}
	for _, e := range entries {
		b = binary.AppendUvarint(b, uint64(e.RunLength))
	}
	for _, e := range entries {
		b = binary.AppendUvarint(b, uint64(e.Length))
	}
	var next uint64
	for i, e := range entries {
		if i > 0 && e.Offset == next {
			b = binary.AppendUvarint(b, 0)
		} else {
			b = binary.AppendUvarint(b, e.Offset+1)
		}
		next = e.Offset + uint64(e.Length)
	}
	return b
}

func encodeHeader(h Header) []byte {
	b := make([]byte, HeaderSize)
	copy(b, "PMTiles")
	b[7] = 3
	le := binary.LittleEndian
	for i, v := range []uint64{h.RootOffset, h.RootLength, h.MetadataOffset, h.MetadataLength,
		h.LeafOffset, h.LeafLength, h.TileDataOffset, h.TileDataLength,
		h.AddressedTiles, h.TileEntries, h.TileContents} {
		le.PutUint64(b[8+8*i:], v)
	}
	if h.Clustered {
		b[96] = 1
	}
	b[97], b[98], b[99] = byte(h.InternalCompression), byte(h.TileCompression), byte(h.TileType)
	b[100], b[101] = h.MinZoom, h.MaxZoom
	for i, v := range []int32{h.MinLonE7, h.MinLatE7, h.MaxLonE7, h.MaxLatE7} {
		le.PutUint32(b[102+4*i:], uint32(v))
	}
	b[118] = h.CenterZoom
	le.PutUint32(b[119:], uint32(h.CenterLonE7))
	le.PutUint32(b[123:], uint32(h.CenterLatE7))
	return b
}

// layout is an archive before assembly; sections are already compressed.
type layout struct {
	h                         Header
	root, meta, leaves, tiles []byte
}

// bytes places the sections in spec order and fills in their offsets.
func (l layout) bytes() []byte {
	h := l.h
	off := uint64(HeaderSize)
	place := func(sec []byte, o, n *uint64) {
		*o, *n = off, uint64(len(sec))
		off += uint64(len(sec))
	}
	place(l.root, &h.RootOffset, &h.RootLength)
	place(l.meta, &h.MetadataOffset, &h.MetadataLength)
	place(l.leaves, &h.LeafOffset, &h.LeafLength)
	place(l.tiles, &h.TileDataOffset, &h.TileDataLength)
	if len(l.leaves) == 0 {
		h.LeafOffset = 0
	}
	out := encodeHeader(h)
	for _, sec := range [][]byte{l.root, l.meta, l.leaves, l.tiles} {
		out = append(out, sec...)
	}
	return out
}

func defaultHeader(o archiveOpts) Header {
	return Header{
		InternalCompression: o.internal,
		TileCompression:     o.tileComp,
		TileType:            o.tileType,
		MinLonE7:            -180e7, MinLatE7: -85e7, MaxLonE7: 180e7, MaxLatE7: 85e7,
		CenterLonE7: 10e7, CenterLatE7: 20e7, CenterZoom: 2,
	}
}

func (o *archiveOpts) fill() {
	if o.tileType == 0 {
		o.tileType = TileTypePNG
	}
	if o.tileComp == 0 {
		o.tileComp = CompressionNone
	}
	if o.internal == 0 {
		o.internal = CompressionGzip
	}
	if o.meta == "" {
		o.meta = testRasterMeta
		if o.tileType == TileTypeMVT {
			o.meta = testVectorMeta
		}
	}
	if o.leafSize > 0 && o.leafLevels == 0 {
		o.leafLevels = 1
	}
}

// buildLayout writes tiles into a layout. Consecutive tile IDs with equal
// data share one entry (run length > 1).
func buildLayout(t testing.TB, tiles []testTile, o archiveOpts) layout {
	t.Helper()
	o.fill()
	sorted := append([]testTile(nil), tiles...)
	sort.Slice(sorted, func(i, j int) bool {
		return TileID(sorted[i].z, sorted[i].x, sorted[i].y) < TileID(sorted[j].z, sorted[j].x, sorted[j].y)
	})
	l := layout{h: defaultHeader(o)}
	l.h.MinZoom, l.h.MaxZoom = sorted[0].z, sorted[0].z
	var entries []Entry
	var prevData []byte
	for _, tt := range sorted {
		l.h.MinZoom, l.h.MaxZoom = min(l.h.MinZoom, tt.z), max(l.h.MaxZoom, tt.z)
		id := TileID(tt.z, tt.x, tt.y)
		if n := len(entries); n > 0 && entries[n-1].TileID+uint64(entries[n-1].RunLength) == id && bytes.Equal(prevData, tt.data) {
			entries[n-1].RunLength++
			continue
		}
		data := compressAs(t, tt.data, o.tileComp)
		entries = append(entries, Entry{TileID: id, Offset: uint64(len(l.tiles)), Length: uint32(len(data)), RunLength: 1})
		l.tiles = append(l.tiles, data...)
		prevData = tt.data
	}
	for level := 0; o.leafSize > 0 && level < o.leafLevels; level++ {
		var pointers []Entry
		for start := 0; start < len(entries); start += o.leafSize {
			chunk := entries[start:min(start+o.leafSize, len(entries))]
			leaf := compressAs(t, encodeDirectory(chunk), o.internal)
			pointers = append(pointers, Entry{TileID: chunk[0].TileID, Offset: uint64(len(l.leaves)), Length: uint32(len(leaf))})
			l.leaves = append(l.leaves, leaf...)
		}
		entries = pointers
	}
	l.root = compressAs(t, encodeDirectory(entries), o.internal)
	l.meta = compressAs(t, []byte(o.meta), o.internal)
	return l
}

func buildArchive(t testing.TB, tiles []testTile, o archiveOpts) []byte {
	return buildLayout(t, tiles, o).bytes()
}

// pyramid returns every tile of zooms minZ..maxZ, each with distinct data.
func pyramid(minZ, maxZ uint8) []testTile {
	var tiles []testTile
	for z := minZ; z <= maxZ; z++ {
		for x := uint32(0); x < 1<<z; x++ {
			for y := uint32(0); y < 1<<z; y++ {
				tiles = append(tiles, testTile{z, x, y, tileBytes(z, x, y)})
			}
		}
	}
	return tiles
}

func tileBytes(z uint8, x, y uint32) []byte {
	return []byte{byte(z), byte(x), byte(x >> 8), byte(y), byte(y >> 8), 0xAB}
}
