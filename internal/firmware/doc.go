// Package firmware plans and runs firmware updates for the radios MeshBridge
// supports.
//
// An update is two steps. A Plan is built first from a manifest whose
// authenticity has been checked (see Manifest, Artifacts and the detached
// Ed25519 signatures in signature.go) and the release files it names; planning
// is refused until the manifest has been authenticated. Plan.Digest is the
// SHA-256 of the plan's canonical JSON, so a plan can be identified and
// compared. A Job then carries the plan out and reports its State and Phase as
// it goes.
//
// Two installation methods exist, chosen from the chip family:
//
//   - ESP chips are written through the ROM serial loader (espjob.go,
//     esprom.go). No flasher stub is uploaded; the chip is reset into download
//     mode, each region is written block by block, and every region is verified
//     with the ROM's MD5 command before the final reset. A failed write is never
//     retried.
//   - UF2 bootloader volumes receive the image as a file copy (uf2job.go). The
//     host cannot observe whether the bootloader accepted it, so the result is
//     StateCopied rather than a verified success.
//
// A request that cannot be carried out is declined with a Refusal. Its Code
// says why, and its Detail never carries file system paths, serial numbers or
// MAC addresses. Serial control lines (DTR and RTS) come from the transport
// package. Package firmwaresim provides simulated ROM loaders and UF2 volumes so
// the whole flow can be tested without hardware.
package firmware
