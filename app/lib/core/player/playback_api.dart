import '../api/api_client.dart';
import '../models/api_error.dart';
import 'playback_session.dart';

/// The subset of the session API the player controller needs; tests replace
/// it with a fake.
abstract class PlaybackSessionClient {
  Future<PlaybackProgressResult> progress(
    String id, {
    required double position,
    required double duration,
    required bool paused,
    String state = 'playing',
  });

  Future<void> stop(String id, {double position = 0, double duration = 0});

  /// Moves within the queue; returns the new session or null when the queue
  /// is exhausted (the daemon settles the session).
  Future<PlaybackSession?> advance(
    String id, {
    required int delta,
    required double position,
    required double duration,
  });

  /// Manual intro/outro skip; null when there is no marker at this position.
  Future<PlaybackSkipAction?> skip(String id, String kind);

  /// Jumps from cinema-mode pre-roll clips straight to the main feature.
  Future<PlaybackSession> skipPreRoll(String id);

  Future<SubtitlePref?> subtitlePref(int itemId);
  Future<void> saveSubtitlePref(
    int itemId, {
    required String kind,
    required String key,
    required int delayMs,
    required String styleJson,
  });
  Future<SeriesSubtitlePref?> seriesSubtitlePref(String seriesKey);
  Future<void> saveSeriesSubtitlePref(
    String seriesKey, {
    required String language,
    required bool preferAss,
  });

  /// Mounts an arbitrary local subtitle file; returns the UTF-8 cached copy.
  Future<ExternalSubtitle?> mountSubtitle(String path);

  /// Persists the HDR passthrough toggle for future playback sessions.
  Future<void> setHdrPassthrough(bool enabled);

  /// Continues the current session in external mpv with HDR passthrough.
  Future<void> handoffHdr(
    String id, {
    required double position,
    required double duration,
  });
}

class SubtitlePref {
  const SubtitlePref({
    required this.kind,
    required this.key,
    required this.delayMs,
    required this.styleJson,
  });
  final String kind;
  final String key;
  final int delayMs;
  final String styleJson;

  factory SubtitlePref.fromJson(Map<String, dynamic> json) => SubtitlePref(
    kind: json['track_kind'] as String? ?? '',
    key: json['track_key'] as String? ?? '',
    delayMs: (json['delay_ms'] as num?)?.toInt() ?? 0,
    styleJson: json['style_json'] as String? ?? '{}',
  );
}

class SeriesSubtitlePref {
  const SeriesSubtitlePref({required this.language, required this.preferAss});
  final String language;
  final bool preferAss;

  factory SeriesSubtitlePref.fromJson(Map<String, dynamic> json) =>
      SeriesSubtitlePref(
        language: json['language'] as String? ?? '',
        preferAss: json['prefer_ass'] as bool? ?? false,
      );
}

/// The daemon's built-in playback session endpoints.
class PlaybackApi implements PlaybackSessionClient {
  PlaybackApi(this._client);

  final ApiClient _client;

  Future<PlaybackSession> create({
    required int itemId,
    bool fromStart = false,
    bool fromHere = false,
    int? playlistId,
    String? path,
    int audio = 0,
  }) async {
    final json = await _client.post<Map<String, dynamic>>(
      'api/playback/sessions',
      body: {
        'item_id': itemId,
        if (fromStart) 'from_start': true,
        if (fromHere) 'from_here': true,
        if (playlistId != null && playlistId > 0) 'playlist_id': playlistId,
        if (path != null && path.isNotEmpty) 'path': path,
        if (audio > 0) 'audio': audio,
      },
    );
    return PlaybackSession.fromJson(json);
  }

  /// Fetches an existing playback session (used by the standalone player window).
  Future<PlaybackSession?> session(String id) async {
    try {
      final json = await _client.get<Map<String, dynamic>>(
        'api/playback/sessions/$id',
      );
      return PlaybackSession.fromJson(json);
    } on Object {
      return null;
    }
  }

  @override
  Future<PlaybackProgressResult> progress(
    String id, {
    required double position,
    required double duration,
    required bool paused,
    String state = 'playing',
  }) async {
    final json = await _client.post<Map<String, dynamic>>(
      'api/playback/sessions/$id/progress',
      body: {
        'position': position,
        'duration': duration,
        'paused': paused,
        'state': state,
      },
    );
    return PlaybackProgressResult.fromJson(json);
  }

  @override
  Future<void> stop(
    String id, {
    double position = 0,
    double duration = 0,
  }) async {
    await _client.post<void>(
      'api/playback/sessions/$id/stop',
      body: {'position': position, 'duration': duration},
    );
  }

  @override
  Future<PlaybackSession?> advance(
    String id, {
    required int delta,
    required double position,
    required double duration,
  }) async {
    final path = delta < 0 ? 'previous' : 'next';
    final json = await _client.post<Map<String, dynamic>>(
      'api/playback/sessions/$id/$path',
      body: {'position': position, 'duration': duration},
    );
    if (json['done'] == true) return null;
    return PlaybackSession.fromJson(json);
  }

  @override
  Future<SubtitlePref?> subtitlePref(int itemId) async {
    try {
      final json = await _client.get<Map<String, dynamic>>(
        'api/local/item/$itemId/subtitle-pref',
      );
      final pref = json['pref'];
      return pref is Map
          ? SubtitlePref.fromJson(Map<String, dynamic>.from(pref))
          : null;
    } on Object {
      return null;
    }
  }

  @override
  Future<void> saveSubtitlePref(
    int itemId, {
    required String kind,
    required String key,
    required int delayMs,
    required String styleJson,
  }) async {
    try {
      await _client.put<void>(
        'api/local/item/$itemId/subtitle-pref',
        body: {
          'track_kind': kind,
          'track_key': key,
          'delay_ms': delayMs,
          'style_json': styleJson,
        },
      );
    } on Object {
      // Preference saves are best-effort.
    }
  }

  @override
  Future<SeriesSubtitlePref?> seriesSubtitlePref(String seriesKey) async {
    if (seriesKey.isEmpty) return null;
    try {
      final json = await _client.get<Map<String, dynamic>>(
        'api/local/series/subtitle-pref',
        query: {'key': seriesKey},
      );
      final pref = json['pref'];
      return pref is Map
          ? SeriesSubtitlePref.fromJson(Map<String, dynamic>.from(pref))
          : null;
    } on Object {
      return null;
    }
  }

  @override
  Future<void> saveSeriesSubtitlePref(
    String seriesKey, {
    required String language,
    required bool preferAss,
  }) async {
    if (seriesKey.isEmpty) return;
    try {
      await _client.put<void>(
        'api/local/series/subtitle-pref',
        body: {
          'series_key': seriesKey,
          'language': language,
          'prefer_ass': preferAss,
        },
      );
    } on Object {
      // Preference saves are best-effort.
    }
  }

  @override
  Future<void> handoffHdr(
    String id, {
    required double position,
    required double duration,
  }) async {
    await _client.post<Map<String, dynamic>>(
      'api/playback/sessions/$id/external-hdr',
      body: {'position': position, 'duration': duration},
    );
  }

  @override
  Future<void> setHdrPassthrough(bool enabled) async {
    try {
      await _client.put<void>(
        'api/local/prefs',
        body: {'hdr_passthrough': enabled},
      );
    } on Object {
      // Persisting the toggle is best-effort; it still applies this session.
    }
  }

  @override
  Future<ExternalSubtitle?> mountSubtitle(String path) async {
    try {
      final json = await _client.post<Map<String, dynamic>>(
        'api/local/subtitles/mount',
        body: {'path': path},
      );
      final sub = ExternalSubtitle.fromJson(json);
      return sub.cachePath.isEmpty ? null : sub;
    } on Object {
      return null;
    }
  }

  @override
  Future<PlaybackSession> skipPreRoll(String id) async {
    final json = await _client.post<Map<String, dynamic>>(
      'api/playback/sessions/$id/skip-preroll',
      body: const <String, dynamic>{},
    );
    return PlaybackSession.fromJson(json);
  }

  @override
  Future<PlaybackSkipAction?> skip(String id, String kind) async {
    try {
      final json = await _client.post<Map<String, dynamic>>(
        'api/playback/sessions/$id/skip',
        body: {'kind': kind},
      );
      return PlaybackSkipAction.fromJson(json);
    } on ApiException {
      return null;
    }
  }
}
