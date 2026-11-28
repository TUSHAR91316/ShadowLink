import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme/app_theme.dart';

/// ShadowLink brand mark: a rounded-hexagon frame enclosing two concentric
/// lilac onion-encryption layers and a mint-green core node.
class ShadowLinkLogo extends StatelessWidget {
  const ShadowLinkLogo({super.key, this.size = 32});

  final double size;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: size,
      height: size,
      child: CustomPaint(painter: _ShadowLinkLogoPainter()),
    );
  }
}

class _ShadowLinkLogoPainter extends CustomPainter {
  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final h = size.height;
    final cx = w / 2;
    final cy = h / 2;
    final r = math.min(w, h) * 0.46;

    // Rounded-hexagon outer shield
    final hex = Path();
    for (var i = 0; i < 6; i++) {
      final angle = (math.pi / 3) * i - math.pi / 2;
      final px = cx + r * math.cos(angle);
      final py = cy + r * math.sin(angle);
      if (i == 0) {
        hex.moveTo(px, py);
      } else {
        hex.lineTo(px, py);
      }
    }
    hex.close();

    canvas.drawPath(
      hex,
      Paint()..color = AppTheme.raised,
    );
    canvas.drawPath(
      hex,
      Paint()
        ..color = AppTheme.layerDeep
        ..style = PaintingStyle.stroke
        ..strokeWidth = math.max(1.4, w * 0.055)
        ..strokeJoin = StrokeJoin.round,
    );

    // Middle onion encryption layer
    canvas.drawCircle(
      Offset(cx, cy),
      r * 0.62,
      Paint()
        ..color = AppTheme.layer.withValues(alpha: 0.20)
        ..style = PaintingStyle.fill,
    );
    canvas.drawCircle(
      Offset(cx, cy),
      r * 0.62,
      Paint()
        ..color = AppTheme.layer
        ..style = PaintingStyle.stroke
        ..strokeWidth = math.max(1.2, w * 0.048),
    );

    // Inner hop ring
    canvas.drawCircle(
      Offset(cx, cy),
      r * 0.36,
      Paint()
        ..color = AppTheme.layer.withValues(alpha: 0.55)
        ..style = PaintingStyle.stroke
        ..strokeWidth = math.max(1.0, w * 0.036),
    );

    // Core node
    canvas.drawCircle(
      Offset(cx, cy),
      r * 0.17,
      Paint()..color = AppTheme.ok,
    );
  }

  @override
  bool shouldRepaint(covariant CustomPainter oldDelegate) => false;
}
