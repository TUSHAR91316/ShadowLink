import 'package:flutter/material.dart';

import '../models/app_settings.dart';
import '../models/node_stats.dart';
import '../services/daemon_service.dart';
import '../theme/app_theme.dart';
import '../widgets/circuit_path.dart';
import '../widgets/common.dart';
import '../widgets/onion_button.dart';

/// The home view: one control, the state it is in, and what is flowing.
class ConnectView extends StatelessWidget {
  const ConnectView({super.key, required this.onOpenSettings});

  final VoidCallback onOpenSettings;

  @override
  Widget build(BuildContext context) {
    final daemon = DaemonService();
    return ListenableBuilder(
      listenable: Listenable.merge([
        daemon.statusNotifier,
        daemon.statsNotifier,
        daemon.errorNotifier,
        daemon.settingsNotifier,
      ]),
      builder: (context, _) {
        final status = daemon.statusNotifier.value;
        final stats = daemon.statsNotifier.value;
        final settings = (daemon.isRunning ? daemon.runningSettings : null) ??
            daemon.settings;

        final hero = _Hero(
          status: status,
          stats: stats,
          settings: settings,
          error: daemon.errorNotifier.value,
          onToggle: () =>
              daemon.isRunning ? daemon.stopDaemon() : daemon.startDaemon(),
          onOpenSettings: onOpenSettings,
        );
        final details =
            _Details(status: status, stats: stats, settings: settings);

        return LayoutBuilder(builder: (context, c) {
          final wide = c.maxWidth >= 920;
          final pad = EdgeInsets.symmetric(
              horizontal: wide ? 32 : 16, vertical: wide ? 28 : 16);
          if (wide) {
            return SingleChildScrollView(
              padding: pad,
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SizedBox(width: 340, child: hero),
                  const SizedBox(width: 32),
                  Expanded(child: details),
                ],
              ),
            );
          }
          return ListView(
            padding: pad,
            children: [hero, const SizedBox(height: 20), details],
          );
        });
      },
    );
  }
}

class _Hero extends StatelessWidget {
  const _Hero({
    required this.status,
    required this.stats,
    required this.settings,
    required this.error,
    required this.onToggle,
    required this.onOpenSettings,
  });

  final DaemonStatus status;
  final NodeStats stats;
  final AppSettings settings;
  final String? error;
  final VoidCallback onToggle;
  final VoidCallback onOpenSettings;

  String get _headline => switch (status) {
        DaemonStatus.connected => !settings.isEntry
            ? 'Serving the network'
            : stats.direct
                ? 'Connected directly'
                : stats.noRelay
                    ? 'Connected without a relay'
                    : 'Connected',
        DaemonStatus.connecting => 'Joining the network…',
        DaemonStatus.error => 'Couldn’t connect',
        DaemonStatus.disconnected => 'Not connected',
      };

  int get _port => stats.socksPort > 0 ? stats.socksPort : settings.socksPort;

  /// How traffic gets into ShadowLink while connected as a client.
  String get _routing {
    if (stats.vpn || (DaemonService.supportsDeviceVpn && settings.deviceVpn)) {
      return 'Every app on this phone now goes through ShadowLink. Website names are looked up by the exit node.';
    }
    if (stats.proxySet) {
      return 'The system proxy points at 127.0.0.1:$_port. Apps that follow it, including most browsers, now go through ShadowLink.';
    }
    return 'The local proxy is on 127.0.0.1:$_port. Point your apps at it to route them through ShadowLink.';
  }

  String get _detail {
    switch (status) {
      case DaemonStatus.connected:
        if (!settings.isEntry) {
          return 'Other peers can route encrypted traffic through this device.';
        }
        if (stats.direct) {
          return 'Your browsing works, but it is not hidden: no other exit node is online, so this device’s traffic goes straight out from your own IP.';
        }
        return stats.noRelay
            ? 'Your IP address is not hidden from the exit node right now. $_routing'
            : _routing;
      case DaemonStatus.connecting:
        return stats.peers > 0
            ? 'Found ${stats.peers} peers. Finishing setup…'
            : 'Finding peers on the distributed hash table. This usually takes 5 to 20 seconds.';
      case DaemonStatus.error:
        return 'Nothing is being routed. Fix the problem below, then try again.';
      case DaemonStatus.disconnected:
        return settings.isEntry
            ? 'Your traffic goes directly to the internet. Connect to send it through a relay and an exit node.'
            : 'Start to contribute this device to the network.';
    }
  }

  Color get _chipColor => switch (status) {
        DaemonStatus.connected => AppTheme.ok,
        DaemonStatus.connecting => AppTheme.busy,
        DaemonStatus.error => AppTheme.danger,
        DaemonStatus.disconnected => AppTheme.textDim,
      };

  String get _chipLabel => switch (status) {
        DaemonStatus.connected => 'On',
        DaemonStatus.connecting => 'Starting',
        DaemonStatus.error => 'Error',
        DaemonStatus.disconnected => 'Off',
      };

  @override
  Widget build(BuildContext context) {
    final circuitWarning = status == DaemonStatus.connected &&
            settings.isEntry &&
            stats.lastError.isNotEmpty &&
            stats.lastErrorAge < 120
        ? DaemonService.describeCircuitError(stats.lastError)
        : null;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            StatusChip(label: _chipLabel, color: _chipColor),
            const SizedBox(width: 8),
            Flexible(
              child: Text(
                _rolesSummary(settings),
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 12, color: AppTheme.textFaint),
              ),
            ),
          ],
        ),
        const SizedBox(height: 14),
        Text(_headline, style: AppTheme.display),
        const SizedBox(height: 8),
        Text(_detail, style: AppTheme.bodyDim),
        const SizedBox(height: 28),
        Center(
          child: OnionButton(
            status: status,
            onPressed: onToggle,
            connectedLabel: settings.isEntry ? 'Disconnect' : 'Stop',
          ),
        ),
        const SizedBox(height: 24),
        Column(
          spacing: 10,
          children: [
            if (status == DaemonStatus.error && error != null)
              NoticeBanner(
                message: error!,
                action: error!.contains('Settings')
                    ? TextButton(
                        onPressed: onOpenSettings,
                        child: const Text('Settings'))
                    : null,
              ),
            if (status == DaemonStatus.connected &&
                settings.isEntry &&
                stats.direct)
              const NoticeBanner(
                message:
                    'This device is the only exit node online, and a circuit never uses your own node as its exit. Sites see your real IP until another exit joins. ShadowLink checks every 30 seconds and switches back to circuits on its own.',
                color: AppTheme.busy,
                icon: Icons.visibility_outlined,
              ),
            if (status == DaemonStatus.connected &&
                settings.isEntry &&
                stats.noRelay &&
                !stats.direct)
              const NoticeBanner(
                message:
                    'No relay is online, so connections go straight to the exit. The exit can see both this device’s IP address and the sites you visit until a relay joins.',
                color: AppTheme.busy,
                icon: Icons.visibility_outlined,
              ),
            if (status == DaemonStatus.connected &&
                settings.isEntry &&
                settings.systemProxy &&
                DaemonService.supportsSystemProxy &&
                !stats.proxySet)
              NoticeBanner(
                message:
                    'The system proxy could not be set, so browsers are not routed through ShadowLink yet. Point your apps at 127.0.0.1:$_port by hand.',
                color: AppTheme.busy,
                icon: Icons.info_outline_rounded,
              ),
            if (circuitWarning != null)
              NoticeBanner(
                message: circuitWarning,
                color: AppTheme.busy,
                icon: Icons.info_outline_rounded,
              ),
          ],
        ),
      ],
    );
  }
}

String _rolesSummary(AppSettings s) {
  final roles = [
    if (s.isEntry) 'Client',
    if (s.isRelay) 'Relay',
    if (s.isExit) 'Exit',
  ];
  return roles.join(' · ');
}

class _Details extends StatelessWidget {
  const _Details({
    required this.status,
    required this.stats,
    required this.settings,
  });

  final DaemonStatus status;
  final NodeStats stats;
  final AppSettings settings;

  @override
  Widget build(BuildContext context) {
    final daemon = DaemonService();
    final live = status == DaemonStatus.connected;
    final port = stats.socksPort > 0 ? stats.socksPort : settings.socksPort;

    final tiles = settings.isEntry
        ? [
            ValueListenableBuilder<List<double>>(
              valueListenable: daemon.downHistory,
              builder: (context, h, _) => StatTile(
                icon: Icons.south_rounded,
                label: 'Download',
                value: live ? formatRate(stats.rateDown) : '—',
                caption: live
                    ? '${formatBytes(stats.bytesDown)} total'
                    : 'From sites, via the exit',
                history: h,
                color: AppTheme.ok,
              ),
            ),
            ValueListenableBuilder<List<double>>(
              valueListenable: daemon.upHistory,
              builder: (context, h, _) => StatTile(
                icon: Icons.north_rounded,
                label: 'Upload',
                value: live ? formatRate(stats.rateUp) : '—',
                caption: live
                    ? '${formatBytes(stats.bytesUp)} total'
                    : 'To sites, via the relay',
                history: h,
                color: AppTheme.layer,
              ),
            ),
            StatTile(
              icon: Icons.route_rounded,
              label: 'Circuits built',
              value: live ? '${stats.circuitsOk}' : '—',
              caption: live
                  ? '${stats.activeCircuits} open · ${stats.circuitsFailed} failed'
                  : 'Built for each new connection',
            ),
            StatTile(
              icon: Icons.schedule_rounded,
              label: 'Session',
              value: live ? formatDuration(stats.uptime) : '—',
              caption: live
                  ? '${stats.peers} peers connected'
                  : 'Starts when you connect',
            ),
          ]
        : [
            StatTile(
              icon: Icons.hub_rounded,
              label: 'Peers connected',
              value: live ? '${stats.peers}' : '—',
              caption: 'Via the libp2p DHT',
            ),
            StatTile(
              icon: Icons.swap_horiz_rounded,
              label: 'Streams served',
              value: live ? '${stats.served}' : '—',
              caption:
                  live ? '${stats.activeServed} active now' : 'Not running',
            ),
            StatTile(
              icon: Icons.schedule_rounded,
              label: 'Uptime',
              value: live ? formatDuration(stats.uptime) : '—',
              caption: 'Longer uptime makes the network sturdier',
            ),
            StatTile(
              icon: Icons.shield_moon_outlined,
              label: 'Role',
              value: _rolesSummary(settings),
              caption: settings.isExit
                  ? 'Traffic exits from your IP'
                  : 'Encrypted only',
              color: settings.isExit ? AppTheme.danger : AppTheme.layer,
            ),
          ];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        LayoutBuilder(builder: (context, c) {
          final cols = c.maxWidth >= 640 ? 4 : 2;
          const gap = 12.0;
          final w = (c.maxWidth - gap * (cols - 1)) / cols;
          return Wrap(
            spacing: gap,
            runSpacing: gap,
            children: [for (final t in tiles) SizedBox(width: w, child: t)],
          );
        }),
        const SizedBox(height: 16),
        if (settings.isEntry)
          SectionCard(
            title: 'How a connection travels',
            trailing: Text(
              live ? 'New circuit per connection' : 'Not active',
              style: TextStyle(
                fontSize: 12,
                color: live ? AppTheme.layer : AppTheme.textFaint,
                fontWeight: FontWeight.w600,
              ),
            ),
            child: CircuitPath(
                active: live, noRelay: live && stats.noRelay && !stats.direct),
          ),
        if (settings.isEntry) ...[
          const SizedBox(height: 16),
          SectionCard(
            title: 'Use with other apps',
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Apps that ignore the system proxy can be pointed at ShadowLink directly. The same port speaks both protocols.',
                  style: AppTheme.bodyDim,
                ),
                const SizedBox(height: 8),
                InfoRow(
                  label: 'SOCKS5 proxy',
                  value: '127.0.0.1:$port',
                  mono: true,
                  copyValue: '127.0.0.1:$port',
                ),
                InfoRow(
                  label: 'HTTP proxy',
                  value: '127.0.0.1:$port',
                  mono: true,
                  copyValue: '127.0.0.1:$port',
                ),
                const SizedBox(height: 6),
                const Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(Icons.dns_outlined,
                        size: 16, color: AppTheme.textFaint),
                    SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        'Website names are looked up by the exit node, so your internet provider’s DNS never sees them. Use “SOCKS5 with remote DNS” (socks5h) where an app offers it.',
                        style: TextStyle(
                            fontSize: 12,
                            height: 1.45,
                            color: AppTheme.textFaint),
                      ),
                    ),
                  ],
                ),
                if (DaemonService.isMobile &&
                    !(DaemonService.supportsDeviceVpn &&
                        settings.deviceVpn)) ...[
                  const SizedBox(height: 12),
                  NoticeBanner(
                    color: AppTheme.busy,
                    icon: Icons.info_outline_rounded,
                    message: DaemonService.supportsDeviceVpn
                        ? 'Route all apps is off in Settings, so only apps you set to use 127.0.0.1 are routed.'
                        : 'On iPhone ShadowLink runs as a local proxy. Only apps you set to use 127.0.0.1 are routed.',
                  ),
                ],
              ],
            ),
          ),
        ],
      ],
    );
  }
}
