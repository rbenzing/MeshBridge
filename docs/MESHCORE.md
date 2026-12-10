# MeshCore companion integration
Targets serial companion protocol v3 subset. USB direction markers differ; frames use little-endian lengths and a bounded payload (176 bytes, with older firmware using 172). No probing unknown firmware. The worker owns the command sequence, one outstanding request at a time, separates push events, and disconnects on an unexpected reply/timeout. Known full contact keys are retained, with six-byte prefix collision checks before sending. Contact positions are treated as advertised data, not direct RF reachability. Public key prefixes in received messages are not assumed globally unique. No secret/PIN retention. Message queue is bounded in app memory; firmware queue retrieval can be destructive, so persistent storage remains a critical future milestone. Read-only device diagnostics are intentionally not configuration writes. Test fixtures are synthetic, not captures from hardware.

References:
- https://docs.meshcore.io/companion_protocol/
- https://github.com/meshcore-dev/MeshCore/wiki/Companion-Radio-Protocol
- https://github.com/meshcore-dev/MeshCore/blob/main/docs/companion_protocol.md
- https://github.com/meshcore-dev/MeshCore/issues/3022 (frame size change context)
