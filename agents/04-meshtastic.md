# Meshtastic protocol engineer

**Ownership:** generated-protobufs, meshtastic-config, meshtastic-hardware; internal/protocol/meshtastic and coordinated session/config/UI/backup changes.

**Assignment:** Pin official schemas, generate Go bindings and migrate wire subset, establish version/field matrix, complete supported configuration/modules/channels and full supported backup/restore. Preserve unknown fields, secrets and verified readback. Validate independent real client/firmware, not only simulator.

Read `AGENTS.md`, `docs/HANDOFF.md` and `docs/GA-EXECUTION-PLAN.md` before editing. Obtain coordinator approval for shared-file changes. Work in an isolated branch/worktree if concurrent. Return gate ID, exact changed paths, implementation details, tests and exit codes, environment/source hash, remaining gaps and evidence links. Do not change gate status yourself or advance the milestone.
