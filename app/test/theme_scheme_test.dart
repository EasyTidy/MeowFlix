import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/theme/lumen.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';

void main() {
  test('ui.theme ids map to the four fixed schemes', () {
    expect(MeowTheme.fromId('dark_gold'), MeowTheme.darkGold);
    expect(MeowTheme.fromId('dark_warm'), MeowTheme.darkWarm);
    expect(MeowTheme.fromId('light_full'), MeowTheme.lightFull);
    expect(MeowTheme.fromId('light_warm'), MeowTheme.lightWarm);
    expect(MeowTheme.fromId('oled'), MeowTheme.oled);
    expect(MeowTheme.all, hasLength(5));
    // Legacy values keep the previous look; auto/empty use the new default.
    expect(MeowTheme.fromId('dark'), MeowTheme.darkWarm);
    expect(MeowTheme.fromId('light'), MeowTheme.lightWarm);
    expect(MeowTheme.fromId('auto'), MeowTheme.darkGold);
    expect(MeowTheme.fromId(null), MeowTheme.darkGold);
    expect(MeowTheme.fromId('sepia'), MeowTheme.darkGold);
  });

  test('the default scheme is the neutral dark + gold from dark-gold.html', () {
    final p = LumenPalette.paletteFor(MeowTheme.darkGold);
    expect(p.canvas, const Color(0xFF0F0F0F));
    expect(p.surface, const Color(0xFF161616));
    expect(p.accent, const Color(0xFFE8B45F));
    expect(p.onAccent, const Color(0xFF1A1611));
  });

  test('the light schemes use the indigo accent and keep gold rating stars', () {
    for (final scheme in [MeowTheme.lightFull, MeowTheme.lightWarm]) {
      final p = LumenPalette.paletteFor(scheme);
      expect(p.accent, const Color(0xFF3B3FA8));
      expect(p.onAccent, const Color(0xFFFFFFFF));
      expect(p.star, const Color(0xFFD9A441));
    }
    // The two dark schemes keep the copper-gold accent.
    for (final scheme in [MeowTheme.darkGold, MeowTheme.darkWarm]) {
      expect(LumenPalette.paletteFor(scheme).accent, const Color(0xFFE8B45F));
    }
  });

  test('the OLED scheme is pure black with a brighter gold accent', () {
    final p = LumenPalette.paletteFor(MeowTheme.oled);
    expect(p.canvas, const Color(0xFF000000));
    expect(p.surface, const Color(0xFF050505));
    expect(p.accent, const Color(0xFFF2C46B));
    expect(p.onAccent, const Color(0xFF14100A));
    expect(p.star, const Color(0xFFF2C46B));
  });

  test('meowTheme attaches the palette for the chosen scheme', () {
    final theme = meowTheme(MeowTheme.lightFull);
    final palette = theme.extension<LumenPalette>();
    expect(palette, same(LumenPalette.paletteFor(MeowTheme.lightFull)));
    expect(theme.brightness, Brightness.light);
    expect(theme.scaffoldBackgroundColor, palette!.canvas);
    expect(theme.colorScheme.primary, palette.accent);
  });
}
