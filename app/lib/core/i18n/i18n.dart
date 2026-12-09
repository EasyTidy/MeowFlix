/// Translation tables keyed by stable identifiers (`nav.home`, `grid.empty`).
///
/// The key is deliberately *not* the Chinese text. With Chinese keys, a stray
/// full-width space or a reworded label silently becomes a "missing key" and
/// leaks Chinese into the English UI. A stable key keeps copy and call sites
/// independent, and a typo fails the debug assertion in [I18n.t] instead of
/// rendering the key.
///
/// ## Adding a language
///
/// 1. Copy `translations/en.dart` to `translations/<tag>.dart` and translate
///    the values (keys stay in English). Partial is fine — untranslated keys
///    fall back to English.
/// 2. Add one line to [translations]: `'<tag>': xxMessages`.
/// 3. Run `flutter test test/i18n_test.dart`; nothing else needs editing.
///
/// ## Lookup order
///
/// requested language -> [fallbackLanguage] (English) -> [sourceLanguage]
/// (Chinese) -> the key itself (release only). Chinese is the source, so a
/// half-finished translation still reads as real copy, never as `nav.home`.
///
/// Region tags resolve to their base language (`zh-CN` -> `zh`, `pt_BR` ->
/// `pt`), and `auto` follows the platform locale. Unknown tags are kept as-is
/// and translate through the fallback chain, so a contributor can ship a new
/// language's file before the daemon knows about it.
///
/// ## Why not ARB / `gen_l10n`
///
/// The app needs no plurals, no gender and no runtime `BuildContext` lookup:
/// one flat key per string is enough, and it keeps the tables reviewable in a
/// plain diff. The keys are already stable identifiers, so moving to ARB later
/// is a storage change, not a call-site change.
library;

import 'dart:ui' show PlatformDispatcher;

import 'translations/en.dart';
import 'translations/zh.dart';

/// Language tag -> table. The source language must be complete, the fallback
/// language must be complete, every other language may be partial.
const Map<String, Map<String, String>> translations = {
  'zh': zhMessages,
  'en': enMessages,
};

/// The language the copy is written in; every key must exist here.
const String sourceLanguage = 'zh';

/// Used when the requested language has no entry for a key.
const String fallbackLanguage = 'en';

class I18n {
  I18n(this.language);

  /// Any language tag (`zh`, `en`, `ja`, `zh-CN`), or `auto` for the platform.
  final String language;

  /// The language actually used, after resolving `auto` and region tags.
  late final String languageCode = resolveLanguage(language);

  late final Map<String, String> _table =
      translations[languageCode] ?? const <String, String>{};

  /// Every key, taken from the source language.
  static Iterable<String> get keys => translations[sourceLanguage]!.keys;

  /// Every registered language tag.
  static Iterable<String> get supportedLanguages => translations.keys;

  /// Keys each language is missing, relative to [sourceLanguage]. Empty for a
  /// complete table; a partial translation reports what is left to do.
  static Map<String, Set<String>> get missingKeys => {
        for (final entry in translations.entries)
          if (entry.key != sourceLanguage)
            entry.key: translations[sourceLanguage]!
                .keys
                .where((key) => !entry.value.containsKey(key))
                .toSet(),
      };

  /// Keys a language has that [sourceLanguage] does not — usually a typo, and
  /// the reason `i18n_test.dart` fails on them.
  static Map<String, Set<String>> get extraKeys => {
        for (final entry in translations.entries)
          entry.key: entry.value.keys
              .where((key) => !translations[sourceLanguage]!.containsKey(key))
              .toSet(),
      };

  /// Resolves `auto` and region tags to a table key. Unknown tags are returned
  /// unchanged so [t] can fall back instead of guessing.
  static String resolveLanguage(String language) {
    final tag = language.trim().toLowerCase();
    if (tag.isEmpty || tag == 'auto') {
      return _match(PlatformDispatcher.instance.locale.languageCode);
    }
    return _match(tag);
  }

  static String _match(String tag) {
    if (translations.containsKey(tag)) return tag;
    final base = tag.split(RegExp(r'[-_]')).first;
    return translations.containsKey(base) ? base : tag;
  }

  /// Translates [key]. Unknown keys fail loudly in debug and fall back to the
  /// key itself in release, so a typo cannot hide behind a silent default.
  ///
  /// `{name}` placeholders in the copy are replaced from [args], so a language
  /// can put the number where its own grammar needs it:
  ///
  /// ```dart
  /// i18n.t('detail.season', {'n': 3}); // 第 3 季 / Season 3
  /// ```
  String t(String key, [Map<String, Object?>? args]) {
    final raw = _table[key] ??
        translations[fallbackLanguage]![key] ??
        translations[sourceLanguage]![key];
    assert(raw != null, 'Unknown i18n key: "$key"');
    if (raw == null) return key;
    if (args == null) return raw;
    var value = raw;
    for (final entry in args.entries) {
      value = value.replaceAll('{${entry.key}}', '${entry.value}');
    }
    return value;
  }
}
