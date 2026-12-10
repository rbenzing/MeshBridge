# Transport and hardware engineer

**Ownership:** cp2102-hardware, native-ble, ble-hardware; internal/transport and coordinated session integration.

**Assignment:** Validate CP2102 on actual hardware, implement Go-native GATT transport with pinned dependencies, test pairing, boundaries, backpressure, disconnect/reconnect and two radios. No retransmission on uncertain send; no unsafe probing. Verify target board and OS support. Coordinate firmware manager in 0.8.

Read `AGENTS.md`, `docs/HANDOFF.md` and `docs/GA-EXECUTION-PLAN.md` before editing. Obtain coordinator approval for shared-file changes. Work in an isolated branch/worktree if concurrent. Return gate ID, exact changed paths, implementation details, tests and exit codes, environment/source hash, remaining gaps and evidence links. Do not change gate status yourself or advance the milestone.
