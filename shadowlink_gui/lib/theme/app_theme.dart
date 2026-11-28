import 'package:flutter/material.dart';

/// ShadowLink design tokens.
///
/// Concept: layers. Onion routing wraps traffic in one encryption layer per
/// hop, so the brand accent (lilac) marks layers and hops, while semantic
/// colours (green / amber / coral) are reserved strictly for connection state.
/// The app commits to a single dark look; every colour is defined here.
class AppTheme {
  // ─── Neutrals (cool, faintly violet-biased ink) ─────────────────────────────
  static const Color ink = Color(0xFF0B0E14); // window background
  static const Color surface = Color(0xFF11151D); // panels, rails
  static const Color raised = Color(0xFF171C26); // cards
  static const Color raisedHigh = Color(0xFF1F2531); // inputs, chips, hover
  static const Color line = Color(0xFF262D3A); // hairlines and borders
  static const Color text = Color(0xFFE7EAF1);
  static const Color textDim = Color(0xFF9AA2B2);
  static const Color textFaint = Color(0xFF636B7B);

  // ─── Brand accent: encryption layers and hops ───────────────────────────────
  static const Color layer = Color(0xFFB4A2FF); // lilac
  static const Color layerDeep = Color(0xFF7B68E0);
  static const Color onLayer = Color(0xFF17112E);

  // ─── Semantic state ─────────────────────────────────────────────────────────
  static const Color ok = Color(0xFF5FD9A0); // protected / serving
  static const Color busy = Color(0xFFF2B84B); // joining the network
  static const Color danger = Color(0xFFFF7A6B); // error, exit-node risk
  static const Color onOk = Color(0xFF062A1C);

  // ─── Type ───────────────────────────────────────────────────────────────────
  static const List<String> monoFallback = [
    'Cascadia Mono',
    'Consolas',
    'SF Mono',
    'Menlo',
    'DejaVu Sans Mono',
    'monospace',
  ];

  static const TextStyle display = TextStyle(
    fontSize: 28,
    height: 1.15,
    fontWeight: FontWeight.w600,
    letterSpacing: -0.6,
    color: text,
  );
  static const TextStyle title = TextStyle(
    fontSize: 17,
    height: 1.3,
    fontWeight: FontWeight.w600,
    letterSpacing: -0.2,
    color: text,
  );
  static const TextStyle body = TextStyle(
    fontSize: 14,
    height: 1.5,
    color: text,
  );
  static const TextStyle bodyDim = TextStyle(
    fontSize: 13,
    height: 1.5,
    color: textDim,
  );
  static const TextStyle label = TextStyle(
    fontSize: 11,
    height: 1.3,
    fontWeight: FontWeight.w600,
    letterSpacing: 0.9,
    color: textFaint,
  );
  static const TextStyle mono = TextStyle(
    fontFamily: 'monospace',
    fontFamilyFallback: monoFallback,
    fontSize: 12.5,
    height: 1.5,
    color: text,
  );
  static const TextStyle metric = TextStyle(
    fontSize: 22,
    height: 1.1,
    fontWeight: FontWeight.w600,
    letterSpacing: -0.4,
    color: text,
    fontFeatures: [FontFeature.tabularFigures()],
  );

  // ─── Shapes ─────────────────────────────────────────────────────────────────
  static const double radius = 14;

  /// A card: the one surface that sets content apart from the background.
  static BoxDecoration card({Color? border}) => BoxDecoration(
        color: raised,
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(color: border ?? line),
      );

  // ─── ThemeData ──────────────────────────────────────────────────────────────
  static ThemeData get darkTheme {
    const scheme = ColorScheme.dark(
      primary: layer,
      onPrimary: onLayer,
      secondary: ok,
      onSecondary: onOk,
      surface: surface,
      onSurface: text,
      surfaceContainerHighest: raisedHigh,
      outline: line,
      outlineVariant: line,
      error: danger,
      onError: Color(0xFF2B0B07),
    );

    return ThemeData(
      useMaterial3: true,
      brightness: Brightness.dark,
      colorScheme: scheme,
      scaffoldBackgroundColor: ink,
      canvasColor: ink,
      splashFactory: InkSparkle.splashFactory,
      textTheme: const TextTheme(
        headlineSmall: display,
        titleMedium: title,
        bodyMedium: body,
        bodySmall: bodyDim,
        labelSmall: label,
      ),
      dividerTheme: const DividerThemeData(color: line, thickness: 1, space: 1),
      iconTheme: const IconThemeData(color: textDim, size: 20),
      tooltipTheme: TooltipThemeData(
        decoration: BoxDecoration(
          color: raisedHigh,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: line),
        ),
        textStyle: const TextStyle(color: text, fontSize: 12),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: raisedHigh,
        contentTextStyle: const TextStyle(color: text, fontSize: 13),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          backgroundColor: layer,
          foregroundColor: onLayer,
          minimumSize: const Size(0, 44),
          padding: const EdgeInsets.symmetric(horizontal: 20),
          shape:
              RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
          textStyle: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: text,
          minimumSize: const Size(0, 40),
          side: const BorderSide(color: line),
          shape:
              RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
          textStyle: const TextStyle(fontWeight: FontWeight.w500, fontSize: 13),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: layer,
          textStyle: const TextStyle(fontWeight: FontWeight.w600, fontSize: 13),
        ),
      ),
      switchTheme: SwitchThemeData(
        thumbColor: WidgetStateProperty.resolveWith((states) {
          if (states.contains(WidgetState.disabled)) return textFaint;
          if (states.contains(WidgetState.selected)) return onLayer;
          return textDim;
        }),
        trackColor: WidgetStateProperty.resolveWith((states) {
          if (states.contains(WidgetState.selected)) {
            return states.contains(WidgetState.disabled)
                ? layer.withValues(alpha: 0.35)
                : layer;
          }
          return raisedHigh;
        }),
        trackOutlineColor: WidgetStateProperty.resolveWith((states) {
          if (states.contains(WidgetState.selected)) return Colors.transparent;
          return line;
        }),
      ),
      checkboxTheme: CheckboxThemeData(
        fillColor: WidgetStateProperty.resolveWith((states) =>
            states.contains(WidgetState.selected) ? layer : Colors.transparent),
        checkColor: const WidgetStatePropertyAll(onLayer),
        side: const BorderSide(color: textFaint, width: 1.5),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(4)),
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: raisedHigh,
        isDense: true,
        contentPadding:
            const EdgeInsets.symmetric(horizontal: 12, vertical: 12),
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: const BorderSide(color: line),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: const BorderSide(color: line),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: const BorderSide(color: layer, width: 1.5),
        ),
        errorBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: const BorderSide(color: danger),
        ),
        hintStyle: const TextStyle(color: textFaint),
      ),
      navigationRailTheme: const NavigationRailThemeData(
        backgroundColor: surface,
        indicatorColor: raisedHigh,
        selectedIconTheme: IconThemeData(color: layer),
        unselectedIconTheme: IconThemeData(color: textDim),
        selectedLabelTextStyle:
            TextStyle(color: text, fontSize: 12, fontWeight: FontWeight.w600),
        unselectedLabelTextStyle: TextStyle(color: textDim, fontSize: 12),
      ),
      navigationBarTheme: NavigationBarThemeData(
        backgroundColor: surface,
        indicatorColor: raisedHigh,
        height: 64,
        iconTheme: WidgetStateProperty.resolveWith((states) => IconThemeData(
            color: states.contains(WidgetState.selected) ? layer : textDim)),
        labelTextStyle: WidgetStateProperty.resolveWith((states) => TextStyle(
              fontSize: 12,
              fontWeight: states.contains(WidgetState.selected)
                  ? FontWeight.w600
                  : FontWeight.w500,
              color: states.contains(WidgetState.selected) ? text : textDim,
            )),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: raised,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(18),
          side: const BorderSide(color: line),
        ),
        titleTextStyle: title,
        contentTextStyle: bodyDim,
      ),
    );
  }
}
