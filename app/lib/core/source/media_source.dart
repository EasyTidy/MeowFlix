import '../models/media.dart';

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

  Future<void> play(String id, {bool fromStart = false});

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
  Future<void> play(String id, {bool fromStart = false}) async {}

  @override
  Uri imageUrl(ImageRef ref, {int? width}) => Uri.parse(
        'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==',
      );
}
