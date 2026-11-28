import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../services/daemon_service.dart';
import '../theme/app_theme.dart';

/// The main connect control, drawn as an onion: the core is this device and
/// each ring is one encryption layer of a circuit (relay key, exit key).
///
/// Off: rings are hairlines. Joining: arcs sweep around the layers.
/// Connected: layers fill in. Error: the outer ring turns coral.
class OnionButton extends StatefulWidget {
  const OnionButton({
    super.key,
    required this.status,
    required this.onPressed,
    this.size = 220,
    this.connectedLabel = 'Disconnect',
  });

  final DaemonStatus status;
  final VoidCallback? onPressed;
  final double size;
  final String connectedLabel;

  @override
  State<OnionButton> createState() => _OnionButtonState();
}

class _OnionButtonState extends State<OnionButton>
    with SingleTickerProviderStateMixin {
  late final AnimationController _spin = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 2400),
  );
  bool _hover = false;
  bool _focused = false;

  @override
  void initState() {
    super.initState();
    _syncAnimation();
  }

  @override
  void didUpdateWidget(OnionButton oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.status != widget.status) _syncAnimation();
  }

  void _syncAnimation() {
    final reduce = WidgetsBinding
        .instance.platformDispatcher.accessibilityFeatures.disableAnimations;
    final animate = !reduce &&
        (widget.status == DaemonStatus.connecting ||
            widget.status == DaemonStatus.connected);
    if (animate) {
      if (!_spin.isAnimating) _spin.repeat();
    } else {
      _spin.stop();
    }
  }

  @override
  void dispose() {
    _spin.dispose();
    super.dispose();
  }

  String get _label => switch (widget.status) {
        DaemonStatus.connected => widget.connectedLabel,
        DaemonStatus.connecting => 'Cancel',
        DaemonStatus.error => 'Try again',
        DaemonStatus.disconnected => 'Connect',
      };

  IconData get _icon => switch (widget.status) {
        DaemonStatus.connected => Icons.lock_rounded,
        DaemonStatus.connecting => Icons.close_rounded,
        DaemonStatus.error => Icons.refresh_rounded,
        DaemonStatus.disconnected => Icons.power_settings_new_rounded,
      };

  Color get _stateColor => switch (widget.status) {
        DaemonStatus.connected => AppTheme.ok,
        DaemonStatus.connecting => AppTheme.busy,
        DaemonStatus.error => AppTheme.danger,
        DaemonStatus.disconnected => AppTheme.textDim,
      };

  @override
  Widget build(BuildContext context) {
    final size = widget.size;
    final core = size * 0.46;
    final active = _hover || _focused;

    return Semantics(
      button: true,
      label: _label,
      child: FocusableActionDetector(
        onShowHoverHighlight: (v) => setState(() => _hover = v),
        onShowFocusHighlight: (v) => setState(() => _focused = v),
        mouseCursor: widget.onPressed == null
            ? SystemMouseCursors.basic
            : SystemMouseCursors.click,
        actions: {
          ActivateIntent: CallbackAction<ActivateIntent>(
            onInvoke: (_) => widget.onPressed?.call(),
          ),
        },
        child: GestureDetector(
          onTap: widget.onPressed,
          child: SizedBox(
            width: size,
            height: size,
            child: Stack(
              alignment: Alignment.center,
              children: [
                AnimatedBuilder(
                  animation: _spin,
                  builder: (context, _) => CustomPaint(
                    size: Size.square(size),
                    painter: _OnionPainter(
                      status: widget.status,
                      progress: _spin.value,
                      highlight: active,
                    ),
                  ),
                ),
                AnimatedContainer(
                  duration: const Duration(milliseconds: 220),
                  width: core,
                  height: core,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: widget.status == DaemonStatus.connected
                        ? AppTheme.ok
                        : active
                            ? AppTheme.raisedHigh
                            : AppTheme.raised,
                    border: Border.all(
                      color: _focused
                          ? AppTheme.layer
                          : _stateColor.withValues(alpha: 0.6),
                      width: _focused ? 2 : 1.2,
                    ),
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        _icon,
                        size: core * 0.3,
                        color: widget.status == DaemonStatus.connected
                            ? AppTheme.onOk
                            : _stateColor,
                      ),
                      const SizedBox(height: 4),
                      Text(
                        _label,
                        style: TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                          color: widget.status == DaemonStatus.connected
                              ? AppTheme.onOk
                              : AppTheme.text,
                        ),
                      ),
                    ],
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

class _OnionPainter extends CustomPainter {
  _OnionPainter({
    required this.status,
    required this.progress,
    required this.highlight,
  });

  final DaemonStatus status;
  final double progress;
  final bool highlight;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final maxR = size.shortestSide / 2;
    // Two encryption layers (relay key, exit key) plus a faint outer orbit.
    final radii = [maxR * 0.62, maxR * 0.80, maxR * 0.97];

    for (var i = 0; i < radii.length; i++) {
      final r = radii[i];
      final isOrbit = i == radii.length - 1;
      final base = Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = isOrbit ? 1 : 1.4
        ..color = AppTheme.line.withValues(alpha: highlight ? 1 : 0.8);
      canvas.drawCircle(center, r, base);

      switch (status) {
        case DaemonStatus.connected:
          if (isOrbit) {
            // A slow marker travelling the orbit: traffic leaving the exit.
            final a = progress * 2 * math.pi - math.pi / 2;
            final dot = center + Offset(math.cos(a) * r, math.sin(a) * r);
            canvas.drawCircle(dot, 3, Paint()..color = AppTheme.ok);
          } else {
            final fill = Paint()
              ..style = PaintingStyle.stroke
              ..strokeWidth = 7
              ..color = AppTheme.layer.withValues(alpha: i == 0 ? 0.55 : 0.32);
            canvas.drawCircle(center, r, fill);
          }
        case DaemonStatus.connecting:
          if (!isOrbit) {
            final sweep = Paint()
              ..style = PaintingStyle.stroke
              ..strokeWidth = 4
              ..strokeCap = StrokeCap.round
              ..color = (i == 0 ? AppTheme.busy : AppTheme.layer)
                  .withValues(alpha: 0.85);
            final start = (i.isEven ? 1 : -1) * progress * 2 * math.pi;
            canvas.drawArc(Rect.fromCircle(center: center, radius: r), start,
                math.pi * 0.55, false, sweep);
          }
        case DaemonStatus.error:
          if (i == 1) {
            canvas.drawCircle(
              center,
              r,
              Paint()
                ..style = PaintingStyle.stroke
                ..strokeWidth = 2
                ..color = AppTheme.danger.withValues(alpha: 0.7),
            );
          }
        case DaemonStatus.disconnected:
          break;
      }
    }
  }

  @override
  bool shouldRepaint(covariant _OnionPainter old) =>
      old.status != status ||
      old.progress != progress ||
      old.highlight != highlight;
}
