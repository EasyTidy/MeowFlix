import '../api/api_client.dart';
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
    favorites: true,
    genres: true,
    versions: false,
    seasons: true,
    libraryFilter: true,
    peopleSearch: true,
  );

  @override
  SourceCapabilities get caps => _caps;

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    if (query.kind == 'continue') {
      final json = await _client.get<Map<String, dynamic>>(
        'api/library/continue',
        query: {'start': query.offset, 'limit': query.limit},
      );
      return Page(
        items: _items(json['items']),
        total: (json['total'] as num?)?.toInt(),
        offset: query.offset,
      );
    }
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
        'type': ?kindOf(q.kind),
        if (q.genre != null && q.genre!.isNotEmpty) 'genre': q.genre,
        if (q.library != null && q.library!.isNotEmpty) 'parent': q.library,
        'sort': ?sortOf(q.sort),
        if (sortOf(q.sort) != null) 'order': q.dir == 'asc' ? 'Ascending' : 'Descending',
        'start': q.offset,
        'limit': q.limit,
        if (q.search != null && q.search!.isNotEmpty) 'search': q.search,
        if (q.yearFrom != null) 'year_from': q.yearFrom,
        if (q.yearTo != null) 'year_to': q.yearTo,
        if (q.ratingMin != null) 'rating_min': q.ratingMin,
        if (q.favorite) 'favorite': '1',
        if (q.playStatus != null && q.playStatus!.isNotEmpty) 'play': q.playStatus,
      };

  static String? kindOf(String? kind) => switch (kind) {
        'movies' || 'movie' => 'Movie',
        'tv' || 'series' => 'Series',
        'collections' => 'BoxSet',
        'all' => 'Movie,Series',
        _ => null,
      };

  /// The UI's `updated` is the daemon's `DateCreated`; anything the server
  /// does not whitelist is dropped instead of producing a 400.
  static String? sortOf(String? sort) => switch (sort) {
        'updated' || 'DateCreated' => 'DateCreated',
        'name' || 'title' || 'SortName' => 'SortName',
        'year' || 'ProductionYear' => 'ProductionYear',
        'rating' || 'CommunityRating' => 'CommunityRating',
        _ => null,
      };

  /// Emby names its types in PascalCase (`Movie`), the filter bar in lowercase.
  static const _typeNames = {
    'movie': 'Movie',
    'series': 'Series',
    'episode': 'Episode',
  };

  static String _typesParam(Set<String> kinds) {
    final names = <String>[
      for (final kind in kinds)
        ?_typeNames[kind],
    ]..sort();
    return names.join(',');
  }

  @override
  Future<List<MediaItem>> search(
    String query, {
    bool byPerson = false,
    Set<String> kinds = allMediaKinds,
  }) async {
    final q = query.trim();
    if (q.isEmpty || kinds.isEmpty) return const [];
    final types = _typesParam(kinds);
    if (types.isEmpty) return const [];
    if (!byPerson) {
      final json = await _client.get<Map<String, dynamic>>(
        'api/library/items',
        query: {'search': q, 'start': 0, 'limit': 500, 'type': types},
      );
      return _items(json['items']);
    }
    // Emby cannot filter items by name, so resolve the person first and then
    // list what they appear in.
    final people = await _client.get<Map<String, dynamic>>(
      'api/library/persons',
      query: {'search': q, 'limit': 5},
    );
    final id = _firstPersonId(people['people']);
    if (id.isEmpty) return const [];
    final json = await _client.get<Map<String, dynamic>>(
      'api/library/items',
      query: {'person': id, 'start': 0, 'limit': 200, 'type': types},
    );
    return _items(json['items']);
  }

  static String _firstPersonId(Object? raw) {
    if (raw is! List || raw.isEmpty) return '';
    final first = raw.first;
    if (first is! Map) return '';
    return first['id']?.toString() ?? '';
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
          genre: row['genre'] as String?,
          rule: row['rule'] as String?,
          total: (row['total'] as num?)?.toInt(),
          items: items,
        ));
      }
    }
    // Older daemons omit `featured`; fall back to the continue row.
    final featuredRaw = json['featured'];
    final featured = featuredRaw is List
        ? _items(featuredRaw)
        : shelves
                .where((s) => s.kind == 'continue' || s.kind == 'resume')
                .map((s) => s.items)
                .firstOrNull ??
            const <MediaItem>[];
    return HomeFeed(
      featured: featured,
      shelves: shelves,
      genres: _strings(json['genres']),
      navGenres: _strings(json['nav_genres']),
      ambient: json['ambient'] as String? ?? 'follow',
      topFade: json['top_fade'] as bool? ?? true,
    );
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
    bool fromHere = false,
    String? playlistId,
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

  // Box sets on a media server are the server's own; editing them here would
  // only work for that one backend.
  @override
  Future<MediaItem> createCollection(String name) async =>
      throw UnsupportedError('the connected library does not own collections');

  @override
  Future<void> renameCollection(String id, String name) async =>
      throw UnsupportedError('the connected library does not own collections');

  @override
  Future<void> deleteCollection(String id) async =>
      throw UnsupportedError('the connected library does not own collections');

  @override
  Future<void> addToCollection(String id, String itemId) async =>
      throw UnsupportedError('the connected library does not own collections');

  @override
  Future<void> removeFromCollection(String id, String itemId) async =>
      throw UnsupportedError('the connected library does not own collections');

  @override
  Future<void> setWatched(String id, bool watched) async {
    await _client.post<void>(
      'api/library/watched',
      body: {'item_id': id, 'watched': watched},
    );
  }

  @override
  Future<void> clearProgress(String id) async {
    // Media servers only expose a played flag; unplaying clears their resume
    // position. Local libraries use the dedicated clear-progress endpoint.
    await _client.post<void>(
      'api/library/watched',
      body: {'item_id': id, 'watched': false},
    );
  }

  @override
  Future<void> setFavorite(String id, bool favorite) async {
    await _client.post<void>(
      'api/library/favorite',
      body: {'item_id': id, 'favorite': favorite},
    );
  }

  @override
  Future<void> deleteItem(String id) async =>
      throw UnsupportedError('a connected media server does not remove items here');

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
      seriesId: (json['series_id'] as String?)?.trim().isNotEmpty == true
          ? (json['series_id'] as String).trim()
          : null,
      seriesName: (json['series_name'] as String?)?.trim().isNotEmpty == true
          ? (json['series_name'] as String).trim()
          : null,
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
