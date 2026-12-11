# Network binding and notifications (0.6.8, re-audited 0.6.21)

The outbox compares the saved protocol, local node identity, transport endpoint and an installation-keyed HMAC-SHA256 fingerprint of reported RF/channel settings. The proof key is domain-separated from the protected history key, so it is stable across SQLite restarts and differs between installations. Raw channel keys and settings are not published through the API. A fingerprint is not public network identification or physical device attestation.

- Meshtastic: capture the reported LoRa configuration (Config oneof field 6) and channel frames, ordered by slot; require a synchronized local node, one primary channel and reported supported active PSK formats. Changes in the observed frames invalidate previous proofs. Semantically equivalent but differently serialized configuration may conservatively change the fingerprint; every `config.lora` field (including non-rebooting ones such as `hop_limit`) is network material.
- MeshCore: use reported frequency, bandwidth, spreading factor, coding rate and channel slot responses; require the full advertised slot inventory (bounded to 64). Slot writes invalidate the proof until successful readback. Firmware that cannot report the full inventory has no proof. Ordinary immediate sends can still be explicitly initiated, but a proofless delayed draft cannot be released.
- Missing or changed proof: delayed drafts remain queued. Old drafts are retained without proof; review their contents and re-create them using the current radio/network if desired. No automatic rebinding or RF resend. Incoming history from before configuration synchronization may have no proof.
- Physical firmware interoperability and the completeness/freshness of reported settings remain unverified. The application cannot guarantee that an external change not reported by the radio has been detected. Verify settings before transmitting; the comparison is not cryptographic remote attestation.

## Configuration paths and tests (0.6.21)

Every configuration-changing path was re-audited after the 0.6.21 administration work. The tests drive the hub as the UI does, against the firmware simulators, and check three properties:

1. **Refused** — a draft queued under the pre-change fingerprint is not released once the change lands; the refused attempt writes nothing to the radio, the record stays `queued`, nothing is retried automatically, and the session itself rejects the stale proof (no cross-network send).
2. **Fresh** — the fingerprint after the change is the one computed from the radio's own reported state: a new session on the same radio, or fresh slot reads, reproduces it; restoring the original state reproduces the original fingerprint.
3. **Fail closed** — while the radio's state is unknown (set acknowledgement lost but the set applied, readback failed, radio unreachable after a commit, slots invalidated by a modem change) no fingerprint is published: nothing can be released, and a connected radio refuses new drafts. A disconnected radio may keep an offline draft against its last binding; it is re-verified before any release.

Settings that are not network material (Meshtastic owner, MeshCore tuning, client repeat and path hash mode) keep the fingerprint by design. Their tests prove the fingerprint is unchanged and recomputed from fresh state, that drafts are still released only explicitly and exactly once, and that a lost reply or outage fails closed.

All tests are in `internal/radios/network_identity_test.go` unless noted.

| Path | Network material | Test (properties) |
|---|---|---|
| Meshtastic direct section write — channel (`channel.N`, incl. PSK) | yes | `TestMeshtasticConfigPathsNetworkIdentity/direct_channel_write` (1, 2); `TestMeshtasticConfigPathsFailClosed/direct_channel_write/lost_acknowledgement` (3) |
| Meshtastic direct section write — `config.lora` non-reboot field | yes | `TestMeshtasticConfigPathsNetworkIdentity/direct_lora_write` (1, 2); `TestMeshtasticConfigPathsFailClosed/direct_lora_write/lost_acknowledgement` (3) |
| Meshtastic transactional section write — `config.lora` reboot field | yes | `TestMeshtasticConfigPathsNetworkIdentity/transactional_lora_write` (1, 2); `TestMeshtasticConfigPathsFailClosed/transactional_lora_write/lost_acknowledgement` and `/radio_unreachable` (3) |
| Meshtastic owner (transactional) | no | `TestMeshtasticConfigPathsNetworkIdentity/owner_write` (unchanged, fresh, explicit single release); `TestMeshtasticConfigPathsFailClosed/owner_write/*` (3) |
| Meshtastic restore (`meshtastic/restore`, channel with secrets) | yes | `TestMeshtasticRestoreNetworkIdentity` (1, 2, 3: lost acknowledgement during restore) |
| Meshtastic native BLE automatic reconnect | yes (recomputed per session) | `TestMeshtasticNativeBLEReconnectNetworkIdentity` (unchanged radio keeps the fingerprint, outage fails closed, configuration changed while disconnected is refused) |
| MeshCore RF/modem (`meshcore/device/set` RF) | yes | `TestMeshCoreModemChangeNetworkIdentity` (3: closed until slots are re-read and on a lost modem reply; 2: fresh slot reads, original modem reproduces the original fingerprint; 1) |
| MeshCore channel slot (`meshcore/channel/set`) | yes | `TestMeshCoreChannelChangeNetworkIdentity` (1, 2, 3: lost write reply); also `TestChangedMeshCoreNetworkBlocksRelease` (`history_test.go`) |
| MeshCore tuning (`meshcore/tuning/set`) | no | `TestMeshCoreLocalOptionsNetworkIdentity/tuning` |
| MeshCore radio options — path hash mode | no | `TestMeshCoreLocalOptionsNetworkIdentity/path_hash_mode` |
| MeshCore radio options — client repeat (re-sends the modem command) | no | `TestMeshCoreLocalOptionsNetworkIdentity/client_repeat` |
| MeshCore restore (`settings/restore`, `rf-modem`, `channel:N`) | yes | `TestMeshCoreRestoreNetworkIdentity` (1, 2, 3) |
| Meshtastic direct channel write, session level | yes | `TestMeshtasticDirectChannelWriteRefreshesNetworkProof` (`internal/session/meshtastic_settings_test.go`) |

Defect fixed in 0.6.21: a Meshtastic **direct** write of a network section (`channel.N` or a non-rebooting `config.lora` field) kept the old fingerprint when the set reached the radio but its acknowledgement or readback was lost, or the readback differed. A draft queued under the old network could then be released onto the changed network. Transactional writes invalidated the proof only after the set was acknowledged. Both paths now discard the section's proof material before the set is sent (`session.invalidateNetwork`); only a verified readback or a fresh synchronization publishes a new fingerprint. After a rejected or unverified network-section write, reconnect to re-establish the fingerprint. MeshCore already discarded proofs before modem and channel writes.

Limits: the simulators are not firmware. Lost replies are modelled by dropping the radio's replies on the link; a physical radio may behave differently (for example a partial write). Physical RF/channel proofs for both firmwares on real radios remain required for the gate.

## Notifications

Native notifications are off by default each launch. Enable them in the browser-host or native desktop UI; both hosts use `application.Open`, which wires `notify.Service` to `notify.OpenPlatform` and to the all-radio arrival counter, and close it on shutdown. The service submits only the count of new durably archived incoming messages since enabling, never message text, node identity, radio name, channel name or location. It batches on a one-second interval, does not replay pre-enable arrivals, reports failures and closes the native sink on disable or shutdown. Windows uses `Shell_NotifyIconW` (a notification-area icon and balloon, shown by Windows 10/11 as a toast attributed to the executable); Linux requires notify-send and a desktop notification service; macOS uses osascript. OS settings (Do Not Disturb, per-app notification settings) may suppress the banner even when submission succeeds.

Clicking the notification does nothing: the icon registers no callback message, so it neither focuses nor opens MeshBridge, and the notification has no close action of its own beyond the OS's.

### Windows verification (0.6.21)

`internal/application/notify_windows_e2e_test.go` runs only with `MESHBRIDGE_WINDOWS_NOTIFY_E2E=1` (otherwise it reports a skip). It drives the production path (`application.Open` → bridge `notifications/set` → `notify.Service` → `Shell_NotifyIconW`) with two simulated Meshtastic radios. It checks the OS side independently: the Windows notification platform (`UserNotificationListener`, queried through PowerShell, reading only this executable's notifications) and the shell (`EnumWindows`, `Shell_NotifyIconGetRect`). It proves the following:

- **Opt-out (default):** arrivals on both radios create no window, no icon and no notification.
- **Opt-in:** the icon is registered with the shell. Arrivals from before enabling are not replayed.
- **All-radio unread:** one arrival on each radio yields notification text that is exactly `MeshBridge` / `2 new mesh message(s). Open MeshBridge to view.`. It contains no message text, sender, node name, radio name, address or channel name.
- **Disable:** the icon and window are removed, and Windows withdraws the delivered notification when its banner period ends (about 6 s). Later arrivals are silent.
- **Shutdown:** `Application.Close` removes the icon and the notification, and the preference API is closed.
- **Process exit:** after a child process exits, the shell reports no icon for its window and the notification is withdrawn. This holds both after a clean shutdown and after an abrupt `os.Exit` with no cleanup.

Evidence: `docs/evidence/0.6.21-security/windows-notification-e2e.txt` (Windows 11 Pro 10.0.26300, exit 0). That run did not use the packaged Wails desktop executable, and the banner's pixels on screen were not captured. The listener proves the notification was accepted and held by the OS, not that a banner was drawn while Do Not Disturb was active. `Shell_NotifyIconGetRect` cannot rule out a stale icon that Explorer draws until it is hovered.

## Remaining verification

1. Back up both database files and the history key together. Use a separate temporary profile path for tests. On Windows, run `python test/storage_smoke.py PATH-TO-MeshBridge.exe` from the source tree, and run `go test ./...` to exercise the SQLite/DPAPI and migration tests on that host.
2. Re-run the notification end-to-end check against the packaged desktop executable (`./desktop/build-windows.ps1 -NativeSmoke`, then enable notifications and receive simulator messages). Record the executable version.
3. On authorized physical radios, verify the following, using lawful region settings:
   - Unchanged configuration permits release after reconnect.
   - Changed channel key or RF settings block old drafts.
   - Unavailable settings block delayed release.
   - No secret is exposed in exported state.

   Record firmware versions, hardware revisions and actual outcomes. Never infer physical interoperability from simulators.
