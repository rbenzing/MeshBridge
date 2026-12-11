package maps

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

// FuzzOpen feeds arbitrary bytes as an archive: Open, Validate and Tile must
// return errors, never panic, hang or allocate without bound.
func FuzzOpen(f *testing.F) {
	f.Add(buildArchive(f, pyramid(0, 2), archiveOpts{}))
	f.Add(buildArchive(f, pyramid(0, 2), archiveOpts{internal: CompressionNone, leafSize: 3}))
	f.Add(buildArchive(f, pyramid(0, 3), archiveOpts{tileType: TileTypeMVT, tileComp: CompressionGzip, leafSize: 2, leafLevels: 2}))
	f.Add(buildArchive(f, append(pyramid(1, 2), runTiles(8)...), archiveOpts{internal: CompressionNone, leafSize: 2, leafLevels: 4}))
	if b, err := os.ReadFile("testdata/test_fixture_1.pmtiles"); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := openBytes(b)
		if err != nil {
			return
		}
		_ = r.Validate()
		h := r.Header()
		for z := h.MinZoom; z <= h.MaxZoom && z <= h.MinZoom+4; z++ {
			n := uint32(1) << z
			for _, xy := range [][2]uint32{{0, 0}, {n - 1, n - 1}, {n / 2, n / 3}, {n - 1, 0}} {
				data, found, err := r.Tile(z, xy[0], xy[1])
				if err == nil && found == (data == nil) {
					t.Fatalf("Tile: found=%v with %d bytes", found, len(data))
				}
				if len(data) > MaxTileBytes {
					t.Fatalf("Tile returned %d bytes", len(data))
				}
			}
		}
	})
}

// FuzzDirectory checks the directory decoder directly, raw and gzip-wrapped:
// accepted directories satisfy the spec invariants and round-trip through
// the spec A.1 encoder.
func FuzzDirectory(f *testing.F) {
	f.Add(encodeDirectory([]Entry{{0, 0, 10, 1}, {1, 10, 5, 3}, {9, 0, 7, 0}}))
	f.Add(encodeDirectory([]Entry{{5, 1337, 42, 1}}))
	f.Add(gz(f, encodeDirectory([]Entry{{0, 0, 1, 1}, {4, 1, 1, 1}})))
	f.Add(uvarints(1<<40, 1, 1, 1, 1))
	f.Add([]byte{0x80})
	h := Header{LeafLength: 1 << 20, TileDataLength: 1 << 20}
	f.Fuzz(func(t *testing.T, b []byte) {
		check := func(b []byte) {
			entries, err := decodeDirectory(b)
			if err != nil {
				return
			}
			if len(entries) == 0 || len(entries) > len(b)/4 {
				t.Fatalf("%d entries from %d bytes", len(entries), len(b))
			}
			for i, e := range entries {
				if e.Length == 0 || (i > 0 && e.TileID <= entries[i-1].TileID) {
					t.Fatalf("invariant broken at %d: %+v", i, e)
				}
			}
			again, err := decodeDirectory(encodeDirectory(entries))
			if err != nil || !reflect.DeepEqual(again, entries) {
				t.Fatalf("round trip: %v", err)
			}
			_ = checkEntries(entries, &h, 0, firstID(MaxZoomLevel+1))
		}
		check(b)
		if out, err := decompress(b, CompressionGzip, maxDirBytes); err == nil && !bytes.Equal(out, b) {
			check(out)
		}
	})
}
