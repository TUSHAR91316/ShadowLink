<p align="center">
  <img src="docs/assets/shadowlink-logo.svg" width="88" height="88" alt="ShadowLink Logo" />
</p>

# 🛡️ ShadowLink — Decentralized Onion-Routed VPN

[![Version](https://img.shields.io/badge/version-3.0.0--beta.1-00ffff?style=for-the-badge&logo=shield&logoColor=black)](https://github.com/TUSHAR91316/ShadowLink)
[![Go Version](https://img.shields.io/badge/Go-1.26.3+-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://golang.org/)
[![Flutter](https://img.shields.io/badge/Flutter-3.x-02569B?style=for-the-badge&logo=flutter&logoColor=white)](https://flutter.dev/)
[![License](https://img.shields.io/badge/license-MIT-00ff88?style=for-the-badge)](LICENSE)
[![DHT Protocol](https://img.shields.io/badge/P2P-libp2p%20Kad--DHT-blueviolet?style=for-the-badge)](https://libp2p.io/)
[![Cryptography](https://img.shields.io/badge/Crypto-XChaCha20--Poly1305%20%7C%20X25519-ff007f?style=for-the-badge)](internal/crypto/)

> **⚠️ LEGAL DISCLAIMER:** ShadowLink is an open-source, peer-to-peer decentralized network routing utility. The developers operate **zero central infrastructure**, maintain **no servers**, and possess **no cryptographic capability** to monitor, inspect, or intercept network traffic. By downloading, compiling, or using this software, you agree to the terms in [TERMS_AND_CONDITIONS.md](TERMS_AND_CONDITIONS.md) and assume 100% of all legal liability.

---

## 🌟 What is ShadowLink?

ShadowLink is a decentralized VPN (dVPN) written in Go with a Flutter interface. Instead of routing traffic through central servers, it uses **Multi-Hop Layered Onion Routing** over a serverless **Kademlia Distributed Hash Table (DHT)**.

When a relay is online, connections route through volunteer nodes with nested encryption, so **no single node learns both who you are and where you are going**.

> **Exception:** if no relay is online, ShadowLink connects straight to an exit node. That exit then sees both your IP address and the site you visit. The app shows a warning while this is the case. If relays are known but none of them works, the connection is refused instead.

---

## Architecture

```
┌──────────────┐     EXTEND      ┌──────────────┐     CONNECT     ┌──────────────┐     TCP      ┌──────────────┐
│  Entry Node  │ ──────────────> │  Relay Node  │ ──────────────> │  Exit Node   │ ───────────> │ Target Host  │
│ (Your Client)│ [Outer: RelayK] │ (Blind Hop)  │ [Inner: ExitK]  │ (Egress Hop) │ (Cleartext)  │ (Internet)   │
└──────────────┘                 └──────────────┘                 └──────────────┘              └──────────────┘
```

### Multi-Hop Onion Routing
- **Layered Encryption**: Payloads are encrypted in layers. Relay nodes only peel their outer layer (`relayKey`) and forward raw inner ciphertext without accessing plaintext application data.
- **Perfect Forward Secrecy (PFS)**: Ephemeral X25519 Elliptic-Curve Diffie-Hellman (ECDH) key exchanges generate distinct session keys derived via **HKDF-SHA256** for every circuit.
- **Authenticated Encryption**: Powered by **XChaCha20-Poly1305 AEAD** with 24-byte random nonces. Each frame is also bound to its direction and its position in the stream, so changed, repeated, reordered or reflected frames are rejected. A relay can still cut a connection.
- **Verified Exit Identity**: The exit signs the key exchange with its node key, and the client checks the signature against the exit's peer ID before it sends the destination. A relay cannot pretend to be the exit.
- **Random Peer Selection**: Peers are shuffled using `crypto/rand.Int` Fisher-Yates permutation to prevent PRNG state observation and route prediction.
- **Deep Packet Inspection (DPI) Resistance**: Structured 4-byte big-endian framed packet streams prevent signature matching and protocol fingerprinting.

### Peer Discovery & Caching (libp2p Kad-DHT)
- **Zero Central Trackers**: Nodes announce themselves under rendezvous namespaces (`shadowlink-v3-relay`, `shadowlink-v3-exit`) and find peers over the Kademlia DHT.
- **Thread-Safe Peer Cache**: A 45-second TTL peer cache cuts discovery latency from ~1000–2000ms down to **<1ms** for bursty connections (such as browser page loads with parallel assets).
- **Fast Eviction on Failure**: Circuit dial failures invalidate dead peers from the cache via `InvalidatePeer()`, avoiding stale connection retries. Each peer attempt has its own time limit, so one unreachable peer cannot use up the 30-second budget.
- **Auto-Mode**: Nodes use `dht.ModeAuto` to act as a DHT server or client depending on public NAT reachability.
- **NAT Traversal Without Port Forwarding**: Exit and relay nodes use `AutoRelay` to reserve circuit-v2 slots on public relays discovered through the DHT and advertise `/p2p-circuit` addresses in their provider records. UPnP/NAT-PMP port mapping is attempted automatically, and both ends try hole punching (DCUtR) to get a direct path. If hole punching fails, a node behind a strict NAT cannot be used.
- **Tor Egress for Exit Nodes**: Exit nodes default to egressing through a local Tor SOCKS5 proxy (`127.0.0.1:9050`); set `SHADOWLINK_TOR_SOCKS` to change the proxy or `off`/`direct` to disable Tor and egress directly (with a private-address SSRF guard). An exit advertises itself only while its Tor proxy (or direct mode) is available, and checks again regularly.

### Throughput & Memory Efficiency
- **In-Place AEAD Decryption**: Packet parsing uses zero-allocation in-place decryption (`DecryptWithAEADInPlace`), achieving **>1.15 GB/s** decryption throughput per core.
- **Pooled Stream Bridging**: The proxy, the VPN and relay and exit nodes share one two-way copy loop (`internal/pipe`) with pooled 32 KiB buffers, reducing runtime allocations and GC pressure.
- **Strict Handshake Deadlines**: Time limits on incoming (15 seconds) and outbound (10 seconds) handshakes protect against slow-loris attacks and hanging peers.
- **Context Cancellation**: Network dials, stream bridges, and discovery calls propagate contexts so goroutines exit cleanly on disconnect.

### Cross-Platform Support
- **Desktop**: Native headless daemon and Flutter desktop GUI for Windows, macOS (Intel & Apple Silicon), and Linux with bounded sliding-window telemetry.
- **Mobile**: Native libraries (`mobile.aar` for Android and `Mobile.xcframework` for iOS) generated via `gomobile`. On Android, a device-wide VPN (`VpnService` with a userspace TCP/IP stack, the same approach as Orbot) routes every app: TCP goes over circuits, DNS is resolved through the exit, and other UDP is blocked so it cannot leak. iOS runs as a local proxy.

---

## 📁 Repository Structure

```
ShadowLink/
├── cmd/
│   └── shadowlink/            # CLI daemon entrypoint & signal handling
├── internal/
│   ├── config/                # Centralized protocol constants & port defaults
│   ├── crypto/                # X25519 ECDH, HKDF-SHA256 & XChaCha20-Poly1305
│   ├── discovery/             # libp2p host lifecycle & Kademlia DHT routing
│   ├── network/               # Onion circuit builder, framing, stream handlers & bridge
│   ├── pipe/                  # Shared two-way copy loop for the proxy, VPN, relay and exit
│   ├── socks5/                # Local SOCKS5 proxy server with custom onion dialer
│   └── sysproxy/              # OS-level proxy automation (Windows, macOS, Linux GNOME)
├── mobile/                    # gomobile export bindings (MobileNode for Swift/Kotlin)
├── shadowlink_gui/            # Flutter desktop and mobile UI
├── release/                   # Local build output folder (ready-made programs are on GitHub Releases)
├── docs/                      # Technical deep-dive documentation & release history
└── .github/workflows/         # CI/CD cross-compilation matrix (Go, Flutter, gomobile)
```

---

## 🚀 Quick Start & Installation

Ready-made programs are on [GitHub Releases](https://github.com/TUSHAR91316/ShadowLink/releases). They are not stored in this repository. To build from source, follow the steps below.

### Prerequisites
- **Go**: Version 1.26.3 or newer ([Download Go](https://go.dev/dl/))
- **Flutter**: Version 3.10+ (for building the GUI)
- **Git**: For cloning the repository

### 1. Clone & Build the Go Daemon

```bash
git clone https://github.com/TUSHAR91316/ShadowLink.git
cd ShadowLink

# Download & verify Go module dependencies
go mod tidy

# Build native binary
go build -o shadowlink ./cmd/shadowlink
```

### 2. Run the CLI Daemon

ShadowLink functions as a modular node. You can run client and routing roles concurrently.

All nodes must run the same protocol version. This version uses `/shadowlink/3.0.0`, which cannot talk to v2 nodes, so everyone must update.

#### 🔹 Client Mode (Entry Node + System Proxy)
Starts a local SOCKS5 proxy on `127.0.0.1:1080` and configures your OS to route traffic through the dVPN:
```bash
# Windows / Linux / macOS
./shadowlink --entry --socks 1080 --sysproxy
```
Your previous proxy settings are saved first and restored when the program stops. On Linux this needs `gsettings` (GNOME); without it, the program reports that it could not set the proxy.

#### Relay Node (Middleman Hop)
Forward encrypted traffic without seeing plaintext:
```bash
./shadowlink --relay --port 9001
```

#### Exit Node (Internet Egress)
Forward exit traffic to the internet:
```bash
./shadowlink --exit --port 9002
```
The exit is advertised only while its Tor proxy is reachable, or while `SHADOWLINK_TOR_SOCKS` is `off` or `direct`.

Relay and exit nodes keep their node ID across restarts. The key is stored in `<user config dir>/shadowlink/node-<port>.key`. Keep this file private. With `--port 0` no key is stored. Clients get a new ID on each start.

#### 🔹 Combined Node
Run client and relay operations simultaneously:
```bash
./shadowlink --entry --relay --port 9000 --socks 1080
```

#### 🔹 Reset System Proxy
If needed, restore the proxy settings you had before ShadowLink changed them (saved in `<user config dir>/shadowlink/proxy-backup.json`). This also works after a crash (the desktop app does it for you if the engine crashes while the app is open):
```bash
./shadowlink --reset-proxy
```

---

## 🖥️ Running the Flutter GUI

ShadowLink includes a desktop and mobile GUI. It starts the daemon for you, shows live traffic, circuits and peers, and restores the system proxy when you disconnect or close the app.

```bash
# Build the engine the app starts (from the repository root)
go build -o shadowlink.exe ./cmd/shadowlink   # On Windows
go build -o shadowlink ./cmd/shadowlink       # On macOS / Linux

cd shadowlink_gui

# Fetch dependencies
flutter pub get

# Run on your desktop platform
flutter run -d windows    # On Windows
flutter run -d macos      # On macOS
flutter run -d linux      # On Linux
```

In a development checkout the GUI uses the newest of `shadowlink(.exe)` at the repository root (from `go build -o shadowlink.exe ./cmd/shadowlink`) and the matching binary in `release/`. Set `SHADOWLINK_BIN` to point it at any other build. Installed builds look for `shadowlink(.exe)` next to the app executable.

---

### Building the mobile engine

The apps embed the Go engine through gomobile. `-checklinkname=0` is required: libp2p's Android network-interface helper (`wlynxg/anet`) uses a `go:linkname` that current Go linkers reject by default.

```bash
gomobile bind -target=android -androidapi 24 -ldflags=-checklinkname=0 -o shadowlink_gui/android/app/libs/mobile.aar ./mobile
gomobile bind -target=ios,iossimulator -ldflags=-checklinkname=0 -o shadowlink_gui/ios/Mobile.xcframework ./mobile
```

---

## 🛠️ CLI Flag Reference

| Flag | Type | Default | Description |
|---|---|---|---|
| `--entry` | `bool` | `false` | Run as an Entry client (starts the local proxy: SOCKS5 and HTTP/HTTPS on one port) |
| `--relay` | `bool` | `false` | Run as a Relay node (transits encrypted traffic) |
| `--exit` | `bool` | `false` | Run as an Exit node (egresses traffic to the internet) |
| `--port` | `int` | `9000` | Port for incoming P2P libp2p connections (`0` = OS-assigned) |
| `--socks` | `int` | `1080` | Port for the local proxy listener (serves SOCKS5 and HTTP proxy clients) |
| `--sysproxy` | `bool` | `false` | Automatically configure OS system proxy (Windows, macOS, Linux GNOME) |
| `--reset-proxy` | `bool` | `false` | Restore the system proxy settings saved before ShadowLink changed them, and exit immediately |
| `--accept-eula` | `bool` | `false` | Accept EULA non-interactively (for headless servers and containers) |
| `--gui` | `bool` | `false` | Print `SLSTAT {json}` status lines on stdout and shut down gracefully when stdin closes (used by the desktop app) |

---

## 🧪 Testing & Verification

ShadowLink includes unit and integration tests covering the cryptographic pipeline, framing integrity, nested relay and exit encryption, and DHT discovery:

```bash
# Run all Go unit tests with race detection
go test -race -v ./...

# Run cryptographic & network framing throughput benchmarks
go test -bench="." -benchmem ./internal/crypto ./internal/network

# Run static analysis
go vet ./...

# Run Flutter GUI analysis
cd shadowlink_gui && flutter analyze && flutter test
```

---

## 📚 Technical Documentation

- 📖 [**Architecture Deep-Dive**](docs/ARCHITECTURE.md): Wire protocols, stream lifecycle, and packet framing specifications.
- 🏛️ [**System Architecture Overview**](ARCHITECTURE.md): Architectural component diagrams, sequence diagrams, and threat models.
- 📦 [**Release Notes**](docs/RELEASE_NOTES.md): Detailed changelog across releases.
- ⚖️ [**Terms & Conditions**](TERMS_AND_CONDITIONS.md): Complete legal agreement and disclaimers.

---

## 🤝 Contributing

We welcome community contributions! Please review [CONTRIBUTING.md](CONTRIBUTING.md) and our [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) before submitting Pull Requests.

---

## 📄 License

ShadowLink is open-source software licensed under the [MIT License](LICENSE).
