import 'dart:async';
import 'dart:convert';
import 'dart:ffi' show Abi;
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import '../config/app_config.dart';
import '../models/app_settings.dart';
import '../models/node_stats.dart';

enum DaemonStatus { disconnected, connecting, connected, error }

/// DaemonService manages the ShadowLink engine.
///
/// On **desktop** (Windows / macOS / Linux) it runs the Go daemon as a child
/// process in `--gui` mode: the daemon prints `SLSTAT {json}` status lines and
/// shuts down gracefully (restoring the system proxy) when its stdin closes.
///
/// On **mobile** (Android / iOS) it talks to the Go engine embedded via
/// gomobile over a MethodChannel and polls it for stats.
class DaemonService {
  // ─── Singleton ──────────────────────────────────────────────────────────────
  static final DaemonService _instance = DaemonService._internal();
  factory DaemonService() => _instance;
  DaemonService._internal();

  // ─── Observable state ───────────────────────────────────────────────────────
  final ValueNotifier<DaemonStatus> statusNotifier =
      ValueNotifier(DaemonStatus.disconnected);
  final ValueNotifier<String> logNotifier = ValueNotifier('');
  final ValueNotifier<NodeStats> statsNotifier = ValueNotifier(NodeStats.empty);

  /// A plain-language explanation of the last failure, or null.
  final ValueNotifier<String?> errorNotifier = ValueNotifier(null);

  /// Recent download/upload rates (bytes/s), newest last, for sparklines.
  final ValueNotifier<List<double>> downHistory = ValueNotifier(const []);
  final ValueNotifier<List<double>> upHistory = ValueNotifier(const []);
  static const int historyLength = 60;

  final ValueNotifier<AppSettings> settingsNotifier =
      ValueNotifier(const AppSettings());
  AppSettings get settings => settingsNotifier.value;

  /// The settings the running engine was started with.
  AppSettings? runningSettings;

  // ─── Private state ──────────────────────────────────────────────────────────
  Process? _process;
  Timer? _connectionTimeout;
  Timer? _mobilePoll;
  bool _mobileStarted = false;
  bool _stopping = false;

  /// Changes on every start and stop, so a start that was cancelled while it
  /// was waiting can tell that its result no longer counts.
  int _startId = 0;

  /// The proxy reset after a crash. A new start waits for it, or the late reset
  /// would switch off the proxy the new engine just set.
  Future<void>? _proxyReset;
  DateTime? _lastSampleAt;
  final List<String> _recentErrors = [];

  static const MethodChannel _mobileChannel = MethodChannel(kDaemonChannel);

  @visibleForTesting
  static bool? debugIsMobile;

  @visibleForTesting
  static String? debugBinaryPath;

  static bool get isMobile =>
      debugIsMobile ?? (Platform.isAndroid || Platform.isIOS);

  /// Relay and exit roles need a reachable, always-on host; the mobile engine
  /// only exposes the entry role.
  static bool get supportsNodeRoles => !isMobile;

  /// Android can route every app through a VpnService; iOS would need a
  /// Network Extension, which the app does not have yet.
  static bool get supportsDeviceVpn => Platform.isAndroid;

  /// System proxy automation exists for Windows, macOS and GNOME on Linux.
  static bool get supportsSystemProxy =>
      Platform.isWindows || Platform.isMacOS || Platform.isLinux;

  bool get isRunning =>
      statusNotifier.value == DaemonStatus.connected ||
      statusNotifier.value == DaemonStatus.connecting;

  // ─── Settings ───────────────────────────────────────────────────────────────

  Future<void> loadSettings() async {
    if (isMobile) await _attachMobile();
    try {
      final file = File(await _settingsPath());
      if (await file.exists()) {
        final json = jsonDecode(await file.readAsString());
        if (json is Map<String, dynamic>) {
          var s = AppSettings.fromJson(json);
          if (!supportsNodeRoles) {
            s = s.copyWith(isEntry: true, isRelay: false, isExit: false);
          }
          settingsNotifier.value = s;
        }
      }
    } catch (_) {
      // Missing or unreadable settings fall back to defaults.
    }
  }

  Future<void> updateSettings(AppSettings next) async {
    if (!next.hasAnyRole) return;
    settingsNotifier.value = next;
    try {
      final file = File(await _settingsPath());
      await file.parent.create(recursive: true);
      await file.writeAsString(jsonEncode(next.toJson()));
    } catch (_) {
      // Persisting is best-effort; the setting still applies this session.
    }
  }

  static Future<String> _settingsPath() async {
    final dir = isMobile
        ? await getApplicationDocumentsDirectory()
        : await getApplicationSupportDirectory();
    return p.join(dir.path, 'settings.json');
  }

  // ─── Public API ─────────────────────────────────────────────────────────────

  Future<void> startDaemon() async {
    if (isRunning || _stopping) return;
    _startId++;
    errorNotifier.value = null;
    _recentErrors.clear();
    statsNotifier.value = NodeStats.empty;
    downHistory.value = const [];
    upHistory.value = const [];
    _lastSampleAt = null;
    runningSettings = settings;
    if (isMobile) {
      await _startMobileDaemon();
    } else {
      await _startDesktopDaemon();
    }
  }

  Future<void> stopDaemon() async {
    _startId++;
    _connectionTimeout?.cancel();
    if (isMobile) {
      await _stopMobileDaemon();
    } else {
      await _stopDesktopDaemon();
    }
  }

  /// Stops the engine before the app exits, so no daemon is left running
  /// with the system proxy pointing at it.
  ///
  /// On phones the connection deliberately outlives the app window, like any
  /// VPN; it is stopped from the app or the notification instead.
  Future<void> shutdown() async {
    if (isMobile) return;
    if (_process != null) await stopDaemon();
    await _proxyReset;
  }

  // ─── Shared helpers ─────────────────────────────────────────────────────────

  void _appendLog(String text) {
    const int maxLogLength = 40000;
    final current = logNotifier.value + text;
    logNotifier.value = current.length > maxLogLength
        ? current.substring(current.length - maxLogLength)
        : current;
  }

  void clearLog() => logNotifier.value = '';

  void _ingestStats(NodeStats next) {
    final now = DateTime.now();
    final prev = statsNotifier.value;
    var stats = next;
    if (_lastSampleAt != null) {
      final dt = now.difference(_lastSampleAt!).inMilliseconds / 1000.0;
      stats = next.withRatesFrom(prev, dt);
    }
    _lastSampleAt = now;
    statsNotifier.value = stats;
    downHistory.value = _push(downHistory.value, stats.rateDown);
    upHistory.value = _push(upHistory.value, stats.rateUp);

    if (stats.isReady && statusNotifier.value == DaemonStatus.connecting) {
      _connectionTimeout?.cancel();
      statusNotifier.value = DaemonStatus.connected;
    }
  }

  static List<double> _push(List<double> list, double v) {
    final out = [...list, v];
    return out.length > historyLength
        ? out.sublist(out.length - historyLength)
        : out;
  }

  void _fail(String message) {
    _connectionTimeout?.cancel();
    errorNotifier.value = message;
    statusNotifier.value = DaemonStatus.error;
  }

  // ─── Mobile implementation ──────────────────────────────────────────────────

  bool _attached = false;

  /// Listens for native events and picks up a connection that is still running
  /// from before the app window was closed (the VPN outlives the UI).
  Future<void> _attachMobile() async {
    if (_attached) return;
    _attached = true;
    _mobileChannel.setMethodCallHandler((call) async {
      if (call.method == kMethodStopped) _onMobileStopped();
      return null;
    });
    try {
      final json = await _mobileChannel.invokeMethod<String>(kMethodStats);
      if (json == null || json.isEmpty) return;
      final decoded = jsonDecode(json);
      if (decoded is Map<String, dynamic>) {
        _mobileStarted = true;
        runningSettings = settings;
        _ingestStats(NodeStats.fromJson(decoded));
        statusNotifier.value = DaemonStatus.connected;
        _startMobilePolling();
      }
    } catch (_) {
      // No engine in this build (tests, or a build without the gomobile library).
    }
  }

  void _onMobileStopped() {
    _mobilePoll?.cancel();
    _mobileStarted = false;
    statsNotifier.value = NodeStats.empty;
    if (statusNotifier.value != DaemonStatus.error) {
      _appendLog('Connection ended.\n');
      statusNotifier.value = DaemonStatus.disconnected;
    }
  }

  void _startMobilePolling() {
    _mobilePoll?.cancel();
    _mobilePoll =
        Timer.periodic(const Duration(seconds: 1), (_) => _pollMobileStats());
  }

  Future<void> _startMobileDaemon() async {
    if (_mobileStarted) return;
    final id = _startId;
    await _attachMobile();
    statusNotifier.value = DaemonStatus.connecting;
    final vpn = supportsDeviceVpn && settings.deviceVpn;
    _appendLog(vpn
        ? 'Starting the ShadowLink engine and device-wide VPN…\n'
        : 'Starting the ShadowLink engine…\n');

    try {
      final started = await _mobileChannel.invokeMethod<bool>(kMethodStart, {
        kArgPort: settings.socksPort,
        kArgVpn: vpn,
      }).timeout(kMobileStartTimeout);
      if (id != _startId) return;
      if (started == true) {
        _mobileStarted = true;
        _appendLog(vpn
            ? 'Connected. All apps are routed through ShadowLink.\n'
            : 'Engine started. Local proxy on 127.0.0.1:${settings.socksPort}\n');
        statusNotifier.value = DaemonStatus.connected;
        _startMobilePolling();
      } else {
        _fail('The engine did not start. Try again.');
      }
    } on TimeoutException {
      if (id != _startId) return;
      _fail(
          'Joining the network took too long. Check your internet connection and try again.');
      await _stopMobileDaemon(keepError: true);
    } on PlatformException catch (e) {
      if (id != _startId) return;
      if (e.code == 'CANCELLED') {
        // Stopped from outside the app, such as the notification.
        statusNotifier.value = DaemonStatus.disconnected;
        return;
      }
      _appendLog('Engine error: ${e.message}\n');
      _fail(e.code == 'VPN_DENIED'
          ? (e.message ?? 'Android did not allow the VPN.')
          : describeError(e.message ?? ''));
    } on MissingPluginException {
      if (id != _startId) return;
      _fail(
          'The ShadowLink engine is missing from this build. Rebuild the app with the gomobile library.');
    }
  }

  Future<void> _pollMobileStats() async {
    try {
      final json = await _mobileChannel.invokeMethod<String>(kMethodStats);
      if (json == null || json.isEmpty) return;
      final decoded = jsonDecode(json);
      if (decoded is Map<String, dynamic>) {
        _ingestStats(NodeStats.fromJson(decoded));
      }
    } catch (_) {
      // Stats are best-effort; a missed sample is harmless.
    }
  }

  Future<void> _stopMobileDaemon({bool keepError = false}) async {
    _mobilePoll?.cancel();
    try {
      _appendLog('Stopping the engine…\n');
      await _mobileChannel.invokeMethod(kMethodStop);
    } catch (e) {
      _appendLog('Failed to stop the engine: $e\n');
    }
    _mobileStarted = false;
    statsNotifier.value = NodeStats.empty;
    if (!keepError) statusNotifier.value = DaemonStatus.disconnected;
  }

  // ─── Desktop implementation ─────────────────────────────────────────────────

  Future<void> _startDesktopDaemon() async {
    if (_process != null) return;
    final id = _startId;

    final binPath = resolveBinaryPath();
    if (binPath == null) {
      _appendLog('Could not find the ShadowLink daemon binary.\n');
      _fail(
          'The ShadowLink engine was not found next to the app. From the repository root, run: '
          'go build -o ${_bundledName()} ./cmd/shadowlink');
      return;
    }

    statusNotifier.value = DaemonStatus.connecting;
    _appendLog('Starting ShadowLink daemon: ${p.basename(binPath)}\n');

    _connectionTimeout?.cancel();
    _connectionTimeout = Timer(kConnectionTimeout, () async {
      if (statusNotifier.value == DaemonStatus.connecting) {
        _appendLog('Startup timed out.\n');
        await stopDaemon();
        _fail(
            'Joining the network took too long. Check your internet connection or firewall, then try again.');
      }
    });

    final args = daemonArgs(settings);

    try {
      final workDir = (await _workingDirectory()) ?? p.dirname(binPath);
      await _proxyReset;
      if (id != _startId) return;
      final process =
          await Process.start(binPath, args, workingDirectory: workDir);
      _process = process;

      void onLine(String line) {
        if (!identical(_process, process)) return;
        if (line.startsWith(kStatusLinePrefix)) {
          try {
            final decoded =
                jsonDecode(line.substring(kStatusLinePrefix.length));
            if (decoded is Map<String, dynamic>) {
              _ingestStats(NodeStats.fromJson(decoded));
            }
          } catch (_) {}
          return;
        }
        _appendLog('$line\n');
        if (_looksLikeError(line)) {
          _recentErrors.add(line);
          if (_recentErrors.length > 5) _recentErrors.removeAt(0);
        }
      }

      process.stdout
          .transform(const Utf8Decoder(allowMalformed: true))
          .transform(const LineSplitter())
          .listen(onLine);
      process.stderr
          .transform(const Utf8Decoder(allowMalformed: true))
          .transform(const LineSplitter())
          .listen(onLine);

      process.exitCode.then((code) {
        if (!identical(_process, process)) return;
        _connectionTimeout?.cancel();
        _process = null;
        statsNotifier.value = NodeStats.empty;
        _appendLog('Daemon exited with code $code\n');
        if (code == 0 || _stopping) {
          statusNotifier.value = DaemonStatus.disconnected;
        } else {
          // A crashed engine skips its cleanup.
          _proxyReset = _resetSystemProxy();
          final last = _recentErrors.isNotEmpty ? _recentErrors.last : '';
          _fail(describeError(last));
        }
      });
    } on ProcessException catch (e) {
      _process = null;
      _appendLog('Failed to start daemon: ${e.message}\n');
      _fail(describeError(e.message));
    }
  }

  @visibleForTesting
  static List<String> daemonArgs(AppSettings s) => [
        if (s.isEntry) '--entry',
        if (s.isRelay) '--relay',
        if (s.isExit) '--exit',
        // A client only dials out, so any free port will do.
        if (s.isEntry && !s.isRelay && !s.isExit) ...['--port', '0'],
        '--socks',
        '${s.socksPort}',
        if (s.isEntry && s.systemProxy && supportsSystemProxy) '--sysproxy',
        '--accept-eula',
        '--gui',
      ];

  /// Switches the system proxy off for an engine that ended without doing so.
  Future<void> _resetSystemProxy() async {
    final ran = runningSettings;
    final bin = resolveBinaryPath();
    if (ran != null && ran.isEntry && ran.systemProxy && bin != null) {
      try {
        await Process.run(bin, ['--reset-proxy']);
        _appendLog('System proxy restored.\n');
      } catch (e) {
        _appendLog('Failed to restore the system proxy: $e\n');
      }
    }
  }

  Future<void> _stopDesktopDaemon() async {
    final process = _process;
    if (process == null) {
      if (statusNotifier.value != DaemonStatus.error) {
        statusNotifier.value = DaemonStatus.disconnected;
      }
      return;
    }
    _stopping = true;
    _appendLog('Stopping daemon…\n');

    // Closing stdin asks the daemon to shut down gracefully: it closes circuits
    // and restores the system proxy itself.
    var exited = false;
    try {
      await process.stdin.close();
      await process.exitCode.timeout(kGracefulStopTimeout);
      exited = true;
    } catch (_) {
      exited = false;
    }

    if (!exited) {
      process.kill();
      // A killed process skips its cleanup, so restore the proxy explicitly.
      await _resetSystemProxy();
    }

    if (identical(_process, process)) _process = null;
    _stopping = false;
    statsNotifier.value = NodeStats.empty;
    statusNotifier.value = DaemonStatus.disconnected;
  }

  /// The daemon writes its EULA marker into its working directory, so give it
  /// the per-user app data folder instead of a possibly read-only install folder.
  static Future<String?> _workingDirectory() async {
    try {
      final dir = await getApplicationSupportDirectory();
      await dir.create(recursive: true);
      return dir.path;
    } catch (_) {
      return null;
    }
  }

  static bool _looksLikeError(String line) {
    final l = line.toLowerCase();
    return l.contains('fail') || l.contains('error') || l.contains('fatal');
  }

  // ─── Error descriptions ─────────────────────────────────────────────────────

  /// Turns raw engine errors into a sentence that says what happened and what to do.
  static String describeError(String raw) {
    final l = raw.toLowerCase();
    final portBusy = l.contains('address already in use') ||
        l.contains('only one usage of each socket address') ||
        l.contains('bind');
    if (l.contains('failed to listen on any addresses') ||
        (portBusy && l.contains('libp2p host'))) {
      return 'Port $kP2PPort is used by another app, and relay and exit nodes need it. Close that app, then try again.';
    }
    if (portBusy) {
      return 'The proxy port is already in use by another app. Choose a different port in Settings, or close the other app.';
    }
    if (l.contains('no exit nodes')) {
      return 'No exit nodes are online right now, so websites cannot be reached yet. ShadowLink keeps looking and will use one as soon as it appears.';
    }
    if (l.contains('access is denied') || l.contains('permission denied')) {
      return 'ShadowLink was not allowed to start. Check that the engine file is executable and not blocked by security software.';
    }
    if (l.contains('no such file') ||
        l.contains('cannot find the file') ||
        l.contains('not found')) {
      return 'The ShadowLink engine was not found. Reinstall the app, or build the daemon with go build ./cmd/shadowlink.';
    }
    if (l.contains('bootstrap') || l.contains('dht')) {
      return 'Could not reach the peer-to-peer network. Check your internet connection or firewall, then try again.';
    }
    if (raw.trim().isEmpty) {
      return 'The engine stopped unexpectedly. Open Activity to see its log.';
    }
    return 'The engine stopped: ${_stripLogPrefix(raw)}';
  }

  /// Like [describeError], for a circuit failure while the node keeps running.
  static String describeCircuitError(String raw) {
    final l = raw.toLowerCase();
    if (l.contains('the exit could not reach this site')) {
      return 'The exit node could not reach a site you opened. The site may be down or may block the exit. ShadowLink itself is working.';
    }
    if (l.contains('the exit has no internet access')) {
      return 'The exit nodes that were tried have no internet access right now. ShadowLink will try others.';
    }
    if (l.contains('no relay could carry this connection')) {
      return 'No relay could carry the last connection, so it was stopped. Skipping the relay would show your IP address to the exit. Try again in a moment.';
    }
    if (l.contains('no exit nodes')) {
      return 'No exit nodes found yet. Sites will load once an exit node comes online.';
    }
    if (l.contains('deadline') ||
        l.contains('timeout') ||
        l.contains('aborted')) {
      return 'Circuit building timed out. Peers may be slow or unreachable.';
    }
    if (l.contains('all') && l.contains('failed')) {
      return 'Every exit node tried was unreachable. ShadowLink will try others.';
    }
    return 'Last circuit failed: ${_stripLogPrefix(raw)}';
  }

  static String _stripLogPrefix(String line) =>
      line.replaceFirst(RegExp(r'^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} '), '');

  // ─── Binary discovery (desktop only) ────────────────────────────────────────

  static String _bundledName() =>
      Platform.isWindows ? 'shadowlink.exe' : 'shadowlink';

  static String? _devName() {
    if (Platform.isWindows) return 'shadowlink-windows-x64.exe';
    if (Platform.isMacOS) {
      return Abi.current() == Abi.macosArm64
          ? 'shadowlink-macos-apple-silicon'
          : 'shadowlink-macos-intel';
    }
    if (Platform.isLinux) return 'shadowlink-linux-x64';
    return null;
  }

  /// Finds the daemon binary, or returns null if none exists.
  String? resolveBinaryPath() =>
      debugBinaryPath ??
      findBinary(
        executablePath: Platform.resolvedExecutable,
        override: Platform.environment[kDaemonBinaryEnvVar],
        bundledName: _bundledName(),
        devName: _devName(),
        exists: (path) => File(path).existsSync(),
        modified: (path) => File(path).lastModifiedSync(),
      );

  /// Search order:
  ///  1. [override] (the SHADOWLINK_BIN environment variable).
  ///  2. [bundledName] next to the app executable (installed builds; on macOS
  ///     also the app bundle's Resources folder).
  ///  3. Development checkouts: walking up from the executable to the folder
  ///     holding go.mod, the newest of `<repo>/<bundledName>` (from
  ///     `go build`) and `<repo>/release/<devName>`.
  @visibleForTesting
  static String? findBinary({
    required String executablePath,
    required String? override,
    required String bundledName,
    required String? devName,
    required bool Function(String) exists,
    required DateTime Function(String) modified,
  }) {
    if (override != null && override.isNotEmpty && exists(override)) {
      return override;
    }

    final execDir = p.dirname(executablePath);
    final besideApp = [
      p.join(execDir, bundledName),
      p.normalize(p.join(execDir, '..', 'Resources', bundledName)),
    ];
    for (final c in besideApp) {
      if (exists(c)) return c;
    }

    var dir = execDir;
    for (var i = 0; i < 12; i++) {
      if (exists(p.join(dir, 'go.mod'))) {
        final candidates = [
          p.join(dir, bundledName),
          if (devName != null) p.join(dir, 'release', devName),
        ].where(exists).toList();
        if (candidates.isEmpty) return null;
        candidates.sort((a, b) => modified(b).compareTo(modified(a)));
        return candidates.first;
      }
      final parent = p.dirname(dir);
      if (parent == dir) break;
      dir = parent;
    }
    return null;
  }

  /// Returns a writable path for the EULA acceptance marker file.
  static Future<String> eulaFilePath() async {
    final Directory dir;
    if (isMobile) {
      dir = await getApplicationDocumentsDirectory();
    } else {
      dir = await getApplicationSupportDirectory();
      await dir.create(recursive: true);
    }
    return p.join(dir.path, kEulaFileName);
  }
}
