import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'playback_session.dart';

/// The built-in session waiting to be opened by the player route. The shell
/// listens and pushes `/player` when a session appears.
class PlayerSessionNotifier extends Notifier<PlaybackSession?> {
  @override
  PlaybackSession? build() => null;

  void open(PlaybackSession session) => state = session;

  void clear() => state = null;
}

final playerSessionProvider =
    NotifierProvider<PlayerSessionNotifier, PlaybackSession?>(
  PlayerSessionNotifier.new,
);
