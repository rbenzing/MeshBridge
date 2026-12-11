package firmware

// Test-only access to unexported parsers for the external test package.
var (
	ParseESPImage       = parseESPImage
	ParsePartitionTable = parsePartitionTable
	BootPartition       = bootPartition
	ParseUF2            = parseUF2
	ParseInfoUF2        = parseInfoUF2
	SLIPEncode          = slipEncode
	FlashSizeFromID     = flashSizeFromID
)

// SLIPDecode feeds data to a fresh decoder bounded to max bytes per frame.
func SLIPDecode(max int, data ...[]byte) (frames [][]byte, dropped int) {
	d := newSLIPDecoder(max)
	for _, p := range data {
		frames = append(frames, d.Feed(p)...)
	}
	return frames, d.Dropped
}
