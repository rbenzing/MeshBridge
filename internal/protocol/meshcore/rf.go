package meshcore

import (
	"errors"
	"math"
)

// RFSettings uses the integer units of the companion protocol: frequency in
// kHz, bandwidth in Hz. Power is separate because it uses another command.
type RFSettings struct {
	FrequencyKHz uint32 `json:"frequencyKHz"`
	BandwidthHz  uint32 `json:"bandwidthHz"`
	SF           byte   `json:"sf"`
	CR           byte   `json:"cr"`
	Power        int8   `json:"power"`
}

func (s Self) RF() RFSettings {
	return RFSettings{uint32(math.Round(s.Frequency * 1000)), uint32(math.Round(s.Bandwidth * 1000)), s.SF, s.CR, s.Power}
}
func (r RFSettings) modemEqual(b RFSettings) bool {
	return r.FrequencyKHz == b.FrequencyKHz && r.BandwidthHz == b.BandwidthHz && r.SF == b.SF && r.CR == b.CR
}

// Conservative supported bands, not a regulatory certification. Do not switch
// bands on unidentified hardware. Require the entire nominal channel inside.
func rfBand(r RFSettings) int {
	f := int64(r.FrequencyKHz) * 1000
	bw := int64(r.BandwidthHz)
	for i, b := range [][2]int64{{433050000, 434790000}, {863000000, 870000000}, {902000000, 928000000}} {
		if 2*f-bw >= 2*b[0] && 2*f+bw <= 2*b[1] {
			return i + 1
		}
	}
	return 0
}
func rfCommand(before, desired RFSettings, maxPower byte) ([]byte, error) {
	if before == desired {
		return nil, errors.New("RF settings unchanged")
	}
	if before.modemEqual(desired) {
		if desired.Power < 0 || desired.Power > 22 || int(desired.Power) > int(maxPower) {
			return nil, errors.New("power exceeds conservative client or reported device bounds")
		}
		return []byte{12, byte(desired.Power)}, nil
	}
	if desired.Power != before.Power {
		return nil, errors.New("edit modem and power separately")
	}
	if rfBand(before) == 0 || rfBand(before) != rfBand(desired) {
		return nil, errors.New("unsupported band or cross-band change")
	}
	switch desired.BandwidthHz {
	case 62500, 125000, 250000, 500000:
	default:
		return nil, errors.New("unsupported bandwidth")
	}
	if desired.SF < 7 || desired.SF > 12 || desired.CR < 5 || desired.CR > 8 {
		return nil, errors.New("unsupported spreading factor or coding rate")
	}
	p := make([]byte, 11)
	p[0] = 11
	le.PutUint32(p[1:5], desired.FrequencyKHz)
	le.PutUint32(p[5:9], desired.BandwidthHz)
	p[9] = desired.SF
	p[10] = desired.CR
	return p, nil
}
