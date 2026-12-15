package meshtastic

// LoRa regional limits and the firmware's LoRa value handling, transcribed
// from meshtastic/firmware v2.7.26.54e0d8d. These checks mirror firmware
// limits so that MeshBridge never asks the radio for a value the firmware
// would silently change; they are not regulatory certification. Whether a
// region, power or frequency is lawful for a given operator, licence, antenna
// and board remains the operator's responsibility.
//
// Sources (file:line at commit 54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb):
//   - src/mesh/RadioInterface.cpp:37-219 region table (SHA-256
//     16b97b6f1a2f945bd903284b465dd16a5ba02bc347a19ee5749ef3b4207ef52c),
//     pinned verbatim in testdata/firmware-v2.7.26-regions.txt;
//   - RadioInterface.cpp:493-506 initRegion: a region code without a table row
//     selects the UNSET row (902–928 MHz);
//   - RadioInterface.cpp:508-534 bootstrapLoRaConfigFromPreset (run at boot,
//     NodeDB.cpp:1320-1324): in preset mode bandwidth and spread_factor are
//     rewritten from the preset, and a preset wider than the region falls back
//     to LONG_FAST;
//   - RadioInterface.cpp:782-885 applyModemConfig: tx_power 0 or above the
//     region limit becomes the limit (written back to config), the number of
//     frequency slots is floor(span / (spacing + bw)), channel_num N selects
//     slot (N-1) mod numChannels;
//   - src/mesh/MeshRadio.h:55-182 (SHA-256
//     2cbe559596138599e3c6d5fd6403ebf50ba80728c84102a3ccc949340668a68b): spread
//     factor 5–12, coding rate 4–8, bandwidth codes, preset parameters;
//   - src/modules/AdminModule.cpp:767-775 set_config lora clamps coding_rate
//     and spread_factor; 817-842 the first region set enables tx and, for a
//     duty-cycle-limited region, sets ignore_mqtt.

import (
	"fmt"
	"math"
	"slices"

	pb "github.com/rbenzing/meshbridge/internal/protocol/meshtastic/meshpb"
)

// RegionCitation is the source of the region table.
const RegionCitation = "firmware v2.7.26 src/mesh/RadioInterface.cpp:37-219 (regions[]), :493-506 (initRegion), :782-885 (applyModemConfig)"

// RegionInfo is one row of the firmware region table.
type RegionInfo struct {
	Code             string  `json:"code"`
	Number           int32   `json:"number"`
	FreqStartMHz     float32 `json:"freqStartMHz"`
	FreqEndMHz       float32 `json:"freqEndMHz"`
	DutyCyclePercent float32 `json:"dutyCyclePercent"`
	SpacingMHz       float32 `json:"spacingMHz"`
	// PowerLimitDBm is the firmware's maximum tx_power for the region (dBm).
	PowerLimitDBm      uint8 `json:"powerLimitDbm"`
	AudioPermitted     bool  `json:"audioPermitted"`
	FrequencySwitching bool  `json:"frequencySwitching"`
	WideLoRa           bool  `json:"wideLora"`
	// Settable: MeshBridge accepts the region as a new value.
	Settable bool   `json:"settable"`
	Note     string `json:"note,omitempty"` // shown to the user
	Ref      string `json:"-"`              // firmware source reference, generated docs only
}

func rdef(code pb.Config_LoRaConfig_RegionCode, start, end, duty, spacing float32, power uint8, audio, switching, wide bool) RegionInfo {
	return RegionInfo{Code: code.String(), Number: int32(code), FreqStartMHz: start, FreqEndMHz: end, DutyCyclePercent: duty, SpacingMHz: spacing,
		PowerLimitDBm: power, AudioPermitted: audio, FrequencySwitching: switching, WideLoRa: wide, Settable: true}
}

// regionTable is RadioInterface.cpp:43-219 in firmware order (UNSET last).
var regionTable = func() []RegionInfo {
	t := []RegionInfo{
		rdef(pb.Config_LoRaConfig_US, 902.0, 928.0, 100, 0, 30, true, false, false),
		rdef(pb.Config_LoRaConfig_EU_433, 433.0, 434.0, 10, 0, 10, true, false, false),
		rdef(pb.Config_LoRaConfig_EU_868, 869.4, 869.65, 10, 0, 27, false, false, false),
		rdef(pb.Config_LoRaConfig_CN, 470.0, 510.0, 100, 0, 19, true, false, false),
		rdef(pb.Config_LoRaConfig_JP, 920.5, 923.5, 100, 0, 13, true, false, false),
		rdef(pb.Config_LoRaConfig_ANZ, 915.0, 928.0, 100, 0, 30, true, false, false),
		rdef(pb.Config_LoRaConfig_ANZ_433, 433.05, 434.79, 100, 0, 14, true, false, false),
		rdef(pb.Config_LoRaConfig_RU, 868.7, 869.2, 100, 0, 20, true, false, false),
		rdef(pb.Config_LoRaConfig_KR, 920.0, 923.0, 100, 0, 23, true, false, false),
		rdef(pb.Config_LoRaConfig_TW, 920.0, 925.0, 100, 0, 27, true, false, false),
		rdef(pb.Config_LoRaConfig_IN, 865.0, 867.0, 100, 0, 30, true, false, false),
		rdef(pb.Config_LoRaConfig_NZ_865, 864.0, 868.0, 100, 0, 36, true, false, false),
		rdef(pb.Config_LoRaConfig_TH, 920.0, 925.0, 10, 0, 27, true, false, false),
		rdef(pb.Config_LoRaConfig_UA_433, 433.0, 434.7, 10, 0, 10, true, false, false),
		rdef(pb.Config_LoRaConfig_UA_868, 868.0, 868.6, 1, 0, 14, true, false, false),
		rdef(pb.Config_LoRaConfig_MY_433, 433.0, 435.0, 100, 0, 20, true, false, false),
		rdef(pb.Config_LoRaConfig_MY_919, 919.0, 924.0, 100, 0, 27, true, true, false),
		rdef(pb.Config_LoRaConfig_SG_923, 917.0, 925.0, 100, 0, 20, true, false, false),
		rdef(pb.Config_LoRaConfig_PH_433, 433.0, 434.7, 100, 0, 10, true, false, false),
		rdef(pb.Config_LoRaConfig_PH_868, 868.0, 869.4, 100, 0, 14, true, false, false),
		rdef(pb.Config_LoRaConfig_PH_915, 915.0, 918.0, 100, 0, 24, true, false, false),
		rdef(pb.Config_LoRaConfig_KZ_433, 433.075, 434.775, 100, 0, 10, true, false, false),
		rdef(pb.Config_LoRaConfig_KZ_863, 863.0, 868.0, 100, 0, 30, true, false, false),
		rdef(pb.Config_LoRaConfig_NP_865, 865.0, 868.0, 100, 0, 30, true, false, false),
		rdef(pb.Config_LoRaConfig_BR_902, 902.0, 907.5, 100, 0, 30, true, false, false),
		rdef(pb.Config_LoRaConfig_LORA_24, 2400.0, 2483.5, 100, 0, 10, true, false, true),
		rdef(pb.Config_LoRaConfig_UNSET, 902.0, 928.0, 100, 0, 30, true, false, false),
	}
	for i := range t {
		switch t[i].Code {
		case "LORA_24":
			t[i].Settable = false
			t[i].Note = "2.4 GHz needs an SX128x radio; firmware reverts the region to UNSET on other chips and MeshBridge cannot verify the chip"
			t[i].Ref = "RadioInterface.cpp:477-489"
		case "UNSET":
			t[i].Settable = false
			t[i].Note = "factory state: the radio neither transmits nor receives until a region is set"
			t[i].Ref = "RadioLibInterface.cpp:154-166, 548-552"
		}
	}
	return t
}()

// Regions returns the firmware region table (copy).
func Regions() []RegionInfo { return slices.Clone(regionTable) }

// regionOf returns the row firmware uses for a region code (initRegion: a code
// without a row selects the UNSET row) and whether the code has its own row.
func regionOf(code pb.Config_LoRaConfig_RegionCode) (RegionInfo, bool) {
	for _, r := range regionTable {
		if r.Number == int32(code) {
			return r, true
		}
	}
	return regionTable[len(regionTable)-1], false
}

// span is freqEnd - freqStart in float32, as firmware computes it.
func (r RegionInfo) span() float32 { return r.FreqEndMHz - r.FreqStartMHz }

// presetParams is modemPresetToParams (MeshRadio.h:132-182): bandwidth in
// kHz, spread factor and coding rate. Unlisted presets select LONG_FAST.
func presetParams(p pb.Config_LoRaConfig_ModemPreset, wide bool) (bw float32, sf, cr uint32) {
	pick := func(normal, wideBW float32) float32 {
		if wide {
			return wideBW
		}
		return normal
	}
	switch p {
	case pb.Config_LoRaConfig_SHORT_TURBO:
		return pick(500, 1625), 7, 5
	case pb.Config_LoRaConfig_SHORT_FAST:
		return pick(250, 812.5), 7, 5
	case pb.Config_LoRaConfig_SHORT_SLOW:
		return pick(250, 812.5), 8, 5
	case pb.Config_LoRaConfig_MEDIUM_FAST:
		return pick(250, 812.5), 9, 5
	case pb.Config_LoRaConfig_MEDIUM_SLOW:
		return pick(250, 812.5), 10, 5
	case pb.Config_LoRaConfig_LONG_TURBO:
		return pick(500, 1625), 11, 8
	case pb.Config_LoRaConfig_LONG_MODERATE:
		return pick(125, 406.25), 11, 8
	//lint:ignore SA1019 deprecated in the schema but still a value radios report, so it must keep its parameters
	case pb.Config_LoRaConfig_LONG_SLOW:
		return pick(125, 406.25), 12, 8
	}
	return pick(250, 812.5), 11, 5
}

// bwCodeToKHz and bwKHzToCode are MeshRadio.h:98-130.
func bwCodeToKHz(code uint32) float32 {
	switch code {
	case 31:
		return 31.25
	case 62:
		return 62.5
	case 200:
		return 203.125
	case 400:
		return 406.25
	case 800:
		return 812.5
	case 1600:
		return 1625
	}
	return float32(code)
}

func bwKHzToCode(bw float32) uint32 {
	switch {
	case bw > 31.24 && bw < 31.26:
		return 31
	case bw > 62.49 && bw < 62.51:
		return 62
	case bw > 203.12 && bw < 203.13:
		return 200
	case bw > 406.24 && bw < 406.26:
		return 400
	case bw > 812.49 && bw < 812.51:
		return 800
	case bw > 1624.99 && bw < 1625.01:
		return 1600
	}
	return uint32(bw + 0.5)
}

// customBandwidths are the bandwidth codes MeshBridge accepts with
// use_preset = false: the codes whose firmware value (bwCodeToKHz) is a
// standard SX126x/SX127x LoRa bandwidth. Other integer codes (7, 10, 15, 20,
// 41) map to non-existent bandwidths that the radio driver rejects; the wide
// SX128x codes need LORA_24, which MeshBridge does not set.
var customBandwidths = []int64{31, 62, 125, 250, 500}

// loraBandwidth is the bandwidth (kHz) firmware uses for the configuration.
func loraBandwidth(l *pb.Config_LoRaConfig, r RegionInfo) float32 {
	if l.GetUsePreset() {
		bw, _, _ := presetParams(l.GetModemPreset(), r.WideLoRa)
		return bw
	}
	return bwCodeToKHz(l.GetBandwidth())
}

// NumChannels is the number of frequency slots firmware derives for a region
// and bandwidth: floor(span / (spacing + bw/1000)) in float32
// (RadioInterface.cpp:846).
func NumChannels(r RegionInfo, bwKHz float32) uint32 {
	d := r.SpacingMHz + bwKHz/1000
	if d <= 0 {
		return 0
	}
	return uint32(math.Floor(float64(r.span() / d)))
}

// normalizeLoRa applies, to after, the changes firmware v2.7.26 makes when it
// receives after as set_config on a radio holding before and then restarts:
// the set-time clamps (AdminModule.cpp:767-775), the first region set
// (AdminModule.cpp:817-842), the boot-time preset bootstrap
// (RadioInterface.cpp:508-534) and applyModemConfig (RadioInterface.cpp:788-843;
// owner.is_licensed is assumed false because MeshBridge does not support
// licensed mode). The result is what the radio reports afterwards, so
// MeshBridge writes it directly and verifies against it. The simulator uses
// the same model.
func normalizeLoRa(before, after *pb.Config_LoRaConfig) {
	if cr := after.GetCodingRate(); cr < 4 || cr > 8 {
		after.CodingRate = 5 // LORA_CR_DEFAULT
	}
	if sf := after.GetSpreadFactor(); sf < 5 || sf > 12 {
		after.SpreadFactor = 11 // LORA_SF_DEFAULT
	}
	r, _ := regionOf(after.GetRegion())
	if before.GetRegion() == pb.Config_LoRaConfig_UNSET && after.GetRegion() != pb.Config_LoRaConfig_UNSET {
		after.TxEnabled = true
		if r.DutyCyclePercent < 100 {
			after.IgnoreMqtt = true
		}
	}
	if after.GetUsePreset() {
		bw, sf, _ := presetParams(after.GetModemPreset(), r.WideLoRa)
		if r.Code != "UNSET" && r.span() < bw/1000 {
			after.ModemPreset = pb.Config_LoRaConfig_LONG_FAST
			bw, sf, _ = presetParams(after.ModemPreset, r.WideLoRa)
		}
		after.Bandwidth, after.SpreadFactor = bwKHzToCode(bw), sf
	} else if r.span() < loraBandwidth(after, r)/1000 {
		after.UsePreset, after.ModemPreset = true, pb.Config_LoRaConfig_LONG_FAST
		bw, sf, _ := presetParams(after.ModemPreset, r.WideLoRa)
		after.Bandwidth, after.SpreadFactor = bwKHzToCode(bw), sf
	}
	if p := after.GetTxPower(); p == 0 || p > int32(r.PowerLimitDBm) {
		after.TxPower = int32(r.PowerLimitDBm)
	}
	if after.TxPower == 0 {
		after.TxPower = 17
	}
}

// loraDerived lists the config.lora fields normalizeLoRa may change.
var loraDerived = []string{"coding_rate", "spread_factor", "bandwidth", "tx_enabled", "ignore_mqtt", "modem_preset", "use_preset", "tx_power"}

// checkLoRa validates a config.lora edit against the firmware region table
// and accepted values, then normalises the payload (normalizeLoRa).
func checkLoRa(before, m *pb.Config_LoRaConfig, changed map[string]bool) error {
	has := func(names ...string) bool {
		for _, n := range names {
			if changed[n] {
				return true
			}
		}
		return false
	}
	if changed["modem_preset"] && !m.GetUsePreset() {
		return fmt.Errorf("modem_preset applies only when use_preset is true")
	}
	if has("bandwidth", "spread_factor", "coding_rate") && m.GetUsePreset() {
		return fmt.Errorf("bandwidth, spread_factor and coding_rate are custom modem parameters; set use_preset = false to edit them")
	}
	r, known := regionOf(m.GetRegion())
	if changed["region"] && (!known || !r.Settable) {
		if known {
			return fmt.Errorf("region %s is not accepted: %s", r.Code, r.Note)
		}
		return fmt.Errorf("region %s has no row in the firmware v2.7.26 region table; firmware would use the UNSET row (902–928 MHz)", m.GetRegion())
	}
	bw := loraBandwidth(m, r)
	if has("region", "use_preset", "modem_preset", "bandwidth") && r.Code != "UNSET" && r.span() < bw/1000 {
		return fmt.Errorf("a %g kHz bandwidth does not fit region %s (%g–%g MHz); firmware would fall back to LONG_FAST", bw, r.Code, r.FreqStartMHz, r.FreqEndMHz)
	}
	if !m.GetUsePreset() && has("use_preset", "bandwidth", "spread_factor", "coding_rate", "region") {
		if !slices.Contains(customBandwidths, int64(m.GetBandwidth())) {
			return fmt.Errorf("custom bandwidth must be one of %v (kHz codes)", customBandwidths)
		}
		if sf := m.GetSpreadFactor(); sf < 7 || sf > 12 {
			return fmt.Errorf("custom spread_factor must be 7–12")
		}
		if cr := m.GetCodingRate(); cr < 5 || cr > 8 {
			return fmt.Errorf("custom coding_rate must be 5–8 (4/5–4/8)")
		}
	}
	if changed["tx_power"] {
		if p := m.GetTxPower(); p < 0 || p > int32(r.PowerLimitDBm) {
			return fmt.Errorf("tx_power %d dBm outside 0 (region maximum) to %d dBm, the firmware limit for region %s", p, r.PowerLimitDBm, r.Code)
		}
	}
	if n := m.GetChannelNum(); n != 0 && has("channel_num", "region", "use_preset", "modem_preset", "bandwidth") {
		if slots := NumChannels(r, bw); n > slots {
			return fmt.Errorf("channel_num %d exceeds the %d frequency slots of region %s at %g kHz (0 derives the slot from the primary channel name)", n, slots, r.Code, bw)
		}
	}
	normalizeLoRa(before, m)
	return nil
}
