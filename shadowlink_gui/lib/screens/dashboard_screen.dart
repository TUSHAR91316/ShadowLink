import 'dart:async';
import 'dart:ui' show AppExitResponse;

import 'package:flutter/material.dart';

import '../models/node_stats.dart';
import '../services/daemon_service.dart';
import '../theme/app_theme.dart';
import '../widgets/shadowlink_logo.dart';
import 'activity_view.dart';
import 'connect_view.dart';
import 'network_view.dart';
import 'settings_view.dart';

class _Section {
  const _Section(this.label, this.icon, this.selectedIcon);
  final String label;
  final IconData icon;
  final IconData selectedIcon;
}

const _sections = [
  _Section('Connect', Icons.power_settings_new_outlined,
      Icons.power_settings_new_rounded),
  _Section('Network', Icons.hub_outlined, Icons.hub_rounded),
  _Section('Activity', Icons.receipt_long_outlined, Icons.receipt_long_rounded),
  _Section('Settings', Icons.tune_outlined, Icons.tune_rounded),
];

/// The main app shell: a side rail on wide windows, a bottom bar on phones.
class DashboardScreen extends StatefulWidget {
  const DashboardScreen({super.key});

  @override
  State<DashboardScreen> createState() => _DashboardScreenState();
}

class _DashboardScreenState extends State<DashboardScreen> {
  final _daemon = DaemonService();
  int _index = 0;
  late final AppLifecycleListener _lifecycle;

  @override
  void initState() {
    super.initState();
    unawaited(_daemon.loadSettings());
    // Stop the engine before the window closes, so the system proxy is restored
    // and no daemon keeps running in the background.
    _lifecycle = AppLifecycleListener(
      onExitRequested: () async {
        await _daemon.shutdown();
        return AppExitResponse.exit;
      },
    );
  }

  @override
  void dispose() {
    _lifecycle.dispose();
    super.dispose();
  }

  Widget _page() => switch (_index) {
        0 => ConnectView(onOpenSettings: () => setState(() => _index = 3)),
        1 => const NetworkView(),
        2 => const ActivityView(),
        _ => const SettingsView(),
      };

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(builder: (context, c) {
      final wide = c.maxWidth >= 840;
      final page = KeyedSubtree(key: ValueKey(_index), child: _page());

      if (!wide) {
        return Scaffold(
          appBar: AppBar(
            backgroundColor: AppTheme.ink,
            surfaceTintColor: Colors.transparent,
            titleSpacing: 16,
            title: const _Brand(compact: true),
            actions: const [
              Padding(padding: EdgeInsets.only(right: 16), child: _StatusDot())
            ],
          ),
          body: SafeArea(top: false, child: page),
          bottomNavigationBar: NavigationBar(
            selectedIndex: _index,
            onDestinationSelected: (i) => setState(() => _index = i),
            destinations: [
              for (final s in _sections)
                NavigationDestination(
                  icon: Icon(s.icon),
                  selectedIcon: Icon(s.selectedIcon),
                  label: s.label,
                ),
            ],
          ),
        );
      }

      return Scaffold(
        body: Row(
          children: [
            Container(
              width: 232,
              color: AppTheme.surface,
              child: SafeArea(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Padding(
                      padding: EdgeInsets.fromLTRB(20, 22, 20, 26),
                      child: _Brand(),
                    ),
                    for (var i = 0; i < _sections.length; i++)
                      _RailItem(
                        section: _sections[i],
                        selected: i == _index,
                        onTap: () => setState(() => _index = i),
                      ),
                    const Spacer(),
                    const Padding(
                      padding: EdgeInsets.all(16),
                      child: _RailStatus(),
                    ),
                  ],
                ),
              ),
            ),
            const VerticalDivider(width: 1),
            Expanded(child: page),
          ],
        ),
      );
    });
  }
}

class _Brand extends StatelessWidget {
  const _Brand({this.compact = false});
  final bool compact;

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        const ShadowLinkLogo(size: 30),
        const SizedBox(width: 10),
        Flexible(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                'ShadowLink',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 16,
                  fontWeight: FontWeight.w700,
                  letterSpacing: -0.2,
                  color: AppTheme.text,
                ),
              ),
              if (!compact)
                const Text(
                  'Onion-routed P2P network',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 11.5, color: AppTheme.textFaint),
                ),
            ],
          ),
        ),
      ],
    );
  }
}

class _RailItem extends StatelessWidget {
  const _RailItem(
      {required this.section, required this.selected, required this.onTap});
  final _Section section;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 2),
      child: Material(
        color: selected ? AppTheme.raisedHigh : Colors.transparent,
        borderRadius: BorderRadius.circular(10),
        child: InkWell(
          borderRadius: BorderRadius.circular(10),
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
            child: Row(
              children: [
                Icon(
                  selected ? section.selectedIcon : section.icon,
                  size: 20,
                  color: selected ? AppTheme.layer : AppTheme.textDim,
                ),
                const SizedBox(width: 12),
                Text(
                  section.label,
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                    color: selected ? AppTheme.text : AppTheme.textDim,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

String _statusLabel(DaemonStatus s) => switch (s) {
      DaemonStatus.connected => 'Connected',
      DaemonStatus.connecting => 'Starting',
      DaemonStatus.error => 'Error',
      DaemonStatus.disconnected => 'Off',
    };

Color _statusColor(DaemonStatus s) => switch (s) {
      DaemonStatus.connected => AppTheme.ok,
      DaemonStatus.connecting => AppTheme.busy,
      DaemonStatus.error => AppTheme.danger,
      DaemonStatus.disconnected => AppTheme.textFaint,
    };

/// Compact connection state for the phone app bar.
class _StatusDot extends StatelessWidget {
  const _StatusDot();

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<DaemonStatus>(
      valueListenable: DaemonService().statusNotifier,
      builder: (context, s, _) => Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 8,
            height: 8,
            decoration:
                BoxDecoration(color: _statusColor(s), shape: BoxShape.circle),
          ),
          const SizedBox(width: 7),
          Text(_statusLabel(s),
              style: const TextStyle(fontSize: 13, color: AppTheme.textDim)),
        ],
      ),
    );
  }
}

/// Connection summary at the foot of the desktop rail.
class _RailStatus extends StatelessWidget {
  const _RailStatus();

  @override
  Widget build(BuildContext context) {
    final d = DaemonService();
    return ListenableBuilder(
      listenable: Listenable.merge([d.statusNotifier, d.statsNotifier]),
      builder: (context, _) {
        final s = d.statusNotifier.value;
        final stats = d.statsNotifier.value;
        return Container(
          width: double.infinity,
          padding: const EdgeInsets.all(12),
          decoration: BoxDecoration(
            color: AppTheme.raised,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: AppTheme.line),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Container(
                    width: 8,
                    height: 8,
                    decoration: BoxDecoration(
                        color: _statusColor(s), shape: BoxShape.circle),
                  ),
                  const SizedBox(width: 8),
                  Text(
                    _statusLabel(s),
                    style: const TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                        color: AppTheme.text),
                  ),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                stats.peerId.isEmpty
                    ? 'No peer identity yet'
                    : '${shortPeerId(stats.peerId)} · ${stats.peers} peers',
                style: AppTheme.mono
                    .copyWith(fontSize: 11.5, color: AppTheme.textDim),
                overflow: TextOverflow.ellipsis,
              ),
            ],
          ),
        );
      },
    );
  }
}
