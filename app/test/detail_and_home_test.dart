import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
// Only Color: the full material_ui export also brings Flutter's own
// `ImageCache`, which would shadow the app's byte cache below.
import 'package:material_ui/material_ui.dart' show Color;
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/local_source.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/ambient.dart';

/// Trimmed copy of a real `GET /api/local/item/{id}` answer.
const _detailJson = {
  'ambient': 'follow',
  'top_fade': true,
  'item': {
    'id': 7,
    'type': 'Series',
    'name': '示例剧',
    'year': 2020,
    'overview': '一句简介',
    'rating': 8.1,
    'runtime_ticks': 36000000000,
    'status': 'Continuing',
    'genres': ['剧情', '演示'],
    'primary_url': '/api/local/image?size=w500&path=%2Fa&v=2',
    'backdrop_url': '/api/local/image?size=w1280&path=%2Fb&v=2',
    'people': [
      {
        'name': '张三',
        'role': '导演',
        'profile_url': '/api/local/image?size=w185&path=%2Fp&v=2',
      },
      {'name': '', 'role': '无名'},
    ],
    'paths': ['D:\\Shows\\Demo'],
  },
  'episodes': [
    {
      'id': 11,
      'type': 'Episode',
      'name': '试播集',
      'season': 1,
      'episode': 1,
      'thumb_url': '/t1.jpg',
      'position': 600,
      'duration': 2400,
    },
    {
      'id': 12,
      'type': 'Episode',
      'name': '第二集',
      'season': 1,
      'episode': 2,
      'played': true,
    },
    {
      'id': 13,
      'type': 'Episode',
      'name': '花絮',
      'season': 0,
      'episode': 1,
    },
  ],
};

void main() {
  group('LocalSource.detailFromJson', () {
    test('parses the item, the cast and every episode', () {
      final detail = LocalSource.detailFromJson(_detailJson);
      expect(detail, isNotNull);
      final item = detail!.item;
      expect(item.title, '示例剧');
      expect(item.isSeries, isTrue);
      expect(item.rating, 8.1);
      expect(item.runtimeMinutes, 60, reason: 'ticks are 100ns units');
      expect(item.status, 'Continuing');
      expect(item.genres, ['剧情', '演示']);
      expect(item.paths, ['D:\\Shows\\Demo']);
      // The nameless credit is dropped instead of rendering an empty tile.
      expect(item.people.length, 1);
      expect(item.people.single.role, '导演');
      expect(item.people.single.profile?.path, contains('/api/local/image'));
      expect(detail.episodes.length, 3);
      expect(detail.hasEpisodes, isTrue);
    });

    test('returns null when the daemon has no item', () {
      expect(LocalSource.detailFromJson(const {}), isNull);
      expect(LocalSource.detailFromJson(const {'item': null}), isNull);
    });
  });

  test('episode detail keeps its parent series identity', () {
    final ep = LocalSource.fromJson(const {
      'id': 11,
      'type': 'Episode',
      'name': '试播集',
      'season': 1,
      'episode': 1,
      'series_id': 7,
      'series_name': '示例剧',
    });
    expect(ep.seriesId, '7');
    expect(ep.seriesName, '示例剧');
  });

  group('MediaDetail seasons', () {
    test('groups episodes and puts specials last', () {
      final detail = LocalSource.detailFromJson(_detailJson)!;
      expect(detail.seasons, [1, 0]);
      expect(detail.episodesOf(1).length, 2);
      final first = detail.episodesOf(1).first;
      expect(first.season, 1);
      expect(first.episode, 1);
      expect(first.still?.path, '/t1.jpg');
      expect(first.resumable, isTrue);
      // A finished episode offers Play, not Resume.
      expect(detail.episodesOf(1).last.played, isTrue);
      expect(detail.episodesOf(1).last.resumable, isFalse);
    });

    test('watched items with rewatch progress stay resumable', () {
      const rewatch = MediaItem(
        id: '1',
        title: '重看',
        played: true,
        positionSeconds: 30,
        durationSeconds: 100,
      );
      expect(rewatch.played, isTrue);
      expect(rewatch.resumable, isTrue);
      const finished = MediaItem(id: '2', title: '看完', played: true);
      expect(finished.resumable, isFalse);
      const finishedWithStaleProgress = MediaItem(
        id: '3',
        title: '接近看完',
        played: true,
        positionSeconds: 96,
        durationSeconds: 100,
      );
      expect(finishedWithStaleProgress.resumable, isFalse);
    });

    test('a movie has no seasons', () {
      final detail = LocalSource.detailFromJson(const {
        'item': {'id': 1, 'type': 'Movie', 'name': '电影'},
      })!;
      expect(detail.seasons, isEmpty);
      expect(detail.hasEpisodes, isFalse);
    });
  });

  group('LocalSource.homeFromJson', () {
    test('reads the billboard, the shelves and the ambience', () {
      final feed = LocalSource.homeFromJson(const {
        'ambient': 'dark',
        'top_fade': false,
        'genres': ['剧情'],
        'nav_genres': ['演示'],
        'featured': [
          {'id': 1, 'type': 'Movie', 'name': 'A'},
        ],
        'rows': [
          {
            'kind': 'recent',
            'title': '最近添加',
            'items': [
              {'id': 2, 'name': 'B'},
            ],
          },
          // Empty shelves are dropped rather than drawn as a bare title.
          {'kind': 'top', 'title': '高分', 'items': []},
        ],
      });
      expect(feed.ambient, 'dark');
      expect(feed.topFade, isFalse);
      expect(feed.featured.single.title, 'A');
      expect(feed.shelves.length, 1);
      expect(feed.shelves.single.kind, 'recent');
      expect(feed.shelves.single.title, '最近添加');
      expect(feed.shelves.single.items.single.id, '2');
      expect(feed.navGenres, ['演示']);
      expect(feed.isEmpty, isFalse);
    });

    test('an empty answer is reported as empty', () {
      final feed = LocalSource.homeFromJson(const {
        'featured': [],
        'rows': [],
      });
      expect(feed.isEmpty, isTrue);
      expect(feed.ambient, 'follow');
    });
  });

  group('ambientColorFromRgba', () {
    Uint8List pixels(List<List<int>> rgba) =>
        Uint8List.fromList([for (final p in rgba) ...p]);

    test('keeps a saturated artwork hue at the fixed dark lightness', () {
      final red = pixels([
        [255, 0, 0, 255],
        [255, 0, 0, 255],
        [255, 0, 0, 255],
        [255, 0, 0, 255],
      ]);
      final color = ambientColorFromRgba(red, width: 2, height: 2)!;
      // Red hue: red leads, green and blue stay equal and muted.
      expect((color.r * 255).round(), greaterThan((color.g * 255).round()));
      expect(
        (color.g * 255).round(),
        closeTo((color.b * 255).round(), 2),
      );
      // The fade is dark, but not the raw near-black average.
      expect(color.b, lessThan(0.4));
    });

    test('lifts a dark still to a visible tint', () {
      // A dark green-grey still: the raw average is #1F2823, which used to
      // vanish into the page. The normalised tint keeps the hue and is
      // noticeably lighter than the canvas.
      final dark = pixels([
        [31, 40, 35, 255],
        [31, 40, 35, 255],
        [31, 40, 35, 255],
        [31, 40, 35, 255],
      ]);
      final color = ambientColorFromRgba(dark, width: 2, height: 2)!;
      expect((color.g * 255).round(), greaterThan((color.r * 255).round()));
      expect((color.r * 255).round(), greaterThan(0x0F));
    });

    test('light mode produces a light tint', () {
      final green = pixels([
        [30, 120, 60, 255],
        [30, 120, 60, 255],
        [30, 120, 60, 255],
        [30, 120, 60, 255],
      ]);
      final color = ambientColorFromRgba(
        green,
        width: 2,
        height: 2,
        light: true,
      )!;
      expect(color.computeLuminance(), greaterThan(0.6));
    });

    test('skips letterbox black and title white', () {
      final bw = pixels([
        [0, 0, 0, 255],
        [255, 255, 255, 255],
        [255, 255, 255, 255],
        [0, 0, 0, 255],
      ]);
      expect(ambientColorFromRgba(bw, width: 2, height: 2), isNull);
    });

    test('returns null for an empty image', () {
      expect(
        ambientColorFromRgba(Uint8List(0), width: 0, height: 0),
        isNull,
      );
    });

    testWidgets('the provider decodes the artwork and samples it',
        (tester) async {
      final color = await tester.runAsync(() async {
        final png = await _solidPng(const Color(0xFF1E7F4F));
        final container = ProviderContainer(overrides: [
          mediaSourceProvider.overrideWithValue(const _FixedImageSource()),
          imageCacheProvider.overrideWithValue(_StubImageCache(png)),
        ]);
        addTearDown(container.dispose);
        return container
            .read(ambientColorProvider(const ImageRef(path: '/x.jpg')).future);
      });
      expect(color, isNotNull);
      // Green must win over red for a green picture.
      expect((color!.g * 255).round(), greaterThan((color.r * 255).round()));
    });
  });

  group('I18n placeholders', () {
    test('each language places the number its own way', () {
      expect(I18n('zh').t('detail.season', {'n': 2}), '第 2 季');
      expect(I18n('en').t('detail.season', {'n': 2}), 'Season 2');
      expect(I18n('en').t('detail.minutes', {'n': 98}), '98 min');
    });

    test('a missing argument leaves the placeholder visible', () {
      expect(I18n('en').t('detail.season'), 'Season {n}');
    });
  });
}

/// Resolves every [ImageRef] to a synthetic URL; the stub cache below ignores
/// the URL and always hands back the same picture.
class _FixedImageSource extends EmptyMediaSource {
  const _FixedImageSource();

  @override
  Uri imageUrl(ImageRef ref, {int? width}) =>
      Uri.parse('http://test/${ref.path}');
}

class _StubImageCache extends ImageCache {
  _StubImageCache(this.bytes)
      : super(ApiClient(baseUrl: 'http://test/', language: 'en'));

  final Uint8List bytes;

  @override
  Future<Uint8List?> load(Uri uri) async => bytes;
}

/// Paints a solid square and returns its PNG bytes, so the test exercises the
/// real decode path instead of hand-built RGBA.
Future<Uint8List> _solidPng(Color color) async {
  final recorder = ui.PictureRecorder();
  final canvas = ui.Canvas(recorder);
  canvas.drawRect(
    const ui.Rect.fromLTWH(0, 0, 8, 8),
    ui.Paint()..color = color,
  );
  final image = await recorder.endRecording().toImage(8, 8);
  final data = await image.toByteData(format: ui.ImageByteFormat.png);
  image.dispose();
  return data!.buffer.asUint8List();
}
