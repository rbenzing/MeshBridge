package meshtastic

import (
	"errors"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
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

// maxChannels is the firmware channel table size (MAX_NUM_CHANNELS).
const maxChannels = 8

// keyMode describes a PSK without revealing it. A one-byte PSK selects a
// well-known default key (0 means no encryption).
func keyMode(key []byte) string {
	switch len(key) {
	case 0:
		return "none or omitted"
	case 1:
		if key[0] == 0 {
			return "none"
		}
		return "well-known shorthand"
	case 16:
		return "128-bit key"
	case 32:
		return "256-bit key"
	}
	return "unknown key format"
}

func channelInfo(c *pb.Channel) (*ChannelInfo, error) {
	idx, role := c.GetIndex(), c.GetRole()
	if idx < 0 || idx >= maxChannels || role < 0 || role > pb.Channel_SECONDARY {
		return nil, errors.New("invalid channel index or role")
	}
	ci := &ChannelInfo{Index: uint8(idx), Role: uint32(role), KeyMode: "not reported"}
	if s := c.Settings; s != nil {
		if len(s.Name) > 12 {
			return nil, errors.New("invalid channel name")
		}
		ci.Name = s.Name
		ci.Uplink = s.UplinkEnabled
		ci.Downlink = s.DownlinkEnabled
		ci.KeyMode = keyMode(s.Psk)
	}
	return ci, nil
}

// ConfigSection returns only the schema field numbers (not values) for module
// and radio config oneofs. This allows capability inventory without leaking secrets.
type ConfigSection struct {
	Kind  string `json:"kind"`
	Field uint64 `json:"field"`
}

func configSection(kind string, m proto.Message) *ConfigSection {
	if n := oneofNumber(m.ProtoReflect()); n != 0 {
		return &ConfigSection{kind, uint64(n)}
	}
	return nil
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

// displayInfo is only called on strictly validated input, where enums are
// non-negative int32 values.
func displayInfo(d *pb.Config_DisplayConfig) *DisplayInfo {
	return &DisplayInfo{
		ScreenOnSeconds: d.GetScreenOnSecs(),
		CarouselSeconds: d.GetAutoScreenCarouselSecs(),
		Flip:            d.GetFlipScreen(),
		Units:           uint32(d.GetUnits()),
		OLED:            uint32(d.GetOled()),
		Mode:            uint32(d.GetDisplaymode()),
		Bold:            d.GetHeadingBold(),
		WakeOnMotion:    d.GetWakeOnTapOrMotion(),
	}
}
