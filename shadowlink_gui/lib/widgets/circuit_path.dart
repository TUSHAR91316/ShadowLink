import 'package:flutter/material.dart';

import '../theme/app_theme.dart';

class _Hop {
  const _Hop(this.icon, this.name, this.knows);
  final IconData icon;
  final String name;
  final String knows;
}

const _hops = [
  _Hop(Icons.laptop_rounded, 'This device', 'Adds both layers'),
  _Hop(Icons.swap_horiz_rounded, 'Relay', 'Sees your IP, not the site'),
  _Hop(Icons.logout_rounded, 'Exit', 'Sees the site, not your IP'),
  _Hop(Icons.public_rounded, 'Website', 'Sees only the exit'),
];

const _hopsWithoutRelay = [
  _Hop(Icons.laptop_rounded, 'This device', 'Adds one layer'),
  _Hop(Icons.logout_rounded, 'Exit', 'Sees your IP and the site'),
  _Hop(Icons.public_rounded, 'Website', 'Sees only the exit'),
];

/// The route a connection takes, and what each hop is able to learn.
///
/// Two bars under the hops show the encryption layers: the relay layer is
/// removed at the relay, the exit layer at the exit. This mirrors the
/// protocol, where the destination travels only under the exit key.
class CircuitPath extends StatelessWidget {
  const CircuitPath({super.key, required this.active, this.noRelay = false});

  /// Whether the local proxy is up and circuits are being built on demand.
  final bool active;

  /// No relay is online, so circuits go straight to the exit.
  final bool noRelay;

  List<_Hop> get _route => noRelay ? _hopsWithoutRelay : _hops;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(builder: (context, c) {
      return c.maxWidth >= 520 ? _horizontal(c.maxWidth) : _vertical();
    });
  }

  Color _hopColor(int i) {
    if (!active) return AppTheme.textFaint;
    return i == 0
        ? AppTheme.ok
        : (i == _route.length - 1 ? AppTheme.textDim : AppTheme.layer);
  }

  Widget _node(int i) {
    final c = _hopColor(i);
    return Container(
      width: 38,
      height: 38,
      decoration: BoxDecoration(
        color: AppTheme.raisedHigh,
        shape: BoxShape.circle,
        border: Border.all(color: c.withValues(alpha: 0.7), width: 1.4),
      ),
      child: Icon(_route[i].icon, size: 18, color: c),
    );
  }

  Widget _horizontal(double width) {
    final slot = width / _route.length;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          height: 38,
          child: Stack(
            children: [
              Positioned(
                left: slot / 2,
                right: slot / 2,
                top: 18.5,
                child: Container(
                  height: 1.4,
                  color: active
                      ? AppTheme.layer.withValues(alpha: 0.5)
                      : AppTheme.line,
                ),
              ),
              Row(
                children: [
                  for (var i = 0; i < _route.length; i++)
                    SizedBox(width: slot, child: Center(child: _node(i))),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            for (final h in _route)
              SizedBox(
                width: slot,
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 4),
                  child: Column(
                    children: [
                      Text(h.name,
                          textAlign: TextAlign.center,
                          style: const TextStyle(
                              fontSize: 13,
                              fontWeight: FontWeight.w600,
                              color: AppTheme.text)),
                      const SizedBox(height: 2),
                      Text(h.knows,
                          textAlign: TextAlign.center,
                          style: const TextStyle(
                              fontSize: 11.5,
                              height: 1.35,
                              color: AppTheme.textDim)),
                    ],
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 14),
        if (!noRelay) ...[
          _layerBar('Relay layer', slot / 2, slot * 1.5, AppTheme.layer),
          const SizedBox(height: 6),
        ],
        _layerBar('Exit layer', slot / 2, slot * (_route.length - 1.5),
            AppTheme.layerDeep),
      ],
    );
  }

  Widget _layerBar(String label, double from, double to, Color color) {
    return Padding(
      padding: EdgeInsets.only(left: from),
      child: SizedBox(
        width: to - from,
        height: 20,
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: (active ? color : AppTheme.line).withValues(alpha: 0.18),
            borderRadius: BorderRadius.circular(6),
            border: Border.all(
                color: (active ? color : AppTheme.line).withValues(alpha: 0.5)),
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 8),
            child: Align(
              alignment: Alignment.centerLeft,
              child: Text(label,
                  style: TextStyle(
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                      color: active ? color : AppTheme.textFaint)),
            ),
          ),
        ),
      ),
    );
  }

  Widget _vertical() {
    return Column(
      children: [
        for (var i = 0; i < _route.length; i++)
          IntrinsicHeight(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Column(
                  children: [
                    _node(i),
                    if (i < _route.length - 1)
                      Expanded(
                        child: Container(
                          width: 1.4,
                          constraints: const BoxConstraints(minHeight: 14),
                          color: active
                              ? AppTheme.layer.withValues(alpha: 0.5)
                              : AppTheme.line,
                        ),
                      ),
                  ],
                ),
                const SizedBox(width: 14),
                Expanded(
                  child: Padding(
                    padding: EdgeInsets.only(
                        top: 2, bottom: i < _route.length - 1 ? 14 : 0),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(_route[i].name,
                            style: const TextStyle(
                                fontSize: 14,
                                fontWeight: FontWeight.w600,
                                color: AppTheme.text)),
                        Text(_route[i].knows, style: AppTheme.bodyDim),
                      ],
                    ),
                  ),
                ),
                SizedBox(
                  width: 92,
                  child: Align(
                    alignment: Alignment.topRight,
                    child: _layerTag(i),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }

  /// On narrow screens each hop states how many layers its traffic still has.
  Widget _layerTag(int i) {
    final layers = _route.length - 2 - i;
    final text = switch (layers) {
      2 => '2 layers',
      1 => '1 layer',
      0 => 'Plain',
      _ => '',
    };
    if (text.isEmpty) return const SizedBox.shrink();
    final color = active
        ? (layers == 0 ? AppTheme.textDim : AppTheme.layer)
        : AppTheme.textFaint;
    return Container(
      margin: const EdgeInsets.only(top: 8),
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(6),
        border: Border.all(color: color.withValues(alpha: 0.45)),
      ),
      child: Text(text,
          style: TextStyle(
              fontSize: 11, fontWeight: FontWeight.w600, color: color)),
    );
  }
}
