# Phase tracker

**Minor advancement frozen at 0.6.x.** Earlier milestones must be closed in order. The previous implemented labels refer to code subsets only and do not constitute milestone sign-off. `MILESTONE-GATES.json` is the acceptance ledger; run `python scripts/milestone_gate.py 0.7.0` before advancing, and add `--release` to check the target itself. Never change a gate to pass without evidence.
| Version | Scope | Status |
|---|---|---|
| 0.1.0 | Go core, embedded UI, TCP, echo simulator, loopback authentication | Partial: backend unit tests and vet pass; 0.6.4 Wails/React preview source and shared Go bridge implemented; 0.6.5 adds native WebView2 simulator smoke source, locked build option and tested export safeguards; dependency-backed build, UI parity and native runtime verification blocked; relational chat/profile SQLite schema and migration implemented/tested on Linux in 0.6.3; Windows runtime validation outstanding |
| 0.2.0 | Windows and Linux USB serial, discovery, raw console | Partial: serial code implemented; hardware validation outstanding |
| 0.3.0 | Meshtastic framing, synchronization, chat, nodes | Partial: stream subset and simulator implemented; device telemetry added in 0.4.0; official generated protobufs, settings, independent firmware tests outstanding; 0.6.6 adds redacted channel and configuration-section inventory, 0.6.9 adds typed read-only display diagnostics; 0.6.10 adds redacted non-restorable configuration reports; 0.6.12 adds verified local display timeout/flip writes in the simulator and Go bridge; 0.6.13 adds carousel, bold and motion wake writes; full settings and restorable backup still open; 0.6.1 adds routing variant and peer/address/channel correlation fixes |
| 0.4.0 | MeshCore companion | Partial: USB v3 protocol subset, contacts, chat, ACK, battery, read-only RF settings, simulator and tests implemented; 0.6.6 adds local companion channel read/write/delete with readback and stale-edit guard; 0.6.9 adds local name and clock management with readback; 0.6.13 adds local advertised coordinates with stale-value validation and readback; real firmware, repeater/room administration and remaining device settings outstanding |
| 0.5.0 | BLE and multi-radio | Partial: multi-radio sessions, endpoint reservation, USB/TCP reconnect and persistent profiles implemented; browser-mediated BLE GATT bridge for both drivers implemented and simulator tested; native BLE, physical pairing and interoperability outstanding |
| 0.6.0 | Persistent messaging and storage | Partial: relational SQLite history (0.6.3), capture for both drivers, identity-scoped outbox, manual dispatch, search, conversation filters, paging, unread, browser notifications and page export implemented and backend-tested; 0.6.7 encrypts message bodies and authenticates record metadata; all-radio unread feed and browser notifications implemented; 0.6.10 encrypts all saved profile fields; 0.6.11 encrypts all chat record/binding/target/tombstone payloads and adds portable key recovery; Windows SQLite/DPAPI runtime validation outstanding; 0.6.8 adds network configuration fingerprint binding and native notification code; native display, complete/fresh firmware reporting, browser and physical validation outstanding |
| 0.7.0 | Offline maps and topology | Not implemented |
| 0.8.0 | Administration and firmware | Not implemented |
| 0.9.0 | Security, packaging, QA | Not implemented |
| 1.0.0 | Hardware-tested GA | Blocked on preceding work and real devices |

0.6.14: MeshCore local companion policy editing tested; broader device/remote administration remains open. Host evidence collector available for Windows runtime validation. Formal status: 6 pass, 2 open, 11 blocked.

0.6.15: manual MeshCore contact approval/dismissal/removal implemented and simulator/bridge tested; broader administration and independent runtime gates still outstanding. 6 pass, 2 open, 11 blocked; minor advancement remains locked.

0.6.16: supported local display/name/position/policy backup and restore implemented and tested; full backup and firmware administration remain open. 6 pass, 2 open, 11 blocked.

0.6.17: optional one-slot MeshCore channel and secret backup/restore implemented and simulator/bridge tested. Other channels, full firmware administration and independent hardware/runtime validation remain open. 6 pass, 2 open, 11 blocked.

0.6.18: full reported MeshCore channel inventory encrypted backup and verified per-slot restore implemented; no gate closure.

0.6.19: MeshCore local modem and TX power management and RF backup/restore implemented and simulator/bridge tested. 6 pass, 2 open, 11 blocked. No minor advancement.

0.6.20: Meshtastic device, position and power typed local config/read/write/readback and opt-in extended backup/restore implemented. 6 pass, 2 open, 11 blocked. No minor advancement.

Handoff at 0.6.20: external connected Windows development environment and physical radios required for gate closure. See docs/HANDOFF.md, docs/GA-EXECUTION-PLAN.md and agents/. No status or version changes.

**Owner override (2026-12-10):** the project owner directed that 0.7.0 (`maps-topology`) code begin before the 0.1–0.6 gates close, because physical radios are not available. 0.7 work is tracked as *code complete, verification pending*. The ledger and `scripts/milestone_gate.py` are unchanged: `maps-topology` remains `open` until its own evidence is reviewed, and the 0.7.0 milestone cannot be signed off or released while any earlier criterion is not `pass`. Application patch versions continue as 0.6.x until the earlier gates close.

**License:** relicensed to GPL-3.0-only from 0.6.21 (owner decision, 2026-12-10), because the generated Meshtastic protobuf code is GPL-3.0.

**Owner override (2026-12-11):** the project owner directed that work continue through 0.8.0 (`radio-administration`) before the 0.1–0.7 gates close. 0.8 work is tracked as *code complete, verification pending*, on the same terms as the 0.7 override: the ledger and `scripts/milestone_gate.py` are unchanged, `radio-administration` stays `open` until its own evidence is reviewed, no 0.8.0 release or sign-off happens while an earlier criterion is not `pass`, and application patch versions continue as 0.6.x. Firmware flashing and destructive radio commands remain operator-approved, per-action only; none are run against hardware by the development team without the operator present.

**UI/UX modernization (owner directive, 2026-12-11):** the desktop application (Go/Wails/React) is to be redesigned from one long scrolling page into a navigable desktop product: information architecture, progressive disclosure (standard and advanced), onboarding, design system with light and dark themes, operational overview, desktop interaction patterns and WCAG 2.2 AA accessibility, with no loss of function. Phases: A discovery, B UX architecture, C design system, D implementation, E quality assurance. Deliverables live under `docs/ux/`. The 0.8 administration screens are built directly in the redesigned shell. The browser UI keeps functional parity in its existing layout. Status: phase A started.
