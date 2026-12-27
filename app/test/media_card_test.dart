import 'dart:typed_data';
import 'dart:ui' show PointerDeviceKind;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/media_card.dart';

class _MenuSource extends EmptyMediaSource {
  final watched = <String, bool>{};
  final cleared = <String>[];
  final deleted = <String>[];
  final plays = <(String, bool, bool)>[];

  @override
  SourceCapabilities get caps => const SourceCapabilities(libraryManage: true);

  @override
  Future<List<MediaItem>> collections() async => const [
    MediaItem(id: 'c1', title: '我的合集', type: 'collection'),
  ];

  @override
  Future<void> setWatched(String id, bool watched) async {
    this.watched[id] = watched;
  }

  @override
  Future<void> clearProgress(String id) async {
    cleared.add(id);
  }

  @override
  Future<void> deleteItem(String id) async {
    deleted.add(id);
  }

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    bool fromHere = false,
    String? playlistId,
    String? path,
    int audio = 0,
  }) async {
    plays.add((id, fromStart, fromHere));
  }
}

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

Future<void> _pumpCard(
  WidgetTester tester,
  MediaSource source, {
  bool continueWatching = false,
  MediaItem item = const MediaItem(id: '5', title: '本地影片'),
}) async {
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        app.imageCacheProvider.overrideWithValue(_EmptyCache()),
        mediaSourceProvider.overrideWithValue(source),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: Scaffold(
          body: Center(
            child: SizedBox(
              width: 200,
              height: 320,
              child: MediaCard(item: item, continueWatching: continueWatching),
            ),
          ),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

Future<TestGesture> _hoverCard(WidgetTester tester) async {
  final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
  await mouse.addPointer(location: tester.getCenter(find.byType(MediaCard)));
  await tester.pumpAndSettle();
  addTearDown(mouse.removePointer);
  return mouse;
}

Future<void> _openMenu(WidgetTester tester) async {
  await tester.tap(find.byIcon(Icons.more_horiz));
  await tester.pumpAndSettle();
}

Future<void> _tapMenu(WidgetTester tester, String label) async {
  final target = find.text(label);
  await tester.ensureVisible(target);
  await tester.pumpAndSettle();
  await tester.tap(target);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('the card ⋯ opens an anchored menu, not a centered dialog', (
    tester,
  ) async {
    await _pumpCard(tester, _MenuSource());
    await _hoverCard(tester);
    await _openMenu(tester);

    // Emby-style anchored dropdown: no centered Dialog. The collection is
    // picked from a dialog opened by the single "add to collection" row.
    expect(find.byType(Dialog), findsNothing);
    expect(find.text('播放'), findsOneWidget);
    expect(find.text('由此开始全部播放'), findsOneWidget);
    expect(find.text('添加到播放列表'), findsOneWidget);
    expect(find.text('标记为已播放'), findsOneWidget);
    expect(find.text('移除继续观看'), findsNothing);
    expect(find.text('从媒体库删除'), findsOneWidget);
    expect(find.text('加入合集'), findsOneWidget);
    expect(find.text('编辑元数据'), findsOneWidget);
    expect(find.text('编辑图像'), findsOneWidget);
    expect(find.text('我的合集'), findsNothing);

    await _tapMenu(tester, '加入合集');
    expect(find.byType(Dialog), findsOneWidget);
    expect(find.text('我的合集'), findsOneWidget);
  });

  testWidgets('the ⋯ menu opens the metadata editor', (tester) async {
    await _pumpCard(tester, _MenuSource());
    await _hoverCard(tester);
    await _openMenu(tester);
    final target = find.text('编辑元数据');
    await tester.ensureVisible(target);
    await tester.pumpAndSettle();
    await tester.tap(target);
    // The editor autofocuses a text field, whose cursor blink keeps
    // pumpAndSettle busy forever; pump fixed frames instead.
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));

    expect(find.byType(Dialog), findsOneWidget);
    expect(find.text('标题'), findsOneWidget);
    expect(find.text('年份'), findsOneWidget);
    expect(find.text('简介'), findsOneWidget);
  });

  testWidgets('play and play-from-here use the expected queue flags', (
    tester,
  ) async {
    final source = _MenuSource();
    await _pumpCard(
      tester,
      source,
      item: const MediaItem(
        id: '5',
        title: '本地影片',
        positionSeconds: 30,
        durationSeconds: 100,
      ),
    );
    await _hoverCard(tester);

    await _openMenu(tester);
    await _tapMenu(tester, '播放');
    await _openMenu(tester);
    await _tapMenu(tester, '由此开始全部播放');

    expect(source.plays, [('5', false, false), ('5', false, true)]);
  });

  testWidgets('continue-watching menu removes progress and delete confirms', (
    tester,
  ) async {
    final source = _MenuSource();
    await _pumpCard(
      tester,
      source,
      continueWatching: true,
      item: const MediaItem(
        id: '5',
        title: '本地影片',
        played: true,
        positionSeconds: 30,
        durationSeconds: 100,
      ),
    );
    await _hoverCard(tester);

    await _openMenu(tester);
    expect(find.text('移除继续观看'), findsOneWidget);
    await _tapMenu(tester, '移除继续观看');
    // Clearing progress must not unwatch: the watched flag stays untouched.
    expect(source.cleared, ['5']);
    expect(source.watched, isEmpty);

    await _openMenu(tester);
    await _tapMenu(tester, '从媒体库删除');
    expect(find.byType(Dialog), findsOneWidget);
    expect(find.textContaining('源文件不会被删除'), findsOneWidget);
    await tester.tap(find.text('删除'));
    await tester.pumpAndSettle();
    expect(source.deleted, ['5']);
  });

  testWidgets(
    'watched item with rewatch progress resumes instead of restarting',
    (tester) async {
      final source = _MenuSource();
      await _pumpCard(
        tester,
        source,
        item: const MediaItem(
          id: '5',
          title: '本地影片',
          played: true,
          positionSeconds: 30,
          durationSeconds: 100,
        ),
      );
      await _hoverCard(tester);
      await _openMenu(tester);
      await _tapMenu(tester, '播放');
      expect(source.plays, [('5', false, false)]);
    },
  );

  testWidgets('watched item without progress starts from the beginning', (
    tester,
  ) async {
    final source = _MenuSource();
    await _pumpCard(
      tester,
      source,
      item: const MediaItem(id: '5', title: '本地影片', played: true),
    );
    await _hoverCard(tester);
    await _openMenu(tester);
    await _tapMenu(tester, '播放');
    expect(source.plays, [('5', true, false)]);
  });
  testWidgets('a watchlog-only card is a reminder, not playable', (
    tester,
  ) async {
    final source = _MenuSource();
    await _pumpCard(
      tester,
      source,
      item: const MediaItem(
        id: '-2',
        title: '外部影片',
        year: 2024,
        watchlogOnly: true,
        watchedExternally: true,
      ),
    );
    // Subtitle carries the watch-log tag.
    expect(find.textContaining('观影记录'), findsOneWidget);
    await _hoverCard(tester);
    // No play / watched / favorite / menu actions on a file-less card.
    expect(find.byIcon(Icons.more_horiz), findsNothing);
    expect(find.byIcon(Icons.play_arrow_rounded), findsNothing);

    await tester.tap(find.byType(MediaCard));
    await tester.pumpAndSettle();
    expect(find.textContaining('本地没有文件'), findsOneWidget);
    expect(source.plays, isEmpty);
  });
}
