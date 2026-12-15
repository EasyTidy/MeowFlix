import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/features/settings/settings_draft.dart';

void main() {
  const document = ConfigDocument(
    config: {
      'ui': {'enabled': true, 'theme': 'auto'},
      'library': {'nav_genres': <String>['动作']},
    },
    exists: true,
    revision: 'r1',
  );

  test('tracks edits and only sends the owned sections', () {
    final draft = SettingsDraft(document, ['ui']);
    expect(draft.dirty, isFalse);

    draft.set('ui', 'theme', 'dark');
    expect(draft.dirty, isTrue);
    expect(draft.changedSections(), {
      'ui': {'enabled': true, 'theme': 'dark'},
    });

    draft.markSaved();
    expect(draft.dirty, isFalse);
  });

  test('comma-separated lists drop empties', () {
    final draft = SettingsDraft(document, ['library']);
    draft.setComma('library', 'nav_genres', ' 动作, 剧情 ,, ');
    expect(draft.getList('library', 'nav_genres'), ['动作', '剧情']);
  });

  test('typed getters fall back on a missing or wrong value', () {
    final draft = SettingsDraft(document, ['ui']);
    expect(draft.get('ui', 'enabled', false), isTrue);
    expect(draft.get('ui', 'missing', 'x'), 'x');
    expect(draft.getInt('ui', 'enabled', 0), 0);
  });
}
