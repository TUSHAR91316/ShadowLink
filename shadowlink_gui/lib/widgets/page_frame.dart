import 'package:flutter/material.dart';

import '../theme/app_theme.dart';

/// Shared page layout: heading, intro line and a readable maximum width.
class PageFrame extends StatelessWidget {
  const PageFrame({
    super.key,
    required this.title,
    required this.subtitle,
    required this.children,
    this.actions = const [],
  });

  final String title;
  final String subtitle;
  final List<Widget> children;
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(builder: (context, c) {
      final wide = c.maxWidth >= 720;
      return Align(
        alignment: Alignment.topLeft,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 820),
          child: ListView(
            padding: EdgeInsets.symmetric(
                horizontal: wide ? 32 : 16, vertical: wide ? 28 : 16),
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(child: Text(title, style: AppTheme.display)),
                  ...actions,
                ],
              ),
              const SizedBox(height: 6),
              Text(subtitle, style: AppTheme.bodyDim),
              const SizedBox(height: 22),
              ...children,
            ],
          ),
        ),
      );
    });
  }
}
