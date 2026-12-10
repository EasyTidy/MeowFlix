import '../api/api_client.dart';
import '../models/api_error.dart';
import '../models/media.dart';
import 'media_source.dart';

/// The daemon's connected media server (Emby/Jellyfin), exposed through
/// `/api/library/*` and backed by `mediaserver.Browser`.
///
/// Two shape differences from [LocalSource] are absorbed here:
///  * images arrive as `{item_id, kind, tag}` objects, resolved through the
///    daemon's image proxy instead of a ready-made URL;
///  * ids are strings, ticks are 100ns, and types are Emby names
///    (`Movie` / `Series` / `Episode` / `BoxSet`).
class LibSource implements MediaSource {
  const LibSource(this._client);

  final ApiClient _client;

  static const SourceCapabilities _caps = SourceCapabilities(
    collections: true,
    favorites: false,
    genres: false,
    versions: false,
    seasons: true,
    libraryFilter: true,
    peopleSearch: false,
  );

  @override
  SourceCapabilities get caps => _caps;

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/library/items',
      query: _query(query),
    );
    return Page(
      items: _items(json['items']),
      total: (json['total'] as num?)?.toInt(),
      offset: query.offset,
    );
  }

  static Map<String, dynamic> _query(ItemQuery q) => {
        if (kindOf(q.kind) case final kind?) 'type': kind,
        if (q.genre != null && q.genre!.isNotEmpty) 'genre': q.genre,
        if (q.library != null && q.library!.isNotEmpty) 'parent': q.library,
        if (sortOf(q.sort) case final sort?) 'sort': sort,
        if (sortOf(q.sort) != null) 'order': 'Descending',
        'start': q.offset,
        'limit': q.limit,
        if (q.search != null && q.search!.isNotEmpty) 'search': q.search,
      };

  static String? kindOf(String? kind) => switch (kind) {
        'movies' || 'movie' => 'Movie',
        'tv' || 'series' => 'Series',
        'collections' => 'BoxSet',
        _ => null,
      };

  /// The UI's `updated` is the daemon's `DateCreated`; anything the server
  /// does not whitelist is dropped instead of producing a 400.
  static String? sortOf(String? sort) => switch (sort) {
        'updated' || 'DateCreated' => 'DateCreated',
        'name' || 'SortName' => 'SortName',
        'year' || 'ProductionYear' => 'ProductionYear',
        'rating' || 'CommunityRating' => 'CommunityRating',
        _ => null,
      };

  @override
  Future<List<MediaItem>> search(String query) async {
    final q = query.trim();
    if (q.isEmpty) return const [];
    final json = await _client.get<Map<String, dynamic>>(
      'api/library/items',
      query: {'search': q, 'start': 0, 'limit': 500},
    );
    return _items(json['items']);
  }

  @override
  Future<HomeFeed> home() async {
    final json = await _client.get<Map<String, dynamic>>('api/library/home');
    final shelves = <HomeShelf>[];
    final rows = json['rows'];
    if (rows is List) {
      for (final row in rows.whereType<Map<String, dynamic>>()) {
        final items = _items(row['items']);
        if (items.isEmpty) continue;
        shelves.add(HomeShelf(
          kind: row['kind'] as String? ?? '',
          title: row['title'] as String? ?? '',
          items: items,
        ));
      }
    }
    // The library home has no dedicated billboard; the continue-watching row
    // is the closest thing and gives the hero real artwork when present.
    final featured = shelves
        .where((s) => s.kind == 'resume')
        .map((s) => s.items)
        .firstOrNull ?? const <MediaItem>[];
    return HomeFeed(featured: featured, shelves: shelves, ambient: 'follow');
  }

  @override
  Future<MediaItem?> item(String id) async => (await detail(id))?.item;

  @override
  Future<MediaDetail?> detail(String id) async {
    final json =
        await _client.get<Map<String, dynamic>>('api/library/item/$id');
    return detailFromJson(json);
  }

  @override
  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId}) async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/library/episodes/${Uri.encodeComponent(seriesId)}',
      query: seasonId == null || seasonId.isEmpty
          ? null
          : {'season': seasonId},
    );
    return _items(json['episodes']);
  }

  @override
  Future<List<MediaItem>> collections() async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/library/items',
      query: {'type': 'BoxSet', 'start': 0, 'limit': 500},
    );
    return _items(json['items']);
  }

  @override
  Future<MediaCollection?> collection(String id) async {
    final json = await _client
        .get<Map<String, dynamic>>('api/library/item/$id');
    final raw = json['item'];
    if (raw is! Map<String, dynamic>) return null;
    final children = await _client.get<Map<String, dynamic>>(
      'api/library/items',
      query: {'parent': id, 'start': 0, 'limit': 500},
    );
    return MediaCollection(
      collection: fromJson(raw),
      items: _items(children['items']),
    );
  }

  @override
  Future<MediaInfo> mediaInfo(String id, {String? path}) async =>
      const MediaInfo();

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    String? path,
    int audio = 0,
  }) async {
    await _client.post<void>(
      'api/play',
      body: {'item_id': id, 'from_start': fromStart},
    );
  }

  @override
  Future<void> playstate(String command, {double position = 0}) async {
    // `/api/playstate` (the cast endpoint) only whitelists PlayPause / Stop /
    // NextTrack / PreviousTrack, while the shell also sends Pause / Resume /
    // Seek. `/api/local/playstate` drives the same active player and accepts
    // all five commands, so use it for transport control in both sources.
    await _client.post<void>(
      'api/local/playstate',
      body: {'command': command, 'position': position},
    );
  }

  @override
  Future<void> setWatched(String id, bool watched) async =>
      throw ApiException(
        statusCode: 501,
        code: 'unsupported',
        message: 'the connected library does not support watched flags',
      );

  @override
  Future<void> setFavorite(String id, bool favorite) async =>
      throw ApiException(
        statusCode: 501,
        code: 'unsupported',
        message: 'the connected library does not support favorites',
      );

  @override
  Uri imageUrl(ImageRef ref, {int? width}) {
    var path = ref.path;
    if (path.startsWith('api/library/image/') && width != null) {
      path += path.contains('?') ? '&w=$width' : '?w=$width';
    }
    return _client.resolve(path);
  }

  /// Parses one `mediaserver.LibraryItem` from `pkg/mediaserver/library.go`.
  static MediaItem fromJson(Map<String, dynamic> json) {
    final rating = (json['rating'] as num?)?.toDouble() ?? 0;
    final critic = (json['critic_rating'] as num?)?.toDouble() ?? 0;
    return MediaItem(
      id: json['id'] as String? ?? '',
      title: json['name'] as String? ?? '',
      year: _positive(json['year']),
      type: _type(json['type'] as String?),
      overview: json['overview'] as String?,
      poster: _image(json['primary']),
      backdrop: _image(json['backdrop']),
      still: _image(json['thumb']),
      logo: _image(json['logo']),
      season: (json['season_number'] as num?)?.toInt(),
      episode: (json['episode_number'] as num?)?.toInt(),
      positionSeconds: _seconds(json['position_ticks']),
      durationSeconds: _seconds(json['runtime_ticks']),
      genres: _strings(json['genres']),
      rating: rating > 0 ? rating : (critic > 0 ? critic / 10 : null),
      status: json['status'] as String?,
      runtimeMinutes: _minutes(json['runtime_ticks']),
      people: _people(json['people']),
      played: json['played'] as bool? ?? false,
      favorite: json['favorite'] as bool? ?? false,
    );
  }

  static MediaDetail? detailFromJson(Map<String, dynamic> json) {
    final raw = json['item'];
    if (raw is! Map<String, dynamic>) return null;
    return MediaDetail(item: fromJson(raw), episodes: _items(json['episodes']));
  }

  static List<MediaItem> _items(Object? raw) => raw is List
      ? raw.whereType<Map<String, dynamic>>().map(fromJson).toList()
      : const [];

  static ImageRef? _image(Object? raw) {
    if (raw is! Map<String, dynamic>) return null;
    final itemId = raw['item_id'] as String?;
    final kind = raw['kind'] as String?;
    if (itemId == null || itemId.isEmpty || kind == null || kind.isEmpty) {
      return null;
    }
    final tag = raw['tag'] as String?;
    final path = 'api/library/image/${Uri.encodeComponent(itemId)}/$kind'
        '${tag == null || tag.isEmpty ? '' : '?tag=${Uri.encodeComponent(tag)}'}';
    return ImageRef(path: path);
  }

  static List<MediaPerson> _people(Object? raw) => raw is List
      ? raw.whereType<Map<String, dynamic>>().map((p) {
          final name = p['name'] as String? ?? '';
          final id = p['id'] as String? ?? '';
          return MediaPerson(
            name: name,
            role: p['role'] as String?,
            profile: p['has_image'] == true && id.isNotEmpty
                ? ImageRef(path: 'api/library/image/$id/Primary')
                : null,
          );
        }).where((p) => p.name.isNotEmpty).toList()
      : const [];

  static List<String> _strings(Object? raw) => raw is List
      ? raw.whereType<String>().where((s) => s.isNotEmpty).toList()
      : const [];

  static int? _positive(Object? raw) {
    final v = (raw as num?)?.toInt();
    return v == null || v <= 0 ? null : v;
  }

  /// Emby reports .NET style 100ns ticks (10,000,000 per second).
  static int? _seconds(Object? raw) {
    final ticks = (raw as num?)?.toInt();
    if (ticks == null || ticks <= 0) return null;
    final seconds = ticks ~/ 10000000;
    return seconds <= 0 ? null : seconds;
  }

  static int? _minutes(Object? raw) {
    final seconds = _seconds(raw);
    if (seconds == null) return null;
    final minutes = seconds ~/ 60;
    return minutes <= 0 ? null : minutes;
  }

  static String? _type(String? raw) => switch (raw?.toLowerCase()) {
        'movie' => 'movie',
        'series' => 'series',
        'season' => 'series',
        'episode' => 'episode',
        'boxset' => 'collection',
        _ => null,
      };
}
