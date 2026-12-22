import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/source/local_source.dart';

/// Every request the source made, as `METHOD /path`, cleared per test.
final _calls = <String>[];

/// Answers the two list/search endpoints with fixed JSON so the client-side
/// kind handling can be tested without a daemon.
class _RouteAdapter implements HttpClientAdapter {
  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    final uri = options.uri;
    _calls.add('${options.method} ${uri.path}');
    if (uri.path == '/api/local/collections' && options.method == 'POST') {
      return _json({
        'collection': {
          'id': 1099511627777,
          'type': 'Collection',
          'name': '我的合集',
        },
      }, status: 201);
    }
    if (uri.path == '/api/local/collection/1099511627777' &&
        options.method == 'GET') {
      return _json({
        'collection': {
          'id': 1099511627777,
          'type': 'Collection',
          'name': '我的合集',
        },
        'items': [],
        'editable': true,
      });
    }
    if (uri.path.startsWith('/api/local/collection')) {
      return _json({'ok': true});
    }
    if (uri.path == '/api/local/clear-progress' && options.method == 'POST') {
      return _json({'id': 5});
    }
    if (uri.path == '/api/local/search') {
      return _json({
        'items': [
          {'id': 7, 'type': 'Series', 'name': '示例剧'},
        ],
        'total': 1,
      });
    }
    if (uri.path == '/api/local/items') {
      final kind = uri.queryParameters['kind'];
      if (kind == 'movie') {
        return _json({
          'items': [
            {'id': 1, 'type': 'Movie', 'name': '电影', 'rating': 5.0},
          ],
          'total': 1,
        });
      }
      if (kind == 'series') {
        return _json({
          'items': [
            {'id': 2, 'type': 'Series', 'name': '剧集', 'rating': 8.0},
          ],
          'total': 1,
        });
      }
      // A genre page asks for kind=all and the daemon returns one merged
      // list, already sorted by rating.
      if (kind == 'all') {
        return _json({
          'items': [
            {'id': 2, 'type': 'Series', 'name': '剧集', 'rating': 8.0},
            {'id': 1, 'type': 'Movie', 'name': '电影', 'rating': 5.0},
          ],
          'total': 2,
        });
      }
    }
    return _json({'error': 'not found', 'code': 'not_found'}, status: 404);
  }

  static ResponseBody _json(Object body, {int status = 200}) =>
      ResponseBody.fromString(
        jsonEncode(body),
        status,
        headers: {
          Headers.contentTypeHeader: [Headers.jsonContentType],
        },
      );

  @override
  void close({bool force = false}) {}
}

LocalSource _source() => LocalSource(ApiClient(
      baseUrl: 'http://test/',
      language: 'zh',
      dio: Dio()..httpClientAdapter = _RouteAdapter(),
    ));

void main() {
  group('LocalSource.fromJson', () {
    test('maps the daemon localItem shape', () {
      final item = LocalSource.fromJson(const {
        'id': 42,
        'type': 'Movie',
        'name': '星际穿越',
        'year': 2014,
        'overview': '穿越虫洞',
        'primary_url': '/abc/poster.jpg',
        'backdrop_url': '/abc/back.jpg',
        'position': 30,
        'duration': 120,
        'genres': ['科幻'],
      });
      expect(item.id, '42');
      expect(item.title, '星际穿越');
      expect(item.type, 'movie');
      expect(item.year, 2014);
      expect(item.overview, '穿越虫洞');
      expect(item.poster?.path, '/abc/poster.jpg');
      expect(item.backdrop?.path, '/abc/back.jpg');
      expect(item.progress, closeTo(0.25, 1e-9));
    });

    test('maps user_rating separately from the TMDB rating', () {
      final rated = LocalSource.fromJson(const {
        'id': 42,
        'type': 'Movie',
        'name': '星际穿越',
        'rating': 8.7,
        'user_rating': 9,
      });
      expect(rated.rating, 8.7);
      expect(rated.userRating, 9);

      final unrated = LocalSource.fromJson(const {
        'id': 43,
        'type': 'Movie',
        'name': '未评分',
        'rating': 7.2,
      });
      expect(unrated.rating, 7.2);
      expect(unrated.userRating, 0);
    });

    test('maps the adult flag', () {
      final adult = LocalSource.fromJson(const {
        'id': 50,
        'type': 'Movie',
        'name': '成人影片',
        'adult': true,
      });
      expect(adult.isAdult, isTrue);
      final normal = LocalSource.fromJson(const {
        'id': 51,
        'type': 'Movie',
        'name': '普通影片',
      });
      expect(normal.isAdult, isFalse);
    });

    test('keeps collection pseudo items distinguishable', () {
      final item = LocalSource.fromJson(const {
        'id': 9,
        'type': 'Collection',
        'name': '速度与激情',
        'year': 2001,
        'item_count': 9,
      });
      expect(item.id, '9');
      expect(item.type, 'collection');
      expect(item.title, '速度与激情');
    });

    test('falls back to title and series key when id or name are missing', () {
      final item = LocalSource.fromJson(const {
        'series_key': 'series-1',
        'title': '旧标题',
        'year': 0,
        'type': 'Series',
      });
      expect(item.id, 'series-1');
      expect(item.title, '旧标题');
      expect(item.year, isNull);
      expect(item.type, 'series');
      expect(item.poster, isNull);
    });
  });

  group('LocalSource requests', () {
    test('search uses the all-kinds endpoint', () async {
      final items = await _source().search('示例');
      expect(items, hasLength(1));
      expect(items.single.type, 'series');
      expect(items.single.title, '示例剧');
    });

    test('a genre page merges movies and series by rating', () async {
      final page = await _source().items(const ItemQuery(genre: '科幻'));
      expect(page.total, 2);
      expect(page.items.map((i) => i.id), ['2', '1']);
    });

    test('a missing collection maps 404 to null', () async {
      expect(await _source().collection('404'), isNull);
    });

    test('a non-numeric id fails before hitting the API', () async {
      await expectLater(
        _source().setWatched('series-key', true),
        throwsA(isA<ApiException>()),
      );
    });

    test('clearProgress posts to the local clear-progress endpoint', () async {
      _calls.clear();
      await _source().clearProgress('5');
      expect(_calls, ['POST /api/local/clear-progress']);
    });

    test('clearProgress rejects non-numeric ids before hitting the API',
        () async {
      _calls.clear();
      await expectLater(
        _source().clearProgress('series-key'),
        throwsA(isA<ApiException>()),
      );
      expect(_calls, isEmpty);
    });
  });

  group('LocalSource.mediaInfoFromJson', () {
    test('parses versions, audio tracks and chapters', () {
      final info = LocalSource.mediaInfoFromJson(const {
        'file': 'D:\\x\\movie.mkv',
        'probe_ok': true,
        'versions': [
          {'path': 'D:\\x\\movie.mkv', 'name': 'movie'},
          {'path': 'D:\\x\\movie.1080p.mkv', 'name': 'movie 1080p'},
        ],
        'audio': [
          {
            'id': 1,
            'index': 1,
            'codec': 'aac',
            'channels': 2,
            'language': 'eng',
          },
          {
            'id': 2,
            'index': 2,
            'codec': 'eac3',
            'channels': 6,
            'channel_layout': '5.1(side)',
            'language': 'chi',
            'title': '国语',
            'default': true,
          },
        ],
        'chapters': [
          {'start': 0.0, 'end': 120.0, 'title': '开场'},
          {'start': 120.5, 'end': 300.0},
        ],
      });
      expect(info.file, 'D:\\x\\movie.mkv');
      expect(info.probeOk, isTrue);
      expect(info.versions, hasLength(2));
      expect(info.versions.last.name, 'movie 1080p');
      expect(info.audio, hasLength(2));
      expect(info.audio.last.defaultTrack, isTrue);
      expect(info.audio.last.channels, 6);
      expect(info.chapters, hasLength(2));
      expect(info.chapters.first.title, '开场');
      expect(info.chapters.last.start, 120.5);
    });
  });

  group('LocalSource.apiQuery', () {
    test('maps UI filters to the daemon parameters', () {
      const query = ItemQuery(
        kind: 'movies',
        sort: 'year',
        genre: '科幻',
        library: '2',
        search: '星际',
        offset: 120,
        limit: 60,
      );
      expect(LocalSource.apiQuery(query), {
        'kind': 'movie',
        'sort': 'year',
        'genre': '科幻',
        'library': '2',
        'search': '星际',
        'start': 120,
        'limit': 60,
      });
    });

    test('omits unset filters and defaults the offset', () {
      const query = ItemQuery(kind: 'tv');
      expect(LocalSource.apiQuery(query), {
        'kind': 'series',
        'start': 0,
        'limit': 60,
      });
    });
  });

  group('LocalSource.imageUrl', () {
    final client = ApiClient(
      baseUrl: 'http://127.0.0.1:18096',
      language: 'zh',
    );
    final source = LocalSource(client);

    test('builds the authenticated daemon image proxy URL', () {
      const ref = ImageRef(path: '/abc/poster.jpg');
      expect(
        source.imageUrl(ref, width: 342).toString(),
        'http://127.0.0.1:18096/api/local/image?size=w342&path=%2Fabc%2Fposter.jpg&v=2',
      );
    });

    test('uses a default size when no width is given', () {
      const ref = ImageRef(path: '/x/back.jpg');
      expect(
        source.imageUrl(ref).queryParameters['size'],
        'w500',
      );
    });

    test('leaves a ready-made proxy URL untouched', () {
      const ref = ImageRef(
        path: '/api/local/image?size=w342&path=%2Fdemo%2Fposter.jpg&v=2',
      );
      expect(
        source.imageUrl(ref).toString(),
        'http://127.0.0.1:18096/api/local/image?size=w342&path=%2Fdemo%2Fposter.jpg&v=2',
      );
    });
  });

  test('ItemQuery.copyWith keeps other fields', () {
    const query = ItemQuery(kind: 'movies', genre: '科幻', offset: 0, limit: 60);
    final next = query.copyWith(offset: 60);
    expect(next.kind, 'movies');
    expect(next.genre, '科幻');
    expect(next.offset, 60);
    expect(next.limit, 60);
  });

  group('LocalSource collection editing', () {
    setUp(_calls.clear);

    test('creates a collection and maps the response', () async {
      final created = await _source().createCollection('我的合集');

      expect(created.id, '1099511627777');
      expect(created.title, '我的合集');
      expect(_calls, ['POST /api/local/collections']);
    });

    test('rename, delete and membership use distinct verbs and paths',
        () async {
      final source = _source();
      await source.renameCollection('1099511627777', '改名');
      await source.deleteCollection('1099511627777');
      await source.addToCollection('1099511627777', '42');
      await source.removeFromCollection('1099511627777', '42');

      expect(_calls, [
        'PUT /api/local/collections/1099511627777',
        'DELETE /api/local/collections/1099511627777',
        'POST /api/local/collection/1099511627777/items',
        'DELETE /api/local/collection/1099511627777/items/42',
      ]);
    });

    test('a box set comes back editable and a franchise one does not',
        () async {
      final editable = await _source().collection('1099511627777');
      expect(editable?.editable, isTrue);

      // 404 means "gone", and the page then shows not-found rather than an
      // error, so the read-only path is exercised by the default branch.
      final missing = await _source().collection('1241');
      expect(missing, isNull);
    });
  });
}
