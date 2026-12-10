native-ble evidence (milestone 0.5.0 gate `native-ble`; not a gate decision)
=============================================================================

Scope: Go-native Windows BLE central (tinygo.org/x/bluetooth v0.17.0) as
transport kind "ble-native"; firmware GATT contracts pinned in docs/BLE.md.
Environment: see environment.txt (Windows 11 x64 Pro 10.0.26300, Go 1.27.5,
GOTOOLCHAIN=local, no cgo, Intel Wireless Bluetooth USB adapter).
No Meshtastic or MeshCore radio was attached: no radio GATT session, pairing,
sync or payload test has been run. Gate `ble-hardware` remains blocked.

Log                           What it shows                                    Exit
----------------------------  -----------------------------------------------  ----
gofmt.txt                     gofmt -l ./cmd ./internal (no output)             0
go-mod-verify.txt             all modules verified                              0
go-vet.txt                    go vet ./...                                      0
go-vet-linux-transport.txt    GOOS=linux go vet ./internal/transport/...        0
go-build-linux.txt            GOOS=linux go build ./...                         0
go-build-darwin.txt           GOOS=darwin go build ./...                        0
go-test-all.txt               go test -count=1 ./... (whole repository)         0
go-test-ble-verbose.txt       BLE unit tests (fake GATT backend), hub, bridge   0
                              and route tests, verbose; the live test SKIPs
                              there by design (needs MESHBRIDGE_BLE_LIVE=1)
go-test-ble-repeat20.txt      BLE/scanner unit tests repeated 20x (flakiness)   0
govulncheck.txt               govulncheck@v1.11.0 ./... : no vulnerabilities    0
                              (golang.org/x/sys raised v0.23.0 -> v0.44.0 to
                              clear package-level GO-2026-5024)
milestone-gate-unittest.txt   python -m unittest (milestone gate script tests)  0
live-adapter-radio-off.txt    live test with the Windows Bluetooth radio OFF:   1
                              scan fails with "adapter off or unavailable"
                              (expected failure path, not an empty success)
live-adapter-radio-on.txt     live test with the radio ON: 8 s scan ended       0
                              cleanly (counts only: 133 reports, 13 devices,
                              0 mesh-service devices); mid-scan cancel stopped
                              in 1 ms; 3 immediate start/cancel cycles stopped
                              cleanly; a following 2 s scan completed

The radio was off on arrival; it was switched on (Windows.Devices.Radios,
access Allowed) only for the live-on run and switched off again afterwards.
Evidence contains no device names, addresses or PINs.
Race detector: not run (requires cgo, unavailable on this machine).
