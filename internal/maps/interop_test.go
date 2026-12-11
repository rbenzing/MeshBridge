package maps

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
)

// TestReferenceFixture opens a PMTiles archive written by the official
// tooling (see testdata/PROVENANCE) to guard the Hilbert and directory code
// against real files rather than only this package's own test writer.
func TestReferenceFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/test_fixture_1.pmtiles")
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != "f3f65093582c81625cdfab11b3d1a27c2fb6aadcf8bd9802b2ad694d4d7cdca5" {
		t.Fatalf("fixture changed: sha256 %x (update testdata/PROVENANCE)", sum)
	}
	r := mustOpen(t, b)
	if err := r.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	h := r.Header()
	if h.TileType != TileTypeMVT || h.TileCompression != CompressionGzip || h.InternalCompression != CompressionGzip ||
		h.MinZoom != 0 || h.MaxZoom != 0 {
		t.Fatalf("header = %+v", h)
	}
	m := r.Metadata()
	if m.Name != "test_fixture_1.pmtiles" || len(m.VectorLayers) != 1 || m.VectorLayers[0].ID != "test_fixture_1pmtiles" {
		t.Fatalf("metadata = %+v", m)
	}
	data, found, err := r.Tile(0, 0, 0)
	if err != nil || !found {
		t.Fatalf("Tile(0,0,0) = %v, %v", found, err)
	}
	// The archive holds exactly one tile, so it spans the tile section.
	if uint64(len(data)) != h.TileDataLength || data[0] != 0x1f || data[1] != 0x8b {
		t.Fatalf("tile is %d bytes starting %x; want %d gzip bytes", len(data), data[:2], h.TileDataLength)
	}
	// A decoded MVT starts with field 3 (layers), wire type 2: byte 0x1a,
	// and names the layer declared in the metadata.
	mvt := gunzip(t, data)
	if len(mvt) < 2 || mvt[0] != 0x1a || !bytes.Contains(mvt, []byte("test_fixture_1pmtiles")) {
		t.Fatalf("decoded tile = %x", mvt)
	}
}
