import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/local/edit_metadata_dialog.dart';

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _RecordingClient extends ApiClient {
  _RecordingClient() : super(baseUrl: 'http://test/', language: 'zh');

  final List<(String, Object?)> posts = [];

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    return {'status': 'ok'} as T;
  }
}

const _series = MediaItem(
  id: '7',
  title: '示例剧',
  type: 'series',
  year: 2001,
  endYear: 2003,
  status: 'Ended',
  rating: 8.5,
  runtimeMinutes: 45,
  certification: 'TV-14',
  overview: '旧简介',
  tmdbId: 12345,
  genres: ['剧情', '动作'],
  people: [MediaPerson(name: '张三', role: '导演')],
);

Future<_RecordingClient> _openEditor(
  WidgetTester tester, {
  MediaItem item = _series,
}) async {
  final client = _RecordingClient();
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        apiClientProvider.overrideWithValue(client),
        app.imageCacheProvider.overrideWithValue(_EmptyCache()),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: Builder(
          builder: (context) => Scaffold(
            body: Center(
              child: ElevatedButton(
                onPressed: () => showEditMetadataDialog(context, item),
                child: const Text('open'),
              ),
            ),
          ),
        ),
      ),
    ),
  );
  await tester.tap(find.text('open'));
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 300));
  return client;
}

void main() {
  testWidgets('metadata editor shows the available fields and saves them', (
    tester,
  ) async {
    final client = await _openEditor(tester);

    expect(find.text('标题'), findsOneWidget);
    expect(find.text('年份'), findsOneWidget);
    expect(find.text('结束年份'), findsOneWidget);
    expect(find.text('TMDB 评分'), findsOneWidget);
    expect(find.text('我的评分'), findsOneWidget);
    expect(find.text('官方分级'), findsOneWidget);
    expect(find.text('外部标识符'), findsOneWidget);
    expect(find.text('TMDB 编号'), findsOneWidget);
    expect(find.text('类型'), findsOneWidget);
    expect(find.text('人物'), findsOneWidget);
    expect(find.text('张三'), findsOneWidget);
    expect(find.text('剧照'), findsNothing);

    final save = tester.widget<LumenButton>(
      find.widgetWithText(LumenButton, '保存'),
    );
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pumpAndSettle();

    expect(client.posts.length, 1);
    final (path, body) = client.posts.single;
    expect(path, 'api/local/item/metadata');
    expect(body, {
      'id': 7,
      'title': '示例剧',
      'year': 2001,
      'end_year': 2003,
      'status': 'Ended',
      'rating': 8.5,
      'user_rating': 0,
      'runtime': 45,
      'certification': 'TV-14',
      'overview': '旧简介',
      'tmdb_id': 12345,
      'genres': ['剧情', '动作'],
      'people': [
        {'name': '张三', 'role': '导演'},
      ],
    });
    expect(save.onPressed, isNotNull);
  });

  testWidgets('metadata editor rejects an empty title', (tester) async {
    final client = await _openEditor(tester);
    await tester.enterText(find.byType(LumenTextField).first, '   ');
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pump();
    expect(find.text('标题不能为空'), findsOneWidget);
    expect(client.posts, isEmpty);
  });

  testWidgets('my rating is submitted separately from the TMDB rating', (
    tester,
  ) async {
    final client = await _openEditor(tester);
    const userRatingKey = ValueKey('edit-metadata-user-rating');
    expect(find.byKey(userRatingKey), findsOneWidget);
    await tester.enterText(find.byKey(userRatingKey), '8');
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pumpAndSettle();

    expect(client.posts.length, 1);
    final body = client.posts.single.$2 as Map<String, Object?>;
    expect(body['user_rating'], 8);
    expect(body['rating'], 8.5);
  });

  testWidgets('my rating is prefilled and rejects an out-of-range value', (
    tester,
  ) async {
    final client = await _openEditor(
      tester,
      item: const MediaItem(
        id: '7',
        title: '示例剧',
        type: 'series',
        rating: 8.5,
        userRating: 8,
      ),
    );
    const userRatingKey = ValueKey('edit-metadata-user-rating');
    final field = tester.widget<LumenTextField>(find.byKey(userRatingKey));
    expect(field.controller?.text, '8');

    await tester.enterText(find.byKey(userRatingKey), '11');
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pump();
    expect(find.text('我的评分需为 0–10 的整数'), findsOneWidget);
    expect(client.posts, isEmpty);
  });

  testWidgets('clearing my rating sends 0 and keeps the TMDB rating', (
    tester,
  ) async {
    final client = await _openEditor(
      tester,
      item: const MediaItem(
        id: '7',
        title: '示例剧',
        type: 'movie',
        rating: 8.5,
        userRating: 8,
      ),
    );
    await tester.enterText(
      find.byKey(const ValueKey('edit-metadata-user-rating')),
      '',
    );
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pumpAndSettle();

    final body = client.posts.single.$2 as Map<String, Object?>;
    expect(body['user_rating'], 0);
    expect(body['rating'], 8.5);
  });
}
