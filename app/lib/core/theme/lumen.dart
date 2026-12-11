import 'package:material_ui/material_ui.dart';

/// Lumen 设计令牌，数值来自 `docs/design/lumen_ui/LUMEN-SPEC.md` §2。
///
/// showcase 的 CSS 只作关键片段参考：hero 高度、禁用态透明度、e1 阴影等
/// CSS 与规范冲突，一律以这里的规范值为准。设计目录本身保持不动。
abstract final class LumenColors {
  static const void_ = Color(0xFF08090C);
  static const surface = Color(0xFF101218);
  static const surfaceRaised = Color(0xFF171A22);
  static const surfaceOverlay = Color(0xFF1F232C);
  static const hairline = Color(0x12FFFFFF);
  static const hairlineStrong = Color(0x29FFFFFF);
  static const textPrimary = Color(0xFFF4F5F7);
  static const textSecondary = Color(0xFF9AA1AF);
  static const textTertiary = Color(0xFF626878);
  static const textInverse = Color(0xFF0A0B0E);
  static const accent = Color(0xFFE8B45F);
  static const accentPressed = Color(0xFFD19E48);
  static const accentSoft = Color(0x1FE8B45F);
  static const onAccent = Color(0xFF1A1305);
  static const info = Color(0xFF6E9CF6);
  static const success = Color(0xFF4FC49A);
  static const warning = Color(0xFFF0B429);
  static const danger = Color(0xFFF2555A);
  static const dangerSoft = Color(0x1FF2555A);
}

/// 浅色映射必须是顶层类：Dart 不允许在类中声明类，设计目录里的
/// `LumenColors.Light` 无法通过编译。语义不变，只是换了存放位置。
abstract final class LumenColorsLight {
  // 浅色不追求纯白：纯白在页面上会显得刺眼，改用一组暖米灰，
  // 侧栏/顶栏/弹层分别比画布亮一档。
  static const void_ = Color(0xFFF2F0EA);
  static const surface = Color(0xFFFAF8F3);
  static const surfaceRaised = Color(0xFFF2EFE9);
  static const surfaceOverlay = Color(0xFFFCFAF6);
  static const hairline = Color(0x14000000);
  static const hairlineStrong = Color(0x29000000);
  static const textPrimary = Color(0xFF14161B);
  static const textSecondary = Color(0xFF5C6270);
  static const textTertiary = Color(0xFF8A909E);
  static const accent = Color(0xFFB67A22);
  // 规范 §2.2 未列浅色 accentPressed；取 showcase/style.css 的等价映射。
  static const accentPressed = Color(0xFF9D6716);
  static const accentSoft = Color(0x1FB67A22);
  static const onAccent = Color(0xFFFFFFFF);
  static const info = Color(0xFF6E9CF6);
  static const success = Color(0xFF4FC49A);
  static const warning = Color(0xFFF0B429);
  static const danger = Color(0xFFD8383E);
  static const dangerSoft = Color(0x1FD8383E);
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
  });

  final Color canvas, surface, raised, overlay, hairline, hairlineStrong;
  final Color textPrimary, textSecondary, textTertiary;
  final Color accent, accentPressed, accentSoft, onAccent;
  final Color info, success, warning, danger, dangerSoft;

  static LumenPalette of(BuildContext context) =>
      Theme.of(context).extension<LumenPalette>() ?? paletteFor(Brightness.dark);

  static LumenPalette paletteFor(Brightness brightness) {
    final dark = brightness == Brightness.dark;
    return LumenPalette(
      canvas: dark ? LumenColors.void_ : LumenColorsLight.void_,
      surface: dark ? LumenColors.surface : LumenColorsLight.surface,
      raised: dark ? LumenColors.surfaceRaised : LumenColorsLight.surfaceRaised,
      overlay: dark ? LumenColors.surfaceOverlay : LumenColorsLight.surfaceOverlay,
      hairline: dark ? LumenColors.hairline : LumenColorsLight.hairline,
      hairlineStrong:
          dark ? LumenColors.hairlineStrong : LumenColorsLight.hairlineStrong,
      textPrimary:
          dark ? LumenColors.textPrimary : LumenColorsLight.textPrimary,
      textSecondary:
          dark ? LumenColors.textSecondary : LumenColorsLight.textSecondary,
      textTertiary:
          dark ? LumenColors.textTertiary : LumenColorsLight.textTertiary,
      accent: dark ? LumenColors.accent : LumenColorsLight.accent,
      accentPressed:
          dark ? LumenColors.accentPressed : LumenColorsLight.accentPressed,
      accentSoft: dark ? LumenColors.accentSoft : LumenColorsLight.accentSoft,
      onAccent: dark ? LumenColors.onAccent : LumenColorsLight.onAccent,
      info: dark ? LumenColors.info : LumenColorsLight.info,
      success: dark ? LumenColors.success : LumenColorsLight.success,
      warning: dark ? LumenColors.warning : LumenColorsLight.warning,
      danger: dark ? LumenColors.danger : LumenColorsLight.danger,
      dangerSoft: dark ? LumenColors.dangerSoft : LumenColorsLight.dangerSoft,
    );
  }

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
  }) =>
      LumenPalette(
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
    );
  }
}

/// 规范 §5 的 ThemeData 装配。业务代码用 `LumenPalette.of(context)`，
/// 不直接读 `LumenColors`——否则浅色模式下的 danger 等语义色不会切换。
ThemeData lumenTheme(
  Brightness brightness, {
  String? fontFamily,
  List<String>? fontFamilyFallback,
}) {
  final p = LumenPalette.paletteFor(brightness);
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
    extensions: [p],
    fontFamily: fontFamily,
    fontFamilyFallback: fontFamilyFallback ?? const [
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
        foregroundColor: p.textSecondary,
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
      backgroundColor: p.overlay,
      surfaceTintColor: Colors.transparent,
      shape: const RoundedRectangleBorder(borderRadius: LumenRadius.rLg),
    ),
    bottomSheetTheme: BottomSheetThemeData(
      backgroundColor: p.raised,
      surfaceTintColor: Colors.transparent,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(LumenRadius.lg)),
      ),
    ),
  );
}
