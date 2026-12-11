import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

import 'lumen.dart';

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

  /// Lumen 的单一强调色：铜金只给播放、主操作、选中态、进度。
  static const accent = LumenColors.accent;
  static const accent2 = LumenColors.accentPressed;

  // 字阶对齐 LUMEN-SPEC §2.3：caption / label / body / headline / title /
  // display / PC display。
  static const textXs = 11.0;
  static const textSm = 13.0;
  static const textBase = 15.0;
  static const textMd = 17.0;
  static const textLg = 22.0;
  static const textXl = 32.0;
  static const text2xl = 40.0;

  // 4pt 网格：2 / 4 / 8 / 12 / 16 / 20 / 24 / 32。
  static const space2xs = LumenSpace.xxs;
  static const spaceXs = LumenSpace.xs;
  static const spaceSm = LumenSpace.sm;
  static const spaceMd = LumenSpace.md;
  static const spaceLg = LumenSpace.lg;
  static const spaceXl = LumenSpace.xl;
  static const space2xl = LumenSpace.xxl;
  static const space3xl = LumenSpace.xxxl;

  static const radiusSm = LumenRadius.xs;
  static const radiusMd = LumenRadius.sm;
  static const radiusLg = LumenRadius.md;

  static const controlH = LumenSizes.buttonHeightSm;
  static const barH = LumenSizes.nav;
  static const nowBarH = 56.0;
  static const railW = LumenSizes.rail;

  static const durMicro = LumenMotion.fast;
  static const durShort = LumenMotion.base;
  static const durLong = LumenMotion.slow;
  static const easeOut = LumenMotion.standard;
  static const emphasized = LumenMotion.emphasized;

  static const light = MeowTokens(
    bg: LumenColorsLight.void_,
    card: LumenColorsLight.surface,
    text: LumenColorsLight.textPrimary,
    muted: LumenColorsLight.textSecondary,
    border: LumenColorsLight.hairline,
    headerBg: LumenColorsLight.surface,
    headerText: LumenColorsLight.textPrimary,
    headerMuted: LumenColorsLight.textSecondary,
    chip: LumenColorsLight.surfaceRaised,
    chipHover: LumenColorsLight.surfaceOverlay,
    overview: LumenColorsLight.textSecondary,
    star: LumenColorsLight.accent,
    placeholder: LumenColorsLight.surfaceRaised,
    ok: LumenColorsLight.success,
    warn: LumenColorsLight.warning,
    err: LumenColorsLight.danger,
    accentInk: LumenColorsLight.onAccent,
    accentText: LumenColorsLight.accent,
    focus: LumenColorsLight.accent,
    onPlaceholder: LumenColorsLight.textTertiary,
    stageScrim: Color(0xFF14161A),
    stageInk: Color(0xFFF5F6F7),
    stageInk2: Color(0xFFD0D4D9),
    stageChip: Color(0xFF2A2E34),
    stageRule: Color(0xFF5A5F66),
  );

  static const dark = MeowTokens(
    bg: LumenColors.void_,
    card: LumenColors.surface,
    text: LumenColors.textPrimary,
    muted: LumenColors.textSecondary,
    border: LumenColors.hairline,
    headerBg: LumenColors.surface,
    headerText: LumenColors.textPrimary,
    headerMuted: LumenColors.textSecondary,
    chip: LumenColors.surfaceRaised,
    chipHover: LumenColors.surfaceOverlay,
    overview: LumenColors.textSecondary,
    star: LumenColors.accent,
    placeholder: LumenColors.surfaceRaised,
    ok: LumenColors.success,
    warn: LumenColors.warning,
    err: LumenColors.danger,
    accentInk: LumenColors.onAccent,
    accentText: LumenColors.accent,
    focus: LumenColors.accent,
    onPlaceholder: LumenColors.textTertiary,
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
/// [fontFamily] / [fontFamilyFallback] override the platform default stack;
/// when omitted the original per-platform fonts are used.
ThemeData meowTheme(
  Brightness brightness, {
  String? fontFamily,
  List<String>? fontFamilyFallback,
}) {
  final t = brightness == Brightness.dark ? MeowTokens.dark : MeowTokens.light;
  final p = LumenPalette.paletteFor(brightness);
  // Lumen 的 ThemeData 提供颜色/字阶/圆角/按钮；这里只保留平台相关的
  // 字体、滚动条、窗口切换动画，以及 app 仍在用的 MeowTokens 扩展。
  return lumenTheme(
    brightness,
    fontFamily: fontFamily ?? _fontFamily,
    fontFamilyFallback: fontFamilyFallback ?? _fontFallback,
  ).copyWith(
    extensions: [t, p],
    switchTheme: SwitchThemeData(
      // 40×24 轨道、20px 拇指由 LumenSwitch 自绘；这里只兜住 Material 版。
      thumbColor: WidgetStateProperty.resolveWith(
        (states) =>
            states.contains(WidgetState.selected) ? Colors.white : p.textPrimary,
      ),
      trackColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected) ? p.accent : p.overlay,
      ),
    ),
    scrollbarTheme: ScrollbarThemeData(
      thumbColor: WidgetStatePropertyAll(p.hairlineStrong),
      radius: const Radius.circular(LumenRadius.full),
      thickness: const WidgetStatePropertyAll(8),
      crossAxisMargin: 2,
    ),
    // The default white Material tooltip clashes with the dark shell.
    tooltipTheme: TooltipThemeData(
      waitDuration: const Duration(milliseconds: 400),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: p.overlay,
        borderRadius: LumenRadius.rXs,
        border: Border.all(color: p.hairline),
      ),
      textStyle: LumenType.caption.copyWith(color: p.textPrimary),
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
String? get _fontFamily => _platformFamily(defaultTargetPlatform);

String? _platformFamily(TargetPlatform p) => switch (p) {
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

/// Family name of the bundled Source Han Sans / Noto Sans SC variable font.
const bundledFontFamily = 'NotoSansSC';

/// Resolves the `ui.font` config value to the (family, fallback) pair the
/// theme should use. Only Windows honours the setting; every other platform
/// keeps its original per-platform stack. The bundled font is always kept in
/// the fallback so a system-only face still renders Chinese glyphs.
({String? family, List<String> fallback}) resolveAppFont(
  String font, {
  TargetPlatform? platform,
}) {
  final p = platform ?? defaultTargetPlatform;
  if (p != TargetPlatform.windows) {
    return (family: _platformFamily(p), fallback: _fontFallback);
  }
  final family = switch (font) {
    'microsoft_yahei' => 'Microsoft YaHei UI',
    'simsun' => 'SimSun',
    'simhei' => 'SimHei',
    'dengxian' => 'DengXian',
    'kaiti' => 'KaiTi',
    'fangsong' => 'FangSong',
    // "" (default) and unknown values fall back to the bundled Source Han Sans.
    _ => bundledFontFamily,
  };
  return (
    family: family,
    fallback: const <String>[bundledFontFamily, ..._fontFallback],
  );
}
