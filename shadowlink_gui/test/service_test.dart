import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;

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

  group('describeError', () {
    test('explains a busy port and points to settings', () {
      final msg = DaemonService.describeError(
          'Local proxy could not start on 127.0.0.1:1080: listen tcp 127.0.0.1:1080: bind: Only one usage of each socket address');
      expect(msg, contains('Settings'));
    });

    test('explains missing exit nodes', () {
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
