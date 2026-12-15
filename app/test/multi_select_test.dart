import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/shell/multi_select_bar.dart';

/// A source that records the batch actions the bar sends.
class _RecordingSource extends EmptyMediaSource {
  final favorites = <String>[];
  final watched = <String>[];

  @override
  SourceCapabilities get caps => const SourceCapabilities(favorites: true);

  @override
  Future<void> setFavorite(String id, bool value) async {
    if (value) favorites.add(id);
  }

  @override
  Future<void> setWatched(String id, bool value) async {
    if (value) watched.add(id);
  }
}

Future<ProviderContainer> _pumpBar(
  WidgetTester tester,
  _RecordingSource source,
) async {
  final container = ProviderContainer(
    overrides: [
      i18nProvider.overrideWithValue(I18n('zh')),
      mediaSourceProvider.overrideWithValue(source),
    ],
  );
  addTearDown(container.dispose);
  container.read(multiSelectProvider.notifier).start('5');
  container.read(multiSelectProvider.notifier).toggle('9');
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: MultiSelectBar()),
      ),
    ),
  );
  await tester.pump();
  return container;
}

void main() {
  testWidgets('multi-select can favorite every selected card', (tester) async {
    final source = _RecordingSource();
    await _pumpBar(tester, source);

    expect(find.text('已选 2 项'), findsOneWidget);
    await tester.tap(find.text('收藏'));
    await tester.pumpAndSettle();

    expect(source.favorites, unorderedEquals(['5', '9']));
    expect(source.watched, isEmpty);
  });

  testWidgets('multi-select can mark every selected card played',
      (tester) async {
    final source = _RecordingSource();
    await _pumpBar(tester, source);

    await tester.tap(find.text('标记已播放'));
    await tester.pumpAndSettle();

    expect(source.watched, unorderedEquals(['5', '9']));
    expect(source.favorites, isEmpty);
  });
}
