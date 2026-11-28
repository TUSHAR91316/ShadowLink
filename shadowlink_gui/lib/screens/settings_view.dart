import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../config/app_config.dart';
import '../models/app_settings.dart';
import '../services/daemon_service.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/page_frame.dart';

class SettingsView extends StatefulWidget {
  const SettingsView({super.key});

  @override
  State<SettingsView> createState() => _SettingsViewState();
}

class _SettingsViewState extends State<SettingsView> {
  final _daemon = DaemonService();
  late final TextEditingController _port =
      TextEditingController(text: '${_daemon.settings.socksPort}');
  String? _portError;

  @override
  void dispose() {
    _port.dispose();
    super.dispose();
  }

  Future<void> _update(AppSettings next) async {
    if (!next.hasAnyRole) {
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(
            const SnackBar(content: Text('Keep at least one role on.')));
      return;
    }
    await _daemon.updateSettings(next);
  }

  Future<void> _setExit(bool on) async {
    if (!on) return _update(_daemon.settings.copyWith(isExit: false));
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        icon: const Icon(Icons.warning_amber_rounded, color: AppTheme.danger),
        title: const Text('Run an exit node?'),
        content: const Text(
          'Other people’s internet traffic will leave from your IP address. Websites, and anyone who watches them, will see your IP as the source. '
          'Only do this on a connection where you accept that legal and abuse-complaint risk.',
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel')),
          FilledButton(
            style: FilledButton.styleFrom(
                backgroundColor: AppTheme.danger,
                foregroundColor: const Color(0xFF2B0B07)),
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Turn on exit node'),
          ),
        ],
      ),
    );
    if (ok == true) await _update(_daemon.settings.copyWith(isExit: true));
  }

  void _savePort() {
    final port = int.tryParse(_port.text.trim());
    if (port == null || !AppSettings.isValidPort(port)) {
      setState(() => _portError = 'Enter a port from 1024 to 65535');
      return;
    }
    setState(() => _portError = null);
    _update(_daemon.settings.copyWith(socksPort: port));
    FocusScope.of(context).unfocus();
  }

  Future<void> _showTerms() async {
    String text;
    try {
      text = await rootBundle.loadString(kTermsAssetKey);
    } catch (_) {
      text =
          'The terms file could not be loaded. See TERMS_AND_CONDITIONS.md in the ShadowLink repository.';
    }
    if (!mounted) return;
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Terms & Conditions'),
        content: SizedBox(
          width: 560,
          height: 420,
          child: SingleChildScrollView(
              child: SelectableText(text, style: AppTheme.mono)),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(ctx), child: const Text('Close'))
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable:
          Listenable.merge([_daemon.settingsNotifier, _daemon.statusNotifier]),
      builder: (context, _) {
        final s = _daemon.settings;
        final locked = _daemon.isRunning;
        final changeRole = locked ? null : (AppSettings n) => _update(n);

        return PageFrame(
          title: 'Settings',
          subtitle:
              'Choose what this device does on the network. Changes apply the next time you connect.',
          children: [
            if (locked) ...[
              const NoticeBanner(
                color: AppTheme.busy,
                icon: Icons.lock_clock_outlined,
                message:
                    'ShadowLink is running. Disconnect to change these settings.',
              ),
              const SizedBox(height: 16),
            ],
            SectionCard(
              title: 'Roles',
              child: Column(
                children: [
                  _RoleTile(
                    key: const Key('role-entry'),
                    title: 'Use ShadowLink for my traffic',
                    subtitle:
                        'Runs the local proxy and sends your connections through a relay and an exit node.',
                    value: s.isEntry,
                    onChanged:
                        changeRole == null || !DaemonService.supportsNodeRoles
                            ? null
                            : (v) => changeRole(s.copyWith(isEntry: v)),
                  ),
                  if (DaemonService.supportsNodeRoles) ...[
                    const Divider(height: 24),
                    _RoleTile(
                      key: const Key('role-relay'),
                      title: 'Relay for others',
                      subtitle:
                          'Forwards encrypted traffic between peers. You never see what it contains or where it goes.',
                      value: s.isRelay,
                      onChanged: changeRole == null
                          ? null
                          : (v) => changeRole(s.copyWith(isRelay: v)),
                    ),
                    const Divider(height: 24),
                    _RoleTile(
                      key: const Key('role-exit'),
                      title: 'Exit node',
                      subtitle:
                          'Sends other people’s traffic to the internet from your IP address.',
                      value: s.isExit,
                      danger: true,
                      onChanged: locked ? null : _setExit,
                    ),
                  ] else ...[
                    const SizedBox(height: 10),
                    const Text(
                      'Relay and exit roles need an always-on computer with a reachable address, so they are available in the desktop app.',
                      style: TextStyle(
                          fontSize: 12,
                          height: 1.45,
                          color: AppTheme.textFaint),
                    ),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 16),
            SectionCard(
              title: 'Local proxy',
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('Port on 127.0.0.1 for SOCKS5 and HTTP clients.',
                      style: AppTheme.bodyDim),
                  const SizedBox(height: 12),
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      SizedBox(
                        width: 160,
                        child: TextField(
                          key: const Key('port-field'),
                          controller: _port,
                          enabled: !locked,
                          keyboardType: TextInputType.number,
                          inputFormatters: [
                            FilteringTextInputFormatter.digitsOnly,
                            LengthLimitingTextInputFormatter(5),
                          ],
                          style: AppTheme.mono.copyWith(fontSize: 14),
                          decoration: InputDecoration(
                            prefixText: '127.0.0.1 : ',
                            prefixStyle: AppTheme.mono
                                .copyWith(color: AppTheme.textFaint),
                            errorText: _portError,
                          ),
                          onChanged: (_) => setState(() {}),
                          onSubmitted: (_) => _savePort(),
                        ),
                      ),
                      const SizedBox(width: 10),
                      OutlinedButton(
                        onPressed: locked || _port.text == '${s.socksPort}'
                            ? null
                            : _savePort,
                        child: const Text('Save'),
                      ),
                    ],
                  ),
                  if (DaemonService.supportsDeviceVpn) ...[
                    const Divider(height: 32),
                    _RoleTile(
                      key: const Key('device-vpn'),
                      title: 'Route all apps (VPN)',
                      subtitle:
                          'Sends every app through ShadowLink, with website names looked up by the exit node. Android asks for permission the first time. Other UDP traffic, such as video calls, is blocked while connected.',
                      value: s.deviceVpn,
                      onChanged: locked
                          ? null
                          : (v) => _update(s.copyWith(deviceVpn: v)),
                    ),
                  ],
                  if (DaemonService.supportsSystemProxy &&
                      !DaemonService.isMobile) ...[
                    const Divider(height: 32),
                    _RoleTile(
                      key: const Key('system-proxy'),
                      title: 'Set as system proxy while connected',
                      subtitle:
                          'Browsers and apps that follow the system setting are routed automatically. It is switched back off when you disconnect or quit.',
                      value: s.systemProxy,
                      onChanged: locked || !s.isEntry
                          ? null
                          : (v) => _update(s.copyWith(systemProxy: v)),
                    ),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 16),
            SectionCard(
              title: 'About',
              child: Column(
                children: [
                  const InfoRow(
                      label: 'Protocol', value: kProtocolId, mono: true),
                  const InfoRow(
                      label: 'Encryption',
                      value:
                          'X25519 key exchange, XChaCha20-Poly1305 per layer'),
                  const InfoRow(
                      label: 'Discovery',
                      value: 'libp2p Kademlia DHT, no central servers'),
                  const SizedBox(height: 6),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: TextButton.icon(
                      onPressed: _showTerms,
                      icon: const Icon(Icons.description_outlined, size: 17),
                      label: const Text('Terms & Conditions'),
                    ),
                  ),
                ],
              ),
            ),
          ],
        );
      },
    );
  }
}

class _RoleTile extends StatelessWidget {
  const _RoleTile({
    super.key,
    required this.title,
    required this.subtitle,
    required this.value,
    required this.onChanged,
    this.danger = false,
  });

  final String title;
  final String subtitle;
  final bool value;
  final ValueChanged<bool>? onChanged;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    return MergeSemantics(
      child: InkWell(
        borderRadius: BorderRadius.circular(10),
        onTap: onChanged == null ? null : () => onChanged!(!value),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                        color:
                            danger && value ? AppTheme.danger : AppTheme.text,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Text(subtitle, style: AppTheme.bodyDim),
                  ],
                ),
              ),
              const SizedBox(width: 16),
              Switch(value: value, onChanged: onChanged),
            ],
          ),
        ),
      ),
    );
  }
}
