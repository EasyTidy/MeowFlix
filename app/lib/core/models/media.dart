/// What a media source can do. Pages read this instead of testing whether the
/// source is "local" or "emby", so one page serves both backends.
class SourceCapabilities {
  const SourceCapabilities({
    this.collections = false,
    this.favorites = false,
    this.genres = false,
    this.versions = false,
    this.seasons = false,
    this.libraryFilter = false,
    this.peopleSearch = false,
    this.collectionEdit = false,
    this.libraryManage = false,
  });

  final bool collections;
  final bool favorites;
  final bool genres;
  final bool versions;
  final bool seasons;
  final bool libraryFilter;
  final bool peopleSearch;

  /// Hand-built collections can be renamed, emptied and deleted.
  final bool collectionEdit;

  /// Items in this source can be removed from the local library index.
  final bool libraryManage;
}

/// A poster/backdrop reference the source resolves to a URL.
class ImageRef {
  const ImageRef({required this.path, this.width, this.height});

  /// Source-relative path, e.g. `/api/local/image?size=poster&path=…`.
  final String path;
  final int? width;
  final int? height;

  @override
  bool operator ==(Object other) =>
      other is ImageRef && other.path == path && other.width == width;

  @override
  int get hashCode => Object.hash(path, width);
}

/// One TMDB image offered by the edit-images dialog. [path] is the TMDB path
/// written back to the item; [image] is the proxied URL used for the preview.
class MediaImageChoice {
  const MediaImageChoice({required this.path, required this.image});

  final String path;
  final ImageRef image;
}

/// One cast or crew member. Only the detail endpoint returns these.
class MediaPerson {
  const MediaPerson({required this.name, this.role, this.profile});

  final String name;
  final String? role;
  final ImageRef? profile;
}

/// The interface-level media item. Both backends are adapted into this shape:
/// ids become strings, ticks become seconds, and image fields become [ImageRef].
///
/// List endpoints fill the first half; the detail endpoint additionally fills
/// [genres], [people], [paths] and the playback flags.
class MediaItem {
  const MediaItem({
    required this.id,
    required this.title,
    this.year,
    this.endYear,
    this.type,
    this.overview,
    this.poster,
    this.backdrop,
    this.still,
    this.logo,
    this.season,
    this.episode,
    this.positionSeconds,
    this.durationSeconds,
    this.genres = const [],
    this.rating,
    this.userRating = 0,
    this.status,
    this.runtimeMinutes,
    this.certification,
    this.tmdbId,
    this.people = const [],
    this.paths = const [],
    this.played = false,
    this.favorite = false,
    this.isPrivate = false,
    this.isAdult = false,
    this.itemCount,
    this.seriesId,
    this.seriesName,
    this.watchlogOnly = false,
    this.watchedExternally = false,
    this.externalWatchId,
    this.externalWatchedAt,
    this.externalVenue,
  });

  final String id;
  final String title;
  final int? year;

  /// Final release year of a series (null for movies / unknown).
  final int? endYear;
  final String? type; // movie | series | episode
  final String? overview;
  final ImageRef? poster;
  final ImageRef? backdrop;

  /// Landscape still: an episode's own frame, used by the episode list.
  final ImageRef? still;

  /// Title artwork; the daemon only supplies one for matched items.
  final ImageRef? logo;
  final int? season;
  final int? episode;
  final int? positionSeconds;
  final int? durationSeconds;
  final List<String> genres;

  /// TMDB community score (0..10), null when unknown.
  final double? rating;

  /// The user's personal rating (1..10); 0 means unrated. Kept separate from
  /// [rating] and used for Trakt rating sync.
  final int userRating;

  /// Series status (Continuing / Ended), already displayed as-is.
  final String? status;
  final int? runtimeMinutes;

  /// US film/TV certification (PG-13, TV-14, ...).
  final String? certification;

  /// TMDB id of the matched movie/series (null/0 when unmatched).
  final int? tmdbId;
  final List<MediaPerson> people;

  /// Files behind a movie, episode or series; detail endpoint only.
  final List<String> paths;
  final bool played;
  final bool favorite;

  /// Marked as part of the private library. Only present when the daemon
  /// serves the item (unlocked); locked requests answer 404.
  final bool isPrivate;

  /// Marked as an adult item: handled only by the adult scraper and hidden
  /// from AI unless agent.include_adult is on.
  final bool isAdult;

  /// Movie count for a collection card ("含 N 部"); null for normal items.
  final int? itemCount;

  /// Parent series id/name for an episode detail (used by "More from season").
  final String? seriesId;
  final String? seriesName;

  /// True for a virtual card that only exists in the external watch log
  /// (观影记录): there is no local file, so it cannot be played.
  final bool watchlogOnly;

  /// True when a local item also has a matching watch-log record.
  final bool watchedExternally;
  final int? externalWatchId;
  final String? externalWatchedAt;
  final String? externalVenue;

  bool get isSeries => type == 'series';
  bool get isEpisode => type == 'episode';

  double get progress {
    final p = positionSeconds, d = durationSeconds;
    if (p == null || d == null || d <= 0) return 0;
    return (p / d).clamp(0.0, 1.0);
  }

  /// True when playback stopped part-way through and a Resume button makes
  /// sense; near-finished items start over instead. A watched item with rewatch
  /// progress still resumes so starting over does not reset remote progress.
  bool get resumable => progress > 0 && progress < 0.95;
}

/// Everything the detail page needs: the item plus its episodes, in one call.
///
/// The local source inlines every episode of a series in the item response, so
/// seasons are derived from the episodes instead of being fetched separately.
class MediaDetail {
  const MediaDetail({required this.item, this.episodes = const []});

  final MediaItem item;
  final List<MediaItem> episodes;

  bool get hasEpisodes => episodes.isNotEmpty;

  /// Season numbers present, ascending; specials (season 0) go last.
  List<int> get seasons {
    final seen = <int>{
      for (final e in episodes)
        if (e.season != null) e.season!,
    };
    final list = seen.toList()
      ..sort((a, b) {
        if (a == 0) return 1;
        if (b == 0) return -1;
        return a.compareTo(b);
      });
    return list;
  }

  List<MediaItem> episodesOf(int season) =>
      episodes.where((e) => e.season == season).toList();
}

/// Skip markers of the current playback (`now_playing.skip`).
class SkipStatus {
  const SkipStatus({
    this.introStart,
    this.introEnd,
    this.outroStart,
    this.outroEnd,
    this.active = '',
  });

  final double? introStart;
  final double? introEnd;
  final double? outroStart;
  final double? outroEnd;

  /// '' | 'intro' | 'outro'
  final String active;

  bool get hasMarkers =>
      introStart != null ||
      introEnd != null ||
      outroStart != null ||
      outroEnd != null;

  factory SkipStatus.fromJson(Map<String, dynamic> json) => SkipStatus(
    introStart: (json['intro_start'] as num?)?.toDouble(),
    introEnd: (json['intro_end'] as num?)?.toDouble(),
    outroStart: (json['outro_start'] as num?)?.toDouble(),
    outroEnd: (json['outro_end'] as num?)?.toDouble(),
    active: json['active'] as String? ?? '',
  );
}

/// The daemon's current playback, from the `now_playing` event.
class NowPlaying {
  const NowPlaying({
    this.itemId = '',
    this.title = '',
    this.player = '',
    this.position = 0,
    this.duration = 0,
    this.paused = false,
    this.skip,
  });

  final String itemId;
  final String title;
  final String player;
  final double position; // seconds
  final double duration; // seconds
  final bool paused;
  final SkipStatus? skip;

  double get progress =>
      duration > 0 ? (position / duration).clamp(0.0, 1.0) : 0.0;

  factory NowPlaying.fromJson(Map<String, dynamic> json) => NowPlaying(
    itemId: json['item_id']?.toString() ?? '',
    title: json['title'] as String? ?? '',
    player: json['player'] as String? ?? '',
    position: (json['position'] as num?)?.toDouble() ?? 0,
    duration: (json['duration'] as num?)?.toDouble() ?? 0,
    paused: json['paused'] as bool? ?? false,
    skip: json['skip'] is Map
        ? SkipStatus.fromJson(Map<String, dynamic>.from(json['skip'] as Map))
        : null,
  );
}

/// A movie collection and its indexed movies, from
/// `/api/local/collection/{id}`.
/// Item kinds the search filter can ask for, spelled the way the daemon's
/// `kind` parameter expects them.
const mediaKindMovie = 'movie';
const mediaKindSeries = 'series';
const mediaKindEpisode = 'episode';

/// Every kind a source can return; the search bar starts on movies and series
/// because a keyword matching a show also matches all of its episodes.
const allMediaKinds = {mediaKindMovie, mediaKindSeries, mediaKindEpisode};

class MediaCollection {
  const MediaCollection({
    required this.collection,
    this.items = const [],
    this.editable = false,
  });

  final MediaItem collection;
  final List<MediaItem> items;

  /// True for hand-built box sets. Franchise collections come from the scraper
  /// and would be overwritten on the next match, so they stay read-only.
  final bool editable;
}

/// One playable file of an item (a movie can have several cuts/versions).
class MediaVersion {
  const MediaVersion({required this.path, required this.name});

  final String path;
  final String name;
}

/// One audio stream, probed by ffprobe. [id] is the 1-based ordinal mpv uses
/// for `--aid`; [index] is the absolute ffprobe stream index.
class AudioTrack {
  const AudioTrack({
    required this.id,
    required this.index,
    this.codec,
    this.channels = 0,
    this.layout,
    this.language,
    this.title,
    this.defaultTrack = false,
  });

  final int id;
  final int index;
  final String? codec;
  final int channels;
  final String? layout;
  final String? language;
  final String? title;
  final bool defaultTrack;
}

/// One chapter marker of a file.
class MediaChapter {
  const MediaChapter({required this.start, this.end = 0, this.title});

  final double start;
  final double end;
  final String? title;
}

/// File versions, audio tracks and chapters for the detail page. Empty when
/// ffprobe is unavailable or the item has no file.
class MediaInfo {
  const MediaInfo({
    this.itemId = 0,
    this.file,
    this.versions = const [],
    this.audio = const [],
    this.chapters = const [],
    this.probeOk = false,
  });

  /// Row the versions belong to. For a series this is the resume episode.
  final int itemId;
  final String? file;
  final List<MediaVersion> versions;
  final List<AudioTrack> audio;
  final List<MediaChapter> chapters;
  final bool probeOk;

  bool get hasOptions => versions.length > 1 || audio.length > 1;
}

/// One row on the home page. The title is localised by the daemon, so the page
/// never needs a per-kind translation table.
class HomeShelf {
  const HomeShelf({
    required this.kind,
    required this.title,
    required this.items,
    this.genre,
    this.rule,
    this.total,
  });

  /// continue | favorites | collections | genre | recent | top
  final String kind;
  final String title;
  final String? genre;

  /// One-line rule shown next to the title ("按加入时间倒序").
  final String? rule;

  /// De-duplicated count under this shelf's rule; can exceed items.length.
  final int? total;
  final List<MediaItem> items;
}

/// `GET /api/local/home`: the billboard, the shelves and the ambience hints.
class HomeFeed {
  const HomeFeed({
    this.featured = const [],
    this.shelves = const [],
    this.genres = const [],
    this.navGenres = const [],
    this.ambient = 'follow',
    this.topFade = true,
  });

  final List<MediaItem> featured;
  final List<HomeShelf> shelves;
  final List<String> genres;
  final List<String> navGenres;

  /// follow (sample the artwork), dark or light.
  final String ambient;
  final bool topFade;

  bool get isEmpty => featured.isEmpty && shelves.isEmpty;

  static const empty = HomeFeed();
}

/// One page of a list endpoint.
class Page<T> {
  const Page({required this.items, this.total, this.offset = 0});

  final List<T> items;
  final int? total;
  final int offset;

  bool get hasMore => total != null && offset + items.length < total!;
}

/// A query against a list endpoint.
class ItemQuery {
  const ItemQuery({
    this.kind,
    this.genre,
    this.library,
    this.sort,
    this.offset = 0,
    this.limit = 60,
    this.search,
    this.yearFrom,
    this.yearTo,
    this.ratingMin,
    this.favorite = false,
    this.playStatus,
    this.certification,
    this.dir,
    this.sourceId,
  });

  final String? kind; // movies | tv | all
  final String? genre;
  final String? library;
  final String? sort;
  final int offset;
  final int limit;
  final String? search;

  /// Release-year bounds; null means unbounded on that side.
  final int? yearFrom;
  final int? yearTo;

  /// Keep items rated at least this high.
  final double? ratingMin;
  final bool favorite;

  /// unplayed | progress | played, or null for any.
  final String? playStatus;

  /// Exact certification (PG-13, TV-14, ...), or null for any.
  final String? certification;

  /// asc | desc, or null for the sort's default direction.
  final String? dir;

  /// Media source filter: null = all, 0 = local folders, >0 = media_sources.id.
  final int? sourceId;

  ItemQuery copyWith({
    String? kind,
    String? genre,
    String? library,
    String? sort,
    int? offset,
    int? limit,
    String? search,
    int? yearFrom,
    int? yearTo,
    double? ratingMin,
    bool? favorite,
    String? playStatus,
    String? certification,
    String? dir,
    int? sourceId,
  }) => ItemQuery(
    kind: kind ?? this.kind,
    genre: genre ?? this.genre,
    library: library ?? this.library,
    sort: sort ?? this.sort,
    offset: offset ?? this.offset,
    limit: limit ?? this.limit,
    search: search ?? this.search,
    yearFrom: yearFrom ?? this.yearFrom,
    yearTo: yearTo ?? this.yearTo,
    ratingMin: ratingMin ?? this.ratingMin,
    favorite: favorite ?? this.favorite,
    playStatus: playStatus ?? this.playStatus,
    certification: certification ?? this.certification,
    dir: dir ?? this.dir,
    sourceId: sourceId ?? this.sourceId,
  );

  Map<String, dynamic> toQuery() => {
    if (kind != null) 'kind': kind,
    if (genre != null) 'genre': genre,
    if (library != null) 'library': library,
    if (sort != null) 'sort': sort,
    if (dir != null) 'dir': dir,
    'offset': offset,
    'limit': limit,
    if (search != null) 'q': search,
    if (yearFrom != null) 'year_from': yearFrom,
    if (yearTo != null) 'year_to': yearTo,
    if (ratingMin != null) 'rating_min': ratingMin,
    if (favorite) 'favorite': 1,
    if (playStatus != null) 'play': playStatus,
    if (certification != null) 'certification': certification,
  };
}
