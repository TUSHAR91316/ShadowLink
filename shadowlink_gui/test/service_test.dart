import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;

import 'package:shadowlink_gui/config/app_config.dart';
import 'package:shadowlink_gui/models/app_settings.dart';
import 'package:shadowlink_gui/models/node_stats.dart';
import 'package:shadowlink_gui/services/daemon_service.dart';

void main() {
  group('NodeStats', () {
    test('parses the daemon status line JSON', () {
      final s = NodeStats.fromJson({
        'phase': 'ready',
        'peer_id': '12D3KooWabc',
        'listen_addrs': [
          '/ip4/127.0.0.1/tcp/9000',
          '/ip4/49.47.1.2/tcp/9000',
          '/ip4/169.254.1.1/tcp/9000'
        ],
        'peers': 72,
        'socks_port': 1080,
        'bytes_up': 100,
        'bytes_down': 2048,
        'circuits_ok': 3,
        'circuits_failed': 1,
        'active_circuits': 2,
        'last_error': 'no exit nodes found in DHT',
        'uptime_s': 10,
      });
      expect(s.isReady, isTrue);
      expect(s.peers, 72);
      expect(s.bytesDown, 2048);
      expect(s.usefulAddrs, ['/ip4/49.47.1.2/tcp/9000']);
      expect(s.lastError, contains('no exit'));
    });

    test('reads the mobile VPN flag and keeps it across rate updates', () {
      final s = NodeStats.fromJson({'phase': 'ready', 'vpn': true});
      expect(s.vpn, isTrue);
      expect(s.withRatesFrom(NodeStats.empty, 1).vpn, isTrue);
      expect(NodeStats.fromJson({}).vpn, isFalse);
    });

    test('reads the direct-egress flag and keeps it across rate updates', () {
      final s = NodeStats.fromJson({'phase': 'ready', 'direct': true});
      expect(s.direct, isTrue);
      expect(s.withRatesFrom(NodeStats.empty, 1).direct, isTrue);
      expect(NodeStats.fromJson({}).direct, isFalse);
    });

    test(
        'reads the no-relay and proxy flags and keeps them across rate updates',
        () {
      final s = NodeStats.fromJson(
          {'phase': 'ready', 'no_relay': true, 'proxy_set': true});
      expect(s.noRelay, isTrue);
      expect(s.proxySet, isTrue);
      final r = s.withRatesFrom(NodeStats.empty, 1);
      expect(r.noRelay, isTrue);
      expect(r.proxySet, isTrue);
      expect(NodeStats.fromJson({}).noRelay, isFalse);
      expect(NodeStats.fromJson({}).proxySet, isFalse);
    });

    test('derives transfer rates from consecutive samples', () {
      const before = NodeStats(bytesDown: 1000, bytesUp: 500);
      const after = NodeStats(bytesDown: 3000, bytesUp: 500);
      final r = after.withRatesFrom(before, 2);
      expect(r.rateDown, 1000);
      expect(r.rateUp, 0);
    });

    test('formats sizes and durations', () {
      expect(formatBytes(512), '512 B');
      expect(formatBytes(5 * 1024 * 1024), '5.0 MB');
      expect(formatDuration(75), '1:15');
      expect(formatDuration(3725), '1:02:05');
      expect(
          shortPeerId('12D3KooWK1pXAn2tkdtQDP3tR1bVkjNzpb3zKJGYrYMxyyTswXiL'),
          '12D3Ko…TswXiL');
    });
  });

  group('AppSettings', () {
    test('round-trips through JSON', () {
      const s = AppSettings(
          isEntry: false, isRelay: true, socksPort: 1090, systemProxy: false);
      expect(AppSettings.fromJson(s.toJson()), s);
    });

    test('device-wide VPN defaults on and persists when turned off', () {
      expect(AppSettings.fromJson({}).deviceVpn, isTrue);
      const off = AppSettings(deviceVpn: false);
      expect(AppSettings.fromJson(off.toJson()).deviceVpn, isFalse);
    });

    test('falls back to safe defaults for bad input', () {
      final s = AppSettings.fromJson(
          {'entry': false, 'relay': false, 'exit': false, 'socks_port': 80});
      expect(s.isEntry, isTrue, reason: 'at least one role must stay on');
      expect(s.socksPort, 1080);
    });
  });

  group('findBinary', () {
    final root = p.join('repo');
    final exe = p.join(root, 'shadowlink_gui', 'build', 'windows', 'x64',
        'runner', 'Debug', 'shadowlink_gui.exe');

    String? find(Set<String> files,
            {String? override, Map<String, int> mtimes = const {}}) =>
        DaemonService.findBinary(
          executablePath: exe,
          override: override,
          bundledName: 'shadowlink.exe',
          devName: 'shadowlink-windows-x64.exe',
          exists: files.contains,
          modified: (f) => DateTime.fromMillisecondsSinceEpoch(mtimes[f] ?? 0),
        );

    test('prefers a binary installed next to the app', () {
      final beside = p.join(p.dirname(exe), 'shadowlink.exe');
      expect(find({beside, p.join(root, 'go.mod')}), beside);
    });

    test('finds the release binary in a development checkout', () {
      // Regression: the old lookup climbed one folder too few and never found it.
      final release = p.join(root, 'release', 'shadowlink-windows-x64.exe');
      expect(find({p.join(root, 'go.mod'), release}), release);
    });

    test('picks the newest of go build output and release binary', () {
      final release = p.join(root, 'release', 'shadowlink-windows-x64.exe');
      final built = p.join(root, 'shadowlink.exe');
      final files = {p.join(root, 'go.mod'), release, built};
      expect(find(files, mtimes: {release: 1, built: 2}), built);
      expect(find(files, mtimes: {release: 3, built: 2}), release);
    });

    test('honours the SHADOWLINK_BIN override', () {
      const custom = 'C:/tools/shadowlink.exe';
      expect(find({custom}, override: custom), custom);
    });

    test('returns null when nothing exists', () {
      expect(find({}), isNull);
    });
  });

  group('daemonArgs', () {
    test('a client only node takes any free P2P port', () {
      final args = DaemonService.daemonArgs(const AppSettings());
      expect(args[args.indexOf('--port') + 1], '0');
    });

    test('relay and exit nodes keep the default P2P port', () {
      for (final s in const [
        AppSettings(isRelay: true),
        AppSettings(isExit: true),
        AppSettings(isEntry: false, isRelay: true),
      ]) {
        expect(DaemonService.daemonArgs(s), isNot(contains('--port')));
      }
    });
  });

  group('Mobile start', () {
    TestWidgetsFlutterBinding.ensureInitialized();
    const channel = MethodChannel(kDaemonChannel);
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    final d = DaemonService();
    late Completer<bool> nativeStart;

    setUp(() {
      DaemonService.debugIsMobile = true;
      d.statusNotifier.value = DaemonStatus.disconnected;
      d.errorNotifier.value = null;
      nativeStart = Completer<bool>();
      messenger.setMockMethodCallHandler(
          channel,
          (call) async => switch (call.method) {
                kMethodStart => await nativeStart.future,
                kMethodStop => true,
                _ => null,
              });
    });
    tearDown(() {
      DaemonService.debugIsMobile = null;
      messenger.setMockMethodCallHandler(channel, null);
    });

    Future<void> startThenCancel(void Function() finishNative) async {
      final start = d.startDaemon();
      await pumpEventQueue();
      expect(d.statusNotifier.value, DaemonStatus.connecting);
      await d.stopDaemon();
      finishNative();
      await start;
      expect(d.statusNotifier.value, DaemonStatus.disconnected);
      expect(d.errorNotifier.value, isNull);
    }

    test('a late success does not undo a cancel', () async {
      await startThenCancel(() => nativeStart.complete(true));
    });

    test('a late error does not undo a cancel', () async {
      for (final code in ['CANCELLED', 'DAEMON_ERROR']) {
        nativeStart = Completer<bool>();
        await startThenCancel(() => nativeStart
            .completeError(PlatformException(code: code, message: 'stopped')));
      }
    });

    test('a start cancelled by the native side ends without an error',
        () async {
      final start = d.startDaemon();
      await pumpEventQueue();
      nativeStart.completeError(PlatformException(code: 'CANCELLED'));
      await start;
      expect(d.statusNotifier.value, DaemonStatus.disconnected);
      expect(d.errorNotifier.value, isNull);
    });

    test('a real start error is still shown', () async {
      final start = d.startDaemon();
      await pumpEventQueue();
      nativeStart.completeError(
          PlatformException(code: 'DAEMON_ERROR', message: 'something odd'));
      await start;
      expect(d.statusNotifier.value, DaemonStatus.error);
      expect(d.errorNotifier.value, contains('something odd'));
    });
  });

  test('after a crash the proxy reset finishes before a new start', () async {
    // A stand-in engine that logs its calls, crashes at once, and resets slowly.
    final dir = await Directory.systemTemp.createTemp('shadowlink_test');
    final calls = File(p.join(dir.path, 'calls.txt'));
    final engine =
        File(p.join(dir.path, Platform.isWindows ? 'engine.bat' : 'engine'));
    await engine.writeAsString(Platform.isWindows
        ? '''
@echo off\r
cd /d "%~dp0"\r
if "%1"=="--reset-proxy" (\r
  ping -n 2 127.0.0.1 >nul\r
  echo reset>>calls.txt\r
  exit /b 0\r
)\r
echo start>>calls.txt\r
exit /b 3\r
'''
        : '''
#!/bin/sh
cd "\$(dirname "\$0")"
if [ "\$1" = "--reset-proxy" ]; then
  sleep 1
  echo reset >> calls.txt
  exit 0
fi
echo start >> calls.txt
exit 3
''');
    if (!Platform.isWindows) {
      await Process.run('chmod', ['+x', engine.path]);
    }
    DaemonService.debugBinaryPath = engine.path;
    final d = DaemonService();
    addTearDown(() async {
      await d.shutdown();
      DaemonService.debugBinaryPath = null;
      d.statusNotifier.value = DaemonStatus.disconnected;
      d.errorNotifier.value = null;
      await dir.delete(recursive: true);
    });
    Future<void> crash() async {
      await d.startDaemon();
      while (d.statusNotifier.value != DaemonStatus.error) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    }

    d.settingsNotifier.value = const AppSettings();
    d.statusNotifier.value = DaemonStatus.disconnected;
    await crash();
    await crash();
    await d.shutdown();
    expect((await calls.readAsLines()).map((l) => l.trim()),
        ['start', 'reset', 'start', 'reset']);

    // Without the system proxy setting there is nothing to reset.
    d.settingsNotifier.value = const AppSettings(systemProxy: false);
    await crash();
    await d.shutdown();
    expect((await calls.readAsLines()).last.trim(), 'start');
    d.settingsNotifier.value = const AppSettings();
  });

  group('describeError', () {
    test('tells a busy P2P port from a busy proxy port', () {
      final msg = DaemonService.describeError(
          'Failed to initialise discovery service: failed to create libp2p host: failed to listen on any addresses: [listen tcp4 0.0.0.0:9000: bind: Only one usage of each socket address]');
      expect(msg, contains('Port 9000 is used by another app'));
      expect(msg, isNot(contains('Settings')));
    });

    test('says when a site, not ShadowLink, is the problem', () {
      final msg = DaemonService.describeCircuitError(
          'all circuit attempts failed: the exit could not reach this site');
      expect(msg, contains('could not reach a site'));
      expect(msg, contains('ShadowLink itself is working'));
    });

    test('explains a connection stopped because every relay failed', () {
      expect(
          DaemonService.describeCircuitError(
              'no relay could carry this connection'),
          startsWith('No relay could carry the last connection'));
    });

    test('explains a busy port and points to settings', () {
      final msg = DaemonService.describeError(
          'Local proxy could not start on 127.0.0.1:1080: listen tcp 127.0.0.1:1080: bind: Only one usage of each socket address');
      expect(msg, contains('Settings'));
    });

    test('explains missing exit nodes', () {
      expect(
          DaemonService.describeCircuitError(
              'no relay could carry this connection: the exit has no internet access'),
          contains('exit nodes that were tried have no internet access'));
      expect(DaemonService.describeCircuitError('no exit nodes found in DHT'),
          contains('No exit nodes'));
    });

    test('strips the Go log timestamp from unknown errors', () {
      final msg = DaemonService.describeError(
          '2026/11/28 08:31:07 something odd happened');
      expect(msg, 'The engine stopped: something odd happened');
    });
  });
}
