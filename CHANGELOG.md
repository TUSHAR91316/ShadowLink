# Changelog

All notable changes to **ShadowLink dVPN** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [3.0.0-beta.1] - 2026-12-29

**Everyone must update.** This version cannot talk to v2 nodes. On Android, uninstall the old app once before installing this one.

### Added
- **Exit Status**: After dialing, the exit sends one encrypted status byte: connected, target failed, or egress unavailable. The client reports "connected" only after that. Of these results, only "egress unavailable" makes it try another exit.
- **Stable Node IDs**: Relays and exits keep their node ID across restarts in `<user config dir>/shadowlink/node-<port>.key`. Clients get a new ID on each start.
- **No-Relay Warning**: The app warns when no relay is online, because the exit then sees both the user's IP and the site.

### Changed
- **Breaking: Protocol v3**: The protocol ID is now `/shadowlink/3.0.0` and the rendezvous names are `shadowlink-v3-relay` and `shadowlink-v3-exit`. Nodes on v2 and v3 cannot talk to each other, so everyone must update.
- **Relay Hop**: If relays are known but none works, the connection is refused. The client goes straight to the exit only when no relay is online.
- **Exit Advertising**: Exit nodes advertise themselves only while their Tor proxy (or direct mode) is available, and check again regularly.
- **Relay Lookup**: An empty relay search is remembered for 45 seconds, so connections do not each wait for a new one.
- **Desktop App**: Client-only nodes start with `--port 0`, so a busy port 9000 no longer stops them.
- **Copy Loop**: The proxy, the VPN, relays and exits share one two-way copy loop in the new `internal/pipe` package.
- **Android Signing**: Release APKs must be signed with the owner's key. Apps signed with an older key must be uninstalled once before updating.
- **Downloads**: Ready-made programs are no longer stored in git. Get them from [GitHub Releases](https://github.com/TUSHAR91316/ShadowLink/releases).

### Removed
- `internal/onion`. Each connection object now has one key, and two are nested for the relay route.
- `crypto.Encrypt`, `crypto.Decrypt`, `crypto.GenerateKey`, `crypto.PerformECDH`, `crypto.RespondECDH` and `config.HKDFInfo`.
- The old Python code (`legacy_python/`) and two outdated reports in `docs/`. They are still in git history.

### Fixed
- **Peer Time Limits**: Each peer attempt has its own time limit, so one unreachable peer no longer uses up the 30-second budget.
- **System Proxy**: The previous proxy settings are saved in `<user config dir>/shadowlink/proxy-backup.json` and restored on exit and by `--reset-proxy`, which the desktop app runs if the engine crashes while the app is open. On Linux without `gsettings`, the program now reports that it could not set the proxy.
- **Proxy Status**: The app no longer says traffic is routed when the system proxy could not be set.
- **Port Advice**: When port 9000 is busy, the error names that port instead of pointing to the proxy port setting.
- **SOCKS5 Connections**: They now close when either side is done. A half-closed connection may stay silent for at most 60 seconds.
- **DNS Retry**: In VPN mode, a failed DNS query is retried on a new connection, not on another dead one.
- **Android Cancel**: Cancel now works while the app is still connecting.

### Security
- **Exit Identity**: The exit signs a label plus both X25519 public keys with its libp2p Ed25519 node key. The client checks this against the exit's peer ID before it sends the destination, so a relay can no longer pretend to be the exit.
- **Replay Protection**: Each frame now authenticates its direction and a frame counter, so repeated, reordered or reflected frames are rejected.
- **Private Logs**: Failed SOCKS5 connections no longer write the site name to the log.

---

## [2.0.3-beta.1] - 2026-12-24

### Added
- **Tor Egress for Exit Nodes**: Exit nodes route egress through a local Tor SOCKS5 proxy (`127.0.0.1:9050`) by default. Override with `SHADOWLINK_TOR_SOCKS`; set it to `off` or `direct` to egress directly (still guarded against private-address SSRF targets). Startup reports Tor reachability.
- **NAT Traversal Without Port Forwarding**: Exit and relay nodes use libp2p `AutoRelay` with a Kad-DHT routing-table peer source to reserve circuit-v2 slots on public relays and advertise dialable `/p2p-circuit` addresses. UPnP/NAT-PMP port mapping is attempted automatically, and DCUtR hole punching is enabled on all nodes to upgrade relayed connections to direct paths. Provider records are re-announced whenever host addresses change.
- **Relay Service**: Relay-role nodes run the circuit-v2 relay service.

### Changed
- **Performance**: Buffered control-line reads preserving pipelined bytes, allocation-free peer shuffle, pooled HTTP/CONNECT/VPN copy buffers and DNS message buffers, and zero-allocation steady-state frame writes.
- **Faster Circuit Setup**: Relay-role DHT discovery is bounded to 3 seconds so entries with no relay-role peers fall back to direct Entry→Exit circuits without stalling.

### Fixed
- **SOCKS5 Circuit Replies**: `streamAdapter.LocalAddr()` now returns a valid unspecified IPv4 bind address, fixing go-socks5 closing every proxied connection before sending its success reply. SOCKS5 HTTP and HTTPS traffic works end-to-end through circuits.
- **Dependencies**: Upgraded `github.com/pion/dtls/v3` to v3.1.14 to address six reachable DTLS vulnerabilities; tidied `go.mod` (`golang.org/x/net` is now a direct dependency).

---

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
