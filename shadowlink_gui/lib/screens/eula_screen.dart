import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../config/app_config.dart';
import '../services/daemon_service.dart';
import '../theme/app_theme.dart';
import '../widgets/shadowlink_logo.dart';
import 'dashboard_screen.dart';

/// First-run agreement. Skipped automatically once accepted.
class EulaScreen extends StatefulWidget {
  const EulaScreen({super.key});

  @override
  State<EulaScreen> createState() => _EulaScreenState();
}

class _EulaScreenState extends State<EulaScreen> {
  bool _accepted = false;
  String _terms = 'Loading terms…';
  final _scroll = ScrollController();

  static const _fallbackTerms =
      'ShadowLink is open-source, peer-to-peer software provided as-is, without warranty. '
      'The developers run no servers and cannot see or control network traffic. '
      'You are responsible for how you use it and for any node role you choose, '
      'especially running an exit node, which sends other people’s traffic from your IP address. '
      'See TERMS_AND_CONDITIONS.md for the full terms.';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _loadTerms();
      _skipIfAccepted();
    });
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  Future<void> _loadTerms() async {
    String text;
    try {
      text = await rootBundle.loadString(kTermsAssetKey);
    } catch (_) {
      text = _fallbackTerms;
    }
    if (mounted) setState(() => _terms = text);
  }

  Future<void> _skipIfAccepted() async {
    try {
      final path = await DaemonService.eulaFilePath();
      if (await File(path).exists() && mounted) _openApp();
    } catch (_) {
      // No storage available (for example in tests): show the agreement.
    }
  }

  Future<void> _accept() async {
    try {
      await File(await DaemonService.eulaFilePath()).writeAsString('accepted');
    } catch (_) {
      // Best-effort: the user accepted, so continue; they will be asked again next launch.
    }
    if (mounted) _openApp();
  }

  void _openApp() {
    Navigator.of(context).pushReplacement(
      PageRouteBuilder(
        pageBuilder: (_, __, ___) => const DashboardScreen(),
        transitionsBuilder: (_, a, __, child) =>
            FadeTransition(opacity: a, child: child),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: LayoutBuilder(builder: (context, c) {
              // Tall windows give the terms all spare height; short ones scroll
              // the whole page with a fixed-height terms box.
              final tall = c.maxHeight >= 720;
              Widget terms(Widget box) => tall
                  ? Expanded(child: box)
                  : SizedBox(height: 220, child: box);
              final children = <Widget>[
                const Row(
                  children: [
                    ShadowLinkLogo(size: 38),
                    SizedBox(width: 12),
                    Expanded(
                      child: Text('Welcome to ShadowLink',
                          style: AppTheme.display),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                const Text(
                  'A peer-to-peer network that sends your traffic through a relay and an exit node, each wrapped in its own layer of encryption.',
                  style: AppTheme.bodyDim,
                ),
                const SizedBox(height: 22),
                const _Point(
                  icon: Icons.dns_outlined,
                  title: 'No company in the middle',
                  text:
                      'There are no ShadowLink servers. Volunteers run the relays and exits, and nobody can see your traffic on the developers’ behalf.',
                ),
                const _Point(
                  icon: Icons.gavel_outlined,
                  title: 'You are responsible for your use',
                  text:
                      'Follow the laws where you live. The software comes with no warranty.',
                ),
                const _Point(
                  icon: Icons.warning_amber_rounded,
                  title: 'Exit nodes carry real risk',
                  text:
                      'If you choose to run one, other people’s traffic leaves from your IP address.',
                  color: AppTheme.danger,
                ),
                const SizedBox(height: 8),
                const Text('FULL TERMS', style: AppTheme.label),
                const SizedBox(height: 8),
                terms(
                  Container(
                    width: double.infinity,
                    decoration: BoxDecoration(
                      color: AppTheme.surface,
                      borderRadius: BorderRadius.circular(AppTheme.radius),
                      border: Border.all(color: AppTheme.line),
                    ),
                    child: Scrollbar(
                      controller: _scroll,
                      thumbVisibility: true,
                      child: SingleChildScrollView(
                        controller: _scroll,
                        padding: const EdgeInsets.all(16),
                        child: SelectableText(
                          _terms,
                          style: AppTheme.mono
                              .copyWith(color: AppTheme.textDim, fontSize: 12),
                        ),
                      ),
                    ),
                  ),
                ),
                const SizedBox(height: 14),
                MergeSemantics(
                  child: InkWell(
                    borderRadius: BorderRadius.circular(8),
                    onTap: () => setState(() => _accepted = !_accepted),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(vertical: 6),
                      child: Row(
                        children: [
                          Checkbox(
                            value: _accepted,
                            onChanged: (v) =>
                                setState(() => _accepted = v ?? false),
                          ),
                          const SizedBox(width: 4),
                          const Expanded(
                            child: Text(
                              'I have read and agree to the Terms & Conditions',
                              style: AppTheme.body,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                const SizedBox(height: 10),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed: _accepted ? _accept : null,
                    style: FilledButton.styleFrom(
                      minimumSize: const Size.fromHeight(48),
                      disabledBackgroundColor: AppTheme.raisedHigh,
                      disabledForegroundColor: AppTheme.textFaint,
                    ),
                    child: const Text('Agree and continue'),
                  ),
                ),
              ];
              const pad = EdgeInsets.symmetric(horizontal: 20, vertical: 24);
              return tall
                  ? Padding(
                      padding: pad,
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: children,
                      ),
                    )
                  : ListView(padding: pad, children: children);
            }),
          ),
        ),
      ),
    );
  }
}

class _Point extends StatelessWidget {
  const _Point({
    required this.icon,
    required this.title,
    required this.text,
    this.color = AppTheme.layer,
  });

  final IconData icon;
  final String title;
  final String text;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 20, color: color),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title,
                    style: const TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                        color: AppTheme.text)),
                const SizedBox(height: 2),
                Text(text, style: AppTheme.bodyDim),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
