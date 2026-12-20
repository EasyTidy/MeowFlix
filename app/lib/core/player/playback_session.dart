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
