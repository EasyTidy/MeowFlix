import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';

void main() {
  group('registry', () {
    test('ships the source and fallback languages', () {
      expect(
        I18n.supportedLanguages,
        containsAll([sourceLanguage, fallbackLanguage]),
      );
    });

    test('no language has keys the source does not', () {
      I18n.extraKeys.forEach((language, keys) {
        expect(keys, isEmpty, reason: '$language has unknown keys: $keys');
      });
    });

    test('the source language is complete and non-empty', () {
      final source = translations[sourceLanguage]!;
      expect(source, isNotEmpty);
      for (final entry in source.entries) {
        expect(
          entry.value.trim(),
          isNotEmpty,
          reason: '$sourceLanguage ${entry.key}',
        );
      }
    });

    test('the fallback language is complete and non-empty', () {
      expect(I18n.missingKeys[fallbackLanguage], isEmpty);
      for (final entry in translations[fallbackLanguage]!.entries) {
        expect(
          entry.value.trim(),
          isNotEmpty,
          reason: '$fallbackLanguage ${entry.key}',
        );
      }
    });

    test('the source language reports no gap of its own', () {
      expect(I18n.missingKeys[sourceLanguage], isNull);
    });

    test('every language has non-empty values', () {
      for (final language in translations.entries) {
        for (final entry in language.value.entries) {
          expect(
            entry.value.trim(),
            isNotEmpty,
            reason: '${language.key} ${entry.key}',
          );
        }
      }
    });

    test('keys are dot-separated identifiers in every language', () {
      final pattern = RegExp(r'^[a-z][a-zA-Z0-9]*(\.[a-zA-Z0-9]+)+$');
      for (final language in translations.entries) {
        for (final key in language.value.keys) {
          expect(pattern.hasMatch(key), isTrue, reason: '${language.key} $key');
        }
      }
    });
  });

  group('resolveLanguage', () {
    test('keeps a registered tag', () {
      expect(I18n.resolveLanguage('en'), 'en');
      expect(I18n.resolveLanguage('zh'), 'zh');
    });

    test('maps region tags to their base language', () {
      expect(I18n.resolveLanguage('zh-CN'), 'zh');
      expect(I18n.resolveLanguage('en_US'), 'en');
      expect(I18n.resolveLanguage('ZH-hans'), 'zh');
    });

    test('keeps unknown tags so t() can fall back', () {
      // `xx` is a private-use tag: it must stay unknown as languages get added.
      expect(I18n.resolveLanguage('xx'), 'xx');
    });

    test('auto resolves to a registered language', () {
      expect(I18n.supportedLanguages, contains(I18n.resolveLanguage('auto')));
    });
  });

  group('t', () {
    test('returns the requested language', () {
      expect(I18n('zh').t('nav.movies'), '电影');
      expect(I18n('en').t('nav.movies'), 'Movies');
    });

    test('an unregistered language falls back to English', () {
      expect(I18n('xx').t('nav.movies'), 'Movies');
    });

    test('a region tag translates like its base language', () {
      expect(I18n('zh-CN').t('nav.home'), '首页');
      expect(I18n('en-GB').t('nav.home'), 'Home');
    });

    test('unknown keys fail the debug assertion', () {
      expect(() => I18n('zh').t('nav.nope'), throwsAssertionError);
    });

    test('every key resolves in every complete language', () {
      for (final language in translations.entries) {
        final i18n = I18n(language.key);
        for (final key in I18n.keys) {
          expect(
            i18n.t(key).trim(),
            isNotEmpty,
            reason: '${language.key} $key',
          );
        }
      }
    });
  });
}
