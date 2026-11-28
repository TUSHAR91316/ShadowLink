import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../services/daemon_service.dart';
import '../theme/app_theme.dart';

/// The engine's log, for troubleshooting. Destinations are never logged.
class ActivityView extends StatefulWidget {
  const ActivityView({super.key});

  @override
  State<ActivityView> createState() => _ActivityViewState();
}

class _ActivityViewState extends State<ActivityView> {
  final _scroll = ScrollController();
  bool _follow = true;

  @override
  void initState() {
    super.initState();
    DaemonService().logNotifier.addListener(_onLog);
    _scroll.addListener(() {
      if (!_scroll.hasClients) return;
      final atEnd =
          _scroll.position.pixels >= _scroll.position.maxScrollExtent - 24;
      if (atEnd != _follow) setState(() => _follow = atEnd);
    });
  }

  @override
  void dispose() {
    DaemonService().logNotifier.removeListener(_onLog);
    _scroll.dispose();
    super.dispose();
  }

  void _onLog() {
    if (!_follow) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_scroll.hasClients) _scroll.jumpTo(_scroll.position.maxScrollExtent);
    });
  }

  @override
  Widget build(BuildContext context) {
    final daemon = DaemonService();
    return ValueListenableBuilder<String>(
      valueListenable: daemon.logNotifier,
      builder: (context, log, _) {
        final lines =
            log.isEmpty ? const <String>[] : log.trimRight().split('\n');
        return LayoutBuilder(builder: (context, c) {
          final wide = c.maxWidth >= 720;
          return Padding(
            padding: EdgeInsets.symmetric(
                horizontal: wide ? 32 : 16, vertical: wide ? 28 : 16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    const Expanded(
                        child: Text('Activity', style: AppTheme.display)),
                    OutlinedButton.icon(
                      onPressed: lines.isEmpty
                          ? null
                          : () async {
                              await Clipboard.setData(ClipboardData(text: log));
                              if (!context.mounted) return;
                              ScaffoldMessenger.of(context)
                                ..hideCurrentSnackBar()
                                ..showSnackBar(const SnackBar(
                                    content: Text('Log copied')));
                            },
                      icon: const Icon(Icons.copy_rounded, size: 16),
                      label: const Text('Copy'),
                    ),
                    const SizedBox(width: 8),
                    OutlinedButton.icon(
                      onPressed: lines.isEmpty ? null : daemon.clearLog,
                      icon: const Icon(Icons.delete_sweep_outlined, size: 16),
                      label: const Text('Clear'),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                const Text(
                  'The engine log, kept only in memory. ShadowLink never logs the sites you visit.',
                  style: AppTheme.bodyDim,
                ),
                const SizedBox(height: 18),
                Expanded(
                  child: Container(
                    width: double.infinity,
                    decoration: BoxDecoration(
                      color: AppTheme.surface,
                      borderRadius: BorderRadius.circular(AppTheme.radius),
                      border: Border.all(color: AppTheme.line),
                    ),
                    child: lines.isEmpty
                        ? const Center(
                            child: Padding(
                              padding: EdgeInsets.all(24),
                              child: Text(
                                'Nothing yet. Engine messages appear here when you connect.',
                                textAlign: TextAlign.center,
                                style: AppTheme.bodyDim,
                              ),
                            ),
                          )
                        : Scrollbar(
                            controller: _scroll,
                            child: SelectionArea(
                              child: ListView.builder(
                                controller: _scroll,
                                padding: const EdgeInsets.all(14),
                                itemCount: lines.length,
                                itemBuilder: (context, i) => _LogLine(lines[i]),
                              ),
                            ),
                          ),
                  ),
                ),
              ],
            ),
          );
        });
      },
    );
  }
}

class _LogLine extends StatelessWidget {
  const _LogLine(this.line);
  final String line;

  @override
  Widget build(BuildContext context) {
    final match = RegExp(r'^(\d{4}/\d{2}/\d{2} )?(\d{2}:\d{2}:\d{2}) (.*)$')
        .firstMatch(line);
    final time = match?.group(2);
    final msg = match?.group(3) ?? line;
    final l = msg.toLowerCase();
    final color =
        l.contains('fail') || l.contains('error') || l.contains('fatal')
            ? AppTheme.danger
            : l.contains('warning')
                ? AppTheme.busy
                : l.contains('established') ||
                        l.contains('listening') ||
                        l.contains('ready')
                    ? AppTheme.ok
                    : AppTheme.text;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 1.5),
      child: Text.rich(
        TextSpan(children: [
          if (time != null)
            TextSpan(
                text: '$time  ',
                style: AppTheme.mono.copyWith(color: AppTheme.textFaint)),
          TextSpan(text: msg, style: AppTheme.mono.copyWith(color: color)),
        ]),
      ),
    );
  }
}
