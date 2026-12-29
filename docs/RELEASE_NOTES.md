# 📜 ShadowLink Release Notes & Changelog

---

## 🚀 Release v3.0.0-beta.1 — Verified Exits & Protocol v3

**Release Date:** December 2026  
**Status:** Beta Pre-Release (Current)

**Everyone must update:** v3 cannot talk to v2 nodes. On Android, uninstall the old app once before installing this one.

- **Verified exits**: A relay can no longer pretend to be the exit.
- **Replay protection**: Repeated, reordered or reflected data is rejected.
- **No silent relay skip**: If relays are known but none works, the connection is refused. If no relay is online, the app warns you.
- **System proxy**: Your previous proxy settings are saved and restored, also after a crash.
- **Android**: Cancel works while connecting.

The full list is in the [changelog](../CHANGELOG.md).

---

## 🚀 Release v2.0.3-beta.1 — Tor Exit Egress & Seamless NAT Traversal

**Release Date:** December 2026  
**Status:** Beta Pre-Release

### Added
- **Tor Egress for Exit Nodes**: Exit operators egress through a local Tor SOCKS5 proxy (`127.0.0.1:9050`) by default, with startup reachability checks. `SHADOWLINK_TOR_SOCKS` overrides the proxy address or disables Tor with `off`/`direct` (direct mode enforces an SSRF guard for private targets).
- **NAT Traversal Without Port Forwarding**: Exit and relay nodes use libp2p `AutoRelay` with a Kad-DHT routing-table peer source, advertising `/p2p-circuit` addresses through DHT provider records that are re-published on address changes. Automatic UPnP/NAT-PMP mapping and DCUtR hole punching (all nodes) upgrade relayed connections to direct paths.
- **Circuit-v2 Relay Service**: Relay-role nodes run the libp2p circuit-v2 relay service alongside their forwarding role.

### Changed
- **Performance**: Buffered control-line reads, zero-allocation CSPRNG shuffle, pooled proxy/VPN/DNS buffers, and zero-allocation steady-state framing.
- **Faster Circuit Builds**: Relay-role discovery is capped at 3s so entries without relay-role peers fall back to direct Entry→Exit circuits instead of waiting the full 15s lookup timeout.

### Fixed
- **SOCKS5 Circuit Replies**: Fixed `streamAdapter.LocalAddr()` returning a nil-IP `*net.TCPAddr`, which caused go-socks5 to fail formatting its success reply and close proxied connections.
- **Dependencies**: Upgraded `github.com/pion/dtls/v3` to v3.1.14 (six reachable DTLS advisories) and tidied `go.mod`.

---

## 🚀 Release v2.0.5-alpha — Zero-Allocation Multi-Layer Onion Pipeline & Singleflight DHT Coalescing

**Release Date:** September 2026  
**Status:** Alpha Release

### ⚡ Performance & Zero-Allocation Pipeline
- **Zero-Allocation Multi-Layer Onion Encapsulation**: Introduced `onion.WrapPayloadWithBuffers` with a ping-pong buffer model between `writeBuf` and `scratchBuf` in `libP2PConn.Write`. Eliminates all intermediate heap slice allocations and extra memory copies during 3-hop circuit data streaming, delivering **>292 MB/s** multi-layer framing throughput.
- **Partial Read Buffer Reuse**: Hardened `libP2PConn.Read` to retain and reuse slice capacity in `readBuf` across sequential partial reads, preventing continuous buffer allocations when callers read in chunks smaller than the frame size.
- **DHT Singleflight Coalescing**: Integrated `singleflight.Group` into `DiscoveryService.FindPeers`. Concurrent cache misses for the same rendezvous key now coalesce into a single in-flight Kad-DHT network query, completely eliminating thundering herd / cache stampede problems under burst connection loads.
- **Concurrent Peer Discovery in Circuit Setup**: Refactored `DialCircuit` to query Relay and Exit rendezvous namespaces simultaneously in parallel goroutines, halving cold-cache circuit setup latency.
- **Stack-Allocated Protocol Line Parser**: Pre-allocated a 128-byte stack array in `readLineRaw` for reading newline-terminated control frames (`CONNECT`, `EXTEND`, PeerIDs, host:port), eliminating heap allocations during connection negotiation.
- **Synchronized Benchmark Suite**: Hardened framing benchmarks with a synchronized producer-consumer architecture, validating sustained throughput at **454 MB/s** (single-layer) and **292 MB/s** (3-hop double-layer) with 1 alloc/op.

---

## 🚀 Release v2.0.4-alpha — Concurrency Hardening, Secret Zeroization & Granular Error Attribution

**Release Date:** September 2026  
**Status:** Alpha Release (Archived)

### 🔒 Concurrency & Cryptographic Defense-in-Depth
- **Eliminated `libP2PConn` Data Race**: Removed the shared `lenBuf` struct member from `libP2PConn`. Replaced with stack-allocated buffers in `Read()` and direct write buffer offsets in `Write()`. Introduced independent `readMu` and `writeMu` mutexes to enable full-duplex parallel bidirectional streaming without lock contention or frame corruption.
- **Frame Length Lower-Bound Validation**: Hardened `Read()` to reject any frame length below 40 bytes (`frameLen < 40`), preventing slice underflows and malformed packet processing before buffer allocation.
- **Cryptographic Memory Zeroization**: Derivation of the raw X25519 shared secret (`rawSecret`) in `crypto.doECDH` now explicitly scrubs memory via `defer`, wiping ephemeral key material from heap to protect against memory scraping and core dump inspection.
- **Granular Circuit Error Attribution**: Refactored `dialViaRelay` with custom `relayConnectError` and `exitConnectError` types. If a relay is offline, it is evicted immediately and the inner exit loop is broken early to prevent multi-timeout stalling. If an exit is offline, only the exit node is evicted, allowing the current relay to attempt remaining healthy exits.
- **Peerstore Fast-Path Lookup**: Optimized `handleRelay` to inspect `ds.Host.Peerstore().PeerInfo(exitID)` before initiating a network DHT traversal, achieving <1ms resolution when exit multiaddresses are already known.
- **Dynamic SOCKS5 Port Inspection**: Added thread-safe `Addr()` and `Port()` methods to `socks5.Server` and exposed `MobileNode.SOCKSPort()` via gomobile, enabling accurate ephemeral port reporting when binding to port 0.
- **Automated GUI EULA Passthrough**: Injected `--accept-eula` directly into desktop daemon spawn arguments in Flutter's `DaemonService`, ensuring background daemon startup never hangs on interactive stdin in headless or permission-restricted environments.

---

## 🚀 Release v2.0.3-alpha — Hardened Onion Routing, Peer Caching & Zero-Allocation Engine

**Release Date:** September 2026  
**Status:** Alpha Release (Archived)

### 🔒 Security & Onion Routing Hardening
- **Cryptographically Secure Shuffling**: Replaced `math/rand` with `crypto/rand.Int` in `cryptoShuffle()`. Candidate peer selection for circuits is now protected against PRNG state observation and route prediction attacks.
- **Strict 15-Second Handshake Deadlines**: Hardened incoming streams and outgoing circuit handshakes with strict 15-second timeouts (`handshakeTimeout`). Slow-loris attacks or unresponsive DHT nodes are cut off immediately, preventing Goroutine or connection stalls.
- **Fast Peer Invalidation**: When an exit or relay fails to dial during circuit construction, `ds.InvalidatePeer(peerID)` immediately purges the dead peer from the discovery cache.
- **Multi-Layer Buffer Separation**: Hardened `WrapPayloadWithCiphers` to isolate frame allocations per layer, eliminating slice aliasing between concentric onion envelopes.
- **True Multi-Hop Encapsulation**: Full 3-hop layered onion routing using `EXTEND` and `CONNECT` control frames. Relay nodes act as blind forwarders and cannot inspect payload traffic or target destinations.
- **Strict Protocol Validation**: Empty-key error guards in `onion.WrapPayload` and `onion.UnwrapPayload` guarantee no unencrypted payloads reach the wire.

### ⚡ Performance, Caching & Zero-Allocation Engine
- **Sub-Millisecond DHT Peer Cache**: Added thread-safe in-memory `peerCache` (45s TTL) protected by `sync.RWMutex`. Parallel requests (e.g. web browser loading dozens of parallel resources) resolve candidate peers in **<1ms** instead of triggering repetitive 1–2 second Kad-DHT traversals.
- **DHT Auto-Mode**: Activated `dht.ModeAuto` allowing nodes to automatically switch between DHT client and server modes based on public reachability.
- **Zero-Allocation In-Place Decryption**: Introduced `DecryptWithAEADInPlace` and `UnwrapPayloadInPlace`, achieving **>1.15 GB/s** decryption throughput per core without allocating intermediate slices.
- **Stream Bridge Buffer Pooling**: Bi-directional proxy forwarding in `bridge()` now uses a 32 KiB `sync.Pool` (`copyBufferPool`) with `io.CopyBuffer`, eliminating GC thrashing during continuous high-throughput transfers.
- **Atomic Wire Writes**: Single-buffer serialization for frame lengths and encrypted payloads prevents TCP packet fragmentation races.

- **Multi-Layer Zero-Allocation Writes**: Reused `writeBuf` for all multi-layer framing in `libP2PConn.Write`, eliminating intermediate buffer allocations during 3-hop circuit data transmission.
- **Strict Slow-Loris Rejection**: Hardened `readLineRaw` to immediately return an explicit error on lines exceeding `maxLineLen = 4096` bytes.
- **Native macOS & Linux System Proxy**: Implemented native OS proxy configuration using `networksetup` (macOS) and `gsettings` (Linux GNOME) in addition to Windows Registry.
- **Headless / Server Non-Interactive EULA**: Added `--accept-eula` CLI flag and `SHADOWLINK_ACCEPT_EULA=1` environment variable support for headless server and Docker deployments.

### 📱 GUI Telemetry & Mobile CI/CD
- **Flutter GUI Status Matcher Fix**: Corrected SOCKS5 daemon stdout pattern matching in `DaemonService` (`daemon_service.dart`) to prevent false 30-second timeouts in entry-only mode.
- **Desktop System Proxy Support**: Enabled `--sysproxy` automation across Windows, macOS, and Linux in the Flutter desktop GUI.
- **Bounded Desktop Log Buffer**: Implemented a sliding window buffer (capped at 20,000 characters) in Flutter's `DaemonService` (`logNotifier`), preventing GUI memory growth during long-running sessions.
- **`gomobile` Tooling Directive**: Integrated Go 1.24+ `tool` dependencies for streamlined `gomobile bind` workflows.
- **NDK API 21+ Compatibility**: Modernized Android NDK compilation pipeline.
- **iOS Framework Search Paths**: Standardized Xcode linkage for `Mobile.xcframework`.

---

## 🏛️ Release v2.0.0-alpha — Go Rewrite & Flutter Cyber UI

**Release Date:** July 2026  
**Status:** Archived

### Major Highlights
- **Complete Go Engine**: Fully deprecated legacy Python codebase in favor of a memory-safe, concurrent Go engine built on `libp2p`.
- **Serverless Discovery**: Implemented Kademlia DHT peer discovery, removing all hardcoded central trackers.
- **Modern Flutter Frontend**: Replaced old Electron GUI with a high-performance Flutter desktop app styled in a Deep Obsidian & Neon Cyan aesthetic.
- **Windows System Proxy**: Automatic registry proxying with failsafe `--reset-proxy` recovery.

---

## ⚠️ Legacy Release v1.0.0 — Electron & Python Prototype

**Status:** Deprecated (removed from the repository; still in git history)

- Hybrid architecture combining Electron frontend with Python backend subprocess.
- Single-hop encrypted proxying via AES-256-GCM.
