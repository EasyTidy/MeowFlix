import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/models/media.dart';
import '../../core/providers.dart';

/// What a grid page shows: the kind comes from the route, the genre name from
/// `/genre/:name`. Kept as a value type so the family provider caches per page.
class BrowseQuery {
  const BrowseQuery({
    required this.kind,
    this.genre,
    this.sort,
    this.dir,
    this.yearFrom,
    this.yearTo,
    this.ratingMin,
    this.favorite = false,
    this.playStatus,
    this.certification,
    this.sourceId,
  });

  /// recent | movies | tv | genre | collections | all | continue
  final String kind;
  final String? genre;

  /// Listing sort (title | updated | year | rating); null = the daemon's
  /// default. Persisted for the movies/TV pages.
  final String? sort;

  /// asc | desc, or null for the sort's default direction.
  final String? dir;
  final int? yearFrom;
  final int? yearTo;
  final double? ratingMin;
  final bool favorite;
  final String? playStatus;
  final String? certification;
  final int? sourceId;

  ItemQuery _filters({String? kind}) => ItemQuery(
        kind: kind,
        sort: sort,
        dir: dir,
        genre: genre,
        yearFrom: yearFrom,
        yearTo: yearTo,
        ratingMin: ratingMin,
        favorite: favorite,
        playStatus: playStatus,
        certification: certification,
        sourceId: sourceId,
      );

  ItemQuery get itemQuery => switch (kind) {
        'movies' => _filters(kind: 'movies'),
        'tv' => _filters(kind: 'tv'),
        // The daemon has no "recent" route: recency is the updated sort.
        'recent' => const ItemQuery(sort: 'updated'),
        'genre' => ItemQuery(
            kind: 'all',
            genre: genre,
            sort: sort ?? 'updated',
            dir: dir,
          ),
        'all' => _filters(kind: 'all'),
        'continue' => _filters(kind: 'continue'),
        _ => const ItemQuery(),
      };

  @override
  bool operator ==(Object other) =>
      other is BrowseQuery &&
      other.kind == kind &&
      other.genre == genre &&
      other.sort == sort &&
      other.dir == dir &&
      other.yearFrom == yearFrom &&
      other.yearTo == yearTo &&
      other.ratingMin == ratingMin &&
      other.favorite == favorite &&
      other.playStatus == playStatus &&
      other.certification == certification &&
      other.sourceId == sourceId;

  @override
  int get hashCode => Object.hash(
        kind,
        genre,
        sort,
        dir,
        yearFrom,
        yearTo,
        ratingMin,
        favorite,
        playStatus,
        certification,
        sourceId,
      );
}

class GridState {
  const GridState({
    this.items = const [],
    this.total,
    this.loading = false,
    this.error,
    this.exhausted = false,
  });

  final List<MediaItem> items;

  /// Server-reported total, when the endpoint supplies one.
  final int? total;
  final bool loading;
  final String? error;
  final bool exhausted;

  GridState copyWith({
    List<MediaItem>? items,
    int? total,
    bool? loading,
    String? error,
    bool clearError = false,
    bool? exhausted,
  }) =>
      GridState(
        items: items ?? this.items,
        total: total ?? this.total,
        loading: loading ?? this.loading,
        error: clearError ? null : (error ?? this.error),
        exhausted: exhausted ?? this.exhausted,
      );
}

/// Appends pages of items until the endpoint runs out. One page is 60 items,
/// so a 5,000-item library costs 84 requests. The provider lives for the app's
/// lifetime, so those MediaItem rows stay in memory (posters are loaded
/// lazily and held by the image cache's LRU, not by this list).
class GridNotifier extends Notifier<GridState> {
  GridNotifier(this.arg);

  /// The family argument: the grid's kind and optional genre.
  final BrowseQuery arg;

  static const int pageSize = 60;

  bool _busy = false;

  /// A library event arrived while a page request was in flight. The request
  /// captured the pre-refresh list, so a refresh is queued instead of being
  /// dropped (which used to leave the grid on stale data).
  bool _pendingRefresh = false;

  /// The library revision this grid's state reflects. A non-autoDispose grid
  /// outlives its page, so a scan that finishes while the page is unmounted
  /// leaves the cached state stale; the page checks [isStale] when it mounts
  /// again and calls [refreshIfStale].
  int _revision = 0;

  bool get isStale => _revision != ref.read(libraryRevisionProvider);

  @override
  GridState build() {
    // Watch the active source: switching between local and the media server
    // (or reconnecting) must rebuild the grid and reload its first page
    // instead of keeping the previous source's empty or stale state.
    ref.watch(mediaSourceProvider);
    _revision = ref.read(libraryRevisionProvider);
    Future.microtask(loadMore);
    return const GridState(loading: true);
  }

  /// Refreshes the grid when a library event happened while its page was not
  /// mounted (the page's listener only fires while mounted).
  Future<void> refreshIfStale() async {
    if (!isStale) return;
    _revision = ref.read(libraryRevisionProvider);
    await refresh();
  }

  Future<void> loadMore() async {
    if (_busy) return;
    final current = state;
    if (current.exhausted) return;

    _busy = true;
    final revision = ref.read(libraryRevisionProvider);
    state = current.copyWith(loading: true, clearError: true);
    try {
      final source = ref.read(mediaSourceProvider);
      final page = await source.items(
        arg.itemQuery.copyWith(offset: current.items.length, limit: pageSize),
      );
      if (!ref.mounted) return;
      if (ref.read(libraryRevisionProvider) != revision) {
        // The library changed while this page was in flight; the response is
        // already stale, so load the fresh first page after it.
        _pendingRefresh = true;
      }
      final items = [...current.items, ...page.items];
      final exhausted =
          page.items.isEmpty || (page.total != null && items.length >= page.total!);
      state = state.copyWith(
        items: items,
        total: page.total ?? current.total,
        loading: false,
        exhausted: exhausted,
        clearError: true,
      );
    } catch (e) {
      if (!ref.mounted) return;
      state = state.copyWith(
        loading: false,
        error: e.toString(),
      );
    } finally {
      _busy = false;
      if (_pendingRefresh && ref.mounted) {
        _pendingRefresh = false;
        // The queued refresh must run after the in-flight request has written
        // its (now stale) result, so it starts from a clean state.
        await refresh();
      }
    }
  }

  /// Drops everything and loads the first page again (library events). When a
  /// page request is in flight the refresh is queued for its completion.
  Future<void> refresh() async {
    if (_busy) {
      _pendingRefresh = true;
      return;
    }
    _revision = ref.read(libraryRevisionProvider);
    state = const GridState(loading: true);
    await loadMore();
  }
}

final browseGridProvider =
    NotifierProvider.family<GridNotifier, GridState, BrowseQuery>(
  GridNotifier.new,
  // The grid reads mediaSourceProvider, which sits on the session chain. The
  // session is overridden in the nested ProviderScope, so the whole chain must
  // declare the dependency or Riverpod falls back to the throwing original.
  dependencies: [mediaSourceProvider, sessionProvider],
);
