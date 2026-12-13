package meshtastic

import (
	"fmt"
	"strconv"
	"strings"
)

// Firmware-version gating. Every firmware behaviour MeshBridge relies on for
// writes (reboot table, edit transactions, value clamps, region table,
// maintenance commands, remote-admin authorisation) was read from firmware
// v2.7.26.54e0d8d only (docs/MESHTASTIC-PROTOBUFS.md, "Validated firmware").
// AGENTS.md: "Do not auto-probe unknown firmware with write commands", so
// writes and maintenance commands are refused outside this range while reads
// keep working. Widening the range requires auditing the firmware diff
// (AdminModule.cpp, NodeDB.cpp, RadioInterface.cpp, Channels.cpp, Router.cpp)
// and updating the table citations first.

// FirmwareVersion is a parsed "major.minor.patch[.build]" firmware string.
type FirmwareVersion struct{ Major, Minor, Patch int }

func (v FirmwareVersion) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

func (v FirmwareVersion) less(o FirmwareVersion) bool {
	if v.Major != o.Major {
		return v.Major < o.Major
	}
	if v.Minor != o.Minor {
		return v.Minor < o.Minor
	}
	return v.Patch < o.Patch
}

// ParseFirmwareVersion parses DeviceMetadata.firmware_version, for example
// "2.7.26.54e0d8d": three decimal components, optionally followed by a build
// suffix (".<hash>", "-<tag>"), which is ignored.
func ParseFirmwareVersion(s string) (FirmwareVersion, error) {
	parts := strings.SplitN(s, ".", 4)
	if len(parts) < 3 {
		return FirmwareVersion{}, fmt.Errorf("firmware version %q is not major.minor.patch", s)
	}
	// The patch component may carry a suffix ("26-sim"); only its leading digits count.
	p := parts[2]
	if i := strings.IndexFunc(p, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		p = p[:i]
	}
	var v [3]int
	for i, x := range []string{parts[0], parts[1], p} {
		n, e := strconv.Atoi(x)
		if e != nil || n < 0 || n > 9999 || len(x) > 4 {
			return FirmwareVersion{}, fmt.Errorf("firmware version %q is not major.minor.patch", s)
		}
		v[i] = n
	}
	return FirmwareVersion{v[0], v[1], v[2]}, nil
}

// FirmwareRange is the inclusive firmware range whose source MeshBridge's
// write behaviour was verified against.
type FirmwareRange struct {
	Min      string `json:"min"`
	Max      string `json:"max"`
	Citation string `json:"-"` // source reference for docs and code; never sent to the UI
}

var validatedMin, validatedMax = FirmwareVersion{2, 7, 26}, FirmwareVersion{2, 7, 26}

// ValidatedFirmware returns the validated range (docs/MESHTASTIC-PROTOBUFS.md).
func ValidatedFirmware() FirmwareRange {
	return FirmwareRange{Min: validatedMin.String(), Max: validatedMax.String(),
		Citation: "firmware v2.7.26.54e0d8d (commit 54e0d8d0ab2ff56b3a9ce967e53f79e49af560fb); docs/MESHTASTIC-PROTOBUFS.md"}
}

// FirmwareSupport is the gating decision for a reported firmware version.
type FirmwareSupport struct {
	Reported string        `json:"reported"`
	Range    FirmwareRange `json:"range"`
	// InRange: writes and maintenance commands are allowed. Reads are always allowed.
	InRange bool   `json:"inRange"`
	Reason  string `json:"reason"`
}

// CheckFirmware decides whether writes are allowed for a reported version.
// An empty version (DeviceMetadata not reported) is out of range.
func CheckFirmware(reported string) FirmwareSupport {
	out := FirmwareSupport{Reported: reported, Range: ValidatedFirmware()}
	if reported == "" {
		out.Reason = "the radio did not report its firmware version; writes are refused until it does (reads still work)"
		return out
	}
	v, e := ParseFirmwareVersion(reported)
	if e != nil {
		out.Reason = e.Error() + "; writes are refused (reads still work)"
		return out
	}
	if v.less(validatedMin) || validatedMax.less(v) {
		out.Reason = fmt.Sprintf("firmware %s is outside the validated range %s–%s; writes are refused because MeshBridge does not send write or maintenance commands to unvalidated firmware (reads still work)",
			v, validatedMin, validatedMax)
		return out
	}
	out.InRange, out.Reason = true, fmt.Sprintf("firmware %s is within the validated range %s–%s", v, validatedMin, validatedMax)
	return out
}
