package meshcore

import "errors"

// DevicePolicy mirrors SELF_INFO bytes 44–47. The telemetry byte packs three
// two-bit modes (0 deny, 1 contact flags, 2 allow all): base in bits 0-1,
// location in bits 2-3 and environment in bits 4-5 (MyMesh.cpp:1088-1092,
// 1479-1494). Unknown modes and bits 6-7 are not rewritten by this driver.
type DevicePolicy struct {
	MultiACK       byte `json:"multiAck"`
	Location       byte `json:"location"`
	Telemetry      byte `json:"telemetry"`
	ManualContacts byte `json:"manualContacts"`
}

func validTelemetry(t byte) bool {
	return t&0xc0 == 0 && t&3 <= 2 && (t>>2)&3 <= 2 && (t>>4)&3 <= 2
}

func policyCommand(version byte, before, desired DevicePolicy) ([]byte, error) {
	// CMD_SET_OTHER_PARAMS first ships in companion-v1.5.0 (FIRMWARE_VER_CODE 4).
	if version < 4 {
		return nil, errors.New("device policy requires companion protocol v4+")
	}
	if before.ManualContacts > 1 || desired.ManualContacts > 1 {
		return nil, errors.New("unsupported manual contacts policy")
	}
	if version < 5 && (desired.Location != before.Location || desired.Telemetry != before.Telemetry) {
		return nil, errors.New("location and telemetry policies require protocol v5+")
	}
	// Environment telemetry first shipped in companion-v1.6.2, which shares
	// FIRMWARE_VER_CODE 5 with releases without it; require v6 to change it.
	if version < 6 && desired.Telemetry&0x30 != before.Telemetry&0x30 {
		return nil, errors.New("environment telemetry policy requires protocol v6+")
	}
	if version < 7 && desired.MultiACK != before.MultiACK {
		return nil, errors.New("extra ACK policy requires protocol v7+")
	}
	p := []byte{38, desired.ManualContacts}
	if version >= 5 {
		if before.Location > 1 || !validTelemetry(before.Telemetry) || desired.Location > 1 || !validTelemetry(desired.Telemetry) {
			return nil, errors.New("unsupported location or telemetry mode")
		}
		p = append(p, desired.Telemetry, desired.Location)
	}
	if version >= 7 {
		if before.MultiACK > 1 || desired.MultiACK > 1 {
			return nil, errors.New("unsupported extra ACK policy")
		}
		p = append(p, desired.MultiACK)
	}
	return p, nil
}
