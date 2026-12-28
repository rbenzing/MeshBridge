<div align="center">

<img src="desktop/icon/icon.svg" alt="" width="112">

# MeshBridge

[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/badge/License-GPL--3.0--only-blue?style=for-the-badge)](LICENSE)
[![Buy Me A Coffee](https://img.shields.io/badge/Buy%20Me%20A%20Coffee-FFDD00?style=for-the-badge&logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/russellbenzing)

**An offline-first client for Meshtastic and MeshCore companion radios**

🛰️ **Multi-radio sessions** • 💬 **Local chat and history** • 🔌 **USB, TCP and experimental BLE** • 🔐 **Encrypted local storage**

[Screenshots](#-screenshots) • [Features](#-features) • [Build](#-build) • [Use](#-use) • [Limitations](#-limitations) • [Documentation](#-documentation)

</div>

---

MeshBridge comes in two forms: a desktop app for Windows (preview) and a program that opens in your browser. Neither uses a cloud service or an account.

- **Desktop app:** download the Windows zip from the [releases](https://github.com/rbenzing/MeshBridge/releases), or [build it yourself](desktop/README.md).
- **In the browser:** the program serves its interface on loopback with a random per-run bearer token. Keep it running while you use it, and never share the session URL.

## 📸 Screenshots

The desktop app with a simulated radio:

| | |
| --- | --- |
| ![Overview: connection, nodes heard, key settings and latest messages](docs/images/overview.png) **Overview** | ![Messages: conversations on the left, the open channel on the right](docs/images/messages.png) **Messages** |
| ![Nodes and map: a table of the nodes the radio has heard](docs/images/nodes.png) **Nodes & map** | ![Configuration in the dark theme: region, modem preset and transmit power](docs/images/configuration-dark.png) **Configuration, dark theme** |

## ✨ Features

- **🛰️ Multiple radios** — manage up to 16 sessions, each with its own console, nodes and chat; save profiles and optionally reconnect USB/TCP sessions.
- **🔌 Flexible connections** — connect over USB serial or TCP. Browser-mediated Bluetooth LE is experimental and requires Web Bluetooth support.
- **💬 Radio messaging** — use the supported Meshtastic and MeshCore companion protocol subsets for synchronization and chat.
- **📚 Local chat history** — keep searchable, encrypted message history, manage unread conversations and export records. An optional outbox holds drafts for explicit release; messages are never automatically retried.
- **⚙️ Device tools** — view available telemetry and make selected, validated settings changes with confirmation and readback. Encrypted settings backups cover supported fields, not a complete firmware image.
- **🧪 Simulator** — try the interface and console without a radio. Simulator behavior is synthetic and does not establish hardware or over-the-air compatibility.

## 🏗️ Build

Requires the Go version specified in [`go.mod`](go.mod). Linux and macOS source builds need cgo and SQLite development headers; Windows uses the system `winsqlite3.dll`.

```bash
go run ./cmd/meshbridge
```

The browser opens automatically. Keep the terminal running while using MeshBridge. To build an executable:

```bash
# Linux / macOS
go build -o meshbridge ./cmd/meshbridge

# Windows
go build -o meshbridge.exe ./cmd/meshbridge
```

The Wails/React desktop preview and its build instructions are in [`desktop/`](desktop/README.md).

## 🚀 Use

1. Start MeshBridge using the command above.
2. Add a radio session, choose its protocol and transport, then connect. The desktop app guides you through this on its first start and under **Radios › Add radio**.
3. Wait for synchronization before using protocol features that require it. For simulator testing, choose the simulator and use its echo function.

For MeshCore, use companion firmware rather than repeater or room-server firmware. For USB serial, close other programs using the port before connecting. For TCP, connect only to a device you trust.

## ⚠️ Limitations

- MeshBridge implements bounded protocol subsets; it is not a full Meshtastic or MeshCore administration suite. Some settings and operations are read-only, unsupported or firmware-dependent.
- Bluetooth LE uses browser Web Bluetooth and remains experimental. macOS serial is not implemented; Linux/macOS GUI support is not certified. Check the [current handoff](docs/HANDOFF.md) for what has and has not been verified.
- TCP transport is plaintext. A successful transport submission or channel acceptance does not prove RF delivery. MeshCore direct acknowledgments are recorded only when a matching acknowledgment is observed.
- The simulator is synthetic. Test results against it do not demonstrate interoperability with physical radios.
- Local radio and device settings can affect radio behavior. Review each confirmation and use lawful, device-compatible radio parameters.

## 🔐 Local data

Chat and saved profiles are encrypted at rest, with keys stored separately. Keep each database together with its matching key file and back them up before upgrading. Legacy plaintext copies or disk remnants are not securely erased by migration. See [storage](docs/STORAGE.md) and [encryption and recovery](docs/ENCRYPTION.md).

## 📖 Documentation

- [USB, TCP and Bluetooth LE](docs/BLE.md)
- [Chat, history and outbox](docs/CHAT.md)
- [Network identity and outbox safety](docs/NETWORK-IDENTITY.md)
- [Device settings](docs/DEVICE-SETTINGS.md)
- [Encrypted settings backup](docs/SETTINGS-BACKUP.md)
- [Channels](docs/CHANNELS.md)
- [Project status and verification handoff](docs/HANDOFF.md)
- [Milestone gates](docs/MILESTONE-GATES.json) and [phase tracker](docs/PHASE-TRACKER.md)

## 📄 License

The current source is licensed under **GPL-3.0-only**; see [`LICENSE`](LICENSE). Releases through 0.6.20 were published under Apache-2.0.

## ❤️ Support

If MeshBridge is useful to you, you can support the work:

<div align="center">

[![Buy Me A Coffee](https://img.shields.io/badge/Buy%20Me%20A%20Coffee-FFDD00?style=for-the-badge&logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/russellbenzing)

</div>
