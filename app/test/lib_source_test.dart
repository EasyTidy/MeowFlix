import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/source/lib_source.dart';

class _RouteAdapter implements HttpClientAdapter {
  final List<RequestOptions> requests = [];

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    requests.add(options);
    final path = options.uri.path;
    if (path == '/api/library/items') {
      return _json({
        'items': [
          {
            'id': 'm1',
            'name': '电影',
            'type': 'Movie',
            'year': 2024,
            'rating': 7.5,
            'primary': {'item_id': 'm1', 'kind': 'Primary', 'tag': 'abc'},
          },
        ],
        'total': 37,
      });
    }
    if (path == '/api/library/home') {
      return _json({
        'views': [
          {'id': 'v1', 'name': '电影', 'collection_type': 'movies'},
        ],
        'rows': [
          {
            'kind': 'resume',
            'title': '继续观看',
            'items': [
              {
                'id': 'e1',
                'name': '剧集 S1E2',
                'type': 'Episode',
                'season_number': 1,
                'episode_number': 2,
                'position_ticks': 600000000,
                'runtime_ticks': 27000000000,
                'backdrop': {'item_id': 'e1', 'kind': 'Backdrop'},
              },
            ],
          },
          {'kind': 'nextup', 'title': '接下来', 'items': []},
        ],
      });
    }
    if (path == '/api/library/episodes/s1') {
      return _json({
        'episodes': [
          {
            'id': 'e1',
            'name': '第一集',
            'type': 'Episode',
            'season_number': 1,
            'episode_number': 1,
          },
        ],
      });
    }
    if (path == '/api/play' || path == '/api/local/playstate') {
      return _json({'status': 'ok'});
    }
    if (path == '/api/library/item/m1') {
      return _json({
        'item': {
          'id': 'm1',
          'name': '电影',
          'type': 'Movie',
          'overview': '简介',
          'genres': ['剧情', '科幻'],
          'people': [
            {
              'id': 'p1',
              'name': '演员',
              'role': '主角',
              'type': 'Actor',
              'has_image': true,
            },
          ],
          'critic_rating': 88,
        },
        'episodes': [],
        'top_fade': true,
      });
    }
    return _json({'error': 'not found', 'code': 'not_found'}, status: 404);
  }

  static ResponseBody _json(Object body, {int status = 200}) =>
      ResponseBody.fromString(
        jsonEncode(body),
        status,
        headers: {Headers.contentTypeHeader: [Headers.jsonContentType]},
      );

  @override
  void close({bool force = false}) {}
}

LibSource _source(_RouteAdapter adapter) => LibSource(ApiClient(
      baseUrl: 'http://test/',
      language: 'zh',
      dio: Dio()..httpClientAdapter = adapter,
    ));

void main() {
  group('LibSource.fromJson', () {
    test('maps LibraryItem ids, types and image refs', () {
      final item = LibSource.fromJson(const {
        'id': 'm7',
        'name': '星际穿越',
        'type': 'Movie',
        'year': 2014,
        'rating': 8.6,
        'runtime_ticks': 101400000000,
        'primary': {'item_id': 'm7', 'kind': 'Primary', 'tag': 'x1'},
        'backdrop': {'item_id': 'm7', 'kind': 'Backdrop'},
        'played': true,
        'favorite': true,
      });
      expect(item.id, 'm7');
      expect(item.type, 'movie');
      expect(item.year, 2014);
      expect(item.rating, 8.6);
      expect(item.runtimeMinutes, 169);
      expect(item.poster?.path, 'api/library/image/m7/Primary?tag=x1');
      expect(item.backdrop?.path, 'api/library/image/m7/Backdrop');
      expect(item.played, isTrue);
      expect(item.favorite, isTrue);
    });

    test('falls back to critic rating and maps Emby types', () {
      final item = LibSource.fromJson(const {
        'id': 'c1',
        'name': '合集',
        'type': 'BoxSet',
        'critic_rating': 90,
      });
      expect(item.type, 'collection');
      expect(item.rating, closeTo(9.0, 0.001));
      expect(LibSource.fromJson({'type': 'Series'}).type, 'series');
      expect(LibSource.fromJson({'type': 'Episode'}).type, 'episode');
    });
  });

  group('LibSource endpoints', () {
    test('maps ItemQuery to library query names', () async {
      final adapter = _RouteAdapter();
      final page = await _source(adapter).items(const ItemQuery(
        kind: 'movies',
        sort: 'updated',
        library: 'v1',
        genre: '剧情',
        offset: 20,
        limit: 10,
      ));
      expect(page.total, 37);
      expect(page.items.single.title, '电影');
      final q = adapter.requests.single.uri.queryParameters;
      expect(q['type'], 'Movie');
      expect(q['sort'], 'DateCreated');
      expect(q['order'], 'Descending');
      expect(q['parent'], 'v1');
      expect(q['genre'], '剧情');
      expect(q['start'], '20');
      expect(q['limit'], '10');
    });

    test('uses resume row as the hero and keeps non-empty shelves', () async {
      final feed = await _source(_RouteAdapter()).home();
      expect(feed.featured.single.id, 'e1');
      expect(feed.featured.single.positionSeconds, 60);
      expect(feed.featured.single.durationSeconds, 2700);
      expect(feed.shelves.length, 1);
      expect(feed.shelves.single.kind, 'resume');
    });

    test('episodes pass the season id', () async {
      final adapter = _RouteAdapter();
      final eps = await _source(adapter).episodes('s1', seasonId: 'se2');
      expect(eps.single.episode, 1);
      expect(
        adapter.requests.single.uri.queryParameters['season'],
        'se2',
      );
    });

    test('search goes through items with a search query', () async {
      final adapter = _RouteAdapter();
      final found = await _source(adapter).search('星际');
      expect(found.single.id, 'm1');
      expect(adapter.requests.single.uri.queryParameters['search'], '星际');
    });

    test('play uses the library endpoint, transport uses local playstate',
        () async {
      final adapter = _RouteAdapter();
      final source = _source(adapter);
      await source.play('m1', fromStart: true);
      await source.playstate('Seek', position: 42);
      expect(adapter.requests[0].uri.path, '/api/play');
      expect(adapter.requests[0].method, 'POST');
      expect(
        adapter.requests[0].data,
        {'item_id': 'm1', 'from_start': true},
      );
      expect(adapter.requests[1].uri.path, '/api/local/playstate');
      expect(
        adapter.requests[1].data,
        {'command': 'Seek', 'position': 42.0},
      );
    });

    test('unsupported flags fail loudly instead of pretending to save', () {
      final source = _source(_RouteAdapter());
      expect(
        source.setFavorite('m1', true),
        throwsA(isA<Exception>().having(
          (e) => e.toString(),
          'message',
          contains('does not support favorites'),
        )),
      );
    });
  });

  group('LibSource image URL', () {
    test('appends width to the daemon proxy path', () {
      final uri = _source(_RouteAdapter()).imageUrl(
            const ImageRef(path: 'api/library/image/m1/Primary?tag=abc'),
            width: 342,
          );
      expect(uri.path, '/api/library/image/m1/Primary');
      expect(uri.queryParameters['tag'], 'abc');
      expect(uri.queryParameters['w'], '342');
    });
  });
}
