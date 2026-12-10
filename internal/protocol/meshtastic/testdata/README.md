# Meshtastic interoperability fixtures

## reference_fixtures.json (Python → Go)

Encoded by the official Python client, an implementation independent of
MeshBridge's generated Go code:

- Generator: `scripts/meshtastic_reference_fixtures.py generate`
- Package: PyPI `meshtastic==2.7.11` (its bundled `*_pb2` modules are generated
  from meshtastic/protobufs commit `da60cee584c6dc1efbb4a3809b98666505179b85`,
  the commit pinned in `third_party/meshtastic-protobufs/PROVENANCE`), runtime
  `protobuf==7.37.0`, Python 3.14.10. Versions are recorded in the file.
- Content: 46 messages — FromRadio my_info, node_info, every Config and
  ModuleConfig variant, primary/secondary channel, text/position/telemetry
  packets, routing ACK and NAK, admin get_config/get_module_config/
  get_channel/get_owner responses with session passkey, config_complete_id,
  rebooted; ToRadio want_config_id, heartbeat, text packet, admin set_config with
  session_passkey and admin get_config. Each entry has the hex bytes, the proto3
  JSON mapping and, for packets, the decoded payload JSON.
- All keys, passwords, names and positions are obvious test values (for
  example PSK `00 01 … 0f`, private key `22 × 32`, `test-password`).

Go tests (`fixtures_test.go`) decode every message, require that the Go schema
knows every field (no unknown fields), compare the JSON mappings, re-encode to
an equal message of identical size, and check MeshBridge's own `Decode`,
`DecodeSection` and request builders against them.

The Python package names its proto package `meshtastic.protobuf` while the
upstream schema uses `meshtastic`; the package name is not part of the wire
format.

## go_encoded.json (Go → Python)

The exact bytes MeshBridge's builders produce (text, want_config, heartbeat,
admin get/set for config, module config, channel and owner with session
passkey, begin/commit edit). `TestGoEncodedFixtures` keeps the file current
(`MESHBRIDGE_UPDATE_FIXTURES=1` to regenerate); `scripts/meshtastic_reference_fixtures.py
verify` decodes each with the reference client and compares it with a message
built independently in Python. The output is recorded in
`docs/evidence/0.6.21-meshtastic/python-verify.txt`.

## fuzz/

Regression inputs for the Go native fuzz targets. `FuzzEditSection/a814ce73abf44514`
was found by fuzzing (a NaN float made the test's equality check fail; the
production code was correct) and is kept as a seed.

## Regenerating

```
python -m venv <scratch>/venv
<scratch>/venv/Scripts/python -m pip install meshtastic==2.7.11
<scratch>/venv/Scripts/python -I scripts/meshtastic_reference_fixtures.py generate internal/protocol/meshtastic/testdata/reference_fixtures.json
MESHBRIDGE_UPDATE_FIXTURES=1 go test ./internal/protocol/meshtastic -run TestGoEncodedFixtures
<scratch>/venv/Scripts/python -I scripts/meshtastic_reference_fixtures.py verify internal/protocol/meshtastic/testdata/go_encoded.json
```
