# BLE transport (experimental)

The loopback web UI uses Web Bluetooth on a compatible browser. Native BLE is deferred; there is no external cloud service. Browser picker/pairing is user initiated. The Go transport adapter wraps each complete GATT payload into the existing stream decoder framing; outgoing frames are validated and stripped before writing GATT. This assumes each characteristic read/notification supplies one full firmware payload. MTU negotiation and platform permissions are browser/OS controlled and are unverified on real hardware. No arbitrary fragmentation is attempted. Keep the tab open; browser timer throttling may cause lease expiry. No automatic replay on uncertain writes. The backend lease is per connection and required for push/next/close calls. All endpoints still require the per-run loopback bearer token. Bounded queues fail closed on overflow. The frontend does not retain pairing PINs.

Meshtastic: service 6ba1b218-15a8-461f-9fa8-5dcae273eafd; ToRadio write-with-response; FromNum notify; FromRadio repeatedly read until empty, with periodic fallback drain. No serial wake preamble.

MeshCore: Nordic UART service 6e400001-b5a3-f393-e0a9-e50e24dcca9e; RX write and TX notification. Use BLE companion firmware; existing command sequencer remains in Go. No USB framing sent to GATT.

References:
- https://github.com/meshtastic/meshtastic-sdk/blob/main/docs/protocol.md
- https://github.com/meshcore-dev/MeshCore/blob/main/docs/companion_protocol.md
- https://developer.mozilla.org/en-US/docs/Web/API/Web_Bluetooth_API

Hardware acceptance: test pairing/PIN, notification/read behavior, full sync, maximum message length, reconnect, two radios at once, browser tab closure, radio reboot, and disconnect during write. Validate actual firmware version and board target first. Native BLE and hardware signoff remain outstanding.
