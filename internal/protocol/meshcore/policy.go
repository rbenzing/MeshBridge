package meshcore

import "errors"

// DevicePolicy mirrors SELF_INFO bytes 44–47. The telemetry byte contains
// two independent two-bit modes (0 deny, 1 contact flags, 2 allow all).
// Unknown future modes are not rewritten by this driver.
type DevicePolicy struct {
	MultiACK       byte `json:"multiAck"`
	Location       byte `json:"location"`
	Telemetry      byte `json:"telemetry"`
	ManualContacts byte `json:"manualContacts"`
}

func policyCommand(version byte, before, desired DevicePolicy) ([]byte, error) {
	if version < 3 || before.ManualContacts > 1 || desired.ManualContacts > 1 {
		return nil, errors.New("unsupported manual contacts policy")
	}
	if version < 5 && (desired.Location != before.Location || desired.Telemetry != before.Telemetry) {
		return nil, errors.New("location and telemetry policies require protocol v5+")
	}
	if version < 7 && desired.MultiACK != before.MultiACK {
		return nil, errors.New("extra ACK policy requires protocol v7+")
	}
	p := []byte{38, desired.ManualContacts}
	if version >= 5 {
		if before.Location > 1 || before.Telemetry&0xf0 != 0 || before.Telemetry&3 > 2 || (before.Telemetry>>2)&3 > 2 || desired.Location > 1 || desired.Telemetry&0xf0 != 0 || desired.Telemetry&3 > 2 || (desired.Telemetry>>2)&3 > 2 {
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
