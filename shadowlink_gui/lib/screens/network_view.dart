import 'package:flutter/material.dart';

import '../config/app_config.dart';
import '../models/node_stats.dart';
import '../services/daemon_service.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/page_frame.dart';

/// This node's identity on the peer-to-peer network and what it is serving.
class NetworkView extends StatelessWidget {
  const NetworkView({super.key});

  @override
  Widget build(BuildContext context) {
    final daemon = DaemonService();
    return ListenableBuilder(
      listenable:
          Listenable.merge([daemon.statusNotifier, daemon.statsNotifier]),
      builder: (context, _) {
        final stats = daemon.statsNotifier.value;
        final running = daemon.isRunning;
        final settings = daemon.runningSettings ?? daemon.settings;
        final addrs = stats.usefulAddrs;

        return PageFrame(
          title: 'Network',
          subtitle:
              'This device’s identity on the ShadowLink mesh. Nothing here identifies the sites you visit.',
          children: [
            if (!running || stats.peerId.isEmpty)
              const NoticeBanner(
                color: AppTheme.textDim,
                icon: Icons.hub_outlined,
                message:
                    'Connect to join the network. Your peer identity and connections appear here once the engine is running.',
              ),
            if (running && stats.peerId.isNotEmpty) ...[
              SectionCard(
                title: 'Identity',
                child: Column(
                  children: [
                    InfoRow(
                      label: 'Peer ID',
                      value: stats.peerId,
                      mono: true,
                      copyValue: stats.peerId,
                    ),
                    InfoRow(
                      label: 'Key lifetime',
                      value: settings.isRelay || settings.isExit
                          ? 'Kept across restarts, so peers can find this node again'
                          : 'New identity every time the engine starts',
                    ),
                    const InfoRow(
                        label: 'Protocol', value: kProtocolId, mono: true),
                  ],
                ),
              ),
              const SizedBox(height: 16),
              SectionCard(
                title: 'Connections',
                child: Column(
                  children: [
                    InfoRow(label: 'Peers connected', value: '${stats.peers}'),
                    InfoRow(
                      label: 'Roles',
                      value: [
                        if (settings.isEntry) 'Client (entry)',
                        if (settings.isRelay) 'Relay',
                        if (settings.isExit) 'Exit',
                      ].join(', '),
                    ),
                    if (settings.isRelay || settings.isExit)
                      InfoRow(
                        label: 'Streams served',
                        value:
                            '${stats.served} total, ${stats.activeServed} active',
                      ),
                    if (settings.isEntry)
                      InfoRow(
                        label: 'Circuits',
                        value:
                            '${stats.circuitsOk} built, ${stats.circuitsFailed} failed',
                      ),
                    InfoRow(
                      label: 'Data carried',
                      value:
                          '${formatBytes(stats.bytesDown)} down, ${formatBytes(stats.bytesUp)} up',
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 16),
              SectionCard(
                title: 'Listening addresses',
                trailing: addrs.isEmpty
                    ? null
                    : CopyButton(value: addrs.join('\n'), what: 'Addresses'),
                child: addrs.isEmpty
                    ? const Text('No reachable addresses reported yet.',
                        style: AppTheme.bodyDim)
                    : Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          for (final a in addrs)
                            Padding(
                              padding: const EdgeInsets.symmetric(vertical: 3),
                              child: SelectableText(a, style: AppTheme.mono),
                            ),
                          const SizedBox(height: 8),
                          const Text(
                            'Relay and exit nodes need at least one public address, or a forwarded port, so other peers can reach them.',
                            style: TextStyle(
                                fontSize: 12,
                                height: 1.45,
                                color: AppTheme.textFaint),
                          ),
                        ],
                      ),
              ),
            ],
          ],
        );
      },
    );
  }
}
