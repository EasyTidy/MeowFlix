/// One chapter of the current media file.
class PlaybackChapter {
  const PlaybackChapter({
    required this.start,
    required this.end,
    this.title = '',
  });

  final double start;
  final double end;
  final String title;

  factory PlaybackChapter.fromJson(Map<String, dynamic> json) =>
      PlaybackChapter(
        start: (json['start'] as num?)?.toDouble() ?? 0,
        end: (json['end'] as num?)?.toDouble() ?? 0,
        title: json['title'] as String? ?? '',
      );
}

/// Skip marker intervals for the current media, when known.
class PlaybackSkipMarkers {
  const PlaybackSkipMarkers({
    this.introStart,
    this.introEnd,
    this.outroStart,
    this.outroEnd,
  });

  final double? introStart;
  final double? introEnd;
  final double? outroStart;
  final double? outroEnd;

  bool introAt(double pos) =>
      introStart != null &&
      introEnd != null &&
      pos >= introStart! &&
      pos < introEnd!;

  bool outroAt(double pos) =>
      outroStart != null &&
      pos >= outroStart! &&
      (outroEnd == null || pos < outroEnd!);

  factory PlaybackSkipMarkers.fromJson(Map<String, dynamic> json) =>
      PlaybackSkipMarkers(
        introStart: (json['intro_start'] as num?)?.toDouble(),
        introEnd: (json['intro_end'] as num?)?.toDouble(),
        outroStart: (json['outro_start'] as num?)?.toDouble(),
        outroEnd: (json['outro_end'] as num?)?.toDouble(),
      );
}

/// The main feature a cinema-mode pre-roll is leading into.
class PlaybackClip {
  const PlaybackClip({
    this.source = '',
    this.id = '',
    this.title = '',
    this.kind = '',
  });

  final String source;
  final String id;
  final String title;
  final String kind;

  factory PlaybackClip.fromJson(Map<String, dynamic> json) => PlaybackClip(
    source: json['source'] as String? ?? '',
    id: json['id'] as String? ?? '',
    title: json['title'] as String? ?? '',
    kind: json['kind'] as String? ?? '',
  );
}

/// Cinema-mode pre-roll state shown by the player OSD.
class PlaybackPreRoll {
  const PlaybackPreRoll({
    required this.index,
    required this.total,
    this.title = '',
    this.kind = '',
    this.upcoming,
  });

  final int index;
  final int total;
  final String title;
  final String kind;
  final PlaybackClip? upcoming;

  factory PlaybackPreRoll.fromJson(Map<String, dynamic> json) =>
      PlaybackPreRoll(
        index: (json['index'] as num?)?.toInt() ?? 0,
        total: (json['total'] as num?)?.toInt() ?? 0,
        title: json['title'] as String? ?? '',
        kind: json['kind'] as String? ?? '',
        upcoming: json['upcoming'] is Map
            ? PlaybackClip.fromJson(
                Map<String, dynamic>.from(json['upcoming'] as Map),
              )
            : null,
      );
}

/// A local subtitle file discovered beside the media.
class ExternalSubtitle {
  const ExternalSubtitle({
    required this.path,
    required this.cachePath,
    this.language = '',
    this.title = '',
    this.forced = false,
  });

  final String path;
  final String cachePath;
  final String language;
  final String title;
  final bool forced;

  factory ExternalSubtitle.fromJson(Map<String, dynamic> json) =>
      ExternalSubtitle(
        path: json['path'] as String? ?? '',
        cachePath: json['cache_path'] as String? ?? '',
        language: json['language'] as String? ?? '',
        title: json['title'] as String? ?? '',
        forced: json['forced'] as bool? ?? false,
      );
}

/// The next playable queue item, used for the built-in up-next prompt.
class PlaybackNextItem {
  const PlaybackNextItem({
    required this.itemId,
    this.title = '',
    this.kind = '',
    this.season = 0,
    this.episode = 0,
    this.poster = '',
  });

  final int itemId;
  final String title;
  final String kind;
  final int season;
  final int episode;
  final String poster;

  bool get isEpisode => kind == 'episode' || episode > 0;

  factory PlaybackNextItem.fromJson(Map<String, dynamic> json) =>
      PlaybackNextItem(
        itemId: (json['item_id'] as num?)?.toInt() ?? 0,
        title: json['title'] as String? ?? '',
        kind: json['kind'] as String? ?? '',
        season: (json['season'] as num?)?.toInt() ?? 0,
        episode: (json['episode'] as num?)?.toInt() ?? 0,
        poster: json['poster'] as String? ?? '',
      );
}

/// A built-in playback session owned by the daemon and rendered by the
/// Flutter shell (`POST /api/playback/sessions`).
class PlaybackSession {
  const PlaybackSession({
    required this.id,
    required this.itemId,
    required this.title,
    required this.mediaUrl,
    required this.position,
    required this.duration,
    required this.paused,
    required this.player,
    required this.queueLen,
    required this.queueIndex,
    this.chapters = const [],
    this.audioTrack = 0,
    this.skip,
    this.seriesKey = '',
    this.externalSubtitles = const [],
    this.phase = '',
    this.preRoll,
    this.autoNext = false,
    this.next,
    this.season = 0,
    this.episode = 0,
    this.hdrPassthrough = false,
    this.mpvConfigured = false,
  });

  final String id;
  final int itemId;
  final String title;
  final String mediaUrl;

  /// Start offset in seconds (resume position).
  final double position;
  final double duration;
  final bool paused;
  final String player;
  final int queueLen;
  final int queueIndex;

  /// Chapters probed by the daemon (empty when unavailable).
  final List<PlaybackChapter> chapters;

  /// Initial 1-based audio track ordinal from the play request (0 = default).
  final int audioTrack;

  /// Skip marker intervals, when the item has any.
  final PlaybackSkipMarkers? skip;

  /// Series key for carrying subtitle language preferences across episodes.
  final String seriesKey;

  /// Local sidecar subtitles converted to UTF-8 by the daemon.
  final List<ExternalSubtitle> externalSubtitles;

  /// "preroll" while cinema-mode clips play before the main feature.
  final String phase;
  final PlaybackPreRoll? preRoll;

  /// Whether the built-in player should switch to the next episode without
  /// asking. Defaults off; the daemon supplies the configured value.
  final bool autoNext;

  /// The next playable queue item, when the queue has one.
  final PlaybackNextItem? next;

  /// Season/episode number of the current item (relevant for series).
  final int season;
  final int episode;

  /// Persisted HDR passthrough preference for the built-in player.
  final bool hdrPassthrough;

  /// True when players.exe.mpv is configured; the HDR handoff button is only
  /// shown when an external mpv can actually be launched.
  final bool mpvConfigured;

  bool get isPreRoll => phase == 'preroll' && preRoll != null;

  factory PlaybackSession.fromJson(Map<String, dynamic> json) {
    return PlaybackSession(
      id: json['id'] as String? ?? '',
      itemId: (json['item_id'] as num?)?.toInt() ?? 0,
      title: json['title'] as String? ?? '',
      mediaUrl: json['media_url'] as String? ?? '',
      position: (json['position'] as num?)?.toDouble() ?? 0,
      duration: (json['duration'] as num?)?.toDouble() ?? 0,
      paused: json['paused'] as bool? ?? false,
      player: json['player'] as String? ?? 'builtin',
      queueLen: (json['queue_len'] as num?)?.toInt() ?? 0,
      queueIndex: (json['queue_index'] as num?)?.toInt() ?? 0,
      chapters: [
        for (final raw in (json['chapters'] as List?) ?? const [])
          if (raw is Map)
            PlaybackChapter.fromJson(Map<String, dynamic>.from(raw)),
      ],
      audioTrack: (json['audio_track'] as num?)?.toInt() ?? 0,
      skip: json['skip'] is Map
          ? PlaybackSkipMarkers.fromJson(
              Map<String, dynamic>.from(json['skip'] as Map),
            )
          : null,
      seriesKey: json['series_key'] as String? ?? '',
      externalSubtitles: [
        for (final raw in (json['external_subtitles'] as List?) ?? const [])
          if (raw is Map)
            ExternalSubtitle.fromJson(Map<String, dynamic>.from(raw)),
      ],
      phase: json['phase'] as String? ?? '',
      preRoll: json['pre_roll'] is Map
          ? PlaybackPreRoll.fromJson(
              Map<String, dynamic>.from(json['pre_roll'] as Map),
            )
          : null,
      autoNext: json['auto_next'] as bool? ?? false,
      next: json['next'] is Map
          ? PlaybackNextItem.fromJson(
              Map<String, dynamic>.from(json['next'] as Map),
            )
          : null,
      season: (json['season'] as num?)?.toInt() ?? 0,
      episode: (json['episode'] as num?)?.toInt() ?? 0,
      hdrPassthrough: json['hdr_passthrough'] as bool? ?? false,
      mpvConfigured: json['mpv_configured'] as bool? ?? false,
    );
  }
}

/// The daemon asks the player to jump over an intro or outro.
class PlaybackSkipAction {
  const PlaybackSkipAction({
    required this.kind,
    required this.seekTo,
    this.notify = '',
  });

  final String kind;
  final double seekTo;
  final String notify;

  factory PlaybackSkipAction.fromJson(Map<String, dynamic> json) {
    return PlaybackSkipAction(
      kind: json['kind'] as String? ?? '',
      seekTo: (json['seek_to'] as num?)?.toDouble() ?? 0,
      notify: json['notify'] as String? ?? '',
    );
  }
}

/// Answer to one progress tick.
class PlaybackProgressResult {
  const PlaybackProgressResult({this.skip, this.pollMs = 0});

  final PlaybackSkipAction? skip;
  final int pollMs;

  factory PlaybackProgressResult.fromJson(Map<String, dynamic> json) {
    final rawSkip = json['skip'];
    return PlaybackProgressResult(
      skip: rawSkip is Map<String, dynamic>
          ? PlaybackSkipAction.fromJson(rawSkip)
          : null,
      pollMs: (json['poll_ms'] as num?)?.toInt() ?? 0,
    );
  }
}
