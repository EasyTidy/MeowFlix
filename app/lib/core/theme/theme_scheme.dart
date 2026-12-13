import 'dart:ui' show Brightness;

/// The four fixed `ui.theme` colour schemes.
///
/// Two dark schemes keep the copper-gold accent; two light schemes use the
/// indigo accent from `docs/design/light-full.html`. The default is
/// [darkGold] (`docs/design/dark-gold.html`).
enum MeowTheme {
  darkGold('dark_gold', Brightness.dark),
  darkWarm('dark_warm', Brightness.dark),
  lightFull('light_full', Brightness.light),
  lightWarm('light_warm', Brightness.light),
  oled('oled', Brightness.dark);

  const MeowTheme(this.id, this.brightness);

  /// Value stored in `ui.theme`.
  final String id;
  final Brightness brightness;

  bool get isDark => brightness == Brightness.dark;

  static const fallback = MeowTheme.darkGold;

  static const all = [darkGold, darkWarm, lightFull, lightWarm, oled];

  /// Resolves a `ui.theme` value, including the pre-four-scheme
  /// `auto` / `light` / `dark` values so an old config or an older daemon
  /// still lands on the closest scheme.
  static MeowTheme fromId(String? id) => switch (id) {
    'dark_gold' => darkGold,
    'dark_warm' => darkWarm,
    'light_full' => lightFull,
    'light_warm' => lightWarm,
    'oled' => oled,
    // Legacy values: keep the previous look.
    'dark' => darkWarm,
    'light' => lightWarm,
    // auto / empty / unknown: the new default.
    _ => fallback,
  };
}
