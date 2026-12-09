import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

/// Colour tokens from docs/zh-CN/12-ui-component-design.md. Every widget reads
/// these, never a hard-coded colour, so the light / dark pair stays in one
/// place.
///
/// The page group follows the theme; the stage group is identical in both
/// modes because photo areas keep a dark scrim and light ink.
@immutable
class MeowTokens extends ThemeExtension<MeowTokens> {
  const MeowTokens({
    required this.bg,
    required this.card,
    required this.text,
    required this.muted,
    required this.border,
    required this.headerBg,
    required this.headerText,
    required this.headerMuted,
    required this.chip,
    required this.chipHover,
    required this.overview,
    required this.star,
    required this.placeholder,
    required this.ok,
    required this.warn,
    required this.err,
    required this.accentInk,
    required this.accentText,
    required this.focus,
    required this.onPlaceholder,
    required this.stageScrim,
    required this.stageInk,
    required this.stageInk2,
    required this.stageChip,
    required this.stageRule,
  });

  final Color bg; // --color-paper
  final Color card; // --color-paper-2
  final Color text; // --color-ink
  final Color muted; // --color-muted
  final Color border; // --color-rule
  final Color headerBg;
  final Color headerText;
  final Color headerMuted;
  final Color chip; // --color-paper-3
  final Color chipHover;
  final Color overview;
  final Color star;
  final Color placeholder;
  final Color ok;
  final Color warn;
  final Color err;
  final Color accentInk;
  final Color accentText;
  final Color focus;
  final Color onPlaceholder;
  final Color stageScrim;
  final Color stageInk;
  final Color stageInk2;
  final Color stageChip;
  final Color stageRule;

  /// Brand accent, shared by both brightnesses.
  static const accent = Color(0xFFF2545B);
  static const accent2 = Color(0xFFFF8A3D);

  static const brandGradient = LinearGradient(
    colors: [accent, accent2],
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
  );

  // Type scale from the component design (12 / 13 / 15 / 17 / 20 / 28 / 40).
  static const textXs = 12.0;
  static const textSm = 13.0;
  static const textBase = 15.0;
  static const textMd = 17.0;
  static const textLg = 20.0;
  static const textXl = 28.0;
  static const text2xl = 40.0;

  // Spacing (4 / 8 / 12 / 16 / 24 / 32 / 48 / 64).
  static const space2xs = 4.0;
  static const spaceXs = 8.0;
  static const spaceSm = 12.0;
  static const spaceMd = 16.0;
  static const spaceLg = 24.0;
  static const spaceXl = 32.0;
  static const space2xl = 48.0;
  static const space3xl = 64.0;

  static const radiusSm = 6.0;
  static const radiusMd = 10.0;
  static const radiusLg = 14.0;

  static const controlH = 36.0;
  static const barH = 56.0;
  static const nowBarH = 72.0;

  static const durMicro = Duration(milliseconds: 120);
  static const durShort = Duration(milliseconds: 220);
  static const easeOut = Cubic(0.16, 1, 0.3, 1);

  static const light = MeowTokens(
    bg: Color(0xFFF8F9FA),
    card: Color(0xFFF0F1F3),
    text: Color(0xFF24282E),
    muted: Color(0xFF6E7681),
    border: Color(0xFFD8DBE0),
    headerBg: Color(0xFFF0F1F3),
    headerText: Color(0xFF24282E),
    headerMuted: Color(0x996E7681),
    chip: Color(0xFFE7E9EC),
    chipHover: Color(0xFFF0F1F3),
    overview: Color(0xFF4E555E),
    star: Color(0xFFC9363E),
    placeholder: Color(0xFFE6E8EB),
    ok: Color(0xFF2E8B57),
    warn: Color(0xFFC77700),
    err: Color(0xFFC0392B),
    accentInk: Color(0xFFFAFAFA),
    accentText: Color(0xFFC9363E),
    focus: Color(0xFFF2545B),
    onPlaceholder: Color(0xFF6E7681),
    stageScrim: Color(0xFF14161A),
    stageInk: Color(0xFFF5F6F7),
    stageInk2: Color(0xFFD0D4D9),
    stageChip: Color(0xFF2A2E34),
    stageRule: Color(0xFF5A5F66),
  );

  static const dark = MeowTokens(
    bg: Color(0xFF16181C),
    card: Color(0xFF1D2025),
    text: Color(0xFFF0F1F3),
    muted: Color(0xFF979DA6),
    border: Color(0xFF2F333A),
    headerBg: Color(0xFF1D2025),
    headerText: Color(0xFFF0F1F3),
    headerMuted: Color(0x99C6CAD0),
    chip: Color(0xFF25292E),
    chipHover: Color(0xFF2F333A),
    overview: Color(0xFFC6CAD0),
    star: Color(0xFFFF9592),
    placeholder: Color(0xFF24272C),
    ok: Color(0xFF3FB950),
    warn: Color(0xFFD29922),
    err: Color(0xFFF85149),
    accentInk: Color(0xFFFAFAFA),
    accentText: Color(0xFFFF9592),
    focus: Color(0xFFFF7A85),
    onPlaceholder: Color(0xFFA3A9B1),
    stageScrim: Color(0xFF14161A),
    stageInk: Color(0xFFF5F6F7),
    stageInk2: Color(0xFFD0D4D9),
    stageChip: Color(0xFF2A2E34),
    stageRule: Color(0xFF5A5F66),
  );

  @override
  MeowTokens copyWith({
    Color? bg,
    Color? card,
    Color? text,
    Color? muted,
    Color? border,
    Color? headerBg,
    Color? headerText,
    Color? headerMuted,
    Color? chip,
    Color? chipHover,
    Color? overview,
    Color? star,
    Color? placeholder,
    Color? ok,
    Color? warn,
    Color? err,
    Color? accentInk,
    Color? accentText,
    Color? focus,
    Color? onPlaceholder,
    Color? stageScrim,
    Color? stageInk,
    Color? stageInk2,
    Color? stageChip,
    Color? stageRule,
  }) {
    return MeowTokens(
      bg: bg ?? this.bg,
      card: card ?? this.card,
      text: text ?? this.text,
      muted: muted ?? this.muted,
      border: border ?? this.border,
      headerBg: headerBg ?? this.headerBg,
      headerText: headerText ?? this.headerText,
      headerMuted: headerMuted ?? this.headerMuted,
      chip: chip ?? this.chip,
      chipHover: chipHover ?? this.chipHover,
      overview: overview ?? this.overview,
      star: star ?? this.star,
      placeholder: placeholder ?? this.placeholder,
      ok: ok ?? this.ok,
      warn: warn ?? this.warn,
      err: err ?? this.err,
      accentInk: accentInk ?? this.accentInk,
      accentText: accentText ?? this.accentText,
      focus: focus ?? this.focus,
      onPlaceholder: onPlaceholder ?? this.onPlaceholder,
      stageScrim: stageScrim ?? this.stageScrim,
      stageInk: stageInk ?? this.stageInk,
      stageInk2: stageInk2 ?? this.stageInk2,
      stageChip: stageChip ?? this.stageChip,
      stageRule: stageRule ?? this.stageRule,
    );
  }

  @override
  MeowTokens lerp(ThemeExtension<MeowTokens>? other, double t) {
    if (other is! MeowTokens) return this;
    Color c(Color a, Color b) => Color.lerp(a, b, t)!;
    return MeowTokens(
      bg: c(bg, other.bg),
      card: c(card, other.card),
      text: c(text, other.text),
      muted: c(muted, other.muted),
      border: c(border, other.border),
      headerBg: c(headerBg, other.headerBg),
      headerText: c(headerText, other.headerText),
      headerMuted: c(headerMuted, other.headerMuted),
      chip: c(chip, other.chip),
      chipHover: c(chipHover, other.chipHover),
      overview: c(overview, other.overview),
      star: c(star, other.star),
      placeholder: c(placeholder, other.placeholder),
      ok: c(ok, other.ok),
      warn: c(warn, other.warn),
      err: c(err, other.err),
      accentInk: c(accentInk, other.accentInk),
      accentText: c(accentText, other.accentText),
      focus: c(focus, other.focus),
      onPlaceholder: c(onPlaceholder, other.onPlaceholder),
      stageScrim: c(stageScrim, other.stageScrim),
      stageInk: c(stageInk, other.stageInk),
      stageInk2: c(stageInk2, other.stageInk2),
      stageChip: c(stageChip, other.stageChip),
      stageRule: c(stageRule, other.stageRule),
    );
  }
}

/// Convenience accessor: `context.tokens.bg`.
extension MeowTokensContext on BuildContext {
  MeowTokens get tokens =>
      Theme.of(this).extension<MeowTokens>() ?? MeowTokens.light;
}

/// Builds the app theme for [brightness] with the tokens attached.
ThemeData meowTheme(Brightness brightness) {
  final t = brightness == Brightness.dark ? MeowTokens.dark : MeowTokens.light;
  final scheme = ColorScheme.fromSeed(
    seedColor: MeowTokens.accent,
    brightness: brightness,
  ).copyWith(
    surface: t.bg,
    onSurface: t.text,
    primary: MeowTokens.accent,
    onPrimary: t.accentInk,
    outline: t.muted,
    error: t.err,
  );

  TextStyle style(double size,
          {FontWeight? weight, Color? color, double? height}) =>
      TextStyle(
        fontSize: size,
        fontWeight: weight,
        color: color,
        height: height,
      );

  return ThemeData(
    useMaterial3: true,
    brightness: brightness,
    colorScheme: scheme,
    scaffoldBackgroundColor: t.bg,
    extensions: [t],
    fontFamily: _fontFamily,
    fontFamilyFallback: _fontFallback,
    visualDensity: VisualDensity.standard,
    textTheme: TextTheme(
      displayLarge: style(MeowTokens.text2xl,
          weight: FontWeight.w600, color: t.text, height: 1.1),
      displayMedium: style(MeowTokens.textXl,
          weight: FontWeight.w600, color: t.text),
      headlineSmall: style(MeowTokens.textLg,
          weight: FontWeight.w600, color: t.text),
      titleLarge:
          style(MeowTokens.textMd, weight: FontWeight.w600, color: t.text),
      titleMedium:
          style(MeowTokens.textBase, weight: FontWeight.w600, color: t.text),
      bodyLarge: style(MeowTokens.textBase, color: t.text, height: 1.6),
      bodyMedium: style(MeowTokens.textSm, color: t.text, height: 1.6),
      bodySmall: style(MeowTokens.textXs, color: t.muted, height: 1.6),
      labelLarge:
          style(MeowTokens.textSm, weight: FontWeight.w600, color: t.text),
      labelMedium: style(MeowTokens.textXs, color: t.muted),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: MeowTokens.accent,
        foregroundColor: t.accentInk,
        minimumSize: const Size(0, MeowTokens.controlH),
        padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceMd),
        shape: const StadiumBorder(),
        textStyle: const TextStyle(
          fontSize: MeowTokens.textSm,
          fontWeight: FontWeight.w600,
        ),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: t.text,
        minimumSize: const Size(0, MeowTokens.controlH),
        padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceMd),
        side: BorderSide(color: t.border),
        shape: const StadiumBorder(),
        textStyle: const TextStyle(fontSize: MeowTokens.textSm),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        foregroundColor: t.text,
        minimumSize: const Size(0, MeowTokens.controlH),
        textStyle: const TextStyle(fontSize: MeowTokens.textSm),
      ),
    ),
    chipTheme: ChipThemeData(
      backgroundColor: t.chip,
      selectedColor: t.card,
      disabledColor: t.chip,
      labelStyle: TextStyle(color: t.text, fontSize: MeowTokens.textXs),
      secondaryLabelStyle:
          TextStyle(color: t.muted, fontSize: MeowTokens.textXs),
      padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceSm),
      shape: const StadiumBorder(),
      showCheckmark: false,
      side: BorderSide.none,
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: t.bg,
      contentPadding: const EdgeInsets.symmetric(
        horizontal: MeowTokens.spaceSm,
        vertical: 9,
      ),
      hintStyle: TextStyle(color: t.muted, fontSize: MeowTokens.textSm),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(MeowTokens.radiusSm),
        borderSide: BorderSide(color: t.muted),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(MeowTokens.radiusSm),
        borderSide: BorderSide(color: t.muted),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(MeowTokens.radiusSm),
        borderSide: BorderSide(color: t.focus),
      ),
    ),
    dividerTheme:
        DividerThemeData(color: t.border, thickness: 1, space: 1),
    switchTheme: SwitchThemeData(
      thumbColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected)
            ? t.accentInk
            : t.onPlaceholder,
      ),
      trackColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected)
            ? MeowTokens.accent
            : t.chip,
      ),
    ),
    scrollbarTheme: ScrollbarThemeData(
      thumbColor: WidgetStatePropertyAll(t.border),
      radius: const Radius.circular(999),
      thickness: const WidgetStatePropertyAll(8),
      crossAxisMargin: 2,
    ),
    pageTransitionsTheme: const PageTransitionsTheme(
      builders: {
        TargetPlatform.windows: FadeForwardsPageTransitionsBuilder(),
        TargetPlatform.macOS: FadeForwardsPageTransitionsBuilder(),
        TargetPlatform.linux: FadeForwardsPageTransitionsBuilder(),
      },
    ),
  );
}

/// Platform font stacks: the CJK fallbacks keep Chinese glyphs from falling
/// back to a Japanese face (see the migration doc's font risk).
String? get _fontFamily => switch (defaultTargetPlatform) {
      TargetPlatform.windows => 'Microsoft YaHei UI',
      TargetPlatform.macOS => 'PingFang SC',
      _ => 'Noto Sans CJK SC',
    };

const _fontFallback = <String>[
  'Microsoft YaHei UI',
  'PingFang SC',
  'Noto Sans CJK SC',
  'Segoe UI',
];
