import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

/// Colour tokens, ported from internal/ui/web/style.css (:root and the dark
/// block). Every widget reads these, never a hard-coded colour, so the light /
/// dark pair stays in one place.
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
  });

  final Color bg;
  final Color card;
  final Color text;
  final Color muted;
  final Color border;
  final Color headerBg;
  final Color headerText;
  final Color headerMuted;
  final Color chip;
  final Color chipHover;
  final Color overview;
  final Color star;
  final Color placeholder;
  final Color ok;
  final Color warn;
  final Color err;

  /// Brand accent, shared by both brightnesses.
  static const accent = Color(0xFFF2545B);
  static const accent2 = Color(0xFFFF8A3D);

  static const brandGradient = LinearGradient(
    colors: [accent, accent2],
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
  );

  static const light = MeowTokens(
    bg: Color(0xFFF7F7F8),
    card: Color(0xFFFFFFFF),
    text: Color(0xFF222222),
    muted: Color(0xFF6B6B6B),
    border: Color(0xFFE3E3E7),
    headerBg: Color(0xFFFFFFFF),
    headerText: Color(0xFF1F1F24),
    headerMuted: Color(0x94000000),
    chip: Color(0x0F000000),
    chipHover: Color(0x1A000000),
    overview: Color(0xFF3D3A37),
    star: Color(0xFFC98500),
    placeholder: Color(0xFFE9E9EC),
    ok: Color(0xFF2E8B57),
    warn: Color(0xFFC77700),
    err: Color(0xFFC0392B),
  );

  static const dark = MeowTokens(
    bg: Color(0xFF101014),
    card: Color(0xFF1C1C22),
    text: Color(0xFFECE9E6),
    muted: Color(0xFFA19C96),
    border: Color(0xFF34343C),
    headerBg: Color(0xFF18181D),
    headerText: Color(0xFFFFFFFF),
    headerMuted: Color(0xB3FFFFFF),
    chip: Color(0x14FFFFFF),
    chipHover: Color(0x29FFFFFF),
    overview: Color(0xFFD8D4CF),
    star: Color(0xFFFFC857),
    placeholder: Color(0xFF25252C),
    ok: Color(0xFF2E8B57),
    warn: Color(0xFFC77700),
    err: Color(0xFFC0392B),
  );

  @override
  MeowTokens copyWith({Color? bg, Color? card, Color? text}) => this;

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
    primary: MeowTokens.accent,
    error: t.err,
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
