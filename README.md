<p align="center">
  <img src="docs/assets/shadowlink-logo.svg" width="96" height="96" alt="ShadowLink logo" />
</p>

<h1 align="center">ShadowLink</h1>

<p align="center">
  A peer-to-peer VPN with onion routing. No company servers, no accounts.
</p>

<p align="center">
  <a href="https://github.com/TUSHAR91316/ShadowLink/releases"><img src="https://img.shields.io/github/v/release/TUSHAR91316/ShadowLink?include_prereleases&label=release" alt="Newest release" /></a>
  <a href="https://github.com/TUSHAR91316/ShadowLink/actions/workflows/ci.yml"><img src="https://github.com/TUSHAR91316/ShadowLink/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI status" /></a>
  <img src="https://img.shields.io/badge/Go-1.26.3%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.26.3 or newer" />
  <img src="https://img.shields.io/badge/app-Flutter-02569B?logo=flutter&logoColor=white" alt="App made with Flutter" />
</p>

<p align="center">
  <a href="#download">Download</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#privacy-limits">Privacy limits</a> ·
  <a href="#help-the-network">Run a node</a> ·
  <a href="#build-from-source">Build</a>
</p>

---

ShadowLink sends your internet traffic through computers run by volunteers instead of through a VPN company. Your data is encrypted in layers: the first computer (the **relay**) knows who you are but not which site you visit, and the last one (the **exit**) knows the site but not who you are.

> [!WARNING]
> ShadowLink is **beta** software and depends on volunteers being online. Read the [privacy limits](#privacy-limits) before you rely on it. If your safety depends on staying anonymous, use [Tor Browser](https://www.torproject.org/).

> [!IMPORTANT]
> Version 3 cannot talk to version 2, so everyone must update. On Android, uninstall the old app once before you install this one.

## Features

- **Onion routing:** two layers of encryption, one for the relay and one for the exit.
- **Verified exits:** the exit proves its identity before your device tells it which site you want.
- **No central server:** nodes find each other through a distributed hash table (DHT), a phone book shared between all nodes.
- **Tor at the exit:** exits send traffic through Tor by default, so volunteers do not expose their own address to the sites you visit.
- **Whole-device VPN on Android**, and automatic system proxy setup on Windows, macOS and Linux (GNOME).
- **Your proxy settings are kept:** ShadowLink saves them before changing anything and puts them back when it stops.

## Download

Get the newest version from the [releases page](https://github.com/TUSHAR91316/ShadowLink/releases). Beta versions are marked "Pre-release".

| System | App | Command line only |
|---|---|---|
| **Windows** | `shadowlink-gui-windows-x64.zip` | `shadowlink-windows-x64.exe`, `shadowlink-windows-arm64.exe` |
| **Linux** | `shadowlink-gui-linux-x64.tar.gz` | `shadowlink-linux-x64`, `shadowlink-linux-arm64` |
| **Android** 7.0+ | `shadowlink-android.apk` | – |
| **macOS** | [Build from source](#build-from-source) | `shadowlink-macos-apple-silicon`, `shadowlink-macos-intel` |
| **iOS** | `shadowlink-ios-unsigned.ipa` (you must sign it yourself) | – |

The Windows, macOS and Linux programs are not code-signed, so your system may warn you when you first open them. To check a download, compare its SHA-256 value with the one in `SHA256SUMS.txt` on the same release:

```bash
sha256sum shadowlink-linux-x64                            # Linux
shasum -a 256 shadowlink-macos-apple-silicon              # macOS
Get-FileHash shadowlink-windows-x64.exe                   # Windows PowerShell
```

## Quick start

### With the app

1. Unpack the download and open `shadowlink_gui`. On Android, install the APK.
2. Read and accept the terms.
3. Press the connect button. The app shows whether a relay is in use and warns you if not.

What gets routed depends on your system:

| System | What goes through ShadowLink |
|---|---|
| **Android** | All apps. DNS is looked up through the exit. Other UDP traffic, such as QUIC, is blocked so it cannot leak. |
| **Windows, macOS, Linux (GNOME)** | Apps that follow the system proxy, such as most browsers. Other apps connect directly. |
| **iOS** | Only apps you set up to use the local proxy at `127.0.0.1:1080`. |

### With the command line

The examples use `shadowlink` for the program. Use the name of the file you downloaded, for example `.\shadowlink-windows-x64.exe`. On Linux and macOS, run `chmod +x <file>` first.

```bash
# Start the local proxy and point the system at it
shadowlink --entry --port 0 --sysproxy
```

The first start asks you to type `I ACCEPT`. Press `Ctrl+C` to stop; your old proxy settings come back.

To use it for one program only, leave out `--sysproxy` and set that program's SOCKS5 or HTTP proxy to `127.0.0.1:1080`. This test prints the address that websites see:

```bash
curl --socks5-hostname 127.0.0.1:1080 https://api.ipify.org
```

## How it works

```mermaid
flowchart LR
    You["Your device<br/>(entry)"] -- "2 layers" --> Relay["Relay<br/>knows you, not the site"]
    Relay -- "1 layer" --> Exit["Exit<br/>knows the site, not you"]
    Exit -- "through Tor by default" --> Site["Website"]
```

1. Your device looks up relays and exits in the DHT and picks one of each at random.
2. It agrees on one fresh key with the relay, and then, through the relay, on another with the exit. The exit signs this step with its node key, so a relay cannot pretend to be the exit.
3. Your device sends the site's address, encrypted so that only the exit can read it.
4. The exit connects to the site, reports whether that worked, and passes data both ways.

If a relay or exit fails, ShadowLink tries others for up to 30 seconds.

| Part | What is used |
|---|---|
| Network | [libp2p](https://libp2p.io/) with a Kademlia DHT, protocol `/shadowlink/3.0.0` |
| Keys | New X25519 keys for every connection, HKDF-SHA256 |
| Encryption | XChaCha20-Poly1305; changed, repeated or reordered data is rejected |
| Exit identity | Ed25519 signature, checked against the exit's node ID |

The [architecture guide](docs/ARCHITECTURE.md) describes the protocol byte by byte.

## Privacy limits

- **No relay online:** ShadowLink then connects straight to the exit, which sees both your IP address and the site. The app warns you while this is the case. If relays are known but none works, the connection is refused instead.
- **The exit can read unencrypted traffic.** Anyone can run an exit. Use HTTPS sites.
- **The relay and the exit could work together.** If one person runs both, they can link you to the site.
- **Traffic timing is not hidden.** Someone who can watch both ends of the connection may match them up.
- **ShadowLink is not disguised.** Your internet provider can tell that you use a peer-to-peer network.
- **On a computer, only apps that follow the system proxy are covered.** See the [table above](#with-the-app).

Found a security problem? Please report it privately, as described in the [security policy](.github/SECURITY.md).

## Help the network

More relays and exits make ShadowLink faster and more private for everyone. Port forwarding is usually not needed, but behind some strict routers a node cannot be reached. You can switch these roles on in the desktop app's settings or run them from the command line.

**Relay.** Passes on encrypted traffic. It cannot see the content or the site.

```bash
shadowlink --relay --port 9001
```

**Exit.** Connects to sites for other people.

> [!CAUTION]
> As an exit, you carry other people's traffic. Without Tor, sites see **your** IP address, and complaints come to you. Check the law where you live and read the [terms](TERMS_AND_CONDITIONS.md) first.

```bash
# Needs Tor running on this computer (127.0.0.1:9050)
shadowlink --exit --port 9002
```

An exit offers itself to others only while Tor is reachable. Set `SHADOWLINK_TOR_SOCKS` to use another Tor address, or to `direct` to go without Tor.

Relays and exits keep their node ID in `<user config dir>/shadowlink/node-<port>.key`. Keep that file private: anyone who copies it can pretend to be your node.

## Command line options

| Option | Default | What it does |
|---|---|---|
| `--entry` | on if no role is given | Use the network: start the local SOCKS5 and HTTP proxy |
| `--relay` | off | Pass on traffic for others |
| `--exit` | off | Connect to sites for others |
| `--port` | `9000` | Port for other nodes (`0` = any free port) |
| `--socks` | `1080` | Port of the local proxy |
| `--sysproxy` | off | Point the system proxy at ShadowLink (Windows, macOS, Linux with GNOME) |
| `--reset-proxy` | | Put back the proxy settings from before ShadowLink, then quit |
| `--accept-eula` | off | Accept the terms without asking, for servers |
| `--gui` | off | Used by the desktop app: prints status lines and stops when its input closes |

You can combine roles, for example `--entry --relay`.

| Environment variable | What it does |
|---|---|
| `SHADOWLINK_TOR_SOCKS` | Tor address for exits (default `127.0.0.1:9050`), or `direct` for no Tor |
| `SHADOWLINK_ACCEPT_EULA` | `1` accepts the terms, like `--accept-eula` |
| `SHADOWLINK_BIN` | Engine file the desktop app should start |

## Troubleshooting

| Problem | What to do |
|---|---|
| No internet after a crash | Run `shadowlink --reset-proxy`, or open the app and connect and disconnect once. If an older version left the proxy on, switch it off in your system settings. |
| "Port 9000 is used by another app" | Start with `--port 0` or another port. |
| The local proxy port is in use | Choose another port with `--socks`, or in the app's settings. |
| No exit found | No volunteer may be online right now. Try again later. |
| System proxy could not be set on Linux | This needs GNOME's `gsettings`. Otherwise set the proxy by hand to `127.0.0.1:1080`. |

## Build from source

You need [Go](https://go.dev/dl/) 1.26.3 or newer. For the app you also need [Flutter](https://docs.flutter.dev/get-started/install); the official builds use 3.47.

```bash
git clone https://github.com/TUSHAR91316/ShadowLink.git
cd ShadowLink
go build -o shadowlink ./cmd/shadowlink        # on Windows: -o shadowlink.exe
```

That is the whole command line program. To run the desktop app with it:

```bash
cd shadowlink_gui
flutter pub get
flutter run -d windows                         # or macos, linux
```

For Android, iOS and signed releases, see the [app guide](shadowlink_gui/README.md).

### Run the tests

```bash
go test -race ./...                            # needs a C compiler; leave out -race if you have none
go vet ./...
cd shadowlink_gui && flutter analyze && flutter test
```

## Project layout

| Folder | What is inside |
|---|---|
| `cmd/shadowlink` | The command line program |
| `internal/network` | Building circuits, relays and exits |
| `internal/crypto` | Key exchange and encryption |
| `internal/discovery` | Finding other nodes |
| `internal/socks5`, `internal/vpn` | Local proxy and Android VPN |
| `internal/sysproxy` | System proxy settings |
| `mobile` | Go code used by the Android and iOS apps |
| `shadowlink_gui` | The Flutter app |

## More documentation

- [Changelog](CHANGELOG.md): what changed in each version
- [System overview](ARCHITECTURE.md): diagrams of the parts and the connection steps
- [Architecture guide](docs/ARCHITECTURE.md): protocol and code details
- [Contributing](CONTRIBUTING.md) and [code of conduct](CODE_OF_CONDUCT.md)

## Terms and license

ShadowLink is open source under the [MIT License](LICENSE). The developers run no servers and cannot see your traffic. By using it you accept the [terms and conditions](TERMS_AND_CONDITIONS.md); you are responsible for how you use it.
