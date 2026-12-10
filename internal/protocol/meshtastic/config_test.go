package meshtastic

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestChannelConfigRedaction(t *testing.T) {
	key := bytes.Repeat([]byte("x"), 16)
	g := varf(bytesf(bytesf(nil, 2, key), 3, []byte("Private")), 5, 1)
	p := bytesf(nil, 10, varf(bytesf(varf(nil, 1, 2), 2, g), 3, 2))
	u, e := Decode(p)
	if e != nil || u.ChannelInfo == nil || u.ChannelInfo.Index != 2 || u.ChannelInfo.Name != "Private" || !u.ChannelInfo.Uplink || u.ChannelInfo.KeyMode != "128-bit key" {
		t.Fatal(u, e)
	}
	b, _ := json.Marshal(u)
	if bytes.Contains(b, key) {
		t.Fatal("secret leaked")
	}
	if _, e = Decode(bytesf(nil, 10, varf(nil, 1, 8))); e == nil {
		t.Fatal("invalid slot accepted")
	}
}
func TestConfigSection(t *testing.T) {
	u, e := Decode(bytesf(nil, 5, bytesf(nil, 6, varf(nil, 1, 1))))
	if e != nil || u.ConfigSection == nil || u.ConfigSection.Field != 6 || u.ConfigSection.Kind != "radio" {
		t.Fatal(u, e)
	}
}

func TestDisplayInfo(t *testing.T) {
	u, e := Decode([]byte{0x2a, 0x08, 0x2a, 0x06, 0x08, 0x3c, 0x28, 0x01, 0x38, 0x01})
	if e != nil || u.DisplayInfo == nil || u.DisplayInfo.ScreenOnSeconds != 60 || !u.DisplayInfo.Flip || u.DisplayInfo.OLED != 1 {
		t.Fatalf("%+v %v", u, e)
	}
	u, e = Decode([]byte{0x2a, 0x04, 0x2a, 0x02, 0x0a, 0})
	if e == nil {
		t.Fatalf("wrong wire accepted: %+v", u)
	}
}
