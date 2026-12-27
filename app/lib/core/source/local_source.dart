import '../api/api_client.dart';
import '../models/api_error.dart';
import '../models/media.dart';
import '../player/playback_api.dart';
import '../player/playback_session.dart';
import 'media_source.dart';

/// The daemon's local scraped library, exposed through `/api/local/*`.
///
/// Only the shape pages consume is parsed here; matching state, library ids
/// and other settings-page fields stay in the JSON until a page needs them.
class LocalSource implements MediaSource {
  const LocalSource(this._client, {this.builtinEnabled, this.onBuiltinSession});

  final ApiClient _client;

  /// Whether `players.default` is `builtin`: play creates a playback session
  /// for the embedded Flutter player instead of the daemon's external player.
  final bool Function()? builtinEnabled;

  /// Receives a freshly created built-in session; the shell opens `/player`.
  final void Function(PlaybackSession session)? onBuiltinSession;

  static const SourceCapabilities _caps = SourceCapabilities(
    collections: true,
    favorites: true,
    genres: true,
    versions: true,
    seasons: true,
    libraryFilter: true,
    peopleSearch: true,
    collectionEdit: true,
    libraryManage: true,
  );

  @override
  SourceCapabilities get caps => _caps;

  /// The daemon uses `start` for the offset and `movie`/`series` for the kind,
  /// while [ItemQuery] speaks the UI's `offset` and plural `movies`/`tv`.
  static Map<String, dynamic> apiQuery(ItemQuery q) => {
    'kind': ?kindOf(q.kind),
    if (q.sort != null) 'sort': q.sort,
    if (q.dir != null) 'dir': q.dir,
    if (q.genre != null) 'genre': q.genre,
    if (q.library != null) 'library': q.library,
    if (q.search != null) 'search': q.search,
    if (q.yearFrom != null) 'year_from': q.yearFrom,
    if (q.yearTo != null) 'year_to': q.yearTo,
    if (q.ratingMin != null) 'rating_min': q.ratingMin,
    if (q.favorite) 'favorite': 1,
    if (q.playStatus != null) 'play': q.playStatus,
    if (q.certification != null) 'certification': q.certification,
    if (q.sourceId != null) 'source_id': q.sourceId,
    'start': q.offset,
    'limit': q.limit,
  };

  static String? kindOf(String? kind) => switch (kind) {
    'movies' || 'movie' => 'movie',
    'tv' || 'series' => 'series',
    'all' => 'all',
    _ => null,
  };

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    // Continue watching is a play_history datasource, not an items filter.
    if (query.kind == 'continue') {
      final json = await _client.get<Map<String, dynamic>>(
        'api/local/continue',
        query: {'start': query.offset, 'limit': query.limit},
      );
      return _page(json, query.offset);
    }
    // A genre page spans movies and series; the daemon now accepts kind=all so
    // one request gives the merged list with a correct total and pagination.
    if (query.kind == null && query.genre != null) {
      return _genrePage(query);
    }
    final json = await _client.get<Map<String, dynamic>>(
      'api/local/items',
      query: apiQuery(query),
    );
    return _page(json, query.offset);
  }

  Future<Page<MediaItem>> _genrePage(ItemQuery query) async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/local/items',
      query: {...apiQuery(query), 'kind': 'all'},
    );
    return _page(json, query.offset);
  }

  @override
  Future<List<MediaItem>> search(
    String query, {
    bool byPerson = false,
    Set<String> kinds = allMediaKinds,
  }) async {
    final q = query.trim();
    if (q.isEmpty || kinds.isEmpty) return const [];
    final json = await _client.get<Map<String, dynamic>>(
      'api/local/search',
      query: {
        'q': q,
        if (byPerson) 'by': 'person',
        // Sorted so the same filter always produces the same request (and the
        // adapter in the tests can assert on it).
        'kind': (kinds.toList()..sort()).join(','),
      },
    );
    return _items(json['items']);
  }

  @override
  Future<HomeFeed> home() async {
    final json = await _client.get<Map<String, dynamic>>('api/local/home');
    return homeFromJson(json);
  }

  @override
  Future<MediaItem?> item(String id) async => (await detail(id))?.item;

  @override
  Future<MediaDetail?> detail(String id) async {
    final json = await _client.get<Map<String, dynamic>>('api/local/item/$id');
    return detailFromJson(json);
  }

  @override
  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId}) async {
    final detail = await this.detail(seriesId);
    if (detail == null) return const [];
    if (seasonId == null) return detail.episodes;
    // The local source inlines every episode; seasons are expressed by the
    // episode's Season field, not by a separate object.
    return detail.episodesOf(int.tryParse(seasonId) ?? -1);
  }

  @override
  Future<List<MediaItem>> collections() async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/local/collections',
    );
    return _items(json['items']);
  }

  @override
  Future<MediaCollection?> collection(String id) async {
    try {
      final json = await _client.get<Map<String, dynamic>>(
        'api/local/collection/$id',
      );
      final raw = json['collection'];
      if (raw is! Map<String, dynamic>) return null;
      return MediaCollection(
        collection: fromJson(raw),
        items: _items(json['items']),
        // The daemon marks hand-built box sets; franchise ones are rebuilt on
        // every match and must stay read-only.
        editable: json['editable'] == true,
      );
    } on ApiException catch (e) {
      // The daemon answers 404 for a collection that disappeared; that is a
      // "not found" page, not a load failure.
      if (e.statusCode == 404) return null;
      rethrow;
    }
  }

  @override
  Future<MediaItem> createCollection(String name) async {
    final json = await _client.post<Map<String, dynamic>>(
      'api/local/collections',
      body: {'name': name},
    );
    return fromJson(json['collection'] as Map<String, dynamic>);
  }

  @override
  Future<void> renameCollection(String id, String name) =>
      _client.put<void>('api/local/collections/$id', body: {'name': name});

  @override
  Future<void> deleteCollection(String id) =>
      _client.delete<void>('api/local/collections/$id');

  @override
  Future<void> addToCollection(String id, String itemId) => _client.post<void>(
    'api/local/collection/$id/items',
    body: {'item_id': int.parse(itemId)},
  );

  @override
  Future<void> removeFromCollection(String id, String itemId) =>
      _client.delete<void>('api/local/collection/$id/items/$itemId');

  @override
  Future<MediaInfo> mediaInfo(String id, {String? path}) async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/local/media/$id',
      query: path == null || path.isEmpty ? null : {'path': path},
    );
    return mediaInfoFromJson(json);
  }

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    bool fromHere = false,
    String? playlistId,
    String? path,
    int audio = 0,
  }) async {
    final itemID = _requireId(id);
    if (builtinEnabled?.call() == true && onBuiltinSession != null) {
      PlaybackSession? session;
      try {
        session = await PlaybackApi(_client).create(
          itemId: itemID,
          fromStart: fromStart,
          fromHere: fromHere,
          playlistId: playlistId == null || playlistId.isEmpty
              ? null
              : _requireId(playlistId),
          path: path,
          audio: audio,
        );
      } on Object {
        // Fall back to the external player: playback still starts even when
        // the embedded session cannot be created.
        session = null;
      }
      if (session != null) {
        if (session.hdrPassthrough && session.mpvConfigured) {
          await PlaybackApi(_client).handoffHdr(
            session.id,
            position: session.position,
            duration: session.duration,
          );
          return;
        }
        onBuiltinSession!(session);
        return;
      }
    }
    await _playExternal(
      itemID,
      fromStart: fromStart,
      fromHere: fromHere,
      playlistId: playlistId,
      path: path,
      audio: audio,
    );
  }

  Future<void> _playExternal(
    int itemID, {
    required bool fromStart,
    required bool fromHere,
    String? playlistId,
    String? path,
    required int audio,
  }) async {
    await _client.post<void>(
      'api/local/play',
      body: {
        'id': itemID,
        'from_start': fromStart,
        if (fromHere) 'from_here': true,
        if (playlistId != null && playlistId.isNotEmpty)
          'playlist_id': _requireId(playlistId),
        if (path != null && path.isNotEmpty) 'path': path,
        if (audio > 0) 'audio': audio,
      },
    );
  }

  @override
  Future<void> playstate(String command, {double position = 0}) async {
    await _client.post<void>(
      'api/local/playstate',
      body: {'command': command, 'position': position},
    );
  }

  @override
  Future<void> setWatched(String id, bool watched) async {
    await _client.post<void>(
      'api/local/watched',
      body: {'id': _requireId(id), 'watched': watched},
    );
  }

  @override
  Future<void> clearProgress(String id) async {
    await _client.post<void>(
      'api/local/clear-progress',
      body: {'id': _requireId(id)},
    );
  }

  @override
  Future<void> setFavorite(String id, bool favorite) async {
    await _client.post<void>(
      'api/local/favorite',
      body: {'id': _requireId(id), 'favorite': favorite},
    );
  }

  @override
  Future<void> deleteItem(String id) async {
    await _client.delete<void>('api/local/item/${_requireId(id)}');
  }

  @override
  Uri imageUrl(ImageRef ref, {int? width}) {
    final path = ref.path;
    // The daemon already hands out a ready proxy URL for posters and
    // backdrops (`/api/local/image?size=w342&path=…&v=2`); only a bare TMDB
    // path needs a size appended.
    if (path.startsWith('/api/') || path.contains('?')) {
      return _client.resolve(path);
    }
    // The daemon validates `wNNNN` (2–4 digits) and maps it to its mirror.
    final size = width == null ? 'w500' : 'w${width.clamp(20, 9999)}';
    return _client.resolve(
      'api/local/image?size=$size&path=${Uri.encodeComponent(path)}&v=2',
    );
  }

  /// Parses one `localItem` from the daemon (`internal/ui/local.go`).
  static MediaItem fromJson(Map<String, dynamic> json) {
    final year = _positive(json['year']);
    final rating = (json['rating'] as num?)?.toDouble();
    return MediaItem(
      id:
          (json['id'] as num?)?.toInt().toString() ??
          json['series_key'] as String? ??
          '',
      title: json['name'] as String? ?? json['title'] as String? ?? '',
      year: year,
      endYear: _positive(json['year_end']),
      type: _type(json['type'] as String?),
      overview: json['overview'] as String?,
      poster: _image(json['primary_url']),
      backdrop: _image(json['backdrop_url']),
      still: _image(json['thumb_url']),
      logo: _image(json['logo_url']),
      season: (json['season'] as num?)?.toInt(),
      episode: (json['episode'] as num?)?.toInt(),
      positionSeconds: (json['position'] as num?)?.toInt(),
      durationSeconds: (json['duration'] as num?)?.toInt(),
      genres: _strings(json['genres']),
      rating: rating == null || rating <= 0 ? null : rating,
      userRating: (json['user_rating'] as num?)?.toInt() ?? 0,
      status: json['status'] as String?,
      runtimeMinutes: _minutes(json['runtime_ticks']),
      certification: _nonEmpty(json['certification']),
      tmdbId: _positive(json['tmdb_id']),
      people: _people(json['people']),
      paths: _strings(json['paths']),
      played: json['played'] as bool? ?? false,
      favorite: json['favorite'] as bool? ?? false,
      isPrivate: json['private'] == true,
      isAdult: json['adult'] == true,
      itemCount: (json['item_count'] as num?)?.toInt(),
      seriesId: _positive(json['series_id'])?.toString(),
      seriesName: _nonEmpty(json['series_name']),
      watchlogOnly: json['watchlog_only'] == true,
      watchedExternally: json['watched_externally'] == true,
      externalWatchId: (json['external_watch_id'] as num?)?.toInt(),
      externalWatchedAt: _nonEmpty(json['external_watched_at']),
      externalVenue: _nonEmpty(json['external_venue']),
    );
  }

  /// Parses `GET /api/local/media/{id}`: versions, audio tracks and chapters.
  static MediaInfo mediaInfoFromJson(Map<String, dynamic> json) {
    final versions = <MediaVersion>[];
    for (final v in _maps(json['versions'])) {
      final path = v['path'] as String? ?? '';
      if (path.isEmpty) continue;
      versions.add(
        MediaVersion(path: path, name: v['name'] as String? ?? path),
      );
    }
    final audio = <AudioTrack>[];
    for (final a in _maps(json['audio'])) {
      audio.add(
        AudioTrack(
          id: (a['id'] as num?)?.toInt() ?? 0,
          index: (a['index'] as num?)?.toInt() ?? 0,
          codec: a['codec'] as String?,
          channels: (a['channels'] as num?)?.toInt() ?? 0,
          layout: a['channel_layout'] as String?,
          language: a['language'] as String?,
          title: a['title'] as String?,
          defaultTrack: a['default'] as bool? ?? false,
        ),
      );
    }
    final chapters = <MediaChapter>[];
    for (final c in _maps(json['chapters'])) {
      chapters.add(
        MediaChapter(
          start: (c['start'] as num?)?.toDouble() ?? 0,
          end: (c['end'] as num?)?.toDouble() ?? 0,
          title: c['title'] as String?,
        ),
      );
    }
    return MediaInfo(
      itemId: (json['item_id'] as num?)?.toInt() ?? 0,
      file: json['file'] as String?,
      versions: versions,
      audio: audio,
      chapters: chapters,
      probeOk: json['probe_ok'] as bool? ?? false,
    );
  }

  /// Parses the detail document: the item plus every episode of a series.
  static MediaDetail? detailFromJson(Map<String, dynamic> json) {
    final raw = json['item'];
    if (raw is! Map<String, dynamic>) return null;
    return MediaDetail(item: fromJson(raw), episodes: _items(json['episodes']));
  }

  /// Parses `GET /api/local/home`.
  static HomeFeed homeFromJson(Map<String, dynamic> json) {
    final shelves = <HomeShelf>[];
    final rows = json['rows'];
    if (rows is List) {
      for (final row in rows.whereType<Map<String, dynamic>>()) {
        final items = _items(row['items']);
        if (items.isEmpty) continue;
        shelves.add(
          HomeShelf(
            kind: row['kind'] as String? ?? '',
            title: row['title'] as String? ?? '',
            genre: row['genre'] as String?,
            rule: row['rule'] as String?,
            total: (row['total'] as num?)?.toInt(),
            items: items,
          ),
        );
      }
    }
    return HomeFeed(
      featured: _items(json['featured']),
      shelves: shelves,
      genres: _strings(json['genres']),
      navGenres: _strings(json['nav_genres']),
      ambient: json['ambient'] as String? ?? 'follow',
      topFade: json['top_fade'] as bool? ?? true,
    );
  }

  static Page<MediaItem> _page(Map<String, dynamic> json, int offset) => Page(
    items: _items(json['items']),
    total: (json['total'] as num?)?.toInt(),
    offset: offset,
  );

  static List<MediaItem> _items(Object? raw) => raw is List
      ? raw.whereType<Map<String, dynamic>>().map(fromJson).toList()
      : const [];

  static List<Map<String, dynamic>> _maps(Object? raw) =>
      raw is List ? raw.whereType<Map<String, dynamic>>().toList() : const [];

  /// Local endpoints take a numeric item id. Failing loudly beats sending
  /// `{"id": null}` and getting an opaque 400; a source with string ids (an
  /// Emby implementation) needs its own endpoint anyway.
  static int _requireId(String id) {
    final n = int.tryParse(id);
    if (n == null || n <= 0) {
      throw ApiException(
        statusCode: 400,
        code: 'bad_id',
        message: 'local item id is not numeric: $id',
      );
    }
    return n;
  }

  static List<String> _strings(Object? raw) => raw is List
      ? raw.whereType<String>().where((s) => s.isNotEmpty).toList()
      : const [];

  static List<MediaPerson> _people(Object? raw) => raw is List
      ? raw
            .whereType<Map<String, dynamic>>()
            .map((p) {
              final name = p['name'] as String? ?? '';
              return MediaPerson(
                name: name,
                role: p['role'] as String?,
                profile: _image(p['profile_url']),
              );
            })
            .where((p) => p.name.isNotEmpty)
            .toList()
      : const [];

  static int? _positive(Object? raw) {
    final v = (raw as num?)?.toInt();
    return v == null || v <= 0 ? null : v;
  }

  static String? _nonEmpty(Object? raw) {
    final s = raw as String?;
    return s == null || s.isEmpty ? null : s;
  }

  /// The daemon sends .NET style 100ns ticks (10,000,000 per second).
  static int? _minutes(Object? raw) {
    final ticks = (raw as num?)?.toInt();
    if (ticks == null || ticks <= 0) return null;
    final minutes = ticks ~/ 600000000;
    return minutes <= 0 ? null : minutes;
  }

  static String? _type(String? raw) => switch (raw?.toLowerCase()) {
    'movie' => 'movie',
    'collection' => 'collection',
    'series' => 'series',
    'episode' => 'episode',
    _ => null,
  };

  static ImageRef? _image(Object? raw) =>
      raw is String && raw.isNotEmpty ? ImageRef(path: raw) : null;
}
