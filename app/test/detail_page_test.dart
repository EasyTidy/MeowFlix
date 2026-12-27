import 'dart:typed_data';

import 'package:flutter/gestures.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/core/widgets/media_card.dart';
import 'package:meowflix_ui/features/detail/detail_page.dart';

const _series = MediaDetail(
  item: MediaItem(
    id: '7',
    title: '示例剧',
    type: 'series',
    year: 2020,
    overview: '一句简介',
    rating: 8.1,
    runtimeMinutes: 45,
    status: 'Continuing',
    genres: ['剧情'],
    people: [MediaPerson(name: '张三', role: '导演')],
    paths: ['D:\\Shows\\Demo'],
  ),
  episodes: [
    MediaItem(id: '11', title: '试播集', type: 'episode', season: 1, episode: 1),
    MediaItem(
      id: '12',
      title: '第二集',
      type: 'episode',
      season: 1,
      episode: 2,
      played: true,
    ),
    MediaItem(id: '21', title: '第二季首集', type: 'episode', season: 2, episode: 1),
  ],
);

class _DetailSource extends EmptyMediaSource {
  _DetailSource(this.result, {this.seasonEpisodes = const []});

  final MediaDetail? result;
  final List<MediaItem> seasonEpisodes;
  final List<String> played = [];
  final List<String> choices = [];
  final List<String> watched = [];
  final List<String> favorites = [];

  @override
  Future<MediaDetail?> detail(String id) async => result;

  @override
  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId}) async =>
      seasonEpisodes;

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    bool fromHere = false,
    String? playlistId,
    String? path,
    int audio = 0,
  }) async {
    played.add('$id/$fromStart');
    choices.add('${path ?? ''}/$audio');
  }

  @override
  Future<MediaInfo> mediaInfo(String id, {String? path}) async {
    return const MediaInfo(
      file: 'D:\\Shows\\Demo\\E01.mkv',
      versions: [
        MediaVersion(path: 'D:\\Shows\\Demo\\E01.mkv', name: 'E01'),
        MediaVersion(path: 'D:\\Shows\\Demo\\E01.1080p.mkv', name: 'E01 1080p'),
      ],
      audio: [
        AudioTrack(id: 1, index: 1, codec: 'aac', channels: 2, language: 'eng'),
        AudioTrack(
          id: 2,
          index: 2,
          codec: 'eac3',
          channels: 6,
          language: 'chi',
          defaultTrack: true,
        ),
      ],
      chapters: [
        MediaChapter(start: 0, title: '开场'),
        MediaChapter(start: 600, title: '第二幕'),
      ],
      probeOk: true,
    );
  }

  @override
  Future<void> setWatched(String id, bool watched) async {
    this.watched.add('$id/$watched');
  }

  @override
  Future<void> setFavorite(String id, bool favorite) async {
    favorites.add('$id/$favorite');
  }

  @override
  Uri imageUrl(ImageRef ref, {int? width}) =>
      Uri.parse('http://test/${ref.path}');
}

/// No bytes, so the page paints its placeholder tiles instead of dialling out.
class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _FlagsClient extends ApiClient {
  _FlagsClient() : super(baseUrl: 'http://test/', language: 'zh');

  final List<(String, Object?)> posts = [];
  ApiException? failure;

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    final fail = failure;
    if (fail != null) throw fail;
    return <String, dynamic>{'status': 'ok'} as T;
  }
}

Future<_DetailSource> _pump(
  WidgetTester tester, {
  MediaDetail detail = _series,
  String id = '7',
  List<MediaItem> seasonEpisodes = const [],
  _FlagsClient? client,
}) async {
  final source = _DetailSource(detail, seasonEpisodes: seasonEpisodes);
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        mediaSourceProvider.overrideWithValue(source),
        apiClientProvider.overrideWithValue(client ?? _FlagsClient()),
        app.imageCacheProvider.overrideWithValue(_EmptyCache()),
        i18nProvider.overrideWithValue(I18n('zh')),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        // Scaffold supplies the Material ancestor the ink wells and the
        // selectable file paths need.
        home: Scaffold(body: DetailPage(id: id)),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return source;
}

void main() {
  testWidgets('renders the item, the cast and the first unwatched season', (
    tester,
  ) async {
    await _pump(tester);

    expect(find.text('示例剧'), findsOneWidget);
    expect(find.text('2020'), findsOneWidget);
    expect(find.text('45 分钟'), findsOneWidget);
    expect(find.text('Continuing'), findsOneWidget);
    expect(find.text('剧情'), findsOneWidget);
    expect(find.text('一句简介'), findsOneWidget);
    // Cast and files sections come from the detail endpoint.
    expect(find.text('演职员'), findsOneWidget);
    expect(find.text('张三'), findsOneWidget);
    expect(find.text('文件'), findsOneWidget);
    expect(find.text('D:\\Shows\\Demo'), findsOneWidget);
    // Season 1 has the first unwatched episode, so it is the one shown.
    expect(find.text('第 1 季'), findsOneWidget);
    expect(find.text('第 2 季'), findsOneWidget);
    expect(find.text('试播集'), findsOneWidget);
    expect(find.text('第二集'), findsOneWidget);
    expect(find.text('第二季首集'), findsNothing);
  });

  testWidgets('switching season swaps the episode list', (tester) async {
    await _pump(tester);

    // The media-options block above the seasons can push it out of the
    // 600px test viewport.
    await tester.ensureVisible(find.text('第 2 季'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('第 2 季'));
    await tester.pumpAndSettle();

    expect(find.text('第二季首集'), findsOneWidget);
    expect(find.text('试播集'), findsNothing);
  });

  testWidgets('a started series shows resume and play-from-start', (
    tester,
  ) async {
    final source = await _pump(tester);

    expect(find.text('继续播放'), findsOneWidget);
    expect(find.text('从头播放'), findsOneWidget);
    await tester.tap(find.text('继续播放'));
    await tester.pumpAndSettle();
    expect(source.played, ['7/false']);

    await tester.tap(find.byKey(const Key('detail-play-from-start')));
    await tester.pumpAndSettle();
    expect(source.played, ['7/false', '7/true']);
  });

  testWidgets('a fully watched series shows Play and starts from episode 1', (
    tester,
  ) async {
    const finished = MediaDetail(
      item: MediaItem(id: '7', title: '示例剧', type: 'series'),
      episodes: [
        MediaItem(
          id: '11',
          title: '试播集',
          type: 'episode',
          season: 1,
          episode: 1,
          played: true,
        ),
        MediaItem(
          id: '12',
          title: '第二集',
          type: 'episode',
          season: 1,
          episode: 2,
          played: true,
        ),
      ],
    );
    final source = await _pump(tester, detail: finished);

    expect(find.byKey(const Key('detail-play')), findsOneWidget);
    expect(find.text('继续播放'), findsNothing);
    expect(find.text('从头播放'), findsNothing);
    await tester.tap(find.byKey(const Key('detail-play')));
    await tester.pumpAndSettle();
    expect(source.played, ['7/true']);
  });

  testWidgets('watched episodes show the Played badge', (tester) async {
    await _pump(tester);
    expect(find.byKey(const Key('episode-played-12')), findsOneWidget);
    expect(find.byKey(const Key('episode-played-11')), findsNothing);
    expect(find.text('已播放'), findsOneWidget);
  });

  testWidgets('tapping an episode row opens that episode detail page', (
    tester,
  ) async {
    final source = _DetailSource(_series);
    final router = GoRouter(
      initialLocation: '/item/7',
      routes: [
        GoRoute(
          path: '/item/:id',
          builder: (_, state) =>
              Scaffold(body: DetailPage(id: state.pathParameters['id'] ?? '')),
        ),
      ],
    );
    addTearDown(router.dispose);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          mediaSourceProvider.overrideWithValue(source),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp.router(
          theme: meowTheme(MeowTheme.darkWarm),
          routerConfig: router,
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.ensureVisible(find.text('试播集'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('试播集'));
    await tester.pumpAndSettle();
    expect(router.routerDelegate.currentConfiguration.uri.path, '/item/11');
    expect(
      source.played,
      isEmpty,
      reason: 'row tap opens detail, not playback',
    );
  });

  testWidgets('episode play icon is a real button and plays that episode', (
    tester,
  ) async {
    final source = await _pump(tester);

    // The trailing play glyph next to the edit-intro button is a real
    // button with a tooltip, not a decorative icon.
    final play = find.byTooltip('播放').first;
    await tester.ensureVisible(play);
    await tester.pumpAndSettle();
    await tester.tap(play);
    await tester.pumpAndSettle();
    expect(source.played, ['11/true']);
  });

  testWidgets('episode detail shows More from season with sibling cards', (
    tester,
  ) async {
    const ep1 = MediaItem(
      id: '11',
      title: '试播集',
      type: 'episode',
      season: 1,
      episode: 1,
      seriesId: '7',
      seriesName: '示例剧',
    );
    const siblings = [
      ep1,
      MediaItem(id: '12', title: '第二集', type: 'episode', season: 1, episode: 2),
      MediaItem(
        id: '21',
        title: '第二季首集',
        type: 'episode',
        season: 2,
        episode: 1,
      ),
    ];
    await _pump(
      tester,
      id: '11',
      detail: const MediaDetail(item: ep1),
      seasonEpisodes: siblings,
    );

    await tester.ensureVisible(find.text('更多来自 第1季'));
    await tester.pumpAndSettle();
    expect(find.text('更多来自 第1季'), findsOneWidget);
    // The current episode is not repeated in its own shelf; other seasons are
    // filtered out by the provider.
    expect(find.text('2. 第二集'), findsOneWidget);
    expect(find.text('1. 试播集'), findsNothing);
    expect(find.text('第二季首集'), findsNothing);
    final card = tester.widget<MediaCard>(find.byType(MediaCard).first);
    expect(card.onPlay, isNotNull, reason: 'hover play must be wired');
  });

  testWidgets('hovering an episode row reveals a thumbnail play button', (
    tester,
  ) async {
    final source = await _pump(tester);
    final row = find.text('试播集');
    await tester.ensureVisible(row);
    await tester.pumpAndSettle();

    final gesture = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await gesture.addPointer(location: Offset.zero);
    addTearDown(gesture.removePointer);
    await gesture.moveTo(tester.getCenter(row));
    await tester.pumpAndSettle();
    final visiblePlays = tester
        .widgetList<LumenHoverPlay>(find.byType(LumenHoverPlay))
        .where((w) => w.visible)
        .toList();
    expect(visiblePlays, isNotEmpty);

    await tester.tap(find.byType(LumenHoverPlay).first);
    await tester.pumpAndSettle();
    expect(source.played, ['11/true']);
  });

  testWidgets('shows file versions, audio tracks and chapters', (tester) async {
    await _pump(tester);

    expect(find.text('版本'), findsOneWidget);
    // The version control is a dropdown; the first version is selected.
    expect(find.text('E01'), findsOneWidget);
    await tester.tap(find.text('E01'));
    await tester.pumpAndSettle();
    expect(find.text('E01 1080p'), findsOneWidget);
    expect(find.text('音频'), findsOneWidget);
    expect(find.text('章节'), findsOneWidget);
    expect(find.text('开场'), findsOneWidget);
  });

  testWidgets('the chosen file version is sent with the hero play', (
    tester,
  ) async {
    final source = await _pump(tester);

    await tester.tap(find.text('E01'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('E01 1080p'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('继续播放'));
    await tester.pumpAndSettle();

    expect(source.choices.last, 'D:\\Shows\\Demo\\E01.1080p.mkv/0');
  });

  testWidgets('watched and favorite buttons update optimistically', (
    tester,
  ) async {
    final source = await _pump(tester);

    await tester.tap(find.text('标记已看'));
    await tester.pumpAndSettle();
    expect(source.watched, ['7/true']);
    expect(find.text('标记未看'), findsOneWidget);

    await tester.tap(find.text('收藏'));
    await tester.pumpAndSettle();
    expect(source.favorites, ['7/true']);
    expect(find.text('取消收藏'), findsOneWidget);
  });

  testWidgets('adult button marks and unmarks the local item', (tester) async {
    final client = _FlagsClient();
    await _pump(tester, client: client);

    expect(find.text('设为成人'), findsOneWidget);
    await tester.tap(find.byKey(const Key('detail-toggle-adult')));
    await tester.pumpAndSettle();
    expect(client.posts, hasLength(1));
    expect(client.posts.single.$1, 'api/local/item/flags');
    expect(client.posts.single.$2, {
      'ids': [7],
      'adult': true,
    });
    expect(find.text('取消成人'), findsOneWidget);

    await tester.tap(find.byKey(const Key('detail-toggle-adult')));
    await tester.pumpAndSettle();
    expect(client.posts, hasLength(2));
    expect(client.posts.last.$2, {
      'ids': [7],
      'adult': false,
    });
    expect(find.text('设为成人'), findsOneWidget);
  });

  testWidgets('an adult item starts with the unmark action', (tester) async {
    final client = _FlagsClient();
    await _pump(
      tester,
      client: client,
      detail: const MediaDetail(
        item: MediaItem(
          id: '8',
          title: 'Adult Film',
          type: 'movie',
          isAdult: true,
        ),
      ),
      id: '8',
    );

    expect(find.text('取消成人'), findsOneWidget);
    await tester.tap(find.byKey(const Key('detail-toggle-adult')));
    await tester.pumpAndSettle();
    expect(client.posts, hasLength(1));
    expect(client.posts.single.$2, {
      'ids': [8],
      'adult': false,
    });
    expect(find.text('设为成人'), findsOneWidget);
  });

  testWidgets('private_locked adult toggle shows the localized notice', (
    tester,
  ) async {
    final client = _FlagsClient()
      ..failure = ApiException(
        statusCode: 403,
        code: 'private_locked',
        message: 'private library is locked',
      );
    await _pump(tester, client: client);

    await tester.tap(find.byKey(const Key('detail-toggle-adult')));
    await tester.pumpAndSettle();
    expect(find.text('私密媒体库已锁定，请先解锁'), findsOneWidget);
    expect(find.text('设为成人'), findsOneWidget);
  });

  testWidgets('private button marks and unmarks the local item', (
    tester,
  ) async {
    final client = _FlagsClient();
    await _pump(tester, client: client);

    expect(find.text('设为私密'), findsOneWidget);
    await tester.tap(find.byKey(const Key('detail-toggle-private')));
    await tester.pumpAndSettle();
    expect(client.posts, hasLength(1));
    expect(client.posts.single.$1, 'api/local/item/flags');
    expect(client.posts.single.$2, {
      'ids': [7],
      'private': true,
    });
    expect(find.text('取消私密'), findsOneWidget);

    await tester.tap(find.byKey(const Key('detail-toggle-private')));
    await tester.pumpAndSettle();
    expect(client.posts, hasLength(2));
    expect(client.posts.last.$2, {
      'ids': [7],
      'private': false,
    });
    expect(find.text('设为私密'), findsOneWidget);
  });

  testWidgets('a private item starts with the unmark action', (tester) async {
    final client = _FlagsClient();
    await _pump(
      tester,
      client: client,
      detail: const MediaDetail(
        item: MediaItem(
          id: '9',
          title: 'Private Film',
          type: 'movie',
          isPrivate: true,
        ),
      ),
      id: '9',
    );

    expect(find.text('取消私密'), findsOneWidget);
    await tester.tap(find.byKey(const Key('detail-toggle-private')));
    await tester.pumpAndSettle();
    expect(client.posts, hasLength(1));
    expect(client.posts.single.$2, {
      'ids': [9],
      'private': false,
    });
    expect(find.text('设为私密'), findsOneWidget);
  });

  testWidgets('private_locked private toggle shows the localized notice', (
    tester,
  ) async {
    final client = _FlagsClient()
      ..failure = ApiException(
        statusCode: 403,
        code: 'private_locked',
        message: 'private library is locked',
      );
    await _pump(tester, client: client);

    await tester.tap(find.byKey(const Key('detail-toggle-private')));
    await tester.pumpAndSettle();
    expect(find.text('私密媒体库已锁定，请先解锁'), findsOneWidget);
    expect(find.text('设为私密'), findsOneWidget);
  });

  testWidgets('a missing item shows the not-found message', (tester) async {
    final source = _DetailSource(null);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          mediaSourceProvider.overrideWithValue(source),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: DetailPage(id: '404')),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('这个条目已经不存在'), findsOneWidget);
  });

  testWidgets('personal rating is rendered separately from the TMDB rating', (
    tester,
  ) async {
    const rated = MediaDetail(
      item: MediaItem(
        id: '8',
        title: '评分剧',
        type: 'series',
        year: 2021,
        rating: 8.1,
        userRating: 8,
      ),
    );
    await _pump(tester, detail: rated);

    // The TMDB score comes from LumenRating, the personal score is its own
    // labelled figure so the two can never be confused.
    expect(find.text('8.1'), findsOneWidget);
    expect(find.text('我的评分'), findsOneWidget);
    expect(find.text('8'), findsOneWidget);
  });

  testWidgets('an unrated item shows no personal rating', (tester) async {
    await _pump(tester);

    expect(find.text('我的评分'), findsNothing);
  });
  testWidgets('detail shows the watch-log badge with date and venue', (
    tester,
  ) async {
    await _pump(
      tester,
      detail: const MediaDetail(
        item: MediaItem(
          id: '7',
          title: '示例剧',
          type: 'series',
          year: 2020,
          watchedExternally: true,
          externalWatchId: 9,
          externalWatchedAt: '2026-01-01',
          externalVenue: '万达影城',
        ),
      ),
    );
    expect(find.text('已在观影记录中看过 · 2026-01-01 · 万达影城'), findsOneWidget);
  });
}
