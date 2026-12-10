# Meshtastic protobufs: pinned schema and generated Go bindings

MeshBridge encodes and decodes the Meshtastic PhoneAPI with Go types generated
from the official schema. The hand-written protobuf varint encoder/parser was
removed; the package keeps only what the schema does not define: the stream
framing, bounds, correlation, strict-encoding checks and secret redaction.

## Pinned versions

| Item | Version | Source / verification |
|---|---|---|
| Schema | meshtastic/protobufs tag `v2.7.26`, commit `da60cee584c6dc1efbb4a3809b98666505179b85` | `third_party/meshtastic-protobufs/PROVENANCE` (SHA256 of every vendored file) |
| Target firmware | v2.7.26.54e0d8d (stable/"Beta", 2026-06-24) | its protobufs submodule is `6b1ded4` (tag v2.7.25); v2.7.25→v2.7.26 only adds two `HardwareModel` values in the vendored files |
| protoc | 37.0 (`protoc-37.0-win64.zip`) | SHA256 `52c6d9c7e3172f1b4fdd4fe4701f6f743acd95a0cb8cbc8d780cf540ce98ec54`, equal to the GitHub release asset digest |
| protoc-gen-go | v1.36.12 | same version as `google.golang.org/protobuf` in `go.mod`; the script refuses a mismatch |
| Go runtime | `google.golang.org/protobuf v1.36.12` (requires go 1.23; root `go` directive unchanged) | `go.sum` |
| Reference client | Python `meshtastic==2.7.11` (embeds protobufs `da60cee`), `protobuf==7.37.0` | `internal/protocol/meshtastic/testdata/README.md` |

The schema (GPL-3.0) is vendored unmodified under `third_party/meshtastic-protobufs/`
with its LICENSE. Only the import closure of `mesh.proto`, `admin.proto` and
`telemetry.proto` is vendored, plus the nanopb `.options` files that define the
firmware's buffer sizes (used as validation bounds).

**Licensing (unresolved, needs an owner decision):** the generated
`internal/protocol/meshtastic/meshpb` package is derived from GPL-3.0 sources,
while MeshBridge's `LICENSE` is Apache-2.0. Apache-2.0 code may be combined
into a GPL-3.0 work, but a distributed MeshBridge binary that links `meshpb`
must then be offered under GPL-3.0 terms (corresponding source, licence
notice). The previous hand-written encoder used the same field numbers from the
same schema. Either accept GPL-3.0 for distributed builds or obtain different
terms from the Meshtastic project; this change does not alter `LICENSE`.

## Regenerating

1. Download `protoc-37.0-win64.zip` from
   https://github.com/protocolbuffers/protobuf/releases/tag/v37.0 into a scratch
   directory outside the repository and check its SHA256 (above).
2. `GOBIN=<scratch>/bin go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12`
3. `python scripts/gen_meshtastic_proto.py --protoc <scratch>/bin/protoc.exe --protoc-gen-go <scratch>/bin/protoc-gen-go.exe`

The script verifies the tool versions, verifies every vendored file against
`PROVENANCE`, maps each `.proto` to `internal/protocol/meshtastic/meshpb` with
fixed `M` flags (the upstream `go_package` is ignored), generates into a
temporary directory and then replaces the checked-in files. Output contains no
timestamps. `--check` regenerates and fails if anything differs from the
checked-in files; the evidence in `docs/evidence/0.6.21-meshtastic/` shows two
independent generations producing identical bytes.

To move to a newer schema: vendor the new files, update `PROVENANCE` (tag,
commit, hashes, firmware range), regenerate, then run the tests. The tests fail
until every new Config/ModuleConfig field has a policy entry in
`internal/protocol/meshtastic/settings_rules.go`, the reference fixtures are
regenerated with a Python `meshtastic` release that embeds the same commit, and
`docs/MESHTASTIC-CONFIG-MATRIX.md` is re-rendered.

## Package layout (`internal/protocol/meshtastic`)

| File | Role |
|---|---|
| `meshpb/*.pb.go` | generated, do not edit |
| `wire.go` | framing (`0x94 0xC3` + big-endian length, `MaxFrame` = 512), `Decode`, text/config/heartbeat requests |
| `strict.go` | rejects encodings `proto.Unmarshal` would silently resolve (duplicate scalars, several oneof members, wrong wire types, out-of-range bool/32-bit varints, groups) for settings payloads; uses the official `protowire` package |
| `settings.go`, `settings_rules.go` | schema-driven settings sections, typed redacted views, validated edits, policy table |
| `admin.go` | admin get/set request builders, edit transactions, correlated reply decoding |
| `display_admin.go`, `local_config.go` | legacy display and device/position/power API used by the session layer, now thin adapters over the section API |
| `simulator.go` | simulated radio for tests (not firmware validation) |

Encoding note: protobuf-go writes oneof members after the regular fields (for
example `MeshPacket.decoded` after `want_ack`), whereas the Python client and
nanopb write in field-number order. Protobuf parsers accept any order; tests
therefore compare messages semantically, and the Python reference client
verifies the exact bytes MeshBridge sends.

Unknown fields: `proto.Unmarshal` keeps unknown fields and `EditSection`
writes them back unchanged at every nesting level (tested), so settings added by
firmware newer than the pinned schema survive a read-edit-write cycle.
Firmware built from the same schema (nanopb) does not keep unknown fields.
