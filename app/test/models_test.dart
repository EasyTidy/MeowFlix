import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/models/scrape.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/models/trakt.dart';

void main() {
  group('DaemonStatus', () {
    test('parses the daemon payload', () {
      final json = jsonDecode('''
      {
        "api_level": 1,
        "version": "1.2.3",
        "state": "running",
        "language": "zh",
        "theme": "dark",
        "nav": "side",
        "notes": ["a", "b"],
        "local": true,
        "local_items": 42,
        "connected": false,
        "image_cache": false,
        "image_cache_days": 90
      }
      ''') as Map<String, dynamic>;
      final status = DaemonStatus.fromJson(json);
      expect(status.apiLevel, 1);
      expect(status.version, '1.2.3');
      expect(status.isRunning, isTrue);
      expect(status.nav, 'side');
      expect(status.notes, ['a', 'b']);
      expect(status.local, isTrue);
      expect(status.localItems, 42);
      expect(status.connected, isFalse);
      expect(status.imageCache, isFalse);
      expect(status.imageCacheDays, 90);
    });

    test('missing fields fall back to defaults', () {
      final status = DaemonStatus.fromJson(const {});
      expect(status.apiLevel, 0);
      expect(status.state, 'starting');
      expect(status.theme, 'auto');
      expect(status.nav, 'top');
      expect(status.imageCache, isTrue);
      expect(status.imageCacheDays, 30);
    });
  });

  group('shortVersion', () {
    test('drops the eight-digit build-date segment', () {
      expect(shortVersion('v1.7.0.20261213'), 'v1.7.0');
      expect(shortVersion('1.7.0.20261213'), '1.7.0');
      expect(shortVersion('v10.20.30.20261213'), 'v10.20.30');
    });

    test('leaves other version strings untouched', () {
      for (final version in [
        'v1.7.0',
        'dev',
        'v1.7.0-4-gabc123',
        'v1.7.0-beta.1',
        'v1.7.0.4',
        '',
      ]) {
        expect(shortVersion(version), version);
      }
    });
  });

  group('MediaItem', () {
    test('progress is clamped and zero without a duration', () {
      const item = MediaItem(id: '1', title: 'x', positionSeconds: 30, durationSeconds: 120);
      expect(item.progress, closeTo(0.25, 1e-9));
      const noDuration = MediaItem(id: '1', title: 'x', positionSeconds: 30);
      expect(noDuration.progress, 0);
      const overrun = MediaItem(id: '1', title: 'x', positionSeconds: 300, durationSeconds: 120);
      expect(overrun.progress, 1.0);
    });
  });

  group('NowPlaying', () {
    test('parses the daemon payload and clamps progress', () {
      final playing = NowPlaying.fromJson(const {
        'item_id': '42',
        'title': '示例',
        'player': 'mpv',
        'position': 30.0,
        'duration': 120.0,
        'paused': true,
      });
      expect(playing.itemId, '42');
      expect(playing.title, '示例');
      expect(playing.paused, isTrue);
      expect(playing.progress, closeTo(0.25, 1e-9));
      expect(NowPlaying.fromJson(const {}).progress, 0);
    });
  });

  group('ScrapeStatus', () {
    test('parses counts, progress and background tasks', () {
      final status = ScrapeStatus.fromJson(const {
        'running': true,
        'phase': 'match',
        'total': 10,
        'done': 4,
        'matched': 3,
        'failed': 1,
        'counts': {'movie': 12, 'series': 2, 'episode': 80},
        'tmdb': true,
        'identify_running': true,
        'identify_done': 1,
        'identify_total': 3,
        'repair_running': false,
      });
      expect(status.active, isTrue);
      expect(status.progress, closeTo(0.4, 1e-9));
      expect(status.count('movie'), 12);
      expect(status.count('missing'), 0);
      expect(status.identifyRunning, isTrue);
      expect(status.phase, 'match');
    });

    test('missing fields fall back to idle defaults', () {
      final status = ScrapeStatus.fromJson(const {});
      expect(status.active, isFalse);
      expect(status.progress, 0);
      expect(status.counts, isEmpty);
    });
  });

  group('ScrapeSettings and LibraryFolder', () {
    test('only sends a new TMDB key when one was entered', () {
      const settings = ScrapeSettings(
        keySet: true,
        tmdbApi: 'https://tmdb/3',
        tmdbLanguage: 'zh-CN',
      );
      expect(settings.toJson()['tmdb_key'], isNull);
      expect(settings.toJson(tmdbKey: 'k')['tmdb_key'], 'k');
      expect(settings.toJson()['tmdb_api'], 'https://tmdb/3');
    });

    test('parses a library folder', () {
      final library = LibraryFolder.fromJson(const {
        'id': 3,
        'name': 'Movies',
        'root': 'Z:\\Movies',
        'kind': 'movies',
        'enabled': true,
      });
      expect(library.id, 3);
      expect(library.root, 'Z:\\Movies');
      expect(library.enabled, isTrue);
    });
  });

  group('UnmatchedItem and ScrapeHit', () {
    test('parses a pending item and a TMDB hit', () {
      final item = UnmatchedItem.fromJson(const {
        'id': 9,
        'name': '未识别',
        'year': 2020,
        'primary_url': '/api/local/image?x',
        'match_state': 'failed',
        'type': 'Series',
      });
      expect(item.id, 9);
      expect(item.title, '未识别');
      expect(item.year, 2020);
      expect(item.state, 'failed');
      expect(item.kind, 'Series');

      final hit = ScrapeHit.fromJson(const {
        'id': 42,
        'title': '示例',
        'year': 2019,
        'overview': '简介',
        'poster': '/p.jpg',
      });
      expect(hit.id, 42);
      expect(hit.title, '示例');
      expect(hit.year, 2019);
      expect(hit.poster, '/p.jpg');
    });
  });

  group('TraktStatus', () {
    test('parses connection and a pending device challenge', () {
      final status = TraktStatus.fromJson(const {
        'configured': true,
        'connected': false,
        'client_id': 'cid',
        'client_secret_set': true,
        'device_code': 'dev',
        'user_code': 'ABCD',
        'verification_url': 'https://trakt.tv/activate',
      });
      expect(status.configured, isTrue);
      expect(status.connected, isFalse);
      expect(status.pending, isTrue);
      expect(status.userCode, 'ABCD');
      expect(status.verificationUrl, 'https://trakt.tv/activate');
    });
  });

  group('ItemQuery', () {
    test('omits unset filters', () {
      const q = ItemQuery(kind: 'movies');
      expect(q.toQuery(), {'kind': 'movies', 'offset': 0, 'limit': 60});
    });
  });
}
