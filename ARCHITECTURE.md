# 🏛️ ShadowLink System Architecture

ShadowLink is a **Decentralized Virtual Private Network (dVPN)** engineered on `libp2p` peer-to-peer networking, ephemeral **X25519 ECDH** session derivation, and **XChaCha20-Poly1305** multi-hop layered onion routing. All network participants operate as autonomous peers without reliance on centralized directory authorities or tracking servers.

---

## 1. System Overview

```mermaid
graph TD
    subgraph "User Device (Client / Entry Node)"
        App["Web Browser / System Applications"]
        GUI["Flutter Desktop / Mobile GUI"]
        SOCKS["Local SOCKS5 Proxy\n(127.0.0.1:1080)"]
        Core["ShadowLink Go Engine\n(Daemon / gomobile)"]
        SysProxy["OS System Proxy Settings\n(Windows Registry / Mobile VPN)"]
    end

    subgraph "Decentralized P2P Network (libp2p DHT & Cache)"
        PeerCache["Thread-Safe Peer Cache\n(45s TTL, Instant Eviction)"]
        RelayNode["Relay Node (Hop 1)\nBlind Routing Intermediate"]
        ExitNode["Exit Node (Hop 2)\nInternet Egress Gateway"]
        DHT["Kademlia DHT (ModeAuto)\n(Autonomous Discovery)"]
    end

    Internet(("Public Internet Target\n(e.g., example.com:443)"))

    App -->|"Plaintext / TLS SOCKS5"| SOCKS
    GUI -->|"Process lifecycle / MethodChannel"| Core
    Core -->|"Configure SOCKS5 proxy"| SysProxy
    SysProxy -->|"Redirects network traffic"| SOCKS
    SOCKS -->|"Custom Dialer (DialCircuit)"| Core

    Core <-->|"Check Cache (<1ms) / DHT Query"| PeerCache
    PeerCache <-->|"Refresh expired peers"| DHT
    RelayNode <-->|"Announce('shadowlink-v2-relay')"| DHT
    ExitNode <-->|"Announce('shadowlink-v2-exit')"| DHT

    Core -->|"Outer Wrap: Encrypt(RelayKey)"| RelayNode
    RelayNode -->|"Inner Wrap: Encrypt(ExitKey)"| ExitNode
    ExitNode -->|"TCP Dial (15s Timeout)"| Internet
```

---

## 2. True Onion Routing: Circuit Negotiation Protocol

Every connection generates independent, ephemeral **X25519 ECDH** key pairs with **HKDF-SHA256** domain separation. Forward secrecy is absolute: keys are never written to disk or reused across circuits. All handshake and dial operations are bound by a strict **15-second deadline** (`handshakeTimeout`) to eliminate slow-loris attacks and hanging remote peers.

```mermaid
sequenceDiagram
    autonumber
    participant E as Entry Node (User)
    participant R as Relay Node (Intermediate)
    participant X as Exit Node (Egress)
    participant I as Target Internet Host

    Note over E,R: Phase 1 — Entry to Relay Handshake [15s Deadline]
    E->>R: Stream Open: "EXTEND\n<ExitPeerID>\n"
    E->>R: X25519 Public Key (32 bytes) [Initiator]
    R->>E: X25519 Public Key (32 bytes) [Responder]
    Note over E,R: Both derive shared secret: RelayKey (via HKDF-SHA256)

    Note over R,X: Phase 2 — Relay Bridges to Exit [15s Deadline]
    R->>X: DHT Lookup & Connect to ExitPeerID
    R->>X: Stream Open (/shadowlink/2.0.0)
    Note over R: Relay establishes transparent bidirectional bridge (32 KiB sync.Pool)

    Note over E,X: Phase 3 — End-to-End Entry to Exit Handshake (Through Relay) [15s Deadline]
    E->>R: Encrypt(RelayKey, "CONNECT\n") — no destination
    R->>X: Decrypt(RelayKey) → Forwards "CONNECT\n"
    E->>R: Encrypt(RelayKey, X25519 Public Key [32 bytes])
    R->>X: Decrypt(RelayKey) → Forwards X25519 Public Key
    X->>R: X25519 Public Key (32 bytes) [Responder]
    R->>E: Encrypt(RelayKey, X25519 Public Key)
    Note over E,X: Both derive shared secret: ExitKey (via HKDF-SHA256)
    E->>R: Encrypt(RelayKey, Encrypt(ExitKey, TargetRecord [512 bytes, padded]))
    R->>X: Decrypt(RelayKey) → Forwards ExitKey-encrypted TargetRecord
    Note over R: Relay never sees the destination or its length

    Note over E,X: Clear Handshake Deadlines → Enter Streaming Mode
    Note over E,I: Phase 4 — Double-Encrypted Onion Data Tunnel (>1.15 GB/s Throughput)
    E->>E: Payload → Encrypt(ExitKey) → Encrypt(RelayKey) → Prepend 4-byte FrameLen
    E->>R: [Length Header][Double Encrypted Frame]
    R->>R: Reads Frame → DecryptInPlace(RelayKey) → Yields [Single Encrypted Frame]
    R->>X: Forwards [Single Encrypted Frame] (Relay NEVER sees plaintext)
    X->>X: DecryptInPlace(ExitKey) → Yields Original Payload
    X->>I: TCP connect & transfer to TargetAddr
    I->>X: Response Data
    X->>X: Encrypt(ExitKey, Response)
    X->>R: Forwards [Single Encrypted Frame]
    R->>R: Encrypt(RelayKey, Frame)
    R->>E: Forwards [Double Encrypted Frame]
    E->>E: DecryptInPlace(RelayKey) → DecryptInPlace(ExitKey) → Original Response
```

---

## 3. Node Roles & Responsibilities

| Role | CLI Flag | Functionality | Cryptographic Visibility |
|---|---|---|---|
| **Entry Node** | `--entry` | Runs local SOCKS5 proxy (`127.0.0.1:1080`); wraps data with `[ExitKey, RelayKey]`. | Knows User IP and Relay IP. Does not expose target to Relay. |
| **Relay Node** | `--relay` | Accepts `EXTEND` requests; bridges traffic to the designated Exit node. | Knows Entry IP and Exit IP. **Cannot read traffic payload or target destination.** |
| **Exit Node** | `--exit` | Accepts `CONNECT` requests; dials target host on the public internet. | Knows Target Host and Relay IP. **Does not know User IP.** |
| **System Proxy** | `--sysproxy` | Directs OS-wide TCP traffic to local SOCKS5 proxy (Windows Registry, macOS networksetup, Linux gsettings). | Client OS automation only. |

---

## 4. Serverless Peer Discovery & Caching (Kademlia DHT)

```mermaid
graph LR
    subgraph "DHT Rendezvous Namespace"
        RelayRendezvous["'shadowlink-v2-relay'"]
        ExitRendezvous["'shadowlink-v2-exit'"]
    end

    Relay1["Relay Peer 1"] -->|Advertise| RelayRendezvous
    Relay2["Relay Peer 2"] -->|Advertise| RelayRendezvous
    Exit1["Exit Peer 1"] -->|Advertise| ExitRendezvous
    Exit2["Exit Peer 2"] -->|Advertise| ExitRendezvous

    Client["Entry Client"] -->|FindPeers| PeerCache["Thread-Safe PeerCache\n(45s TTL, RWMutex)"]
    PeerCache -->|Cache Miss| RelayRendezvous
    PeerCache -->|Cache Miss| ExitRendezvous
    PeerCache -->|Evict on Dial Failure| InvalidatePeer["InvalidatePeer()"]
```

1. **Bootstrap Phase**: The node dials multiaddresses of well-known decentralized seed peers (`DefaultBootstrapPeers`) under a 10-second timeout context.
2. **Auto-Mode Routing**: The discovery service activates `dht.ModeAuto`, allowing the node to dynamically determine whether to run as a full DHT routing table server or client based on public NAT reachability.
3. **Advertisement Phase**: Relays and Exits advertise their respective roles to the Kad-DHT routing table.
4. **Sub-Millisecond Peer Caching & Peerstore Fast-Path**: Discovered peers are stored in an in-memory `peerCache` protected by a `sync.RWMutex` with a 45-second Time-To-Live (TTL). When extending circuits (`handleRelay`), known peer addresses are resolved directly via `ds.Host.Peerstore()` in **<1ms** before falling back to network DHT traversals.
5. **DHT Singleflight Coalescing**: Concurrent cache misses on burst connection requests (e.g. dozens of parallel browser asset requests) are coalesced via `singleflight.Group` into a single Kad-DHT lookup, completely preventing DHT query storms and CPU saturation.
6. **Concurrent Peer Discovery**: Initial circuit construction in `DialCircuit` queries Relay and Exit rendezvous namespaces simultaneously in parallel goroutines, cutting cold-cache discovery latency in half.
7. **Granular Failure Attribution**: When negotiating 3-hop circuits, errors are partitioned into `relayConnectError` (relay node offline; evicts relay and immediately breaks inner loop to advance to next relay) and `exitConnectError` (exit node offline; evicts exit and tries alternative exits with the same relay).
8. **Cryptographically Secure Shuffling**: Candidate peer lists are randomized via `cryptoShuffle()` using `crypto/rand.Int`. This eliminates pseudo-random number generator (PRNG) state observation attacks, guaranteeing uniform non-deterministic circuit path selection.
9. **Ephemeral Key Memory Zeroing**: Intermediate raw X25519 shared secrets (`rawSecret`) are wiped immediately via defer after HKDF derivation, preventing key material persistence in process heap.
10. **NAT Traversal**: Relay and Exit nodes run `AutoRelay` with a `PeerSource` backed by the Kad-DHT routing table, reserving circuit-v2 slots on reachable public DHT peers. `Announce` re-publishes rendezvous records whenever the host's address set changes, so provider records carry dialable `/p2p-circuit` (or publicly mapped) addresses. UPnP/NAT-PMP port mapping is attempted automatically; hole punching (DCUtR) is enabled on all nodes to upgrade relayed connections to direct paths.
11. **Tor Exit Egress**: Exit nodes route target egress through a local Tor SOCKS5 proxy (`127.0.0.1:9050`) by default, configured via `SHADOWLINK_TOR_SOCKS`. Disabling Tor (`off`/`direct`) selects the direct egress dialer, which rejects private/loopback/link-local targets as an SSRF guard.

---

## 5. Layered Cryptographic Encapsulation

```
┌────────────────────────────────────────────────────────┐
│ Outer Layer: Entry ↔ Relay Hop                         │
│ Cipher: XChaCha20-Poly1305 AEAD                        │
│ Key: RelayKey (X25519 ECDH + HKDF-SHA256)              │
│ ┌────────────────────────────────────────────────────┐ │
│ │ Inner Layer: Entry ↔ Exit End-to-End Hop           │ │
│ │ Cipher: XChaCha20-Poly1305 AEAD                    │ │
│ │ Key: ExitKey (X25519 ECDH + HKDF-SHA256)           │ │
│ │ ┌────────────────────────────────────────────────┐ │ │
│ │ │ Plaintext Application Payload                  │ │ │
│ │ │ (HTTP/HTTPS, SOCKS5 TCP Stream)                │ │ │
│ │ └────────────────────────────────────────────────┘ │ │
│ └────────────────────────────────────────────────────┘ │
└────────────────────────────────────────────────────────┘
```

### Framing & Zero-Allocation Memory Model
All frames transmitted through `libP2PConn` follow a strict binary layout:
```
[4 Bytes Big-Endian Length Prefix][24-Byte Nonce][Ciphertext Payload][16-Byte Poly1305 Tag]
```
- **Zero-Allocation Multi-Layer Encapsulation**: Outbound 3-hop layered onion wrapping uses a ping-pong buffer model (`WrapPayloadWithBuffers`) between reusable `writeBuf` and `scratchBuf`, achieving **0 heap allocations** per frame write without intermediate slice allocations or memory copies.
- **Capacity-Reusing Partial Reads**: When applications perform partial reads, `libP2PConn.Read` reuses the backing capacity of `readBuf` rather than allocating new heap buffers.
- **Frame Length Bounds**: Frames are checked against `40 <= frameLen <= MaxFrameSize` (128 KiB). Frames below 40 bytes (minimum 24-byte nonce + 16-byte Poly1305 AEAD tag) or exceeding max size are rejected before buffer allocation to prevent memory underflow and DoS exploits.
- **Thread-Safe Full-Duplex I/O**: `libP2PConn` utilizes decoupled `readMu` and `writeMu` mutexes and stack-allocated frame length buffers. Readers and writers operate fully concurrently in parallel streams without lock contention or frame header clobbering.
- **Zero-Allocation In-Place Decryption**: During frame reads, `DecryptWithAEADInPlace` and `UnwrapPayloadInPlace` peel cryptographic layers directly inside the pre-allocated slice buffer, eliminating heap allocations and achieving **>1.15 GB/s** decryption throughput per CPU core.
- **Stack-Allocated Control Line Parsing**: Control frames (`CONNECT\n`, `EXTEND\n`, peer IDs, and targets) are parsed via `readLineRaw` using a pre-allocated 128-byte stack buffer, eliminating heap allocations during connection establishment.
- **Pooled Stream Bridging**: The bi-directional forwarding engine in `bridge()` uses a `sync.Pool` of 32 KiB byte slices (`copyBufferPool`) with `io.CopyBuffer`, eliminating runtime GC churn during high-bandwidth proxying.
- **Atomic Wire Writes**: The 4-byte big-endian frame length header and encrypted payload are serialized into a single atomic write call to prevent partial-packet TCP segmentation races.

---

## 6. GUI Control Plane & Lifecycle Management

```mermaid
graph TD
    subgraph "Desktop Platforms (Windows / macOS / Linux)"
        FlutterDesktop["Flutter Desktop GUI"] -->|"Process.start(args)"| DaemonProcess["Go Daemon Binary (shadowlink.exe)"]
        DaemonProcess -->|"Stdout log stream"| FlutterDesktop
        FlutterDesktop -->|"Sliding Window Log Cap (20,000 chars)"| TelemetryBuffer["Bounded In-Memory Buffer"]
        FlutterDesktop -->|"Process.kill() + --reset-proxy failsafe"| DaemonProcess
    end

    subgraph "Mobile Platforms (Android / iOS)"
        FlutterMobile["Flutter Mobile App"] -->|"MethodChannel (connect/disconnect)"| MobileBindings["gomobile Bindings (MobileNode)"]
        MobileBindings -->|"In-process libp2p Host & SOCKS5"| NetworkInterface["Local Network Loopback"]
    end
```

### Memory-Safe Telemetry Streaming
Desktop GUI telemetry continuously consumes stdout from the Go daemon. To prevent unbounded heap consumption during multi-day sessions, `DaemonService` enforces a strict **sliding window cap of 20,000 characters** on `logNotifier`, retaining the most recent operational logs while discarding older log entries.

---

## 7. Component Map

```
cmd/shadowlink/main.go            # Daemon CLI entrypoint, flag parsing, signal handling & EULA
internal/
  config/config.go                # Centralized protocol constants, rendezvous keys, port defaults
  crypto/
    ecdh.go                       # Ephemeral X25519 key negotiation & HKDF-SHA256 derivation
    encryption.go                 # XChaCha20-Poly1305 AEAD encryption & decryption
  discovery/dht.go                # libp2p host instantiation, Kad-DHT routing, peer discovery
  network/
    circuit.go                    # Circuit builder (3-hop via relay, 1-hop direct), libP2PConn framing
    handler.go                    # Protocol dispatcher (EXTEND relaying & CONNECT exit proxying)
  onion/onion.go                  # Recursive multi-layer encryption wrap & unwrap logic
  socks5/server.go                # RFC 1928 SOCKS5 proxy server with custom onion dialer
  sysproxy/
    sysproxy_windows.go           # Windows registry system proxy automation (HKCU)
    sysproxy_darwin.go            # macOS networksetup system proxy automation
    sysproxy_linux.go             # Linux GNOME gsettings system proxy automation
    sysproxy_other.go             # Fallback stub for unsupported POSIX targets
mobile/shadowlink.go              # gomobile exported MobileNode interface for iOS and Android
shadowlink_gui/lib/               # Flutter cross-platform UI with cyber aesthetic
```
