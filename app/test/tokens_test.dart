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
    final theme = meowTheme(Brightness.dark);
    expect(theme.extension<MeowTokens>(), MeowTokens.dark);
    expect(theme.textTheme.bodyLarge?.fontSize, MeowTokens.textBase);
    // Lumen：display = 32，chip label = 13（不再是旧的 40 / 11）。
    expect(theme.textTheme.displayLarge?.fontSize, MeowTokens.textXl);
    expect(theme.chipTheme.labelStyle?.fontSize, MeowTokens.textSm);
    expect(theme.scrollbarTheme.thumbColor?.resolve({}), isNotNull);
  });
}
