import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/media_actions.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/meow_grid.dart';
import '../../core/widgets/message_view.dart';
import '../collections/collection_page.dart';
import 'grid_controller.dart';

/// Grid pages: recently added, movies, TV, genre and collections. Items load
/// lazily in pages of 60 and the library event refreshes them in place.
///
/// Movies and TV also get a filter/sort bar: the sort is persisted in the
/// daemon's SQLite settings, the filters live with the page.
class BrowsePage extends ConsumerStatefulWidget {
  const BrowsePage({
    super.key,
    required this.titleKey,
    required this.kind,
    this.genre,
    this.titleText,
  });

  /// Translation key for the header (`page.movies`).
  final String titleKey;

  /// Overrides the translated header; the genre name comes from the URL.
  final String? titleText;

  /// recent | movies | tv | genre | collections
  final String kind;
  final String? genre;

  @override
  ConsumerState<BrowsePage> createState() => _BrowsePageState();
}

class _BrowsePageState extends ConsumerState<BrowsePage> {
  final ScrollController _scroll = ScrollController();

  /// Filter state for the Movies/TV bar; genre pages fix the genre in the URL.
  String? _genre;
  String _year = 'all';
  String _rating = 'all';
  bool _favorite = false;

  /// Rebuilt on every build so the scroll listener can use the same query.
  late BrowseQuery _query;

  bool get _filterable => widget.kind == 'movies' || widget.kind == 'tv';

  static const _yearRanges = <String, (int?, int?)>{
    'all': (null, null),
    '2020': (2020, 2029),
    '2010': (2010, 2019),
    '2000': (2000, 2009),
    '1990': (1990, 1999),
    'older': (null, 1989),
  };

  BrowseQuery _buildQuery(String sort) {
    if (!_filterable) {
      return BrowseQuery(
        kind: widget.kind,
        genre: widget.genre ?? (widget.kind == 'genre' ? widget.titleText : null),
      );
    }
    final (from, to) = _yearRanges[_year] ?? (null, null);
    return BrowseQuery(
      kind: widget.kind,
      sort: sort,
      genre: _genre,
      yearFrom: from,
      yearTo: to,
      ratingMin: _rating == 'all' ? null : double.tryParse(_rating),
      favorite: _favorite,
    );
  }

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  void _onScroll() {
    if (!_scroll.hasClients) return;
    final position = _scroll.position;
    // Start the next page before the user reaches the bottom.
    if (position.pixels >= position.maxScrollExtent - 600) {
      ref.read(browseGridProvider(_query).notifier).loadMore();
    }
  }

  /// Filters create a fresh grid, so send the list back to the top.
  void _applyFilter(VoidCallback change) {
    setState(change);
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  @override
  Widget build(BuildContext context) {
    if (widget.kind == 'collections') {
      return const CollectionsView();
    }
    final i18n = ref.watch(i18nProvider);
    final sort = ref.watch(browseSortProvider).asData?.value ?? 'title';
    _query = _buildQuery(sort);

    // A scan finished or the library changed: re-fetch the first page.
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      ref.read(browseGridProvider(_query).notifier).refresh();
    });

    final state = ref.watch(browseGridProvider(_query));
    final genres = _filterable
        ? ref.watch(localGenresProvider).asData?.value ?? const <String>[]
        : const <String>[];

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          LayoutBuilder(
            builder: (context, constraints) {
              final header = _Header(
                title: widget.titleText ?? i18n.t(widget.titleKey),
                count: state.total,
              );
              if (!_filterable) return header;
              final filters = _FilterBar(
                i18n: i18n,
                sort: sort,
                onSort: (value) {
                  ref.read(browseSortProvider.notifier).set(value);
                  if (_scroll.hasClients) _scroll.jumpTo(0);
                },
                genre: _genre,
                genres: genres,
                onGenre: (value) => _applyFilter(() => _genre = value),
                year: _year,
                onYear: (value) => _applyFilter(() => _year = value),
                rating: _rating,
                onRating: (value) => _applyFilter(() => _rating = value),
                favorite: _favorite,
                onFavorite: (value) => _applyFilter(() => _favorite = value),
                onReset: () => _applyFilter(() {
                  _genre = null;
                  _year = 'all';
                  _rating = 'all';
                  _favorite = false;
                }),
              );
              // One line with the title on a wide window; stack on narrow ones.
              if (constraints.maxWidth >= 1000) {
                return Row(
                  children: [Expanded(child: header), filters],
                );
              }
              return Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  header,
                  const SizedBox(height: 12),
                  filters,
                ],
              );
            },
          ),
          const SizedBox(height: 12),
          Expanded(child: _body(state, i18n)),
        ],
      ),
    );
  }

  Widget _body(GridState state, I18n i18n) {
    if (state.items.isEmpty) {
      if (state.loading) {
        return const Center(child: CircularProgressIndicator(strokeWidth: 2));
      }
      if (state.error != null) {
        return MessageView(
          icon: Icons.cloud_off_outlined,
          text: i18n.t('common.loadFailed'),
          detail: state.error,
          action: TextButton(
            onPressed: () =>
                ref.read(browseGridProvider(_query).notifier).refresh(),
            child: Text(i18n.t('common.retry')),
          ),
        );
      }
      return MessageView(
        icon: Icons.movie_filter_outlined,
        text: i18n.t('grid.empty'),
        detail: i18n.t('grid.emptyHint'),
      );
    }

    return GridView.builder(
      controller: _scroll,
      padding: const EdgeInsets.only(bottom: 24),
      gridDelegate: meowGridDelegate,
      itemCount: state.items.length + (state.loading ? 1 : 0),
      itemBuilder: (context, index) {
        if (index >= state.items.length) {
          return const Center(
            child: SizedBox(
              width: 22,
              height: 22,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
          );
        }
        final item = state.items[index];
        return MediaCard(
          item: item,
          onPlay: () => playMedia(context, ref, item),
        );
      },
    );
  }
}

/// Sort and the most useful Emby-style filters: genre, decade, minimum
/// rating and favorites.
class _FilterBar extends StatelessWidget {
  const _FilterBar({
    required this.i18n,
    required this.sort,
    required this.onSort,
    required this.genre,
    required this.genres,
    required this.onGenre,
    required this.year,
    required this.onYear,
    required this.rating,
    required this.onRating,
    required this.favorite,
    required this.onFavorite,
    required this.onReset,
  });

  final I18n i18n;
  final String sort;
  final ValueChanged<String> onSort;
  final String? genre;
  final List<String> genres;
  final ValueChanged<String?> onGenre;
  final String year;
  final ValueChanged<String> onYear;
  final String rating;
  final ValueChanged<String> onRating;
  final bool favorite;
  final ValueChanged<bool> onFavorite;
  final VoidCallback onReset;

  @override
  Widget build(BuildContext context) {
    final dirty =
        genre != null || year != 'all' || rating != 'all' || favorite;
    return Wrap(
      spacing: LumenSpace.sm,
      runSpacing: LumenSpace.sm,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        SizedBox(
          width: 150,
          child: LumenSelect<String>(
            value: sort,
            options: [
              ('title', i18n.t('sort.title')),
              ('updated', i18n.t('sort.updated')),
              ('year', i18n.t('sort.year')),
              ('rating', i18n.t('sort.rating')),
            ],
            onChanged: onSort,
          ),
        ),
        SizedBox(
          width: 150,
          child: LumenSelect<String>(
            value: genre ?? '',
            options: [
              ('', i18n.t('filter.allGenres')),
              for (final g in genres) (g, g),
            ],
            onChanged: (value) => onGenre(value.isEmpty ? null : value),
          ),
        ),
        SizedBox(
          width: 140,
          child: LumenSelect<String>(
            value: year,
            options: [
              ('all', i18n.t('filter.anyYear')),
              ('2020', i18n.t('filter.decade', {'from': 2020})),
              ('2010', i18n.t('filter.decade', {'from': 2010})),
              ('2000', i18n.t('filter.decade', {'from': 2000})),
              ('1990', i18n.t('filter.decade', {'from': 1990})),
              ('older', i18n.t('filter.older')),
            ],
            onChanged: onYear,
          ),
        ),
        SizedBox(
          width: 130,
          child: LumenSelect<String>(
            value: rating,
            options: [
              ('all', i18n.t('filter.anyRating')),
              ('8', '≥ 8'),
              ('7', '≥ 7'),
              ('6', '≥ 6'),
            ],
            onChanged: onRating,
          ),
        ),
        LumenButton(
          label: i18n.t('filter.favorite'),
          icon: favorite ? Icons.favorite : Icons.favorite_border,
          variant: favorite
              ? LumenButtonVariant.primary
              : LumenButtonVariant.secondary,
          size: LumenButtonSize.medium,
          onPressed: () => onFavorite(!favorite),
        ),
        if (dirty)
          LumenButton(
            label: i18n.t('filter.reset'),
            variant: LumenButtonVariant.ghost,
            size: LumenButtonSize.medium,
            onPressed: onReset,
          ),
      ],
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({required this.title, this.count});

  final String title;
  final int? count;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.baseline,
      textBaseline: TextBaseline.alphabetic,
      children: [
        Text(
          title,
          style: TextStyle(
            color: tokens.text,
            fontSize: 20,
            fontWeight: FontWeight.w600,
          ),
        ),
        if (count != null) ...[
          const SizedBox(width: 8),
          Text(
            '$count',
            style: TextStyle(color: tokens.muted, fontSize: 13),
          ),
        ],
      ],
    );
  }
}
