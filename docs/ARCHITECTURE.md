# 🔬 ShadowLink Architecture — Technical Deep-Dive

> **Reference**: For the high-level architecture overview, see [ARCHITECTURE.md](../ARCHITECTURE.md).
> This document specifies the low-level protocols, internal package APIs, and wire formats for developers and protocol engineers.

---

## 1. Complete Packet Lifecycle: Application to Internet

```
[ Application / Browser ]
         │ (HTTP/HTTPS, TCP over SOCKS5 on 127.0.0.1:1080)
         ▼
[ internal/socks5 — Server.ListenAndServe() ]
         │ Intercepts connection, reads destination (e.g., example.com:443)
         │ Invokes custom dialer: dialer(ctx, "tcp", "example.com:443")
         ▼
[ internal/network — DialCircuit() ]
         │ 1. Checks peerCache (<1ms); on miss, queries Kad-DHT ("shadowlink-v3-relay", "shadowlink-v3-exit")
         │ 2. Randomizes peer lists via cryptoShuffle() (crypto/rand.Int Fisher-Yates)
         │ 3. Selects (relayPeer, exitPeer) pair; gives each attempt its own time limit
         │ 4. Calls tryViaRelay(ctx, ds, relayPeer, exitPeer, "example.com:443")
         │ 5. On dial/handshake failure, evicts the node at fault via ds.InvalidatePeer(rendezvous, id)
         │ 6. No relay online: connects straight to the exit (the app shows a warning)
         │    (a node that is itself the only exit does not count as a relay)
         │    Relays known but none works: refuses the connection
         ▼
[ Handshake Phase: Entry ↔ Relay Hop ]
         │ Entry dials relay via libp2p Host.NewStream(relayPeer, "/shadowlink/3.0.0")
         │ Entry sends: "EXTEND\n<exitPeer.ID>\n"
         │ Entry & Relay perform X25519 ECDH → derives RelayKey via HKDF-SHA256
         │ Entry wraps stream into relayConn: newLibP2PConn(stream, RelayKey, initiator=true)
         ▼
[ Handshake Phase: Entry ↔ Exit Hop (Tunneled Through Relay) ]
         │ Relay resolves exitPeer via Kad-DHT/cache and dials NewStream(exitPeer, "/shadowlink/3.0.0")
         │ Relay creates upstreamConn: newLibP2PConn(s, RelayKey, initiator=false)
         │ Relay bridges upstreamConn and exitStream with pipe.Both (pooled 32 KiB buffers)
         │ Entry writes through relayConn: "CONNECT\n" (no destination)
         │ Entry & Exit perform X25519 ECDH through relay tunnel → derives ExitKey via HKDF-SHA256
         │ Exit signs a label + both X25519 public keys with its libp2p Ed25519 node key
         │ Entry checks the signature against exitPeer.ID and stops here if it does not match
         │ Entry wraps relayConn into exitConn: newLibP2PConn(relayConn, ExitKey, initiator=true)
         │ Entry sends the 512-byte padded target record ("example.com:443") through exitConn,
         │   so the relay only forwards ExitKey ciphertext and never learns the destination or its length
         │ Exit dials "example.com:443" (through its Tor SOCKS5 proxy by default)
         │ Exit sends one encrypted status byte: connected, target failed, or egress unavailable
         │   Entry reports "connected" only after "connected"
         │   Of the three, only "egress unavailable" makes Entry try another exit
         │ Deadlines cleared on both streams (SetDeadline(time.Time{})) for streaming
         ▼
[ Data Transfer Phase: Onion Encapsulation ]
         │ Application writes N plaintext bytes to exitConn:
         │ 1. exitConn encrypts with ExitKey → ciphertext1
         │ 2. exitConn writes to relayConn with 4-byte BE length header
         │ 3. relayConn encrypts with RelayKey → ciphertext2
         │ 4. relayConn writes [4-byte BE length][ciphertext2] to wire in single atomic write
         ▼
[ Relay Transit Hop ]
         │ 1. Relay reads 4-byte length header from stream
         │ 2. Relay reads ciphertext2 from stream into reusable buffer
         │ 3. Relay decrypts ciphertext2 in-place (DecryptWithAEADInPlace) → yields [4-byte header][ciphertext1]
         │ 4. Relay forwards [4-byte header][ciphertext1] to exitStream (Relay NEVER sees plaintext)
         ▼
[ Exit Egress Hop ]
         │ 1. Exit reads 4-byte length header from exitStream
         │ 2. Exit reads ciphertext1 into reusable buffer
         │ 3. Exit decrypts ciphertext1 in-place (DecryptWithAEADInPlace) → yields original N plaintext bytes
         │ 4. Exit proxies bidirectionally between encrypted dVPN stream and cleartext TCP socket via pipe.Both
         ▼
[ Target Host: example.com:443 (Public Internet) ]
```

---

## 2. Internal Package API Specification

### `internal/config`
Defines protocol-wide constants to eliminate magic values:
| Constant | Value | Purpose |
|---|---|---|
| `ProtocolID` | `"/shadowlink/3.0.0"` | libp2p stream protocol identifier. v2 and v3 nodes cannot talk to each other |
| `ExtendHeader` | `"EXTEND"` | Sentinel command to relay nodes for circuit extension |
| `ConnectHeader` | `"CONNECT"` | Sentinel command to exit nodes for internet egress (target follows, ExitKey-encrypted) |
| `TargetRecordSize` | `512` | Fixed, padded size of the encrypted exit-target record |
| `RendezvousRelay` | `"shadowlink-v3-relay"` | Kad-DHT rendezvous namespace for relay nodes |
| `RendezvousExit` | `"shadowlink-v3-exit"` | Kad-DHT rendezvous namespace for exit nodes |
| `DefaultP2PPort` | `9000` | Default listening port for libp2p incoming streams |
| `DefaultSOCKSPort` | `1080` | Default listening port for local SOCKS5 proxy |
| `MaxFrameSize` | `131072` (128 KiB) | Maximum allowed frame size to prevent OOM attacks |
| `HKDFInfoRelay` | `"shadowlink-v2-relay-key"` | HKDF-SHA256 domain separation string for relay hops (label unchanged in v3) |
| `HKDFInfoExit` | `"shadowlink-v2-exit-key"` | HKDF-SHA256 domain separation string for exit hops (label unchanged in v3) |
| `PeerConnectTimeout` | 6 seconds | Time limit for connecting to one peer |
| `DefaultConnectionTimeout` | 30 seconds | Time limit for the whole circuit build |
| `ExitProbeInterval` | 30 seconds | How often an exit checks that its egress still works |

---

### `internal/crypto`
Provides primitives for forward secrecy and authenticated encryption:
| Function | Description |
|---|---|
| `PerformECDHWithInfo(rw, info)` | Initiator side: generates ephemeral X25519 key, sends public key, reads peer public key, derives 32-byte key via HKDF-SHA256 with the hop's label. |
| `RespondECDHWithInfo(rw, info)` | Responder side: reads peer public key, generates ephemeral X25519 key, sends public key, derives 32-byte key via HKDF-SHA256 with the hop's label. |
| `PerformSignedECDH(rw, info, peerKey)` | Initiator side of the exit handshake: as above, but also checks the exit's Ed25519 signature. Fails with `ErrPeerNotAuthentic` if it does not match. |
| `RespondSignedECDH(rw, info, ownKey)` | Responder side of the exit handshake: as above, but also signs the exchange with the node key. |
| `EncryptWithAEAD(aead, plaintext, dst, aad)` | Encrypts using a reusable contiguous buffer: `[24-byte nonce][ciphertext + 16-byte tag]`. Also authenticates the frame's additional data, which is not sent. |
| `DecryptWithAEADInPlace(aead, encrypted, aad)` | Decrypts directly within the slice without memory allocations, achieving >1.15 GB/s per core. Fails if the additional data does not match. |

---

### `internal/discovery`
Manages the libp2p host lifecycle, Kademlia DHT routing, and in-memory peer caching:
| Function / Method | Signature | Description |
|---|---|---|
| `NewDiscoveryService(ctx, port, bootstrapPeers, opts...)` | `(context.Context, int, []string, ...DiscoveryOption) (*DiscoveryService, error)` | Starts libp2p host, connects to bootstrap peers (10s timeout), enables `dht.ModeAuto`, and initializes peer cache. |
| `FindPeers(ctx, rendezvous)` | `(context.Context, string) ([]peer.AddrInfo, error)` | Queries thread-safe `peerCache` (<1ms hit). On miss or expiration (45s TTL), queries Kad-DHT routing table and updates cache. |
| `InvalidatePeer(rendezvous, id)` | `(string, peer.ID)` | Evicts an unreachable or dead peer from `peerCache`. |
| `WithIdentityFile(path)` | `(string) DiscoveryOption` | Keeps the node ID across restarts by storing its key at `path`. Used by relays and exits with a fixed port, never by clients. |
| `Close()` | `() error` | Shuts down Kad-DHT routing table and terminates libp2p host cleanly. |

---

### `internal/network`
Implements core onion circuit negotiation, framing, stream dispatching, and buffer pooling:
| Type / Function | Description |
|---|---|
| `DialCircuit(ctx, ds, addr, onNoRelay)` | Discovers DHT peers, randomizes candidates via `cryptoShuffle`, gives each peer attempt its own time limit within the 30s budget, builds the onion circuit, and invalidates dead peers via `InvalidatePeer`. Connects straight to an exit only when no relay is online, and reports this through `onNoRelay`. |
| `HandleStream(ctx, s, role, ds)` | Stream dispatcher: enforces 15s deadline while reading sentinel command (`EXTEND` or `CONNECT`) and completing ECDH, clears deadline, and routes to `handleRelay` or `handleExit`. |
| `libP2PConn` | `net.Conn` implementation with one session key, 4-byte BE length framing, a frame counter per direction, zero-allocation in-place AEAD decryption (`DecryptWithAEADInPlace`), and atomic wire writes. Two are nested for the relay route. |
| `streamAdapter` | Adapts libp2p `network.Stream` to `net.Conn` interface by providing stub address methods. |

---

### `internal/pipe`
The shared two-way copy loop. The proxy, the VPN and the relay and exit bridges all use it:
| Function | Signature | Description |
|---|---|---|
| `Both(a, b)` | `(net.Conn, net.Conn) error` | Copies both ways with pooled 32 KiB buffers until both directions finish, then closes both connections. After one side finishes, the other may stay silent for at most 60 seconds. |
| `CloseWrite(c)` | `(net.Conn) error` | Tells the peer that no more data will be sent and leaves the other direction open. |

---

### `internal/socks5`
Standard RFC 1928 SOCKS5 server for desktop/mobile local client entry:
| Type / Function | Description |
|---|---|
| `NewServer(port, dialer)` | Creates SOCKS5 listener with custom circuit dialer function. |
| `ListenAndServe(ctx)` | Serves connections until context cancellation; handles clean teardown without error leakage. |
| `Server.Addr()` | Returns the bound listener `net.Addr` (thread-safe, protected by `sync.RWMutex`). |
| `Server.Port()` | Returns the actual bound TCP port (dynamically allocated if initialized with port 0). |

---

### `internal/sysproxy`
System-wide proxy automation. The previous settings are saved in `<user config dir>/shadowlink/proxy-backup.json` before they are changed, and restored on exit or with `--reset-proxy`, which the desktop app runs if the engine crashes while the app is open. If there is no backup, ShadowLink did not set the current proxy, so `Disable()` leaves it alone:
| Function | Platform | Implementation |
|---|---|---|
| `EnableSOCKS5(host, port)` | Windows | Sets `ProxyEnable=1`, `ProxyServer="host:port"` (used as an HTTP proxy for every scheme) and a loopback bypass list in `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`, then notifies WinINet so running apps reload. A `SOCKS=host:port` value is not used: WinINet and Chromium read it as SOCKS4. |
| `Disable()` | Windows | Restores the saved proxy settings. |
| `EnableSOCKS5(host, port)` | macOS | Configures active network services via `networksetup -setsocksfirewallproxy` and `-setsocksfirewallproxystate on`. |
| `Disable()` | macOS | Restores the saved proxy settings via `networksetup`. |
| `EnableSOCKS5(host, port)` | Linux | Configures GNOME desktop proxy mode to `manual` and sets SOCKS host/port via `gsettings`. Without `gsettings` it returns an error, and the program reports that it could not set the proxy. |
| `Disable()` | Linux | Restores the saved GNOME proxy settings via `gsettings`. |
| `EnableSOCKS5(host, port)` | Other POSIX | Returns an error with instructions for manual proxy setup. |
| `Disable()` | Other POSIX | No-op safe stub returning nil. |

---

### `mobile`
Cross-platform bindings compiled via `gomobile`:
| Function / Method | Description |
|---|---|
| `StartEntryNode(socksPort)` | Instantiates mobile discovery service (port 0, opportunistic DHT) and starts SOCKS5 server. |
| `DefaultSOCKSPort()` | Returns standard SOCKS5 port (`1080`) as `int64` for Swift/Kotlin. |
| `MobileNode.SOCKSPort()` | Returns actual bound SOCKS5 port as `int64` (especially useful when started with port 0). |
| `MobileNode.Stop()` | Cancels context and closes libp2p host. |

---

## 3. Wire Protocol Specification

### Header & Handshake Phase
During the handshake phase, a serving node allows its peer **15 seconds** (`handshakeTimeout`) and the entry allows **10 seconds** (`entryHandshakeTimeout`). A relay has 8 seconds of that to reach the exit. After the target record, the entry waits up to 25 seconds for the exit's status. If a remote peer stalls during protocol command transmission or public key exchange, the connection is aborted immediately:

```
1. Entry to Relay Initial Stream:
   ASCII text: "EXTEND\n<exit_peer_id>\n"
   Binary:     32 Bytes Entry Ephemeral X25519 Public Key
   Binary:     32 Bytes Relay Ephemeral X25519 Public Key (in response)

2. Entry to Exit Stream Forwarded by Relay (every item wrapped in RelayKey encryption):
   ASCII text: "CONNECT\n" (no destination)
   Binary:     32 Bytes Entry Ephemeral X25519 Public Key
   Binary:     32 Bytes Exit Ephemeral X25519 Public Key (in response)
   Binary:     64-Byte Ed25519 Signature by the exit's node key (in response), over:
               "shadowlink-v3-handshake\0" + HKDFInfoExit + "\0" + entry public key + exit public key
               Entry checks it against the exit's peer ID before it continues
   Frame:      512-Byte Padded Target Record (encrypted with ExitKey)
   Frame:      1-Byte Status (in response, encrypted with ExitKey):
               0 = connected, 1 = target failed, 2 = egress unavailable

3. Post-Handshake Transition:
   Deadlines cleared on both streams (SetDeadline(time.Time{})) for unrestricted continuous streaming.
```

### Data Framing Phase
All post-handshake frames on the wire obey the following binary layout:
```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                  Frame Length (uint32 BE)                     |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                  24-Byte XChaCha20 Nonce                      |
|                           ...                                 |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                  Ciphertext Data (Variable)                   |
|                           ...                                 |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                  16-Byte Poly1305 AEAD Tag                    |
|                           ...                                 |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```
The authentication tag also covers 9 bytes: one direction byte (1 = sent by the initiator, 0 = sent by the responder) and an 8-byte big-endian frame counter that starts at 0. They are additional data and are not sent. A repeated, reordered or reflected frame does not match the receiver's counter or direction, so it is rejected and the connection ends. A relay can still cut a connection.

---

## 4. Test Suite & Benchmarks Reference

### Test Suites
| Test Suite | Package | Covered Scenarios |
|---|---|---|
| `ecdh_test.go` | `internal/crypto` | Ephemeral key generation, shared secret parity, HKDF derivation length, forward secrecy across multiple handshakes. |
| `encryption_test.go` | `internal/crypto` | XChaCha20-Poly1305 round-trips, in-place AEAD decryption, wrong key rejection, ciphertext tampering detection. |
| `dht_test.go` | `internal/discovery` | Peer cache TTL freshness/expiration, InvalidatePeer selective eviction, and thread-safe concurrent read/invalidation. |
| `pipe_test.go` | `internal/pipe` | Two-way copying and how connections end. |
| `framing_test.go` | `internal/network` | Stream framing round-trips, 3-hop nested onion framing (Entry-Relay-Exit), atomic writes, large 32KiB payloads, wrong key AEAD rejection. |
| `handler_test.go` | `internal/network` | Byte-by-byte `readLineRaw` bounds, stop at newline without consuming key bytes, CRLF trimming, empty lines, maxLineLen slow-loris rejection. |
| `server_test.go` | `internal/socks5` | Nil dialer fallback, custom circuit dialer, context cancellation clean shutdown, port collision handling. |

To execute the test suite with race detection:
```bash
go test -race -v ./...
```

### Performance Benchmarks
Execute the benchmark suite:
```bash
go test -bench="." -benchmem ./internal/crypto ./internal/network
```

**Recorded Performance (Intel Core i5-11400H @ 2.70GHz, single core; measured before protocol v3):**
| Benchmark | Speed / Throughput | Latency | Allocations |
|---|---|---|---|
| `BenchmarkDecrypt_1KB` | **1,173.23 MB/s** (~1.17 GB/s) | 872.8 ns/op | 2 allocs/op (1,184 B) |
| `BenchmarkEncrypt_1KB` | **1,031.34 MB/s** (~1.03 GB/s) | 992.9 ns/op | 2 allocs/op (1,184 B) |
| `BenchmarkFraming_Throughput_4KB` | **505.12 MB/s** | 8,109 ns/op | **1 alloc/op** (48 B) |
| `PeerCache Lookup` | **< 1 ms** | ~0.2 µs | 0 allocs/op |
