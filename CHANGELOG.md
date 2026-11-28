# Changelog

All notable changes to **ShadowLink dVPN** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [2.0.3-beta] - 2026-11-28

### Added
- **Obsidian Cyber Grid UI**: Redesigned Flutter mobile & desktop UI inspired by modern privacy clients (Proton VPN / ExpressVPN aesthetic) with responsive `LayoutBuilder` layouts, animated radar shield button, 3-hop circuit topology visualizer, and interactive exit node selector.
- **Android VPN Service**: Added `ShadowLinkVpnService` (`VpnService` integration) and status notification icon for native Android tunneling.
- **HTTP & SOCKS5 Proxy Improvements**: Added HTTP proxy support (`internal/socks5/httpproxy.go`) alongside loopback-isolated SOCKS5 listener (`127.0.0.1:1080`).
- **Telemetry & Views**: Added `internal/telemetry` and `internal/vpn` packages plus dedicated GUI views (`connect_view`, `network_view`, `activity_view`, `settings_view`).
- **Android R8 & Dart Obfuscation**: Enabled R8 code shrinking, resource shrinking, ProGuard keep rules (`proguard-rules.pro`), and Dart symbol obfuscation (`--obfuscate --split-debug-info`) for release APK/AAB builds.
- **Windows MSI Installer**: Added WiX Toolset v4 `.msi` installer packaging the Flutter desktop GUI and bundled `shadowlink.exe` daemon.

### Changed
- **Protocol v2 Hardening**: Relays no longer see exit targets in multi-hop `EXTEND` circuit setup; hardened circuit framing and exit handling.
- **Core Performance & Audit Fixes (A-01 – A-17)**:
  - Differentiated HKDF info labels (`shadowlink-v2-relay-key`, `shadowlink-v2-exit-key`) with ephemeral X25519 ECDH + XChaCha20-Poly1305 AEAD.
  - Zero-allocation multi-layer onion pipeline with 32 KiB `sync.Pool` stream bridging and `crypto/rand` peer shuffling.
  - Singleflight DHT peer coalescing and 45s TTL peer cache with instant failure eviction.
  - 15-second handshake deadlines on relay/exit streams and graceful mobile `Stop()` teardown.
  - Windows registry proxy cleanup on `sysproxy.Disable()`.
- **Build & Dependencies**: Upgraded Android Gradle/Kotlin/Java 21 and Flutter dependencies; cleaned up legacy build artifacts.

### Security
- Enforced context cancellation and 15s dial timeouts in `handleExit`.
- Explicit panic guards on invalid AEAD key sizes in `initCiphers`.
- Bound SOCKS5/HTTP local proxies strictly to loopback (`127.0.0.1`).

---

## [2.0.2-alpha] - 2026-07-15

### Added
- Initial Go core migration with `libp2p` Kademlia DHT discovery and Flutter cross-platform GUI.
- Cross-platform headless CLI binaries for Windows, Linux, and macOS.
- Android `gomobile` AAR and iOS `XCFramework` bindings.
