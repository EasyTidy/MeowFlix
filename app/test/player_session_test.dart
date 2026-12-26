import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/player/playback_api.dart';
import 'package:meowflix_ui/core/player/playback_session.dart';
import 'package:meowflix_ui/core/source/local_source.dart';

final _calls = <String>[];
final _bodies = <Map<String, dynamic>>[];
var _failSession = false;
var _advanceDone = false;
var _skipMissing = false;

class _Adapter implements HttpClientAdapter {
  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    final uri = options.uri;
    _calls.add('${options.method} ${uri.path}');
    if (options.data is Map) {
      _bodies.add(Map<String, dynamic>.from(options.data as Map));
    }
    if (uri.path == '/api/playback/sessions' && options.method == 'POST') {
      if (_failSession) {
        return _json({'error': 'no file', 'code': 'no_file'}, status: 422);
      }
      return _json({
        'id': 's1',
        'item_id': 7,
        'title': '电影',
        'media_url': '/m.mkv',
        'position': 12.5,
        'duration': 100.0,
        'paused': false,
        'player': 'builtin',
        'queue_len': 2,
        'queue_index': 1,
      });
    }
    if (uri.path == '/api/local/play' && options.method == 'POST') {
      return _json({'status': 'playing'});
    }
    if (uri.path == '/api/playback/sessions/s1/next') {
      if (_advanceDone) return _json({'done': true});
      return _json({
        'id': 's1', 'item_id': 8, 'title': '下一集', 'media_url': '/n.mkv',
        'position': 0, 'player': 'builtin', 'queue_len': 2, 'queue_index': 1,
        'chapters': [
          {'start': 0, 'end': 20, 'title': 'OP'},
        ],
        'audio_track': 2,
      });
    }
    if (uri.path == '/api/playback/sessions/s1/skip') {
      if (_skipMissing) return _json({'error': 'no skip', 'code': 'no_skip'}, status: 409);
      return _json({'kind': 'intro', 'seek_to': 90, 'notify': '跳过'});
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

LocalSource _source({
  bool Function()? builtinEnabled,
  void Function(PlaybackSession)? onBuiltin,
}) =>
    LocalSource(
      ApiClient(
        baseUrl: 'http://test/',
        language: 'zh',
        dio: Dio()..httpClientAdapter = _Adapter(),
      ),
      builtinEnabled: builtinEnabled,
      onBuiltinSession: onBuiltin,
    );

void main() {
  setUp(() {
    _calls.clear();
    _bodies.clear();
    _failSession = false;
    _advanceDone = false;
    _skipMissing = false;
  });

  test('PlaybackSession.fromJson maps the daemon session document', () {
    final s = PlaybackSession.fromJson(const {
      'id': 's1',
      'item_id': 7,
      'title': '电影',
      'media_url': '/m.mkv',
      'position': 12.5,
      'duration': 100.0,
      'paused': true,
      'player': 'builtin',
      'queue_len': 2,
      'queue_index': 1,
      'auto_next': true,
      'mpv_configured': true,
      'season': 1,
      'episode': 2,
      'next': {
        'item_id': 8,
        'title': 'Next',
        'kind': 'episode',
        'season': 2,
        'episode': 1,
      },
    });
    expect(s.id, 's1');
    expect(s.itemId, 7);
    expect(s.title, '电影');
    expect(s.mediaUrl, '/m.mkv');
    expect(s.position, 12.5);
    expect(s.duration, 100.0);
    expect(s.paused, isTrue);
    expect(s.player, 'builtin');
    expect(s.queueLen, 2);
    expect(s.queueIndex, 1);
    expect(s.autoNext, isTrue);
    expect(s.mpvConfigured, isTrue);
    expect(s.season, 1);
    expect(s.episode, 2);
    expect(s.next?.itemId, 8);
    expect(s.next?.isEpisode, isTrue);
    expect(s.next?.season, 2);
    expect(s.next?.episode, 1);
  });

  test('builtin mode creates a playback session and hands it to the host',
      () async {
    PlaybackSession? opened;
    await _source(
      builtinEnabled: () => true,
      onBuiltin: (s) => opened = s,
    ).play('7', path: '/cut.mkv', audio: 2);

    expect(_calls, ['POST /api/playback/sessions']);
    expect(_bodies.single['item_id'], 7);
    expect(_bodies.single['path'], '/cut.mkv');
    expect(_bodies.single['audio'], 2);
    expect(opened?.id, 's1');
  });

  test('external mode still posts /api/local/play', () async {
    await _source(builtinEnabled: () => false).play('7');
    expect(_calls, ['POST /api/local/play']);
  });

  test('a failed builtin session falls back to the external player', () async {
    _failSession = true;
    PlaybackSession? opened;
    await _source(
      builtinEnabled: () => true,
      onBuiltin: (s) => opened = s,
    ).play('7', fromStart: true);
    expect(_calls, ['POST /api/playback/sessions', 'POST /api/local/play']);
    expect(opened, isNull);
    expect(_bodies.last['from_start'], isTrue);
  });

  test('a host callback error does not fall back to the external player',
      () async {
    await expectLater(
      _source(
        builtinEnabled: () => true,
        onBuiltin: (_) => throw StateError('navigation failed'),
      ).play('7'),
      throwsStateError,
    );
    expect(_calls, ['POST /api/playback/sessions']);
  });

  test('PlaybackSession parses chapters and audio_track', () {
    final s = PlaybackSession.fromJson(const {
      'id': 's1', 'item_id': 8, 'title': 'T', 'media_url': '/n.mkv',
      'position': 0, 'player': 'builtin',
      'chapters': [
        {'start': 0, 'end': 20, 'title': 'OP'},
      ],
      'audio_track': 2,
    });
    expect(s.chapters.single.title, 'OP');
    expect(s.chapters.single.end, 20);
    expect(s.audioTrack, 2);
  });

  test('PlaybackApi advance returns the next session or null when done', () async {
    final api = PlaybackApi(ApiClient(
      baseUrl: 'http://test/', language: 'zh',
      dio: Dio()..httpClientAdapter = _Adapter(),
    ));
    final next = await api.advance('s1', delta: 1, position: 96, duration: 100);
    expect(next?.queueIndex, 1);
    expect(next?.chapters.single.title, 'OP');
    _advanceDone = true;
    expect(await api.advance('s1', delta: 1, position: 100, duration: 100), isNull);
  });

  test('PlaybackApi skip returns null on 409', () async {
    final api = PlaybackApi(ApiClient(
      baseUrl: 'http://test/', language: 'zh',
      dio: Dio()..httpClientAdapter = _Adapter(),
    ));
    final action = await api.skip('s1', 'intro');
    expect(action?.seekTo, 90);
    _skipMissing = true;
    expect(await api.skip('s1', 'outro'), isNull);
  });

  test('PlaybackProgressResult parses a skip action', () {
    final r = PlaybackProgressResult.fromJson(const {
      'skip': {'kind': 'intro', 'seek_to': 90.0, 'notify': '已跳过片头'},
      'poll_ms': 1000,
    });
    expect(r.skip?.kind, 'intro');
    expect(r.skip?.seekTo, 90.0);
    expect(r.skip?.notify, '已跳过片头');
    expect(r.pollMs, 1000);
  });
}
