import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/models/status.dart';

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
        "connected": false
      }
      ''') as Map<String, dynamic>;
      final status = DaemonStatus.fromJson(json);
      expect(status.apiLevel, 1);
      expect(status.version, '1.2.3');
      expect(status.isRunning, isTrue);
      expect(status.nav, 'side');
      expect(status.notes, ['a', 'b']);
      expect(status.local, isTrue);
      expect(status.connected, isFalse);
    });

    test('missing fields fall back to defaults', () {
      final status = DaemonStatus.fromJson(const {});
      expect(status.apiLevel, 0);
      expect(status.state, 'starting');
      expect(status.theme, 'auto');
      expect(status.nav, 'top');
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

  group('ItemQuery', () {
    test('omits unset filters', () {
      const q = ItemQuery(kind: 'movies');
      expect(q.toQuery(), {'kind': 'movies', 'offset': 0, 'limit': 60});
    });
  });
}
