package firmware

import (
	"errors"
	"fmt"
)

// Code identifies why a firmware plan or job was refused. Codes are stable API
// strings; the UI and audit store may key on them.
type Code string

const (
	CodeManifestInvalid       Code = "manifest-invalid"
	CodeSignatureInvalid      Code = "signature-invalid"
	CodeArtifactMismatch      Code = "artifact-mismatch"
	CodeIdentityMissing       Code = "identity-missing"
	CodeIdentityStale         Code = "identity-stale"
	CodeIdentityProject       Code = "identity-project-mismatch"
	CodeIdentityHardware      Code = "identity-hardware-model-mismatch"
	CodeIdentityEnvironment   Code = "identity-environment-mismatch"
	CodeIdentityModel         Code = "identity-model-mismatch"
	CodePlanKindUnsupported   Code = "plan-kind-unsupported"
	CodeImageInvalid          Code = "image-invalid"
	CodeImageChip             Code = "image-chip-mismatch"
	CodeImageFlashSize        Code = "image-flash-size-mismatch"
	CodeRegionOutsideApp      Code = "region-outside-application"
	CodePortInvalid           Code = "port-invalid"
	CodeResetUnsupported      Code = "reset-unsupported-adapter"
	CodePortBusy              Code = "port-busy"
	CodePlanDigest            Code = "plan-digest-mismatch"
	CodeNoSync                Code = "bootloader-no-sync"
	CodeChipUnsupported       Code = "chip-unsupported"
	CodeChipMismatch          Code = "chip-mismatch"
	CodeFlashUnknown          Code = "flash-size-unknown"
	CodeFlashTooSmall         Code = "flash-too-small"
	CodeFlashTooLarge         Code = "flash-too-large-for-rom"
	CodeSecureBoot            Code = "secure-boot-enabled"
	CodeFlashEncryption       Code = "flash-encryption-enabled"
	CodeSecureDownload        Code = "secure-download-mode"
	CodePartitionTable        Code = "partition-table-mismatch"
	CodeBootSlot              Code = "boot-slot-mismatch"
	CodeUF2Invalid            Code = "uf2-invalid"
	CodeUF2Family             Code = "uf2-family-mismatch"
	CodeUF2Board              Code = "uf2-board-mismatch"
	CodeVolumeNotBootloader   Code = "volume-not-uf2-bootloader"
	CodeUnsupportedTransport  Code = "transport-unsupported"
	CodeTargetMethodMismatch  Code = "target-method-mismatch"
	CodeArtifactRoleMissing   Code = "artifact-role-missing"
	CodeImageLayout           Code = "image-layout-mismatch"
	CodeUpstreamManifest      Code = "upstream-manifest-invalid"
	CodeUpstreamHashMismatch  Code = "upstream-hash-mismatch"
	CodeTrustedKeyInvalid     Code = "trusted-key-invalid"
	CodeVolumeUnreadable      Code = "volume-unreadable"
	CodeManagerClosed         Code = "manager-closed"
	CodeIdentityChipFamily    Code = "identity-chip-family-mismatch"
	CodeArtifactSetIncomplete Code = "artifact-set-incomplete"
)

// Refusal is returned when MeshBridge declines to plan or run a firmware
// operation. Nothing has been written to the device when a Refusal is
// returned by NewPlan or Manager.Start, or by a job before its first write.
// Detail never contains file system paths, serial numbers, MAC addresses or
// other device identifiers.
type Refusal struct {
	Code   Code
	Detail string
}

func (r *Refusal) Error() string { return fmt.Sprintf("firmware refused (%s): %s", r.Code, r.Detail) }

func refuse(code Code, format string, args ...any) *Refusal {
	return &Refusal{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// RefusalCode returns the code of a Refusal in err's chain, or "".
func RefusalCode(err error) Code {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}
