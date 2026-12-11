package firmware

// SLIP framing as used by the Espressif ROM serial loader.
//
// Source: esptool v5.7.0 (commit 9873d4ea12a887fdbe9e769b43c5a121401ba3c4),
// docs/en/advanced-topics/serial-protocol.rst lines 28-30: each packet begins
// and ends with 0xC0; inside a packet 0xC0 is sent as 0xDB 0xDC and 0xDB as
// 0xDB 0xDD. The encoder matches esptool/loader.py lines 540-548; the decoder
// follows slip_reader, esptool/loader.py lines 2275-2335.

const (
	slipEnd    = 0xC0
	slipEsc    = 0xDB
	slipEscEnd = 0xDC
	slipEscEsc = 0xDD
)

// slipEncode frames packet for transmission.
func slipEncode(packet []byte) []byte {
	out := make([]byte, 0, len(packet)+len(packet)/8+2)
	out = append(out, slipEnd)
	for _, b := range packet {
		switch b {
		case slipEnd:
			out = append(out, slipEsc, slipEscEnd)
		case slipEsc:
			out = append(out, slipEsc, slipEscEsc)
		default:
			out = append(out, b)
		}
	}
	return append(out, slipEnd)
}

// slipDecoder reassembles SLIP frames from a byte stream.
//
// It differs from esptool only in how it treats garbage: esptool raises an
// error for bytes outside a frame and for an invalid escape; the decoder
// instead drops them and resynchronises on the next 0xC0, counting each event
// in Dropped. A ROM response therefore never contains bytes that were not
// framed, and a corrupted response is lost rather than misparsed (the caller
// then sees a timeout or a malformed response, both of which fail the
// command). Empty frames (two adjacent 0xC0) are ignored. Frames longer than
// max are dropped whole.
type slipDecoder struct {
	max     int
	buf     []byte
	in      bool
	esc     bool
	bad     bool
	Dropped int
}

func newSLIPDecoder(max int) *slipDecoder { return &slipDecoder{max: max} }

// Feed consumes p and returns the complete frames it finished, in order. The
// returned slices are owned by the caller.
func (d *slipDecoder) Feed(p []byte) [][]byte {
	var frames [][]byte
	for _, b := range p {
		if !d.in {
			if b == slipEnd {
				d.in, d.esc, d.bad, d.buf = true, false, false, d.buf[:0]
			} else {
				d.Dropped++
			}
			continue
		}
		if b == slipEnd {
			if d.bad || d.esc {
				d.Dropped++
			} else if len(d.buf) > 0 {
				frames = append(frames, append([]byte(nil), d.buf...))
			}
			// A closing 0xC0 may also open the next frame; treat it as an
			// opener so back-to-back frames sharing a delimiter still decode.
			d.in, d.esc, d.bad, d.buf = true, false, false, d.buf[:0]
			continue
		}
		if d.bad {
			continue
		}
		if d.esc {
			d.esc = false
			switch b {
			case slipEscEnd:
				b = slipEnd
			case slipEscEsc:
				b = slipEsc
			default:
				d.bad = true
				continue
			}
		} else if b == slipEsc {
			d.esc = true
			continue
		}
		if len(d.buf) >= d.max {
			d.bad = true
			continue
		}
		d.buf = append(d.buf, b)
	}
	return frames
}
