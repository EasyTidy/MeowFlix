import '../models/media.dart';

/// Which backend the library pages read. [auto] follows the daemon status:
/// a connected media server without a scraped local library uses [lib];
/// otherwise [local]. The user can pin a choice from the shell.
enum SourceMode { auto, local, lib }

/// One backend behind the media library pages. The local scraped library and
/// the Emby/Jellyfin server are two implementations; pages never branch on
/// which one they got.
abstract class MediaSource {
  SourceCapabilities get caps;

  Future<Page<MediaItem>> items(ItemQuery query);

  /// The home feed: billboard, shelves and ambience hints. Sources without a
  /// home feed return [HomeFeed.empty].
  Future<HomeFeed> home();

  Future<MediaItem?> item(String id);

  /// Item plus episodes in one round trip; null when the id is unknown.
  Future<MediaDetail?> detail(String id);

  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId});

  /// Movie collections in the library; sources without them return an empty
  /// list.
  Future<List<MediaItem>> collections();

  /// One collection and its movies, or null when it no longer exists.
  Future<MediaCollection?> collection(String id);

  /// File versions, audio tracks and chapters for one item. [path] selects a
  /// version to probe; empty probes the first version.
  Future<MediaInfo> mediaInfo(String id, {String? path});

  /// Keyword search across every kind the source indexes (movies, series and
  /// episodes for the local library).
  Future<List<MediaItem>> search(String query);

  /// Plays [id]. [path] picks a file version and [audio] a 1-based audio
  /// ordinal (0 = player default).
  Future<void> play(
    String id, {
    bool fromStart = false,
    String? path,
    int audio = 0,
  });

  /// Transport control for the active playback: PlayPause | Pause | Resume |
  /// Stop | Seek (position in seconds).
  Future<void> playstate(String command, {double position = 0});

  /// Marks one item (a series marks every episode) watched or unwatched.
  Future<void> setWatched(String id, bool watched);

  /// Toggles the favorite flag of one item.
  Future<void> setFavorite(String id, bool favorite);

  /// Absolute URL for [ref], including the auth header needed to fetch it.
  Uri imageUrl(ImageRef ref, {int? width});
}

/// Safe stand-in until the two real sources land in stage 3. Pages may already
/// read [MediaSource] through a provider; throwing there would paint the whole
/// window red before the placeholders get a chance to render.
class EmptyMediaSource implements MediaSource {
  const EmptyMediaSource();

  @override
  SourceCapabilities get caps => const SourceCapabilities();

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async => const Page(items: []);

  @override
  Future<HomeFeed> home() async => HomeFeed.empty;

  @override
  Future<MediaItem?> item(String id) async => null;

  @override
  Future<MediaDetail?> detail(String id) async => null;

  @override
  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId}) async =>
      const [];

  @override
  Future<List<MediaItem>> collections() async => const [];

  @override
  Future<MediaCollection?> collection(String id) async => null;

  @override
  Future<MediaInfo> mediaInfo(String id, {String? path}) async =>
      const MediaInfo();

  @override
  Future<List<MediaItem>> search(String query) async => const [];

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    String? path,
    int audio = 0,
  }) async {}

  @override
  Future<void> playstate(String command, {double position = 0}) async {}

  @override
  Future<void> setWatched(String id, bool watched) async {}

  @override
  Future<void> setFavorite(String id, bool favorite) async {}

  @override
  Uri imageUrl(ImageRef ref, {int? width}) => Uri.parse(
        'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==',
      );
}
