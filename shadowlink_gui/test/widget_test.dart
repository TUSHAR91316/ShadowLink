import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:shadowlink_gui/main.dart';
import 'package:shadowlink_gui/models/app_settings.dart';
import 'package:shadowlink_gui/models/node_stats.dart';
import 'package:shadowlink_gui/screens/dashboard_screen.dart';
import 'package:shadowlink_gui/screens/eula_screen.dart';
import 'package:shadowlink_gui/services/daemon_service.dart';
import 'package:shadowlink_gui/theme/app_theme.dart';

Widget _app(Widget home) => MaterialApp(theme: AppTheme.darkTheme, home: home);

void _setSize(WidgetTester tester, Size size) {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.resetPhysicalSize);
}

void _resetDaemon() {
  final d = DaemonService();
  d.statusNotifier.value = DaemonStatus.disconnected;
  d.statsNotifier.value = NodeStats.empty;
  d.errorNotifier.value = null;
  d.settingsNotifier.value = const AppSettings();
  d.runningSettings = null;
  d.logNotifier.value = '';
}

void main() {
  setUp(_resetDaemon);

  group('Agreement screen', () {
    testWidgets('shows the key points and a disabled continue button',
        (tester) async {
      _setSize(tester, const Size(800, 900));
      await tester.pumpWidget(const ShadowLinkApp());
      expect(find.text('Welcome to ShadowLink'), findsOneWidget);
      expect(find.text('Exit nodes carry real risk'), findsOneWidget);

      final button = find.widgetWithText(FilledButton, 'Agree and continue');
      expect(tester.widget<FilledButton>(button).onPressed, isNull);
    });

    testWidgets('accepting enables continue', (tester) async {
      _setSize(tester, const Size(800, 900));
      await tester.pumpWidget(_app(const EulaScreen()));
      await tester.tap(find.byType(Checkbox));
      await tester.pump();
      final button = find.widgetWithText(FilledButton, 'Agree and continue');
      expect(tester.widget<FilledButton>(button).onPressed, isNotNull);
    });
  });

  testWidgets('short windows scroll to the continue button', (tester) async {
    _setSize(tester, const Size(400, 600));
    await tester.pumpWidget(_app(const EulaScreen()));
    await tester.scrollUntilVisible(find.text('Agree and continue'), 200,
        scrollable: find.byType(Scrollable).first);
    expect(find.text('Agree and continue'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  group('Shell layout', () {
    testWidgets('phone width uses a bottom navigation bar', (tester) async {
      _setSize(tester, const Size(400, 860));
      await tester.pumpWidget(_app(const DashboardScreen()));
      await tester.pump();

      expect(find.byType(NavigationBar), findsOneWidget);
      expect(find.text('Not connected'), findsOneWidget);
      expect(find.text('Connect'), findsWidgets);
      expect(find.text('USE WITH OTHER APPS'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('desktop width uses a side rail and two columns',
        (tester) async {
      _setSize(tester, const Size(1280, 820));
      await tester.pumpWidget(_app(const DashboardScreen()));
      await tester.pump();

      expect(find.byType(NavigationBar), findsNothing);
      expect(find.text('Onion-routed P2P network'), findsOneWidget);
      expect(find.text('HOW A CONNECTION TRAVELS'), findsOneWidget);
      expect(find.text('Sees the site, not your IP'), findsOneWidget);
      expect(find.text('No peer identity yet'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('navigates to every section without layout errors',
        (tester) async {
      _setSize(tester, const Size(400, 860));
      await tester.pumpWidget(_app(const DashboardScreen()));
      await tester.pump();

      for (final label in ['Network', 'Activity', 'Settings', 'Connect']) {
        await tester.tap(find.descendant(
            of: find.byType(NavigationBar), matching: find.text(label)));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: label);
      }
    });
  });

  group('Live state', () {
    testWidgets('connected state shows real counters from the engine',
        (tester) async {
      _setSize(tester, const Size(1280, 820));
      await tester.pumpWidget(_app(const DashboardScreen()));
      final d = DaemonService();
      d.runningSettings = const AppSettings();
      d.statsNotifier.value = const NodeStats(
        phase: 'ready',
        peerId: '12D3KooWK1pXAn2tkdtQDP3tR1bVkjNzpb3zKJGYrYMxyyTswXiL',
        peers: 42,
        socksPort: 1080,
        bytesDown: 5 * 1024 * 1024,
        circuitsOk: 7,
        circuitsFailed: 1,
        activeCircuits: 2,
        uptime: 75,
      );
      d.statusNotifier.value = DaemonStatus.connected;
      await tester.pump();

      expect(find.text('Connected'), findsWidgets);
      expect(find.text('5.0 MB total'), findsOneWidget);
      expect(find.text('7'), findsOneWidget);
      expect(find.text('2 open · 1 failed'), findsOneWidget);
      expect(find.text('1:15'), findsOneWidget);
      expect(find.text('12D3Ko…TswXiL · 42 peers'), findsOneWidget);

      d.statusNotifier.value = DaemonStatus.disconnected;
      await tester.pump(const Duration(seconds: 3));
    });

    Future<void> showConnected(WidgetTester tester, NodeStats stats,
        {AppSettings settings = const AppSettings(), Size? size}) async {
      _setSize(tester, size ?? const Size(1280, 1200));
      await tester.pumpWidget(_app(const DashboardScreen()));
      final d = DaemonService();
      d.runningSettings = settings;
      d.statsNotifier.value = stats;
      d.statusNotifier.value = DaemonStatus.connected;
      await tester.pump();
      expect(tester.takeException(), isNull);
    }

    Future<void> disconnect(WidgetTester tester) async {
      DaemonService().statusNotifier.value = DaemonStatus.disconnected;
      await tester.pump(const Duration(seconds: 3));
    }

    for (final (name, size) in const [
      ('wide', Size(1280, 1200)),
      ('narrow', Size(400, 2400)),
    ]) {
      testWidgets('no relay online: warns and drops the relay hop ($name)',
          (tester) async {
        final layers = name == 'wide' ? 'Relay layer' : '2 layers';
        await showConnected(tester, const NodeStats(phase: 'ready'),
            size: size);
        expect(find.text('Relay'), findsOneWidget);
        expect(find.text(layers), findsOneWidget);
        expect(find.text('Sees the site, not your IP'), findsOneWidget);
        expect(find.textContaining('No relay is online'), findsNothing);

        DaemonService().statsNotifier.value =
            const NodeStats(phase: 'ready', noRelay: true);
        await tester.pump();
        expect(tester.takeException(), isNull);
        expect(find.text('Connected without a relay'), findsOneWidget);
        expect(find.textContaining('No relay is online'), findsOneWidget);
        expect(find.textContaining('not hidden from the exit'), findsOneWidget);
        expect(find.text('Relay'), findsNothing);
        expect(find.text(layers), findsNothing);
        expect(find.text('Sees the site, not your IP'), findsNothing);
        expect(find.text('Sees your IP and the site'), findsOneWidget);
        await disconnect(tester);
      });
    }

    testWidgets('direct mode does not also show the no-relay warning',
        (tester) async {
      await showConnected(
          tester, const NodeStats(phase: 'ready', direct: true, noRelay: true));
      expect(find.text('Connected directly'), findsOneWidget);
      expect(find.textContaining('No relay is online'), findsNothing);
      await disconnect(tester);
    });

    testWidgets('says the system proxy is set only when it really is',
        (tester) async {
      final claim = find.textContaining('The system proxy points at');
      final failed = find.textContaining('system proxy could not be set');

      await showConnected(tester,
          const NodeStats(phase: 'ready', socksPort: 1090, proxySet: true));
      expect(claim, findsOneWidget);
      expect(failed, findsNothing);

      DaemonService().statsNotifier.value =
          const NodeStats(phase: 'ready', socksPort: 1090);
      await tester.pump();
      expect(claim, findsNothing);
      expect(failed, findsOneWidget);
      expect(find.textContaining('at 127.0.0.1:1090 by hand'), findsOneWidget);
      await disconnect(tester);
    });

    testWidgets('no proxy warning when the setting is off', (tester) async {
      await showConnected(tester, const NodeStats(phase: 'ready'),
          settings: const AppSettings(systemProxy: false));
      expect(
          find.textContaining('system proxy could not be set'), findsNothing);
      await disconnect(tester);
    });

    testWidgets('error state explains the problem and links to settings',
        (tester) async {
      _setSize(tester, const Size(400, 900));
      await tester.pumpWidget(_app(const DashboardScreen()));
      final d = DaemonService();
      d.errorNotifier.value = DaemonService.describeError(
          'listen tcp 127.0.0.1:1080: bind: address already in use');
      d.statusNotifier.value = DaemonStatus.error;
      await tester.pump();

      expect(find.text('Couldn’t connect'), findsOneWidget);
      expect(find.textContaining('port is already in use'), findsOneWidget);
      await tester.tap(find.widgetWithText(TextButton, 'Settings'));
      await tester.pumpAndSettle();
      expect(find.text('LOCAL PROXY'), findsOneWidget);
    });
  });

  group('Settings', () {
    testWidgets('roles are locked while the engine runs', (tester) async {
      _setSize(tester, const Size(1280, 1400));
      await tester.pumpWidget(_app(const DashboardScreen()));
      await tester.tap(find.text('Settings'));
      await tester.pumpAndSettle();

      Switch relaySwitch() => tester.widget<Switch>(find.descendant(
          of: find.byKey(const Key('role-relay')),
          matching: find.byType(Switch)));
      expect(relaySwitch().onChanged, isNotNull);

      DaemonService().statusNotifier.value = DaemonStatus.connected;
      await tester.pump();
      expect(find.textContaining('Disconnect to change these settings'),
          findsOneWidget);
      expect(relaySwitch().onChanged, isNull);

      DaemonService().statusNotifier.value = DaemonStatus.disconnected;
      await tester.pump();
    });

    testWidgets('turning on the exit role asks for confirmation',
        (tester) async {
      _setSize(tester, const Size(1280, 1400));
      await tester.pumpWidget(_app(const DashboardScreen()));
      await tester.tap(find.text('Settings'));
      await tester.pumpAndSettle();

      await tester.tap(find.descendant(
          of: find.byKey(const Key('role-exit')),
          matching: find.byType(Switch)));
      await tester.pumpAndSettle();
      expect(find.text('Run an exit node?'), findsOneWidget);

      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
      expect(DaemonService().settings.isExit, isFalse);

      await tester.tap(find.descendant(
          of: find.byKey(const Key('role-exit')),
          matching: find.byType(Switch)));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Turn on exit node'));
      await tester.pumpAndSettle();
      expect(DaemonService().settings.isExit, isTrue);
    });

    testWidgets('rejects an invalid proxy port', (tester) async {
      _setSize(tester, const Size(1280, 1400));
      await tester.pumpWidget(_app(const DashboardScreen()));
      await tester.tap(find.text('Settings'));
      await tester.pumpAndSettle();

      await tester.enterText(find.byKey(const Key('port-field')), '80');
      await tester.pump();
      await tester.tap(find.widgetWithText(OutlinedButton, 'Save'));
      await tester.pump();
      expect(find.text('Enter a port from 1024 to 65535'), findsOneWidget);
      expect(DaemonService().settings.socksPort, 1080);

      await tester.enterText(find.byKey(const Key('port-field')), '1090');
      await tester.pump();
      await tester.tap(find.widgetWithText(OutlinedButton, 'Save'));
      await tester.pump();
      expect(DaemonService().settings.socksPort, 1090);
    });
  });
}
