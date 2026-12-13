import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';

void main() {
  test('copyWith applies overrides and keeps the rest', () {
    final tokens = MeowTokens.dark.copyWith(
      bg: const Color(0xFF010203),
      accentText: const Color(0xFF112233),
    );
    expect(tokens.bg, const Color(0xFF010203));
    expect(tokens.accentText, const Color(0xFF112233));
    expect(tokens.text, MeowTokens.dark.text);
    expect(tokens.stageInk, MeowTokens.dark.stageInk);
  });

  test('the theme carries the tokens and the type scale', () {
    final theme = meowTheme(MeowTheme.darkWarm);
    final tokens = theme.extension<MeowTokens>()!;
    expect(tokens.bg, MeowTokens.dark.bg);
    expect(tokens.accentText, MeowTokens.dark.accentText);
    expect(theme.textTheme.bodyLarge?.fontSize, MeowTokens.textBase);
    // Lumen：display = 32，chip label = 13（不再是旧的 40 / 11）。
    expect(theme.textTheme.displayLarge?.fontSize, MeowTokens.textXl);
    expect(theme.chipTheme.labelStyle?.fontSize, MeowTokens.textSm);
    expect(theme.scrollbarTheme.thumbColor?.resolve({}), isNotNull);
  });

  group('resolveAppFont', () {
    test('defaults to the bundled Source Han Sans on Windows', () {
      final font = resolveAppFont('', platform: TargetPlatform.windows);
      expect(font.family, bundledFontFamily);
      expect(font.fallback, contains(bundledFontFamily));
    });

    test('maps the curated system faces on Windows', () {
      expect(
        resolveAppFont('microsoft_yahei', platform: TargetPlatform.windows).family,
        'Microsoft YaHei UI',
      );
      expect(
        resolveAppFont('simsun', platform: TargetPlatform.windows).family,
        'SimSun',
      );
      expect(
        resolveAppFont('fangsong', platform: TargetPlatform.windows).family,
        'FangSong',
      );
    });

    test('unknown Windows values fall back to the bundled font', () {
      expect(
        resolveAppFont('not-a-font', platform: TargetPlatform.windows).family,
        bundledFontFamily,
      );
    });

    test('ignores the setting on other platforms', () {
      expect(
        resolveAppFont('microsoft_yahei', platform: TargetPlatform.macOS).family,
        'PingFang SC',
      );
      expect(
        resolveAppFont('', platform: TargetPlatform.linux).family,
        'Noto Sans CJK SC',
      );
    });
  });
}
