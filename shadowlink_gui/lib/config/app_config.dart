/// Central configuration constants for the ShadowLink Flutter application.
///
/// All hardcoded values (ports, channel names, file paths, asset keys) belong
/// here so they can be changed in one place and stay in sync across the app.
library;

/// The Flutter MethodChannel name used to communicate with the native Go engine
/// on Android (Kotlin) and iOS (Swift). Must match the channel name registered
/// in MainActivity.kt and AppDelegate.swift exactly.
const String kDaemonChannel = 'com.shadowlink/daemon';

/// The default SOCKS5 proxy port passed to the native Go engine on mobile.
/// Must match [config.DefaultSOCKSPort] in the Go config package.
const int kDefaultSOCKSPort = 1080;

/// The port relay and exit nodes accept peers on.
/// Must match [config.DefaultP2PPort] in the Go config package.
const int kP2PPort = 9000;

/// The name of the file written to disk when the user accepts the EULA.
/// Must match [config.EULAFileName] in the Go config package.
const String kEulaFileName = '.shadowlink_accepted';

/// The Flutter asset key for the bundled TERMS_AND_CONDITIONS.md file.
/// Must match the path listed in pubspec.yaml assets section.
const String kTermsAssetKey = '../TERMS_AND_CONDITIONS.md';

/// The MethodChannel method name to start the Go daemon.
const String kMethodStart = 'start';

/// The MethodChannel method name to stop the Go daemon.
const String kMethodStop = 'stop';

/// The MethodChannel method name that returns the engine's live counters as JSON.
const String kMethodStats = 'stats';

/// Native → Dart notification that the engine stopped on its own (for example
/// the user turned the VPN off in Android settings).
const String kMethodStopped = 'stopped';

/// Prefix of the machine-readable status lines the desktop daemon prints in
/// `--gui` mode. Must match `statusPrefix` in cmd/shadowlink/main.go.
const String kStatusLinePrefix = 'SLSTAT ';

/// Environment variable that points the desktop app at a specific daemon binary.
const String kDaemonBinaryEnvVar = 'SHADOWLINK_BIN';

/// The libp2p protocol the engine speaks. Must match config.ProtocolID in Go.
const String kProtocolId = '/shadowlink/3.0.0';

/// How long a graceful desktop shutdown may take before the daemon is killed.
const Duration kGracefulStopTimeout = Duration(seconds: 6);

/// The MethodChannel argument key for the SOCKS5 port.
const String kArgPort = 'port';

/// The MethodChannel argument key that asks Android for a device-wide VPN.
const String kArgVpn = 'vpn';

/// How long a mobile start may take, including the one-time VPN consent dialog.
const Duration kMobileStartTimeout = Duration(minutes: 2);

/// How long the daemon may take to join the network before startup is treated
/// as failed. DHT bootstrap alone can take 10-20 seconds on a slow network.
const Duration kConnectionTimeout = Duration(seconds: 45);
