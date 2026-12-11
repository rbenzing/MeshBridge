package firmware

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// UF2 container parsing.
//
// Source: microsoft/uf2 README.md at commit
// 70fdee51cf15a487526e88ada2d52346596f80af, lines 32-47 (512-byte blocks:
// magic 0x0A324655 at 0, magic 0x9E5D5157 at 4, flags at 8, target address at
// 12, payload size at 16, block number at 20, block count at 24, file size or
// family ID at 28, 476 data bytes at 32, final magic 0x0AB16F30 at 508; all
// little endian), lines 69-78 (flags: 0x1 not main flash, 0x1000 file
// container, 0x2000 family ID present, 0x4000 MD5 present, 0x8000 extension
// tags), lines 82-95 (family ID semantics), line 145 (payload size and target
// address 4-byte aligned). Family IDs from utils/uf2families.json at the same
// commit: nRF52840 0xADA52840 (line 188), RP2040 0xE48BFF56 (line 268).
//
// MeshBridge accepts only plain application images: every block must carry
// exactly the "family ID present" flag (0x2000), the family must match the
// target, blocks must be numbered 0..n-1 with a consistent count and must not
// overlap. Files using the other flags (comments, file containers, MD5 or
// extension tags) are refused rather than partially understood.

const (
	uf2BlockSize      = 512
	uf2Magic0         = 0x0A324655
	uf2Magic1         = 0x9E5D5157
	uf2MagicEnd       = 0x0AB16F30
	uf2FlagFamilyID   = 0x00002000
	uf2MaxPayload     = 476
	uf2MaxFileBytes   = 32 << 20
	FamilyNRF52840    = 0xADA52840
	FamilyRP2040      = 0xE48BFF56
	uf2DataOffset     = 32
	uf2MagicEndOffset = 508
)

// UF2Info summarises a validated UF2 file.
type UF2Info struct {
	Blocks       int    `json:"blocks"`
	Family       uint32 `json:"family"`
	FirstAddress uint32 `json:"firstAddress"`
	EndAddress   uint32 `json:"endAddress"` // exclusive
	PayloadBytes int64  `json:"payloadBytes"`
}

type uf2Range struct{ start, end uint64 }

// parseUF2 validates b as a UF2 application image.
func parseUF2(b []byte) (UF2Info, error) {
	var info UF2Info
	if len(b) == 0 || len(b)%uf2BlockSize != 0 {
		return info, fmt.Errorf("UF2 size %d is not a positive multiple of %d", len(b), uf2BlockSize)
	}
	if len(b) > uf2MaxFileBytes {
		return info, fmt.Errorf("UF2 larger than %d bytes", uf2MaxFileBytes)
	}
	n := len(b) / uf2BlockSize
	ranges := make([]uf2Range, 0, n)
	for i := 0; i < n; i++ {
		blk := b[i*uf2BlockSize : (i+1)*uf2BlockSize]
		u := func(off int) uint32 { return binary.LittleEndian.Uint32(blk[off:]) }
		if u(0) != uf2Magic0 || u(4) != uf2Magic1 || u(uf2MagicEndOffset) != uf2MagicEnd {
			return info, fmt.Errorf("block %d: bad magic", i)
		}
		if flags := u(8); flags != uf2FlagFamilyID {
			return info, fmt.Errorf("block %d: unsupported flags %#x (only family-ID blocks are accepted)", i, flags)
		}
		addr, size, no, count, family := u(12), u(16), u(20), u(24), u(28)
		if no != uint32(i) || count != uint32(n) {
			return info, fmt.Errorf("block %d: numbered %d of %d, expected %d of %d", i, no, count, i, n)
		}
		if size == 0 || size > uf2MaxPayload || size%4 != 0 || addr%4 != 0 {
			return info, fmt.Errorf("block %d: invalid payload size %d or address alignment", i, size)
		}
		if i == 0 {
			info.Family = family
		} else if family != info.Family {
			return info, fmt.Errorf("block %d: family %#x differs from block 0 (%#x)", i, family, info.Family)
		}
		ranges = append(ranges, uf2Range{uint64(addr), uint64(addr) + uint64(size)})
		info.PayloadBytes += int64(size)
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	for i := 1; i < len(ranges); i++ {
		if ranges[i].start < ranges[i-1].end {
			return info, fmt.Errorf("blocks overlap at %#x", ranges[i].start)
		}
	}
	if ranges[len(ranges)-1].end > 0xFFFFFFFF {
		return info, fmt.Errorf("block extends past the 32-bit address space")
	}
	info.Blocks = n
	info.FirstAddress = uint32(ranges[0].start)
	info.EndAddress = uint32(ranges[len(ranges)-1].end)
	return info, nil
}
