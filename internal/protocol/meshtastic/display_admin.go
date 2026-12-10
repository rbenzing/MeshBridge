package meshtastic

import (
	"encoding/binary"
	"errors"
)

// DisplayEdit exposes only local, non-RF display settings. A fresh read is required.
type DisplayEdit struct {
	Local           uint32  `json:"local"`
	Revision        string  `json:"revision"`
	Confirm         bool    `json:"confirm"`
	ScreenOnSeconds *uint32 `json:"screenOnSeconds"`
	Flip            *bool   `json:"flip"`
	CarouselSeconds *uint32 `json:"carouselSeconds"`
	Bold            *bool   `json:"bold"`
	WakeOnMotion    *bool   `json:"wakeOnMotion"`
}
type DisplaySettings struct {
	Local    uint32      `json:"local"`
	Revision string      `json:"revision"`
	Display  DisplayInfo `json:"display"`
}
type AdminDisplayReply struct {
	RequestID, From, To uint32
	Config, Passkey     []byte
}

func localAdminPacket(local, id uint32, admin []byte, read bool) ([]byte, error) {
	if local == 0 || local == Broadcast || id == 0 {
		return nil, errors.New("invalid local admin identity")
	}
	d := bytesf(varf(nil, 1, 6), 2, admin)
	if read {
		d = varf(d, 3, 1)
	}
	p := fix(nil, 2, local)
	p = bytesf(p, 4, d)
	p = fix(p, 6, id)
	p = varf(p, 10, 1)
	return Frame(bytesf(nil, 1, p))
}
func ReadDisplayRequest(local, id uint32) ([]byte, error) {
	return localAdminPacket(local, id, varf(nil, 5, 4), true)
}
func WriteDisplayRequest(local, id uint32, config, key []byte) ([]byte, error) {
	if _, e := ValidateDisplayConfig(config); e != nil {
		return nil, e
	}
	if len(key) != 0 && len(key) != 8 {
		return nil, errors.New("invalid admin session key")
	}
	a := bytesf(nil, 34, config)
	if len(key) > 0 {
		a = bytesf(a, 101, key)
	}
	return localAdminPacket(local, id, a, false)
}

// Reject ambiguous or multiple Config variants; preserve unedited display fields.
func ValidateDisplayConfig(config []byte) (DisplayInfo, error) {
	f, e := parse(config)
	if e != nil {
		return DisplayInfo{}, e
	}
	if len(f) != 1 || f[0].num != 5 || f[0].wire != 2 {
		return DisplayInfo{}, errors.New("expected exactly one display config variant")
	}
	g, e := parse(f[0].b)
	if e != nil {
		return DisplayInfo{}, e
	}
	seen := map[uint64]bool{}
	for _, x := range g {
		if x.num == 1 || x.num == 3 || x.num == 5 || x.num == 9 || x.num == 10 {
			if seen[x.num] || x.wire != 0 || ((x.num == 5 || x.num == 9 || x.num == 10) && x.v > 1) || x.v > 0xffffffff {
				return DisplayInfo{}, errors.New("ambiguous display setting")
			}
			seen[x.num] = true
		}
	}
	d, e := displayInfo(config)
	if e != nil {
		return DisplayInfo{}, e
	}
	return *d, nil
}
func EditDisplayConfig(config []byte, edit DisplayEdit) ([]byte, DisplayInfo, error) {
	d, e := ValidateDisplayConfig(config)
	if e != nil {
		return nil, d, e
	}
	if !edit.Confirm || (edit.ScreenOnSeconds == nil && edit.Flip == nil && edit.CarouselSeconds == nil && edit.Bold == nil && edit.WakeOnMotion == nil) {
		return nil, d, errors.New("explicit confirmation and display change required")
	}
	if edit.ScreenOnSeconds != nil && *edit.ScreenOnSeconds > 86400 && *edit.ScreenOnSeconds != ^uint32(0) {
		return nil, d, errors.New("screen timeout must be 0–86400 seconds or 4294967295 for always on")
	}
	if edit.CarouselSeconds != nil && *edit.CarouselSeconds != 0 && (*edit.CarouselSeconds < 15 || *edit.CarouselSeconds > 900) {
		return nil, d, errors.New("carousel interval must be 0 or 15–900 seconds")
	}
	changes := map[uint64]uint64{}
	if edit.ScreenOnSeconds != nil {
		changes[1] = uint64(*edit.ScreenOnSeconds)
	}
	if edit.CarouselSeconds != nil {
		changes[3] = uint64(*edit.CarouselSeconds)
	}
	for n, value := range map[uint64]*bool{5: edit.Flip, 9: edit.Bold, 10: edit.WakeOnMotion} {
		if value != nil {
			changes[n] = 0
			if *value {
				changes[n] = 1
			}
		}
	}
	f, _ := parse(config)
	g, _ := parse(f[0].b)
	var out []byte
	for _, x := range g {
		if _, changed := changes[x.num]; changed {
			continue
		}
		switch x.wire {
		case 0:
			out = varf(out, x.num, x.v)
		case 1:
			out = binary.AppendUvarint(out, x.num<<3|1)
			out = binary.LittleEndian.AppendUint64(out, x.v)
		case 2:
			out = bytesf(out, x.num, x.b)
		case 5:
			out = fix(out, x.num, uint32(x.v))
		}
	}
	for _, n := range []uint64{1, 3, 5, 9, 10} {
		if value, ok := changes[n]; ok {
			out = varf(out, n, value)
		}
	}
	cfg := bytesf(nil, 5, out)
	d, e = ValidateDisplayConfig(cfg)
	return cfg, d, e
}
func decodeAdminDisplay(payload []byte, from, to, request uint32) (*AdminDisplayReply, error) {
	f, e := parse(payload)
	if e != nil {
		return nil, e
	}
	// Exactly one payload variant, optional passkey. Unknown variants ignored.
	var config, key []byte
	count := 0
	keys := 0
	for _, x := range f {
		if x.num == 101 {
			keys++
			if keys > 1 || x.wire != 2 || len(x.b) != 8 {
				return nil, errors.New("invalid admin key")
			}
			key = x.b
			continue
		}
		count++
		if x.num == 6 && x.wire == 2 {
			config = x.b
		}
	}
	if count != 1 || config == nil || from == 0 || to == 0 || request == 0 {
		return nil, nil
	}
	if AdminConfigVariant(config) == 0 {
		return nil, errors.New("invalid or unsupported local admin config")
	}
	return &AdminDisplayReply{request, from, to, append([]byte(nil), config...), append([]byte(nil), key...)}, nil
}
