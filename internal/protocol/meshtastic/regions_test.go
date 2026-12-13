package meshtastic

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
	"google.golang.org/protobuf/proto"
)

// The Go region table must equal the firmware table byte-for-byte as pinned
// in testdata (RadioInterface.cpp:43-219 at commit 54e0d8d, SHA-256 in the
// file header): same rows, same order, same values.
func TestRegionTableMatchesFirmwareSource(t *testing.T) {
	raw, e := os.ReadFile(filepath.Join("testdata", "firmware-v2.7.26-regions.txt"))
	if e != nil {
		t.Fatal(e)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.Contains(src, "File SHA-256: 16b97b6f1a2f945bd903284b465dd16a5ba02bc347a19ee5749ef3b4207ef52c") ||
		!strings.Contains(src, "#define RDEF(name, freq_start, freq_end, duty_cycle, spacing, power_limit, audio_permitted, frequency_switching, wide_lora)") {
		t.Fatal("testdata header or RDEF macro signature changed")
	}
	re := regexp.MustCompile(`RDEF\(([A-Z0-9_]+), ([0-9.]+)f, ([0-9.]+)f, ([0-9]+), ([0-9]+), ([0-9]+), (true|false), (true|false), (true|false)\)`)
	rows := re.FindAllStringSubmatch(src, -1)
	if len(rows) != len(regionTable) || len(rows) != 27 {
		t.Fatalf("firmware rows %d, Go rows %d", len(rows), len(regionTable))
	}
	f32 := func(s string) float32 { v, _ := strconv.ParseFloat(s, 32); return float32(v) }
	for i, m := range rows {
		g := regionTable[i]
		power, _ := strconv.Atoi(m[6])
		want := RegionInfo{Code: m[1], FreqStartMHz: f32(m[2]), FreqEndMHz: f32(m[3]), DutyCyclePercent: f32(m[4]), SpacingMHz: f32(m[5]),
			PowerLimitDBm: uint8(power), AudioPermitted: m[7] == "true", FrequencySwitching: m[8] == "true", WideLoRa: m[9] == "true"}
		got := g
		got.Number, got.Settable, got.Note, got.Ref = 0, false, "", ""
		if got != want {
			t.Errorf("row %d: Go %+v, firmware %+v", i, got, want)
		}
		if pb.Config_LoRaConfig_RegionCode_value[g.Code] != g.Number {
			t.Errorf("%s: enum number %d does not match the schema", g.Code, g.Number)
		}
	}
	if last := regionTable[len(regionTable)-1]; last.Code != "UNSET" {
		t.Fatal("UNSET must be the last row (initRegion fallback)")
	}
}

func TestRegionFallbackAndSlots(t *testing.T) {
	// Schema region codes without a firmware row select the UNSET row.
	if r, ok := regionOf(pb.Config_LoRaConfig_ITU1_2M); ok || r.Code != "UNSET" {
		t.Fatal(r, ok)
	}
	us, _ := regionOf(pb.Config_LoRaConfig_US)
	eu, _ := regionOf(pb.Config_LoRaConfig_EU_868)
	for _, c := range []struct {
		r    RegionInfo
		bw   float32
		want uint32
	}{
		{us, 250, 104}, // 26 MHz / 0.25 MHz
		{us, 125, 208},
		{us, 500, 52},
		{eu, 250, 1}, // 0.25 MHz span: exactly one LongFast slot
		{eu, 125, 2},
		{eu, 500, 0},
	} {
		if n := NumChannels(c.r, c.bw); n != c.want {
			t.Errorf("%s %g kHz: %d slots, want %d", c.r.Code, c.bw, n, c.want)
		}
	}
	if bw, sf, cr := presetParams(pb.Config_LoRaConfig_LONG_MODERATE, false); bw != 125 || sf != 11 || cr != 8 {
		t.Fatal(bw, sf, cr)
	}
	if bw, _, _ := presetParams(pb.Config_LoRaConfig_SHORT_TURBO, true); bwKHzToCode(bw) != 1600 || bwCodeToKHz(1600) != 1625 {
		t.Fatal(bw)
	}
}

// normalizeLoRa mirrors the firmware: set-time clamps, first region set,
// preset bootstrap and the applied transmit power.
func TestNormalizeLoRaMirrorsFirmware(t *testing.T) {
	before := &pb.Config_LoRaConfig{Region: pb.Config_LoRaConfig_UNSET, UsePreset: true, TxPower: 30}
	after := proto.Clone(before).(*pb.Config_LoRaConfig)
	after.Region = pb.Config_LoRaConfig_EU_868
	normalizeLoRa(before, after)
	// AdminModule.cpp:767-775 (cr 0 → 5, sf 0 → 11), 817-842 (tx on,
	// ignore_mqtt for 10 % duty cycle), RadioInterface.cpp:508-534 (LongFast
	// 250 kHz) and 832-843 (30 dBm above the 27 dBm EU_868 limit).
	want := &pb.Config_LoRaConfig{Region: pb.Config_LoRaConfig_EU_868, UsePreset: true, CodingRate: 5, SpreadFactor: 11, Bandwidth: 250,
		TxEnabled: true, IgnoreMqtt: true, TxPower: 27}
	if !proto.Equal(after, want) {
		t.Fatalf("got %v want %v", after, want)
	}
	// A later change keeps tx_enabled/ignore_mqtt as set; 0 dBm becomes the limit.
	again := proto.Clone(want).(*pb.Config_LoRaConfig)
	again.TxPower, again.TxEnabled = 0, false
	normalizeLoRa(want, again)
	if again.TxPower != 27 || again.TxEnabled {
		t.Fatal(again)
	}
	// A custom modem wider than the region falls back to LONG_FAST (RadioInterface.cpp:801-826).
	custom := &pb.Config_LoRaConfig{Region: pb.Config_LoRaConfig_EU_868, Bandwidth: 500, SpreadFactor: 7, CodingRate: 5, TxPower: 14}
	normalizeLoRa(custom, custom)
	if !custom.UsePreset || custom.ModemPreset != pb.Config_LoRaConfig_LONG_FAST || custom.Bandwidth != 250 {
		t.Fatal(custom)
	}
}

func loraPayload(l *pb.Config_LoRaConfig) []byte {
	return mustMarshal(&pb.Config{PayloadVariant: &pb.Config_Lora{Lora: l}})
}

func editedLoRa(t *testing.T, before *pb.Config_LoRaConfig, changes map[string]any) (*pb.Config_LoRaConfig, error) {
	t.Helper()
	out, _, e := EditSection("config.lora", loraPayload(before), changes, EditOptions{})
	if e != nil {
		return nil, e
	}
	var c pb.Config
	if e = proto.Unmarshal(out, &c); e != nil {
		t.Fatal(e)
	}
	return c.GetLora(), nil
}

func TestLoRaRegionalEdits(t *testing.T) {
	// The factory state after the firmware boot normalisation (UNSET row: 30 dBm).
	factory := &pb.Config_LoRaConfig{UsePreset: true, HopLimit: 3, TxEnabled: true, Bandwidth: 250, SpreadFactor: 11, TxPower: 30}
	l, e := editedLoRa(t, factory, map[string]any{"region": "EU_868"})
	if e != nil || l.Region != pb.Config_LoRaConfig_EU_868 || l.TxPower != 27 || !l.IgnoreMqtt || l.CodingRate != 5 {
		t.Fatal(l, e)
	}
	if l, e = editedLoRa(t, factory, map[string]any{"region": "US", "tx_power": 20, "channel_num": 20}); e != nil || l.TxPower != 20 || l.ChannelNum != 20 || l.IgnoreMqtt {
		t.Fatal(l, e)
	}
	us := proto.Clone(factory).(*pb.Config_LoRaConfig)
	us.Region, us.CodingRate = pb.Config_LoRaConfig_US, 5
	if l, e = editedLoRa(t, us, map[string]any{"use_preset": false, "bandwidth": 125, "spread_factor": 10, "coding_rate": 7}); e != nil ||
		l.UsePreset || l.Bandwidth != 125 || l.SpreadFactor != 10 || l.CodingRate != 7 {
		t.Fatal(l, e)
	}
	if l, e = editedLoRa(t, us, map[string]any{"ignore_incoming": []any{0x0badc0de, jsonNum(7)}}); e != nil || len(l.IgnoreIncoming) != 2 || l.IgnoreIncoming[1] != 7 {
		t.Fatal(l, e)
	}
	for _, c := range []struct {
		from    *pb.Config_LoRaConfig
		changes map[string]any
		why     string
	}{
		{factory, map[string]any{"region": "EU_868", "tx_power": 30}, "above the EU_868 limit"},
		{factory, map[string]any{"region": "JP", "tx_power": 14}, "above the JP limit (13 dBm)"},
		{factory, map[string]any{"region": "EU_868", "channel_num": 2}, "EU_868 has one LongFast slot"},
		{us, map[string]any{"channel_num": 105}, "US has 104 LongFast slots"},
		{factory, map[string]any{"region": "EU_868", "modem_preset": "SHORT_TURBO"}, "500 kHz does not fit 250 kHz"},
		{us, map[string]any{"use_preset": false, "bandwidth": 41, "spread_factor": 9, "coding_rate": 5}, "41 is not a standard bandwidth"},
		{us, map[string]any{"use_preset": false, "bandwidth": 125, "spread_factor": 6, "coding_rate": 5}, "sf 6 (RF95)"},
		{us, map[string]any{"use_preset": false, "bandwidth": 125, "spread_factor": 9, "coding_rate": 4}, "cr 4/4"},
		{us, map[string]any{"bandwidth": 125}, "custom parameter in preset mode"},
		{us, map[string]any{"region": "LORA_24"}, "needs SX128x"},
		{us, map[string]any{"region": "EU_866"}, "no firmware row"},
	} {
		if l, e := editedLoRa(t, c.from, c.changes); e == nil {
			t.Errorf("%s: accepted %v", c.why, l)
		}
	}
}

func jsonNum(n int) float64 { return float64(n) } // JSON-decoded numbers are float64
