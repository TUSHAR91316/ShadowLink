# ShadowLink — Security Policy

## Supported Versions

| Version | Supported | Notes |
|---|---|---|
| `2.x.x` | ✅ Active | Go + Flutter architecture |
| `1.x.x` | ❌ End of Life | Legacy Electron + Python |
| `< 1.0` | ❌ End of Life | Legacy Python-only |

Only the `main` branch receives security patches. Older releases are not backported.

---

## Scope of Security Concerns

ShadowLink's security model depends on several independently important components.
We especially welcome reports in these areas:

| Area | Attack Surface |
|---|---|
| **Cryptography** | XChaCha20-Poly1305 encryption, X25519 ECDH key exchange, nonce reuse |
| **Traffic Deanonymization** | Timing attacks, circuit correlation, exit node logging |
| **DHT Poisoning** | Sybil attacks against libp2p Kademlia DHT, routing table manipulation |
| **Memory Safety** | Buffer overflows, use-after-free in the Go binary |
| **Exit Node Abuse** | The exit node's IP is exposed to third-party traffic — exit node operators could be targeted |
| **EULA Bypass** | Any mechanism allowing the binary to run without user accepting the EULA |
| **Proxy Leak** | Previous system proxy settings not being restored after a crash |
| **GUI → Daemon IPC** | Process injection, argument injection into the child Go process |

---

## Reporting a Vulnerability

**DO NOT open a public GitHub issue for security vulnerabilities.**

Send a private report directly to the repository maintainer via GitHub's
[private vulnerability reporting](https://github.com/TUSHAR91316/ShadowLink/security/advisories/new).

### Your report should include:
1. **Description** — What is the vulnerability and what is its impact?
2. **Reproduction steps** — Minimal steps to reproduce
3. **Severity assessment** — Your estimate (Critical / High / Medium / Low)
4. **Affected versions** — Which binary version(s) are affected?
5. **Suggested mitigation** — If you have one (optional but very helpful)

We will:
- Acknowledge your report within **48 hours**
- Provide status updates every **7 days**
- Work with you on a coordinated disclosure timeline
- Credit you in the release notes (unless you request anonymity)

---

## Security Architecture Summary

- **Encryption**: XChaCha20-Poly1305 (256-bit key, 192-bit random nonce per message)
- **Replay Protection**: Each frame authenticates its direction and a frame counter, so repeated, reordered or reflected frames are rejected. A relay can still cut a connection
- **Key Exchange**: X25519 ECDH (stdlib `crypto/ecdh`) — ephemeral per-session keys
- **Forward Secrecy**: Yes — each connection uses a fresh ephemeral key pair
- **Message Authentication**: The AEAD tag protects every frame
- **Exit Authentication**: The exit signs a label plus both X25519 public keys with its libp2p Ed25519 node key. The client checks this against the exit's peer ID before it sends the destination, so a relay cannot pretend to be the exit. This proves which node answered, not that its operator is honest
- **Node Keys**: Relays and exits store their node key in `<user config dir>/shadowlink/node-<port>.key`. Anyone who copies this file can pretend to be that node. Clients get a new ID on each start
- **No Central Server**: The developers operate zero infrastructure — all traffic is P2P
- **Exit Node Trust**: Exit node operators can see destinations. With a relay in the circuit, they cannot see source (entry) IPs
- **Direct Circuits**: When no relay is online, the client connects straight to the exit. That exit sees both the source IP and the destination, and the app shows a warning. If relays are known but none works, the connection is refused

---

## Responsible Disclosure Policy

We follow a **90-day coordinated disclosure** window:
- Patch will be developed and tested privately
- Binary release published to GitHub Releases
- CVE requested (if applicable)
- Full public disclosure after 90 days or patch release, whichever is earlier
