# MeshBridge plan
Go desktop mesh client for Heltec V3/R8, Windows first. Transport abstraction (USB serial CP2102, BLE, TCP, simulation); firmware drivers (Meshtastic, MeshCore, raw); chat, console, map, topology, telemetry, settings, backups and safe firmware management. Offline-first, no cloud, local data protection and regional RF safeguards. Wails + React + TypeScript desktop integration preview added in 0.6.4; dependency resolution, full build, UI parity and runtime verification blocked; 0.6.5 adds a separate tagged native simulator smoke harness and locked-build support; both require a connected Windows host to run. Embedded UI is temporary. Relational SQLite schema for current chat/profile scope implemented in 0.6.3; Message-body encryption and all-radio unread feed added in 0.6.7; 0.6.8 adds durable configuration fingerprints and opt-in native notification source; native notification display, complete live network verification and full storage protection still require validation. Windows runtime validation remains required. See phase tracker; do not claim GA until real USB/BLE, supported firmware, interoperability, QA, signed packaging and documentation pass. Each minor milestone requires all acceptance criteria and evidence to pass before the next minor begins. Open or blocked criteria prohibit advancement. Remediation uses cumulative patch releases; no existing work is discarded. Check the gate manifest and run the milestone gate before beginning or releasing a minor version.

0.6.13: extended display and MeshCore advertised coordinates implemented and simulator-tested; 0.6.12: local Meshtastic display administration implemented and simulator-tested; full settings, backup/restore and hardware validation still open. No minor advancement.

0.6.11: completed protected chat payload schema and portable key recovery implementation. Windows DPAPI runtime verification remains a mandatory gate. No minor advancement.

0.6.14: version-gated MeshCore companion privacy policy administration and host-validation evidence collector. Manual contact approval and broader administration remain open. Collect Windows evidence before closing runtime gates. No minor advancement.

0.6.15: manual MeshCore contact approval/dismissal/removal implemented and simulator/bridge tested; broader administration and independent runtime gates still outstanding. 6 pass, 2 open, 11 blocked; minor advancement remains locked.

0.6.16: encrypted scoped local settings backup/restore with preview and per-section verification; simulator/bridge tested. Full firmware configuration, channels, security settings and independent physical/runtime validation remain unresolved. Minor advancement locked.

0.6.17: optional single-slot MeshCore encrypted channel backup/restore, fresh radio identity and stale-key checks, exact readback and redacted preview. Full channel inventory backup, other firmware configuration, native runtime and hardware validation remain unresolved; minor advancement locked.

0.6.18: full MeshCore channel inventory backup and per-slot restoration implemented; remaining RF/local/remote administration and external validation still open.

0.6.19: local MeshCore modem and power read/write/readback, network proof invalidation, encrypted RF settings backup/restore implemented; remaining local/remote firmware administration and external validation open.

0.6.20: typed local device, position and power settings, readback and encrypted backup/restore added; full config/modules/channels and external runtime validation remain open.

Handoff at 0.6.20: external connected Windows development environment and physical radios required for gate closure. See docs/HANDOFF.md, docs/GA-EXECUTION-PLAN.md and agents/. No status or version changes.
