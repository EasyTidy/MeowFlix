// Lumen 主题：把令牌装配成 ThemeData。
// 用法：MaterialApp(theme: LumenTheme.dark(), darkTheme: LumenTheme.dark(), themeMode: ThemeMode.dark)

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'lumen_tokens.dart';

abstract final class LumenTheme {
  static ThemeData dark() => _build(Brightness.dark);
  static ThemeData light() => _build(Brightness.light);

  static bool _isDark(Brightness b) => b == Brightness.dark;

  static Color _surface(Brightness b) =>
      _isDark(b) ? LumenColors.surface : LumenColors.Light.surface;
  static Color _raise(Brightness b) =>
      _isDark(b) ? LumenColors.surfaceRaised : LumenColors.Light.surfaceRaised;
  static Color _overlay(Brightness b) =>
      _isDark(b) ? LumenColors.surfaceOverlay : LumenColors.Light.surfaceOverlay;
  static Color _text(Brightness b) =>
      _isDark(b) ? LumenColors.textPrimary : LumenColors.Light.textPrimary;
  static Color _text2(Brightness b) =>
      _isDark(b) ? LumenColors.textSecondary : LumenColors.Light.textSecondary;
  static Color _text3(Brightness b) =>
      _isDark(b) ? LumenColors.textTertiary : LumenColors.Light.textTertiary;
  static Color _hair(Brightness b) =>
      _isDark(b) ? LumenColors.hairline : LumenColors.Light.hairline;
  static Color _accent(Brightness b) =>
      _isDark(b) ? LumenColors.accent : LumenColors.Light.accent;

  static ThemeData _build(Brightness brightness) {
    final isDark = _isDark(brightness);
    final scheme = ColorScheme(
      brightness: brightness,
      primary: _accent(brightness),
      onPrimary: isDark ? LumenColors.onAccent : LumenColors.Light.onAccent,
      primaryContainer: isDark ? LumenColors.accentSoft : LumenColors.Light.accentSoft,
      onPrimaryContainer: _accent(brightness),
      secondary: LumenColors.info,
      onSecondary: Colors.white,
      error: LumenColors.danger,
      onError: Colors.white,
      surface: _surface(brightness),
      onSurface: _text(brightness),
      surfaceContainerHighest: overlayOf(brightness),
      outline: _hair(brightness),
      outlineVariant: _hair(brightness),
      shadow: Colors.black,
      scrim: Colors.black,
      inverseSurface: _raise(brightness),
      onInverseSurface: _text(brightness),
    );

    final base = ThemeData(
      useMaterial3: true,
      brightness: brightness,
      colorScheme: scheme,
      scaffoldBackgroundColor: isDark ? LumenColors.void_ : LumenColors.Light.void_,
      canvasColor: isDark ? LumenColors.void_ : LumenColors.Light.void_,
      splashFactory: InkSparkle.splashFactory,
      visualDensity: VisualDensity.standard,
      fontFamilyFallback: const [
        'Inter',
        'PingFang SC',
        'Noto Sans SC',
        'Noto Sans CJK SC',
        'sans-serif',
      ],
    );

    return base.copyWith(
      textTheme: TextTheme(
        displayLarge: LumenType.display.copyWith(color: _text(brightness)),
        titleLarge: LumenType.title.copyWith(color: _text(brightness)),
        titleMedium: LumenType.headline.copyWith(color: _text(brightness)),
        bodyLarge: LumenType.body.copyWith(color: _text(brightness)),
        bodyMedium: LumenType.body.copyWith(color: _text2(brightness)),
        labelLarge: LumenType.label.copyWith(color: _text(brightness)),
        labelSmall: LumenType.caption.copyWith(color: _text3(brightness)),
      ),
      extensions: [
        LumenPalette(
          canvas: isDark ? LumenColors.void_ : LumenColors.Light.void_,
          surface: _surface(brightness),
          raised: _raise(brightness),
          overlay: _overlay(brightness),
          hairline: _hair(brightness),
          textPrimary: _text(brightness),
          textSecondary: _text2(brightness),
          textTertiary: _text3(brightness),
          accent: _accent(brightness),
          accentSoft: isDark ? LumenColors.accentSoft : LumenColors.Light.accentSoft,
        ),
      ],
      dividerTheme: DividerThemeData(color: _hair(brightness), thickness: 1, space: 1),
      iconTheme: IconThemeData(size: 20, color: _text(brightness)),
      appBarTheme: AppBarTheme(
        backgroundColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
        centerTitle: false,
        titleTextStyle: LumenType.headline.copyWith(color: _text(brightness)),
        systemOverlayStyle:
            isDark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark,
      ),
      chipTheme: ChipThemeData(
        backgroundColor: _raise(brightness),
        side: BorderSide(color: _hair(brightness)),
        labelStyle: LumenType.label.copyWith(color: _text(brightness)),
        shape: const StadiumBorder(),
        padding: const EdgeInsets.symmetric(
            horizontal: LumenSpace.md, vertical: LumenSpace.sm),
      ),
      snackBarTheme: SnackBarThemeData(
        backgroundColor: _overlay(brightness),
        contentTextStyle: LumenType.body.copyWith(color: _text(brightness)),
        behavior: SnackBarBehavior.floating,
        shape: const RoundedRectangleBorder(borderRadius: LumenRadius.rMd),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: _raise(brightness),
        surfaceTintColor: Colors.transparent,
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.vertical(top: Radius.circular(LumenRadius.lg)),
        ),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: _overlay(brightness),
        surfaceTintColor: Colors.transparent,
        shape: const RoundedRectangleBorder(borderRadius: LumenRadius.rLg),
      ),
    );
  }

  static Color overlayOf(Brightness b) =>
      _isDark(b) ? LumenColors.surfaceOverlay : LumenColors.Light.surfaceOverlay;
}

/// 自定义语义色集合，组件里用 LumenPalette.of(context) 取。
@immutable
class LumenPalette extends ThemeExtension<LumenPalette> {
  const LumenPalette({
    required this.canvas,
    required this.surface,
    required this.raised,
    required this.overlay,
    required this.hairline,
    required this.textPrimary,
    required this.textSecondary,
    required this.textTertiary,
    required this.accent,
    required this.accentSoft,
  });

  final Color canvas, surface, raised, overlay, hairline;
  final Color textPrimary, textSecondary, textTertiary, accent, accentSoft;

  static LumenPalette of(BuildContext c) =>
      Theme.of(c).extension<LumenPalette>()!;

  @override
  LumenPalette copyWith({
    Color? canvas,
    Color? surface,
    Color? raised,
    Color? overlay,
    Color? hairline,
    Color? textPrimary,
    Color? textSecondary,
    Color? textTertiary,
    Color? accent,
    Color? accentSoft,
  }) =>
      LumenPalette(
        canvas: canvas ?? this.canvas,
        surface: surface ?? this.surface,
        raised: raised ?? this.raised,
        overlay: overlay ?? this.overlay,
        hairline: hairline ?? this.hairline,
        textPrimary: textPrimary ?? this.textPrimary,
        textSecondary: textSecondary ?? this.textSecondary,
        textTertiary: textTertiary ?? this.textTertiary,
        accent: accent ?? this.accent,
        accentSoft: accentSoft ?? this.accentSoft,
      );

  @override
  LumenPalette lerp(ThemeExtension<LumenPalette>? other, double t) {
    if (other is! LumenPalette) return this;
    return LumenPalette(
      canvas: Color.lerp(canvas, other.canvas, t)!,
      surface: Color.lerp(surface, other.surface, t)!,
      raised: Color.lerp(raised, other.raised, t)!,
      overlay: Color.lerp(overlay, other.overlay, t)!,
      hairline: Color.lerp(hairline, other.hairline, t)!,
      textPrimary: Color.lerp(textPrimary, other.textPrimary, t)!,
      textSecondary: Color.lerp(textSecondary, other.textSecondary, t)!,
      textTertiary: Color.lerp(textTertiary, other.textTertiary, t)!,
      accent: Color.lerp(accent, other.accent, t)!,
      accentSoft: Color.lerp(accentSoft, other.accentSoft, t)!,
    );
  }
}