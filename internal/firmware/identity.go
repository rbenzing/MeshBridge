package firmware

import (
	"strings"
	"time"
)

// DeviceIdentity is what the running firmware reported about itself, captured
// by the radio hub over the normal Meshtastic or MeshCore session before the
// radio leaves its normal mode. It carries model-level facts only: never the
// node number, MAC address, device_id, public keys or names.
//
// Meshtastic (protobufs v2.7.26, commit da60cee584c6dc1efbb4a3809b98666505179b85,
// meshtastic/mesh.proto; MeshBridge vendors this file under
// third_party/meshtastic-protobufs):
//   - HardwareModel: DeviceMetadata.hw_model, field 9 (line 2626), the
//     HardwareModel enum (UNSET = 0; HELTEC_V3 = 43 at line 443).
//   - PlatformIOEnv: MyNodeInfo.pio_env, field 13 (line 2105), "the PlatformIO
//     environment used to build this firmware". Empty when the firmware does
//     not report it.
//   - FirmwareVersion: DeviceMetadata.firmware_version, field 1 (line 2586).
//
// MeshCore (companion-v1.19.0, commit a2921870ce519bc05db29e1a8aa6d717ba19624c,
// examples/companion_radio/MyMesh.cpp lines 1049-1062, RESP_CODE_DEVICE_INFO):
//   - Model: the manufacturer name, bytes 20-59, NUL padded (for example
//     "Heltec V3", variants/heltec_v3/HeltecV3Board.h line 69).
//   - FirmwareVersion: bytes 60-79 (FIRMWARE_VERSION, for example "v1.19.0").
//   - FirmwareBuild: bytes 8-19 (FIRMWARE_BUILD_DATE).
//   - ProtocolVersion: byte 1 (FIRMWARE_VER_CODE).
//
// MeshCore does not report a build environment, so MeshCore targets are bound
// by model name and chip only; the USB, BLE and role builds for one board
// share a model name.
type DeviceIdentity struct {
	Project         string    `json:"project"`
	HardwareModel   int       `json:"hardwareModel,omitempty"`
	PlatformIOEnv   string    `json:"platformioEnv,omitempty"`
	Model           string    `json:"model,omitempty"`
	FirmwareVersion string    `json:"firmwareVersion"`
	FirmwareBuild   string    `json:"firmwareBuild,omitempty"`
	ProtocolVersion int       `json:"protocolVersion,omitempty"`
	CapturedAt      time.Time `json:"capturedAt"`
}

// DefaultMaxIdentityAge bounds how old a captured identity may be when a plan
// is made and when a job starts.
const DefaultMaxIdentityAge = 15 * time.Minute

// matchIdentity compares the device's report with the manifest target. Every
// element the target requires must be present and equal; there is no override.
func matchIdentity(m *Manifest, id DeviceIdentity, now time.Time, maxAge time.Duration) error {
	if id.Project == "" {
		return refuse(CodeIdentityMissing, "no identity was captured from the running firmware; MeshBridge cannot confirm the board")
	}
	if id.CapturedAt.IsZero() {
		return refuse(CodeIdentityMissing, "the identity has no capture time")
	}
	if age := now.Sub(id.CapturedAt); age > maxAge || age < -time.Minute {
		return refuse(CodeIdentityStale, "the identity was captured %s ago; reconnect the radio and capture it again (limit %s)", age.Round(time.Second), maxAge)
	}
	if id.Project != m.Project {
		return refuse(CodeIdentityProject, "the radio runs %s firmware but the manifest is for %s; cross-project installs are not supported", id.Project, m.Project)
	}
	if strings.TrimSpace(id.FirmwareVersion) == "" {
		return refuse(CodeIdentityMissing, "the radio did not report its firmware version")
	}
	want := m.Target.Identity
	switch m.Project {
	case ProjectMeshtastic:
		if id.HardwareModel <= 0 {
			return refuse(CodeIdentityMissing, "the radio did not report a hardware model")
		}
		if id.HardwareModel != want.HardwareModel {
			return refuse(CodeIdentityHardware, "the radio reports hardware model %d, the manifest targets %d", id.HardwareModel, want.HardwareModel)
		}
		if id.PlatformIOEnv == "" {
			return refuse(CodeIdentityMissing, "the radio did not report its PlatformIO environment (MyNodeInfo.pio_env), so the exact build target cannot be confirmed")
		}
		if id.PlatformIOEnv != want.PlatformIOEnv {
			return refuse(CodeIdentityEnvironment, "the radio was built for environment %q, the manifest targets %q", id.PlatformIOEnv, want.PlatformIOEnv)
		}
	case ProjectMeshCore:
		model := strings.TrimRight(id.Model, "\x00")
		if model == "" {
			return refuse(CodeIdentityMissing, "the radio did not report its model name")
		}
		if model != want.Model {
			return refuse(CodeIdentityModel, "the radio reports model %q, the manifest targets %q", model, want.Model)
		}
	}
	return nil
}
