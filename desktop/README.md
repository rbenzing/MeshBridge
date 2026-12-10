# Wails / React desktop integration preview (0.6.5)

This separate Go module shares the production Go application, radio drivers and relational SQLite stores with the existing command-line/browser host. It does not start a localhost HTTP listener: Wails binds `Desktop.Request` directly to an allowlisted in-process handler. UI-provided strings are rendered as React text, not HTML. No arbitrary shell commands, HTTP destinations or filesystem paths are exposed by the binding. Native save dialogs require an explicit destination and refuse to overwrite existing files.

The React TypeScript UI implements radio/profile management, raw terminal, Meshtastic and MeshCore live chat and nodes/contacts, telemetry summaries, and searchable persistent history with manual outbox release. USB/TCP/simulator are supported by the shared core. **Native Bluetooth and notifications remain outstanding**; the desktop explicitly disables browser BLE leases. The older browser host continues to provide its existing Web Bluetooth behavior while native BLE is unfinished. Do not run both hosts against the same databases at once.

## Build on Windows 11 x64

Prerequisites: Go 1.23.2 or compatible, Node 22, Microsoft Edge WebView2 runtime, and network access to Go/npm registries. From a PowerShell prompt in the repository:

```powershell
.\desktop\build-windows.ps1
```

Expected output: `desktop/build/bin/MeshBridge-desktop.exe`. The script installs the declared React dependencies, typechecks/bundles the UI, resolves the Wails module, and invokes the pinned Wails v2.11.0 CLI. Direct dependencies are pinned, but transitive lockfiles cannot be generated here. Review and commit `desktop/go.sum` and `desktop/frontend/package-lock.json` after a successful connected build; future builds should use `npm ci` once reviewed. The current dependency versions are provisional pending security audit and runtime validation. Once lockfiles are reviewed, use `-Locked` to fail if any reviewed dependency manifest changes and to require `npm ci`. The build checks Go module integrity and builds frontend assets once. Wails documentation: https://v2.wails.io/docs/reference/options/ and https://v2.wails.io/docs/howdoesitwork/.

## Native WebView2 validation (Windows x64)

```powershell
.\desktop\build-windows.ps1 -NativeSmoke
# Once reviewed lockfiles exist:
.\desktop\build-windows.ps1 -Locked -NativeSmoke
```

`-NativeSmoke` additionally builds a separate executable using the `meshbridge_native_smoke` Go tag. It opens a real Wails window with the React bundle and runs an embedded DOM interaction test through the actual Wails Go bindings. It uses only isolated temporary simulator databases. It checks connection, raw echo, radio isolation, profile save, Meshtastic chat and archive, offline draft and normal shutdown; the Go harness independently checks records and reopens both databases. A failed or timed-out smoke process fails the build. The smoke script is absent from the production build and is not distributed as the normal executable. The separate browser smoke still exercises the real Go core with a test-only binding shim. Neither suite replaces hardware tests or interactive native dialog testing.

## Verification status

The Go core, in-process bridge and exclusive export file writer are tested in the root module. Standalone API types pass strict TypeScript checking; TSX syntax is validated without React dependencies. Full React typechecking, bundling, Wails compilation and both UI runtime tests have **not been verified** here because the dependency registries cannot be resolved and Windows is unavailable. `.github/workflows/desktop-preview.yml` includes the native test, browser smoke and a production-window launch/close check; the workflow has not been executed remotely. Native BLE/notifications, full UI parity, audited lockfiles, physical devices and native dialog tests remain outstanding. The v0.1.0 gate stays blocked. The Windows ZIP accompanying 0.6.5 is the existing browser-host executable, not the unbuilt native desktop preview.

Wails runtime reference for native testing: https://v2.wails.io/docs/reference/runtime/window/ and https://v2.wails.io/docs/reference/cli/.
