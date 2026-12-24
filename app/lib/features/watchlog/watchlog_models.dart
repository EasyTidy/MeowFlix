/// One record in the external watch log (a title watched at a cinema or on a
/// streaming service). Records live only in the app and never enter the local
/// media library.
class ExternalWatch {
  const ExternalWatch({
    required this.id,
    required this.title,
    this.year = 0,
    this.kind = 'movie',
    this.tmdbID = 0,
    this.watchedAt = '',
    this.venue = '',
    this.venueKind = '',
    this.rating = 0,
    this.favorite = false,
    this.note = '',
    this.posterPath = '',
    this.backdropPath = '',
    this.overview = '',
    this.isAdult = false,
    this.matchState = 'unmatched',
    this.duplicate = false,
    this.localMatches = const [],
  });

  final int id;
  final String title;
  final int year;
  final String kind;
  final int tmdbID;
  final String watchedAt;
  final String venue;
  final String venueKind;
  final double rating;
  final bool favorite;
  final String note;
  final String posterPath;
  final String backdropPath;
  final String overview;
  final bool isAdult;
  final String matchState;
  final bool duplicate;
  final List<int> localMatches;

  factory ExternalWatch.fromJson(Map<String, dynamic> json) => ExternalWatch(
    id: (json['id'] as num?)?.toInt() ?? 0,
    title: json['title'] as String? ?? '',
    year: (json['year'] as num?)?.toInt() ?? 0,
    kind: json['kind'] as String? ?? 'movie',
    tmdbID: (json['tmdb_id'] as num?)?.toInt() ?? 0,
    watchedAt: json['watched_at'] as String? ?? '',
    venue: json['venue'] as String? ?? '',
    venueKind: json['venue_kind'] as String? ?? '',
    rating: (json['rating'] as num?)?.toDouble() ?? 0,
    favorite: json['favorite'] as bool? ?? false,
    note: json['note'] as String? ?? '',
    posterPath: json['poster_path'] as String? ?? '',
    backdropPath: json['backdrop_path'] as String? ?? '',
    overview: json['overview'] as String? ?? '',
    isAdult: json['is_adult'] as bool? ?? false,
    matchState: json['match_state'] as String? ?? 'unmatched',
    duplicate: json['duplicate'] as bool? ?? false,
    localMatches:
        (json['local_matches'] as List?)
            ?.whereType<num>()
            .map((e) => e.toInt())
            .toList() ??
        const [],
  );

  Map<String, dynamic> toJson() => {
    'title': title,
    if (year > 0) 'year': year,
    'kind': kind,
    if (tmdbID > 0) 'tmdb_id': tmdbID,
    if (watchedAt.isNotEmpty) 'watched_at': watchedAt,
    if (venue.isNotEmpty) 'venue': venue,
    if (venueKind.isNotEmpty) 'venue_kind': venueKind,
    if (rating > 0) 'rating': rating,
    if (favorite) 'favorite': true,
    if (note.isNotEmpty) 'note': note,
    if (isAdult) 'is_adult': true,
  };
}

/// Query parameters for the watch log list endpoint. Value equality makes it
/// safe to use as a Riverpod family key.
class WatchlogFilter {
  const WatchlogFilter({
    this.query = '',
    this.year = 0,
    this.venueKind = '',
    this.favorite,
    this.from = '',
    this.to = '',
    this.sort = '',
    this.limit = 0,
    this.offset = 0,
  });

  final String query;
  final int year;
  final String venueKind;
  final bool? favorite;
  final String from;
  final String to;
  final String sort;
  final int limit;
  final int offset;

  WatchlogFilter copyWith({
    String? query,
    int? year,
    String? venueKind,
    Object? favorite = _unset,
    String? from,
    String? to,
    String? sort,
    int? limit,
    int? offset,
  }) => WatchlogFilter(
    query: query ?? this.query,
    year: year ?? this.year,
    venueKind: venueKind ?? this.venueKind,
    favorite: identical(favorite, _unset) ? this.favorite : favorite as bool?,
    from: from ?? this.from,
    to: to ?? this.to,
    sort: sort ?? this.sort,
    limit: limit ?? this.limit,
    offset: offset ?? this.offset,
  );

  Map<String, dynamic> toQuery() => {
    if (query.trim().isNotEmpty) 'query': query.trim(),
    if (year > 0) 'year': year,
    if (venueKind.isNotEmpty) 'venue_kind': venueKind,
    if (favorite != null) 'favorite': favorite.toString(),
    if (from.isNotEmpty) 'from': from,
    if (to.isNotEmpty) 'to': to,
    if (sort.isNotEmpty) 'sort': sort,
    if (limit > 0) 'limit': limit,
    if (offset > 0) 'offset': offset,
  };

  @override
  bool operator ==(Object other) =>
      other is WatchlogFilter &&
      other.query == query &&
      other.year == year &&
      other.venueKind == venueKind &&
      other.favorite == favorite &&
      other.from == from &&
      other.to == to &&
      other.sort == sort &&
      other.limit == limit &&
      other.offset == offset;

  @override
  int get hashCode => Object.hash(
    query,
    year,
    venueKind,
    favorite,
    from,
    to,
    sort,
    limit,
    offset,
  );
}

const Object _unset = Object();

class WatchlogList {
  const WatchlogList({
    required this.items,
    required this.total,
    this.limit = 50,
    this.offset = 0,
  });

  final List<ExternalWatch> items;
  final int total;
  final int limit;
  final int offset;
}
