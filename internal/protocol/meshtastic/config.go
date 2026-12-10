package meshtastic

import (
	"errors"
	"unicode/utf8"
)

// ChannelInfo is deliberately a public view, not a raw configuration backup.
// Key bytes, passwords, private keys and unknown fields are never exported.
type ChannelInfo struct {
	Index    uint8  `json:"index"`
	Role     uint32 `json:"role"`
	Name     string `json:"name"`
	KeyMode  string `json:"keyMode"`
	Uplink   bool   `json:"uplink"`
	Downlink bool   `json:"downlink"`
}

func channelInfo(p []byte) (*ChannelInfo, error) {
	f, e := parse(p)
	if e != nil {
		return nil, e
	}
	idx, role := v(f, 1, 0), v(f, 3, 0)
	if idx > 7 || role > 2 {
		return nil, errors.New("invalid channel index or role")
	}
	c := &ChannelInfo{Index: uint8(idx), Role: uint32(role), KeyMode: "not reported"}
	if settings, ok := get(f, 2, 2); ok {
		g, e := parse(settings.b)
		if e != nil {
			return nil, e
		}
		name := b(g, 3)
		if len(name) > 12 || !utf8.Valid(name) {
			return nil, errors.New("invalid channel name")
		}
		c.Name = string(name)
		c.Uplink = v(g, 5, 0) != 0
		c.Downlink = v(g, 6, 0) != 0
		key := b(g, 2)
		switch len(key) {
		case 0:
			c.KeyMode = "none or omitted"
		case 1:
			if key[0] == 0 {
				c.KeyMode = "none"
			} else {
				c.KeyMode = "well-known shorthand"
			}
		case 16:
			c.KeyMode = "128-bit key"
		case 32:
			c.KeyMode = "256-bit key"
		default:
			c.KeyMode = "unknown key format"
		}
	}
	return c, nil
}

// ConfigSection returns only the schema field numbers (not values) for module
// and radio config oneofs. This allows capability inventory without leaking secrets.
type ConfigSection struct {
	Kind  string `json:"kind"`
	Field uint64 `json:"field"`
}

func configSection(kind string, p []byte) (*ConfigSection, error) {
	f, e := parse(p)
	if e != nil {
		return nil, e
	}
	for i := len(f) - 1; i >= 0; i-- {
		x := f[i]
		if x.wire == 2 && x.num <= 64 {
			if _, e = parse(x.b); e != nil {
				return nil, e
			}
			return &ConfigSection{kind, x.num}, nil
		}
	}
	return nil, nil
}

// DisplayInfo exposes only known non-secret display fields from a reported Config.
type DisplayInfo struct {
	ScreenOnSeconds uint32 `json:"screenOnSeconds"`
	CarouselSeconds uint32 `json:"carouselSeconds"`
	Flip            bool   `json:"flip"`
	Units           uint32 `json:"units"`
	OLED            uint32 `json:"oled"`
	Mode            uint32 `json:"mode"`
	Bold            bool   `json:"bold"`
	WakeOnMotion    bool   `json:"wakeOnMotion"`
}

func displayInfo(p []byte) (*DisplayInfo, error) {
	f, e := parse(p)
	if e != nil {
		return nil, e
	}
	g, e := parse(b(f, 5))
	if e != nil {
		return nil, e
	}
	for _, x := range g {
		switch x.num {
		case 1, 3, 5, 6, 7, 8, 9, 10:
			if x.wire != 0 || x.v > 0xffffffff {
				return nil, errors.New("invalid display setting")
			}
		}
	}
	return &DisplayInfo{uint32(v(g, 1, 0)), uint32(v(g, 3, 0)), v(g, 5, 0) != 0, uint32(v(g, 6, 0)), uint32(v(g, 7, 0)), uint32(v(g, 8, 0)), v(g, 9, 0) != 0, v(g, 10, 0) != 0}, nil
}
