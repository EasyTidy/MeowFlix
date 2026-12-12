import 'package:material_ui/material_ui.dart';

import 'theme_scheme.dart';

/// Lumen 设计令牌，数值来自 `docs/design/lumen_ui/LUMEN-SPEC.md` §2。
///
/// showcase 的 CSS 只作关键片段参考：hero 高度、禁用态透明度、e1 阴影等
/// CSS 与规范冲突，一律以这里的规范值为准。设计目录本身保持不动。
/// 默认暗色：中性近黑 + 铜金，来自 `docs/design/dark-gold.html`。
abstract final class LumenColorsDarkGold {
  static const void_ = Color(0xFF0F0F0F);
  static const surface = Color(0xFF161616);
  static const surfaceRaised = Color(0xFF1D1D1D);
  static const surfaceOverlay = Color(0xFF262626);
  static const hairline = Color(0xFF2A2A2A);
  static const hairlineStrong = Color(0x42FFFFFF);
  static const textPrimary = Color(0xFFF0F0F0);
  static const textSecondary = Color(0xFFA8A8A8);
  static const textTertiary = Color(0xFF808080);
  static const textInverse = Color(0xFF1A1611);
  static const accent = Color(0xFFE8B45F);
  static const accentPressed = Color(0xFFD19E48);
  static const accentSoft = Color(0x1FE8B45F);
  static const onAccent = Color(0xFF1A1611);
  static const info = Color(0xFF6E9CF6);
  static const success = Color(0xFF5FBF8B);
  static const warning = Color(0xFFE0A44A);
  static const danger = Color(0xFFEE736A);
  static const dangerSoft = Color(0x1FEE736A);
  static const star = Color(0xFFE8B45F);
}

/// 暖夜暗色：暖棕黑 + 铜金，来自 `docs/design/index(1).html` 的暗色方案。
abstract final class LumenColorsDarkWarm {
  static const void_ = Color(0xFF100E0C);
  static const surface = Color(0xFF1A1714);
  static const surfaceRaised = Color(0xFF23201C);
  static const surfaceOverlay = Color(0xFF2A2721);
  static const hairline = Color(0xFF35312B);
  static const hairlineStrong = Color(0x4DFFFFFF);
  static const textPrimary = Color(0xFFEDE9E2);
  static const textSecondary = Color(0xFFADA79E);
  static const textTertiary = Color(0xFF7C7770);
  static const textInverse = Color(0xFF14130F);
  static const accent = Color(0xFFE8B45F);
  static const accentPressed = Color(0xFFD19E48);
  static const accentSoft = Color(0x1FE8B45F);
  static const onAccent = Color(0xFF1A1305);
  static const info = Color(0xFF6E9CF6);
  static const success = Color(0xFF5FBF8B);
  static const warning = Color(0xFFE0A44A);
  static const danger = Color(0xFFEE736A);
  static const dangerSoft = Color(0x1FEE736A);
  static const star = Color(0xFFE8B45F);
}

/// 纯黑暗色：OLED 黑 + 铜金，来自 `docs/design/oled-full.html`。
abstract final class LumenColorsOled {
  static const void_ = Color(0xFF000000);
  static const surface = Color(0xFF050505);
  static const surfaceRaised = Color(0xFF0C0C0C);
  static const surfaceOverlay = Color(0xFF161616);
  static const hairline = Color(0xFF1C1C1C);
  static const hairlineStrong = Color(0x1FFFFFFF);
  static const textPrimary = Color(0xFFF7F7F7);
  static const textSecondary = Color(0xFFAAAAAA);
  static const textTertiary = Color(0xFF7A7A7A);
  static const textInverse = Color(0xFF14100A);
  static const accent = Color(0xFFF2C46B);
  static const accentPressed = Color(0xFFDBAD55);
  static const accentSoft = Color(0xFF241F13);
  static const onAccent = Color(0xFF14100A);
  static const info = Color(0xFF7A9FD4);
  static const success = Color(0xFF4FB77D);
  static const warning = Color(0xFFE0A44A);
  static const danger = Color(0xFFEE736A);
  static const dangerSoft = Color(0x1FEE736A);
  static const star = Color(0xFFF2C46B);
}

/// 素白亮色：中性浅灰 + 靛蓝，来自 `docs/design/light-full.html`。
abstract final class LumenColorsLightFull {
  static const void_ = Color(0xFFEDEDED);
  static const surface = Color(0xFFF6F6F6);
  static const surfaceRaised = Color(0xFFFFFFFF);
  static const surfaceOverlay = Color(0xFFFFFFFF);
  static const hairline = Color(0xFFDFDFDF);
  static const hairlineStrong = Color(0xFFCDCDCD);
  static const textPrimary = Color(0xFF171717);
  static const textSecondary = Color(0xFF565656);
  static const textTertiary = Color(0xFF6B6B6B);
  static const textInverse = Color(0xFFFFFFFF);
  static const accent = Color(0xFF3B3FA8);
  static const accentPressed = Color(0xFF26297A);
  static const accentSoft = Color(0xFFECEDFA);
  static const onAccent = Color(0xFFFFFFFF);
  static const info = Color(0xFF2A6FA8);
  static const success = Color(0xFF1F7A4D);
  static const warning = Color(0xFF8C5A10);
  static const danger = Color(0xFFB5342C);
  static const dangerSoft = Color(0x1FB5342C);
  static const star = Color(0xFFD9A441);
}

/// 暖沙亮色：暖米灰 + 靛蓝，来自 `docs/design/index(1).html` 的亮色方案。
abstract final class LumenColorsLightWarm {
  static const void_ = Color(0xFFDED8CD);
  static const surface = Color(0xFFEFEBE4);
  static const surfaceRaised = Color(0xFFF8F5F0);
  static const surfaceOverlay = Color(0xFFFDFCFA);
  static const hairline = Color(0xFFD6D0C6);
  static const hairlineStrong = Color(0x381A1917);
  static const textPrimary = Color(0xFF1A1917);
  static const textSecondary = Color(0xFF575249);
  static const textTertiary = Color(0xFF66625A);
  static const textInverse = Color(0xFFFDFCFA);
  static const accent = Color(0xFF3B3FA8);
  // 设计文件未列浅色按下态；在靛蓝基础上压暗一档。
  static const accentPressed = Color(0xFF2F3390);
  static const accentSoft = Color(0x1F3B3FA8);
  static const onAccent = Color(0xFFFFFFFF);
  static const info = Color(0xFF6E9CF6);
  static const success = Color(0xFF27703F);
  static const warning = Color(0xFF8C5600);
  static const danger = Color(0xFFB5342C);
  static const dangerSoft = Color(0x1FB5342C);
  static const star = Color(0xFFD9A441);
}

abstract final class LumenSpace {
  static const xxs = 2.0;
  static const xs = 4.0;
  static const sm = 8.0;
  static const md = 12.0;
  static const lg = 16.0;
  static const xl = 20.0;
  static const xxl = 24.0;
  static const xxxl = 32.0;
  static const huge = 40.0;
  static const giant = 48.0;
  static const page = 20.0;
  static const cardPad = 16.0;
}

abstract final class LumenRadius {
  static const xs = 6.0;
  static const sm = 10.0;
  static const md = 14.0;
  static const lg = 20.0;
  static const xl = 28.0;
  static const full = 999.0;
  static const rXs = BorderRadius.all(Radius.circular(xs));
  static const rSm = BorderRadius.all(Radius.circular(sm));
  static const rMd = BorderRadius.all(Radius.circular(md));
  static const rLg = BorderRadius.all(Radius.circular(lg));
  static const rFull = BorderRadius.all(Radius.circular(full));
}

abstract final class LumenSizes {
  static const buttonHeight = 48.0;
  static const buttonHeightSm = 38.0;
  // 规范 §2.4 列了 32 档，设计目录的 LumenSizes 漏了，按规范补上。
  static const buttonCompact = 32.0;
  // 桌面表单的统一控件高度：输入框、下拉、中号按钮同为 38，一行里才对得齐。
  // 规范的 54 高输入框是移动端触控尺寸，设置页不用。
  static const control = buttonHeightSm;
  static const fieldHeight = 54.0;
  static const searchHeight = 48.0;
  static const iconButton = 44.0;
  static const heroPlay = 76.0;
  static const heroPlayLarge = 88.0;
  static const miniPlay = 40.0;
  static const touchTarget = 44.0;
  static const posterWidth = 118.0;
  static const posterRatio = 2 / 3;
  static const segmented = 40.0;
  static const segmentedDense = 32.0;
  static const progress = 3.0;
  static const progressInline = 2.0;
  static const nav = 68.0;
  static const rail = 76.0;
  static const subnav = 52.0;
}

abstract final class LumenType {
  static const display = TextStyle(
    fontSize: 32,
    height: 1.2,
    fontWeight: FontWeight.w700,
    letterSpacing: -0.6,
  );
  static const title = TextStyle(
    fontSize: 22,
    height: 1.27,
    fontWeight: FontWeight.w600,
    letterSpacing: -0.3,
  );
  static const headline = TextStyle(
    fontSize: 17,
    height: 1.4,
    fontWeight: FontWeight.w600,
    letterSpacing: -0.1,
  );
  static const body = TextStyle(
    fontSize: 15,
    height: 1.47,
    fontWeight: FontWeight.w400,
  );
  static const label = TextStyle(
    fontSize: 13,
    height: 1.38,
    fontWeight: FontWeight.w500,
  );
  static const caption = TextStyle(
    fontSize: 11,
    height: 1.45,
    fontWeight: FontWeight.w500,
    letterSpacing: 0.4,
  );
  static const numeric = TextStyle(
    fontSize: 13,
    height: 1.3,
    fontWeight: FontWeight.w500,
    fontFeatures: [FontFeature.tabularFigures()],
  );
}

abstract final class LumenShadow {
  static const e1 = [
    BoxShadow(color: Color(0x66000000), blurRadius: 2, offset: Offset(0, 1)),
  ];
  static const e2 = [
    BoxShadow(color: Color(0x73000000), blurRadius: 24, offset: Offset(0, 8)),
  ];
  static const e3 = [
    BoxShadow(color: Color(0x8C000000), blurRadius: 48, offset: Offset(0, 20)),
  ];
  static const accentGlow = [
    BoxShadow(color: Color(0x40E8B45F), blurRadius: 28, offset: Offset(0, 8)),
    BoxShadow(color: Color(0x66000000), blurRadius: 12, offset: Offset(0, 4)),
  ];
  static const focusRing = [
    BoxShadow(color: Color(0x4DE8B45F), blurRadius: 0, spreadRadius: 4),
  ];
}

abstract final class LumenMotion {
  static const fast = Duration(milliseconds: 120);
  static const base = Duration(milliseconds: 200);
  static const slow = Duration(milliseconds: 320);
  static const standard = Cubic(0.2, 0.0, 0.0, 1.0);
  static const emphasized = Cubic(0.05, 0.7, 0.1, 1.0);
}

abstract final class LumenMaterial {
  static const blurNav = 24.0;
  static const blurOverlay = 32.0;
  static const blurCard = 12.0;
  static const scrim = Color(0xEB08090C);

  /// Paper opacities for the surviving glass surfaces. The main window shows
  /// the system's Mica directly (no app-made page sheet); only the frosted
  /// stage chrome and dialogs remain translucent.
  static const micaChromeAlpha = 0.72;
  static const micaDialogAlpha = 0.86;

  /// WinUI-style card layer over Mica: a faint white wash in dark mode and a
  /// faint ink wash in light mode, so the card reads as part of the material
  /// instead of a solid block pasted on top.
  static Color micaCardFill(Brightness brightness) =>
      (brightness == Brightness.dark ? Colors.white : Colors.black)
          .withValues(alpha: 0.05);

  static Color micaCardFillHover(Brightness brightness) =>
      (brightness == Brightness.dark ? Colors.white : Colors.black)
          .withValues(alpha: 0.08);

  static Color micaCardBorder(Brightness brightness) =>
      (brightness == Brightness.dark ? Colors.white : Colors.black)
          .withValues(alpha: 0.08);

  static Color micaCardDivider(Brightness brightness) =>
      (brightness == Brightness.dark ? Colors.white : Colors.black)
          .withValues(alpha: 0.06);

  /// 主按钮顶部那道 16% 白高光；没有它铜金会显成棕色。
  static const sheen = LinearGradient(
    begin: Alignment.topCenter,
    end: Alignment.bottomCenter,
    colors: [Color(0x29FFFFFF), Color(0x00FFFFFF)],
    stops: [0, 0.55],
  );
}

/// 组件只从这里取语义色。字段覆盖规范 §2.1 的全部颜色，包括设计目录
/// 漏掉的 `hairlineStrong`（它导致 3 处编译错误）。
@immutable
class LumenPalette extends ThemeExtension<LumenPalette> {
  const LumenPalette({
    required this.canvas,
    required this.surface,
    required this.raised,
    required this.overlay,
    required this.hairline,
    required this.hairlineStrong,
    required this.textPrimary,
    required this.textSecondary,
    required this.textTertiary,
    required this.accent,
    required this.accentPressed,
    required this.accentSoft,
    required this.onAccent,
    required this.info,
    required this.success,
    required this.warning,
    required this.danger,
    required this.dangerSoft,
    required this.star,
  });

  final Color canvas, surface, raised, overlay, hairline, hairlineStrong;
  final Color textPrimary, textSecondary, textTertiary;
  final Color accent, accentPressed, accentSoft, onAccent;
  final Color info, success, warning, danger, dangerSoft;

  /// Rating stars stay gold even on the indigo light schemes.
  final Color star;

  static LumenPalette of(BuildContext context) =>
      Theme.of(context).extension<LumenPalette>() ??
      paletteFor(MeowTheme.darkGold);

  static LumenPalette paletteFor(MeowTheme scheme) => switch (scheme) {
    MeowTheme.darkGold => _darkGold,
    MeowTheme.darkWarm => _darkWarm,
    MeowTheme.lightFull => _lightFull,
    MeowTheme.lightWarm => _lightWarm,
    MeowTheme.oled => _oled,
  };

  static const _darkGold = LumenPalette(
    canvas: LumenColorsDarkGold.void_,
    surface: LumenColorsDarkGold.surface,
    raised: LumenColorsDarkGold.surfaceRaised,
    overlay: LumenColorsDarkGold.surfaceOverlay,
    hairline: LumenColorsDarkGold.hairline,
    hairlineStrong: LumenColorsDarkGold.hairlineStrong,
    textPrimary: LumenColorsDarkGold.textPrimary,
    textSecondary: LumenColorsDarkGold.textSecondary,
    textTertiary: LumenColorsDarkGold.textTertiary,
    accent: LumenColorsDarkGold.accent,
    accentPressed: LumenColorsDarkGold.accentPressed,
    accentSoft: LumenColorsDarkGold.accentSoft,
    onAccent: LumenColorsDarkGold.onAccent,
    info: LumenColorsDarkGold.info,
    success: LumenColorsDarkGold.success,
    warning: LumenColorsDarkGold.warning,
    danger: LumenColorsDarkGold.danger,
    dangerSoft: LumenColorsDarkGold.dangerSoft,
    star: LumenColorsDarkGold.star,
  );

  static const _darkWarm = LumenPalette(
    canvas: LumenColorsDarkWarm.void_,
    surface: LumenColorsDarkWarm.surface,
    raised: LumenColorsDarkWarm.surfaceRaised,
    overlay: LumenColorsDarkWarm.surfaceOverlay,
    hairline: LumenColorsDarkWarm.hairline,
    hairlineStrong: LumenColorsDarkWarm.hairlineStrong,
    textPrimary: LumenColorsDarkWarm.textPrimary,
    textSecondary: LumenColorsDarkWarm.textSecondary,
    textTertiary: LumenColorsDarkWarm.textTertiary,
    accent: LumenColorsDarkWarm.accent,
    accentPressed: LumenColorsDarkWarm.accentPressed,
    accentSoft: LumenColorsDarkWarm.accentSoft,
    onAccent: LumenColorsDarkWarm.onAccent,
    info: LumenColorsDarkWarm.info,
    success: LumenColorsDarkWarm.success,
    warning: LumenColorsDarkWarm.warning,
    danger: LumenColorsDarkWarm.danger,
    dangerSoft: LumenColorsDarkWarm.dangerSoft,
    star: LumenColorsDarkWarm.star,
  );

  static const _lightFull = LumenPalette(
    canvas: LumenColorsLightFull.void_,
    surface: LumenColorsLightFull.surface,
    raised: LumenColorsLightFull.surfaceRaised,
    overlay: LumenColorsLightFull.surfaceOverlay,
    hairline: LumenColorsLightFull.hairline,
    hairlineStrong: LumenColorsLightFull.hairlineStrong,
    textPrimary: LumenColorsLightFull.textPrimary,
    textSecondary: LumenColorsLightFull.textSecondary,
    textTertiary: LumenColorsLightFull.textTertiary,
    accent: LumenColorsLightFull.accent,
    accentPressed: LumenColorsLightFull.accentPressed,
    accentSoft: LumenColorsLightFull.accentSoft,
    onAccent: LumenColorsLightFull.onAccent,
    info: LumenColorsLightFull.info,
    success: LumenColorsLightFull.success,
    warning: LumenColorsLightFull.warning,
    danger: LumenColorsLightFull.danger,
    dangerSoft: LumenColorsLightFull.dangerSoft,
    star: LumenColorsLightFull.star,
  );

  static const _oled = LumenPalette(
    canvas: LumenColorsOled.void_,
    surface: LumenColorsOled.surface,
    raised: LumenColorsOled.surfaceRaised,
    overlay: LumenColorsOled.surfaceOverlay,
    hairline: LumenColorsOled.hairline,
    hairlineStrong: LumenColorsOled.hairlineStrong,
    textPrimary: LumenColorsOled.textPrimary,
    textSecondary: LumenColorsOled.textSecondary,
    textTertiary: LumenColorsOled.textTertiary,
    accent: LumenColorsOled.accent,
    accentPressed: LumenColorsOled.accentPressed,
    accentSoft: LumenColorsOled.accentSoft,
    onAccent: LumenColorsOled.onAccent,
    info: LumenColorsOled.info,
    success: LumenColorsOled.success,
    warning: LumenColorsOled.warning,
    danger: LumenColorsOled.danger,
    dangerSoft: LumenColorsOled.dangerSoft,
    star: LumenColorsOled.star,
  );

  static const _lightWarm = LumenPalette(
    canvas: LumenColorsLightWarm.void_,
    surface: LumenColorsLightWarm.surface,
    raised: LumenColorsLightWarm.surfaceRaised,
    overlay: LumenColorsLightWarm.surfaceOverlay,
    hairline: LumenColorsLightWarm.hairline,
    hairlineStrong: LumenColorsLightWarm.hairlineStrong,
    textPrimary: LumenColorsLightWarm.textPrimary,
    textSecondary: LumenColorsLightWarm.textSecondary,
    textTertiary: LumenColorsLightWarm.textTertiary,
    accent: LumenColorsLightWarm.accent,
    accentPressed: LumenColorsLightWarm.accentPressed,
    accentSoft: LumenColorsLightWarm.accentSoft,
    onAccent: LumenColorsLightWarm.onAccent,
    info: LumenColorsLightWarm.info,
    success: LumenColorsLightWarm.success,
    warning: LumenColorsLightWarm.warning,
    danger: LumenColorsLightWarm.danger,
    dangerSoft: LumenColorsLightWarm.dangerSoft,
    star: LumenColorsLightWarm.star,
  );

  @override
  LumenPalette copyWith({
    Color? canvas,
    Color? surface,
    Color? raised,
    Color? overlay,
    Color? hairline,
    Color? hairlineStrong,
    Color? textPrimary,
    Color? textSecondary,
    Color? textTertiary,
    Color? accent,
    Color? accentPressed,
    Color? accentSoft,
    Color? onAccent,
    Color? info,
    Color? success,
    Color? warning,
    Color? danger,
    Color? dangerSoft,
    Color? star,
  }) => LumenPalette(
    canvas: canvas ?? this.canvas,
    surface: surface ?? this.surface,
    raised: raised ?? this.raised,
    overlay: overlay ?? this.overlay,
    hairline: hairline ?? this.hairline,
    hairlineStrong: hairlineStrong ?? this.hairlineStrong,
    textPrimary: textPrimary ?? this.textPrimary,
    textSecondary: textSecondary ?? this.textSecondary,
    textTertiary: textTertiary ?? this.textTertiary,
    accent: accent ?? this.accent,
    accentPressed: accentPressed ?? this.accentPressed,
    accentSoft: accentSoft ?? this.accentSoft,
    onAccent: onAccent ?? this.onAccent,
    info: info ?? this.info,
    success: success ?? this.success,
    warning: warning ?? this.warning,
    danger: danger ?? this.danger,
    dangerSoft: dangerSoft ?? this.dangerSoft,
    star: star ?? this.star,
  );

  @override
  LumenPalette lerp(ThemeExtension<LumenPalette>? other, double t) {
    if (other is! LumenPalette) return this;
    Color mix(Color a, Color b) => Color.lerp(a, b, t)!;
    return LumenPalette(
      canvas: mix(canvas, other.canvas),
      surface: mix(surface, other.surface),
      raised: mix(raised, other.raised),
      overlay: mix(overlay, other.overlay),
      hairline: mix(hairline, other.hairline),
      hairlineStrong: mix(hairlineStrong, other.hairlineStrong),
      textPrimary: mix(textPrimary, other.textPrimary),
      textSecondary: mix(textSecondary, other.textSecondary),
      textTertiary: mix(textTertiary, other.textTertiary),
      accent: mix(accent, other.accent),
      accentPressed: mix(accentPressed, other.accentPressed),
      accentSoft: mix(accentSoft, other.accentSoft),
      onAccent: mix(onAccent, other.onAccent),
      info: mix(info, other.info),
      success: mix(success, other.success),
      warning: mix(warning, other.warning),
      danger: mix(danger, other.danger),
      dangerSoft: mix(dangerSoft, other.dangerSoft),
      star: mix(star, other.star),
    );
  }
}

/// Mica-aware tokens for plain controls. The theme carries them so text
/// fields and dropdowns can turn into faint washes over Mica without reading
/// Riverpod providers (and keep working in widget tests without a scope).
@immutable
class LumenGlass extends ThemeExtension<LumenGlass> {
  const LumenGlass({
    required this.enabled,
    required this.controlFill,
    required this.controlFillHover,
    required this.controlBorder,
  });

  const LumenGlass.disabled()
      : enabled = false,
        controlFill = const Color(0x00000000),
        controlFillHover = const Color(0x00000000),
        controlBorder = const Color(0x00000000);

  /// A light wash in dark mode, an ink wash in light mode: the WinUI control
  /// fill over Mica, one step above the card wash.
  factory LumenGlass.forTheme(Brightness brightness, {required bool mica}) {
    final wash = brightness == Brightness.dark ? Colors.white : Colors.black;
    final dark = brightness == Brightness.dark;
    return LumenGlass(
      enabled: mica,
      controlFill: wash.withValues(alpha: dark ? 0.055 : 0.04),
      controlFillHover: wash.withValues(alpha: dark ? 0.09 : 0.06),
      controlBorder: wash.withValues(alpha: 0.09),
    );
  }

  final bool enabled;
  final Color controlFill;
  final Color controlFillHover;
  final Color controlBorder;

  static LumenGlass of(BuildContext context) =>
      Theme.of(context).extension<LumenGlass>() ?? const LumenGlass.disabled();

  @override
  LumenGlass copyWith({
    bool? enabled,
    Color? controlFill,
    Color? controlFillHover,
    Color? controlBorder,
  }) => LumenGlass(
    enabled: enabled ?? this.enabled,
    controlFill: controlFill ?? this.controlFill,
    controlFillHover: controlFillHover ?? this.controlFillHover,
    controlBorder: controlBorder ?? this.controlBorder,
  );

  @override
  LumenGlass lerp(ThemeExtension<LumenGlass>? other, double t) {
    if (other is! LumenGlass) return this;
    return LumenGlass(
      enabled: t < 0.5 ? enabled : other.enabled,
      controlFill: Color.lerp(controlFill, other.controlFill, t)!,
      controlFillHover: Color.lerp(controlFillHover, other.controlFillHover, t)!,
      controlBorder: Color.lerp(controlBorder, other.controlBorder, t)!,
    );
  }
}

/// A soft opposite-tone halo for chrome and hero copy drawn directly on
/// artwork. With `library.top_fade: false` there is no scrim behind the top
/// bar, so the shadow is what keeps the ink readable over bright or busy
/// stills (and over dark ones in light mode).
List<Shadow> stageTextShadows(BuildContext context) {
  final light = Theme.of(context).brightness == Brightness.light;
  return [
    Shadow(
      color: (light ? Colors.white : Colors.black)
          .withValues(alpha: light ? 0.75 : 0.55),
      blurRadius: 6,
    ),
  ];
}

/// 规范 §5 的 ThemeData 装配。业务代码用 `LumenPalette.of(context)`，
/// 不直接读 `LumenColors`——否则浅色模式下的 danger 等语义色不会切换。
ThemeData lumenTheme(
  MeowTheme theme, {
  String? fontFamily,
  List<String>? fontFamilyFallback,
  bool mica = false,
}) {
  final p = LumenPalette.paletteFor(theme);
  final brightness = theme.brightness;
  final scheme = ColorScheme(
    brightness: brightness,
    primary: p.accent,
    onPrimary: p.onAccent,
    secondary: p.info,
    onSecondary: p.textPrimary,
    error: p.danger,
    onError: p.textPrimary,
    surface: p.surface,
    onSurface: p.textPrimary,
    surfaceContainerHighest: p.raised,
    outline: p.hairlineStrong,
    outlineVariant: p.hairline,
    surfaceTint: Colors.transparent,
  );
  final onSurface = p.textPrimary;

  return ThemeData(
    useMaterial3: true,
    brightness: brightness,
    colorScheme: scheme,
    scaffoldBackgroundColor: p.canvas,
    extensions: [p, LumenGlass.forTheme(brightness, mica: mica)],
    fontFamily: fontFamily,
    fontFamilyFallback:
        fontFamilyFallback ??
        const [
          'Inter',
          'PingFang SC',
          'Noto Sans SC',
          'Noto Sans CJK SC',
          'system-ui',
        ],
    visualDensity: VisualDensity.standard,
    splashFactory: NoSplash.splashFactory,
    textTheme: TextTheme(
      displayLarge: LumenType.display.copyWith(color: onSurface),
      displayMedium: LumenType.title.copyWith(color: onSurface),
      displaySmall: LumenType.headline.copyWith(color: onSurface),
      headlineMedium: LumenType.headline.copyWith(color: onSurface),
      titleLarge: LumenType.title.copyWith(color: onSurface),
      titleMedium: LumenType.headline.copyWith(color: onSurface),
      bodyLarge: LumenType.body.copyWith(color: onSurface),
      bodyMedium: LumenType.body.copyWith(color: p.textSecondary),
      bodySmall: LumenType.label.copyWith(color: p.textTertiary),
      labelLarge: LumenType.label.copyWith(color: onSurface),
      labelSmall: LumenType.caption.copyWith(color: p.textTertiary),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: p.accent,
        foregroundColor: p.onAccent,
        minimumSize: const Size(0, LumenSizes.buttonHeight),
        padding: const EdgeInsets.symmetric(horizontal: LumenSpace.xl),
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.all(Radius.circular(LumenRadius.md)),
        ),
        textStyle: LumenType.body.copyWith(fontWeight: FontWeight.w600),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: p.textPrimary,
        backgroundColor: p.raised,
        minimumSize: const Size(0, LumenSizes.buttonHeight),
        padding: const EdgeInsets.symmetric(horizontal: LumenSpace.xl),
        side: BorderSide(color: p.hairline),
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.all(Radius.circular(LumenRadius.md)),
        ),
        textStyle: LumenType.body.copyWith(fontWeight: FontWeight.w600),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        // Dialogs use text buttons for "cancel"; secondary ink was too dim
        // against the dialog sheet.
        foregroundColor: p.textPrimary,
        minimumSize: const Size(0, LumenSizes.buttonHeightSm),
        textStyle: LumenType.label,
      ),
    ),
    chipTheme: ChipThemeData(
      backgroundColor: p.raised,
      selectedColor: p.accentSoft,
      disabledColor: p.raised,
      labelStyle: LumenType.label.copyWith(color: p.textSecondary),
      secondaryLabelStyle: LumenType.label.copyWith(color: p.accent),
      padding: const EdgeInsets.symmetric(
        horizontal: LumenSpace.md,
        vertical: LumenSpace.xs,
      ),
      shape: const StadiumBorder(),
      side: BorderSide(color: p.hairline),
      showCheckmark: false,
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: p.raised,
      hintStyle: LumenType.body.copyWith(color: p.textTertiary),
      contentPadding: const EdgeInsets.symmetric(
        horizontal: LumenSpace.lg,
        vertical: LumenSpace.lg,
      ),
      border: InputBorder.none,
      enabledBorder: OutlineInputBorder(
        borderRadius: LumenRadius.rMd,
        borderSide: BorderSide(color: p.hairline),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: LumenRadius.rMd,
        borderSide: BorderSide(color: p.accent, width: 1.5),
      ),
      errorBorder: OutlineInputBorder(
        borderRadius: LumenRadius.rMd,
        borderSide: BorderSide(color: p.danger, width: 1.5),
      ),
    ),
    dividerTheme: DividerThemeData(color: p.hairline, thickness: 1, space: 1),
    iconTheme: IconThemeData(size: 20, color: p.textSecondary),
    snackBarTheme: SnackBarThemeData(
      backgroundColor: p.overlay,
      contentTextStyle: LumenType.body.copyWith(color: p.textPrimary),
      behavior: SnackBarBehavior.floating,
      shape: const RoundedRectangleBorder(borderRadius: LumenRadius.rMd),
    ),
    dialogTheme: DialogThemeData(
      // A translucent sheet over the dialog's blurred backdrop; dialogs that
      // set their own background (the collection ones) opt out.
      backgroundColor: mica
          ? p.overlay.withValues(alpha: LumenMaterial.micaDialogAlpha)
          : p.overlay,
      surfaceTintColor: Colors.transparent,
      shape: const RoundedRectangleBorder(borderRadius: LumenRadius.rLg),
    ),
    bottomSheetTheme: BottomSheetThemeData(
      backgroundColor: p.raised,
      surfaceTintColor: Colors.transparent,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(
          top: Radius.circular(LumenRadius.lg),
        ),
      ),
    ),
  );
}
