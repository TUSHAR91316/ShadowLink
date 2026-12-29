# 📦 ShadowLink v3.0.0-beta.1 Release

**ShadowLink v3.0.0-beta.1** moves the network to protocol v3, which verifies the exit node and rejects replayed data. It cannot talk to v2 nodes, so everyone must update. See the [changelog](../CHANGELOG.md).

> **⚖️ LEGAL DISCLAIMER:** By downloading, distributing, or running any of these binaries, you legally bind yourself to the [TERMS_AND_CONDITIONS.md](../TERMS_AND_CONDITIONS.md). The developers assume zero liability for your actions. Operating an Exit Node exposes your IP address to third-party egress traffic; you do so entirely at your own personal and legal risk.

---

## 🚀 Key Release Highlights

- **🔒 True 3-Hop Onion Routing**: Relays act as transparent intermediaries via the `EXTEND` protocol without access to plaintext application data or destination endpoints. If no relay is online, the client connects straight to an exit, which then sees both your IP and the site.
- **⚡ Sub-Millisecond DHT Peer Cache**: Built-in 45s TTL cache resolves peers in **<1ms** for parallel connection bursts, with instant eviction (`InvalidatePeer`) on dial failure.
- **🎲 Cryptographically Secure Shuffling**: Node selection utilizes `crypto/rand.Int` Fisher-Yates randomization to prevent PRNG state observation and route prediction.
- **⏱️ 15-Second Handshake Deadlines**: Hard timeouts protect stream negotiations and ECDH exchanges from slow-loris attacks and hung peers.
- **🚀 High-Throughput & Zero-Allocation**: In-place AEAD decryption achieves **>1.15 GB/s** per core with zero GC pressure; stream bridging uses 32 KiB `sync.Pool` buffers.
- **🔑 Forward-Secret Cryptography**: Ephemeral **X25519 ECDH** + **HKDF-SHA256** session key derivation paired with **XChaCha20-Poly1305 AEAD**.
- **🌐 Serverless Kad-DHT Discovery**: Automatic decentralized node discovery over `libp2p` with `dht.ModeAuto`.
- **📱 Universal Desktop & Mobile Engine**: Native binaries for Windows, macOS, and Linux, plus `gomobile` packages for Android and iOS with bounded memory telemetry.

---

## 📥 Available Artifacts

Ready-made programs are on [GitHub Releases](https://github.com/TUSHAR91316/ShadowLink/releases). They are no longer stored in this folder. `release/` is only a local build output folder, and git ignores the programs you build into it.

### 🖥️ Desktop CLI Binaries
- **Windows (x64)**: `shadowlink-windows-x64.exe`
- **Linux (x64)**: `shadowlink-linux-x64`
- **macOS (Apple Silicon M1/M2/M3/M4)**: `shadowlink-macos-apple-silicon`
- **macOS (Intel x64)**: `shadowlink-macos-intel`

### 📱 Mobile Frameworks (built locally or by CI, not published)
- **Android**: `shadowlink_gui/android/app/libs/mobile.aar` (Compiled targeting Android API 24+)
- **iOS**: `shadowlink_gui/ios/Mobile.xcframework` (Multi-architecture XCFramework for iOS Device & Simulator)

---

## 🛠️ Usage Instructions

### 1. Windows (Client / Entry Node with System Proxy)
Open PowerShell and run:
```powershell
.\shadowlink-windows-x64.exe --entry --socks 1080 --sysproxy
```
*This starts the local SOCKS5 proxy on port 1080 and automatically configures Windows Internet Settings to route traffic through the dVPN.*

To restore your previous proxy settings at any time:
```powershell
.\shadowlink-windows-x64.exe --reset-proxy
```

### 2. Linux & macOS (Client / Entry Node)
Open Terminal and run:
```bash
# Make binary executable
chmod +x shadowlink-linux-x64

# Start Entry Node
./shadowlink-linux-x64 --entry --socks 1080
```

### 3. Community Nodes (Relay & Exit)
Help power the decentralized network by volunteering bandwidth:

#### Run a Relay Node (Blind Traffic Hop):
```bash
./shadowlink-linux-x64 --relay --port 9001
```

#### Run an Exit Node (Internet Egress Gateway):
```bash
./shadowlink-linux-x64 --exit --port 9002   # needs a local Tor proxy, or SHADOWLINK_TOR_SOCKS=direct
```

#### Run Combined Roles:
```bash
./shadowlink-linux-x64 --entry --relay --port 9000 --socks 1080
```

---

## 🔍 Binary Integrity Verification

Compare your downloaded program with its line in `SHA256SUMS.txt` on the same [GitHub release](https://github.com/TUSHAR91316/ShadowLink/releases):

```powershell
# On Windows PowerShell
Get-FileHash shadowlink-windows-x64.exe -Algorithm SHA256

# On Linux / macOS
sha256sum shadowlink-linux-x64
```
