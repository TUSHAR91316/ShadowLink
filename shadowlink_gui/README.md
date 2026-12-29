# 🎨 ShadowLink GUI (Desktop & Mobile)

This is the Flutter interface for the **ShadowLink Decentralized VPN**, with a **Deep Obsidian & Neon Cyan** theme.

---

## 🏗️ Architecture

The Flutter application serves as the control plane for the dVPN. It dynamically adapts its backend integration strategy depending on the host platform:

```mermaid
graph TD
    subgraph "Desktop Platform (Windows / macOS / Linux)"
        GUI_Desktop["Flutter Desktop App"] -->|"DaemonService (Process.start, --port 0 for client-only)"| DaemonBin["shadowlink.exe / binary"]
        DaemonBin -->|"Stdout log stream"| GUI_Desktop
        GUI_Desktop -->|"On Exit: --reset-proxy failsafe"| DaemonBin
    end

    subgraph "Mobile Platform (Android / iOS)"
        GUI_Mobile["Flutter Mobile App"] -->|"MethodChannel ('com.shadowlink/node')"| MobileEngine["MobileNode (gomobile bindings)"]
        MobileEngine -->|"In-process libp2p + SOCKS5"| Loopback["127.0.0.1:1080"]
    end
```

---

## ✨ Features

- **Dark Cyber Theme**: Deep dark surfaces, cyan accents, and animated connection states.
- **Dynamic Role Management**: Switch between Client (Entry), Relay, and Exit node configurations on desktop.
- **Live Terminal Telemetry**: Real-time log capture and stream parsing with a bounded sliding window buffer (20,000 characters) to prevent memory growth during prolonged runtime.
- **Failsafe System Proxy**: On desktop abnormal exit, invokes `shadowlink --reset-proxy` to restore the proxy settings you had before.
- **No-Relay Warning**: Warns when no relay is online, because the exit then sees both your IP and the site.
- **Strict Legal Compliance**: Enforces non-skippable EULA acceptance before initializing any networking operations.

---

## 🚀 Development & Build

### 1. Prerequisites
- **Flutter SDK**: 3.10+
- **Go**: 1.26.3 or newer

### 2. Desktop Development
Before launching the desktop GUI in development mode, compile the Go binary:

```bash
# From repository root
go build -o release/shadowlink-windows-x64.exe ./cmd/shadowlink

# Navigate to GUI directory and run
cd shadowlink_gui
flutter pub get
flutter run -d windows    # Or -d macos / -d linux
```

### 3. Desktop Production Build
```bash
flutter build windows --release
flutter build macos --release
flutter build linux --release
```

### 4. Mobile Compilation (Android / iOS)
Mobile builds leverage `gomobile` to compile Go core bindings into native libraries:

```bash
# 1. Install gomobile tools
go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
gomobile init

# 2. Build Android AAR
mkdir -p shadowlink_gui/android/app/libs
gomobile bind -v -target=android -androidapi 24 -ldflags=-checklinkname=0 -o shadowlink_gui/android/app/libs/mobile.aar ./mobile

# 3. Build iOS XCFramework
gomobile bind -v -target=ios,iossimulator -ldflags=-checklinkname=0 -o shadowlink_gui/ios/Mobile.xcframework ./mobile

# 4. Build Flutter mobile app
cd shadowlink_gui
flutter build apk --release      # Android APK
flutter build ipa --no-codesign  # iOS IPA
```

### 5. Android Release Signing
Android releases must be signed with the owner's key. Create the key once, outside the repository:

```bash
keytool -genkeypair -keystore shadowlink-release.jks -alias shadowlink -keyalg RSA -keysize 4096 -validity 10000
```

`keytool` comes with the Java JDK, in its `bin` folder. On Windows, run these commands in Git Bash. `keytool` asks for the password. Do not put a password on the command line. Keep a safe backup of the file and the password: without them you cannot update an installed app. Never commit the file.

Turn the file into text for the first secret:

```bash
base64 < shadowlink-release.jks | tr -d '\n' > keystore.b64
```

Add these four secrets on GitHub under **Settings > Secrets and variables > Actions**:

| Secret | Value |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | The content of `keystore.b64` |
| `ANDROID_KEYSTORE_PASSWORD` | The password you gave `keytool` |
| `ANDROID_KEY_ALIAS` | `shadowlink` |
| `ANDROID_KEY_PASSWORD` | The same password, unless `keytool` asked for a separate key password |

Delete `keystore.b64` afterwards.

Without these secrets, a `v*` release tag fails. Other builds, including a local `flutter build apk --release`, fall back to a debug key. Do not publish those.

Android does not update an app that was signed with a different key. Anyone with an app signed with an older key must uninstall it once, then install the new one.
