import 'dart:math';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/media_actions.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/models/media_source.dart';
import '../../core/source/local_source.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/meow_grid.dart';
import '../../core/widgets/message_view.dart';
import '../collections/collection_page.dart';
import 'grid_controller.dart';

/// The filters shared by the toolbar dialog and the grid query.
@immutable
class _Filters {
  const _Filters({
    this.genre,
    this.year = 'all',
    this.rating = 'all',
    this.favorite = false,
    this.playStatus = 'any',
    this.certification = '',
    this.sourceId,
  });

  final String? genre;
  final String year;
  final String rating;
  final bool favorite;

  /// any | unplayed | progress | played.
  final String playStatus;

  /// Empty = any certification.
  final String certification;

  /// null = all sources, 0 = local folders, >0 = media source id.
  final int? sourceId;

  int get count =>
      (genre != null ? 1 : 0) +
      (year != 'all' ? 1 : 0) +
      (rating != 'all' ? 1 : 0) +
      (favorite ? 1 : 0) +
      (playStatus != 'any' ? 1 : 0) +
      (certification.isNotEmpty ? 1 : 0) +
      (sourceId != null ? 1 : 0);

  bool get active => count > 0;

  /// Emby supports genre/year/rating/favorite/play-status; certification is
  /// local-only.
  _Filters get withoutLocalOnly => _Filters(
        genre: genre,
        year: year,
        rating: rating,
        favorite: favorite,
        playStatus: playStatus,
      );
}

/// Grid pages: recently added, movies, TV, genre and collections. Items load
/// lazily in pages of 60 and the library event refreshes them in place.
///
/// Movies and TV get a library toolbar: sort (persisted), a filter dialog, a
/// grid/list switch and the result count. The sort lives in the daemon's
/// SQLite settings so it survives restarts.
class BrowsePage extends ConsumerStatefulWidget {
  const BrowsePage({
    super.key,
    required this.titleKey,
    required this.kind,
    this.genre,
    this.titleText,
    this.initialQuery,
  });

  /// Translation key for the header (`page.movies`).
  final String titleKey;

  /// Overrides the translated header; the genre name comes from the URL.
  final String? titleText;

  /// recent | movies | tv | genre | collections | all | continue
  final String kind;
  final String? genre;

  /// Initial filter/sort state read from the URL (the `/all` page).
  final Map<String, String>? initialQuery;

  @override
  ConsumerState<BrowsePage> createState() => _BrowsePageState();
}

class _BrowsePageState extends ConsumerState<BrowsePage> {
  final ScrollController _scroll = ScrollController();

  /// Filter state for the Movies/TV toolbar; genre pages fix it in the URL.
  _Filters _filters = const _Filters();
  bool _wideView = false;

  /// Narrowest header that keeps the title, the sort control and the toolbar
  /// on one line with the toolbar pinned right. The row needs roughly 550px in
  /// zh/en (title + sort ≈ 150, toolbar ≈ 350, gaps ≈ 50), so the limit is set
  /// below the smallest content width the window allows: 960 - 224 (side nav)
  /// - 48 (page padding) = 688px. Only extreme text scaling hits the stacked
  /// fallback; the title gives way with an ellipsis first.
  static const double _singleRowMinWidth = 640;

  /// Sort/direction for the `/all` page, seeded from and written back to the
  /// URL so refresh, back and shared links reproduce the same view.
  String? _urlSort;
  String? _urlDir;

  /// Rebuilt on every build so the scroll listener can use the same query.
  late BrowseQuery _query;

  bool get _filterable =>
      widget.kind == 'movies' || widget.kind == 'tv' || widget.kind == 'all';

  static const _yearRanges = <String, (int?, int?)>{
    'all': (null, null),
    '2020': (2020, 2029),
    '2010': (2010, 2019),
    '2000': (2000, 2009),
    '1990': (1990, 1999),
    'older': (null, 1989),
  };

  BrowseQuery _buildQuery(String sort, _Filters filters) {
    if (!_filterable) {
      return BrowseQuery(
        kind: widget.kind,
        genre: widget.genre ?? (widget.kind == 'genre' ? widget.titleText : null),
      );
    }
    final (from, to) = _yearRanges[filters.year] ?? (null, null);
    return BrowseQuery(
      kind: widget.kind,
      sort: sort,
      dir: widget.kind == 'all' ? _urlDir : null,
      genre: filters.genre,
      yearFrom: from,
      yearTo: to,
      ratingMin:
          filters.rating == 'all' ? null : double.tryParse(filters.rating),
      favorite: filters.favorite,
      playStatus: filters.playStatus == 'any' ? null : filters.playStatus,
      certification:
          filters.certification.isEmpty ? null : filters.certification,
      sourceId: filters.sourceId,
    );
  }

  @override
  void initState() {
    super.initState();
    final p = widget.initialQuery ?? const <String, String>{};
    _urlSort = p['sort'];
    _urlDir = p['dir'];
    _filters = _Filters(
      genre: p['genre'],
      year: p['year'] ?? 'all',
      rating: p['rating'] ?? 'all',
      favorite: p['favorite'] == '1',
      playStatus: _playOf(p['watch']) ?? 'any',
      certification: p['certification'] ?? '',
      sourceId: int.tryParse(p['source'] ?? ''),
    );
    _scroll.addListener(_onScroll);
  }

  /// URL `watch=unwatched|inprogress|watched` → the dialog's play status.
  static String? _playOf(String? watch) => switch (watch) {
        'unwatched' => 'unplayed',
        'inprogress' => 'progress',
        'watched' => 'played',
        _ => null,
      };

  static String _watchOf(String play) => switch (play) {
        'unplayed' => 'unwatched',
        'progress' => 'inprogress',
        'played' => 'watched',
        _ => play,
      };

  /// Mirror the `/all` filter/sort state into the URL.
  void _syncUrl() {
    if (widget.kind != 'all') return;
    final params = <String, String>{};
    if (_urlSort != null) params['sort'] = _urlSort!;
    if (_urlDir != null) params['dir'] = _urlDir!;
    if (_filters.favorite) params['favorite'] = '1';
    if (_filters.genre != null) params['genre'] = _filters.genre!;
    if (_filters.year != 'all') params['year'] = _filters.year;
    if (_filters.rating != 'all') params['rating'] = _filters.rating;
    if (_filters.playStatus != 'any') {
      params['watch'] = _watchOf(_filters.playStatus);
    }
    if (_filters.certification.isNotEmpty) {
      params['certification'] = _filters.certification;
    }
    if (_filters.sourceId != null) {
      params['source'] = '${_filters.sourceId}';
    }
    final uri = Uri(
      path: '/all',
      queryParameters: params.isEmpty ? null : params,
    );
    GoRouter.of(context).replace(uri.toString());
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
  void _applyFilters(_Filters filters) {
    setState(() => _filters = filters);
    _syncUrl();
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  void _applySort(String sort) {
    if (widget.kind == 'all') {
      setState(() => _urlSort = sort);
      _syncUrl();
    } else {
      ref.read(browseSortProvider.notifier).set(sort);
    }
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  Future<void> _openFilters(
    I18n i18n,
    String sort,
    List<String> genres,
    List<String> certifications,
    bool local,
  ) async {
    await showDialog<void>(
      context: context,
      builder: (_) => _FilterDialog(
        kind: widget.kind,
        sort: sort,
        genres: genres,
        certifications: certifications,
        local: local,
        initial: local ? _filters : _filters.withoutLocalOnly,
        onChanged: _applyFilters,
      ),
    );
  }

  /// Shuffle: the local library picks server-side under the current filters;
  /// a media server can only shuffle what the grid already loaded.
  Future<void> _randomPlay(I18n i18n) async {
    MediaItem? item;
    if (ref.read(useLibSourceProvider)) {
      final state = ref.read(browseGridProvider(_query));
      if (state.items.isNotEmpty) {
        item = state.items[Random().nextInt(state.items.length)];
      }
    } else {
      try {
        final json = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
              'api/local/random',
              query: LocalSource.apiQuery(_query.itemQuery),
            );
        item = LocalSource.fromJson(json);
      } on ApiException catch (error) {
        // A 404 simply means the filters match nothing; show the friendly
        // "nothing to play" message instead of the raw API error.
        if (error.statusCode == 404) {
          item = null;
        } else {
          if (mounted) {
            ScaffoldMessenger.of(
              context,
            ).showSnackBar(SnackBar(content: Text('$error')));
          }
          return;
        }
      } on Object catch (error) {
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(SnackBar(content: Text('$error')));
        }
        return;
      }
    }
    if (!mounted) return;
    if (item == null) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(i18n.t('filter.randomEmpty'))));
      return;
    }
    await playMedia(context, ref, item);
  }

  @override
  Widget build(BuildContext context) {
    if (widget.kind == 'collections') {
      return const CollectionsView();
    }
    final i18n = ref.watch(i18nProvider);
    final local = !ref.watch(useLibSourceProvider);
    var sort = _urlSort ?? ref.watch(browseSortProvider).asData?.value ?? 'title';
    if (!local && (sort == 'runtime' || sort == 'lastplayed')) {
      sort = 'title';
    }
    final filters = local ? _filters : _filters.withoutLocalOnly;
    _query = _buildQuery(sort, filters);

    // A scan finished or the library changed: re-fetch the first page.
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      Future<void>.microtask(
        () => ref.read(browseGridProvider(_query).notifier).refreshIfStale(),
      );
    });

    final state = ref.watch(browseGridProvider(_query));
    // The grid provider outlives its page; if the library changed while this
    // page was unmounted, its listener did not run. Refresh the stale cache on
    // mount instead of showing the pre-scan items (no artwork).
    if (ref.read(browseGridProvider(_query).notifier).isStale) {
      Future<void>.microtask(
        ref.read(browseGridProvider(_query).notifier).refreshIfStale,
      );
    }
    final genres = _filterable
        ? ref.watch(sourceGenresProvider).asData?.value ?? const <String>[]
        : const <String>[];
    final certifications = _filterable
        ? ref.watch(localCertificationsProvider(widget.kind)).asData?.value ??
              const <String>[]
        : const <String>[];
    final total = ref.watch(browseTotalProvider(widget.kind)).asData?.value;

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          LayoutBuilder(
            builder: (context, constraints) {
              final title = _Title(
                text: widget.titleText ?? i18n.t(widget.titleKey),
              );
              if (!_filterable) {
                return Row(
                  crossAxisAlignment: CrossAxisAlignment.baseline,
                  textBaseline: TextBaseline.alphabetic,
                  children: [
                    title,
                    if (state.total != null) ...[
                      const SizedBox(width: 8),
                      _CountText(i18n: i18n, total: state.total),
                    ],
                  ],
                );
              }
              final sortCtl = _SortControl(
                i18n: i18n,
                sort: sort,
                onPick: _applySort,
                allowRuntime: local && widget.kind != 'tv',
                allowLastPlayed: local,
              );
              final toolbar = Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _FilterControl(
                    i18n: i18n,
                    filters: filters,
                    onTap: () => _openFilters(
                      i18n,
                      sort,
                      genres,
                      certifications,
                      local,
                    ),
                  ),
                  const SizedBox(width: 8),
                  _ToolbarControl(
                    icon: Icons.shuffle,
                    label: i18n.t('filter.random'),
                    onTap: () => _randomPlay(i18n),
                  ),
                  const SizedBox(width: 8),
                  _ToolbarDivider(),
                  const SizedBox(width: 8),
                  _ViewToggle(
                    wide: _wideView,
                    i18n: i18n,
                    onChanged: (wide) => setState(() => _wideView = wide),
                  ),
                  const SizedBox(width: 12),
                  _CountText(
                    i18n: i18n,
                    total: total,
                    filtered: filters.active ? state.total : null,
                  ),
                ],
              );
              if (constraints.maxWidth >= _singleRowMinWidth) {
                // The toolbar is pinned to the right edge; the title takes the
                // slack and ellipsizes only when the row genuinely runs out of
                // room, so no width threshold can strand it on a second row.
                return Row(
                  children: [
                    Expanded(
                      child: Row(
                        children: [
                          Flexible(child: title),
                          const SizedBox(width: 12),
                          sortCtl,
                        ],
                      ),
                    ),
                    const SizedBox(width: 12),
                    toolbar,
                  ],
                );
              }
              return Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(children: [title, const SizedBox(width: 12), sortCtl]),
                  const SizedBox(height: 12),
                  toolbar,
                ],
              );
            },
          ),
          const SizedBox(height: 12),
          Expanded(child: _gridBody(state, i18n)),
        ],
      ),
    );
  }

  Widget _gridBody(GridState state, I18n i18n) {
    if (state.items.isEmpty) return _empty(state, i18n);

    return GridView.builder(
      controller: _scroll,
      padding: const EdgeInsets.only(bottom: 24),
      gridDelegate: _wideView
          ? const SliverGridDelegateWithMaxCrossAxisExtent(
              maxCrossAxisExtent: 380,
              mainAxisSpacing: 24,
              crossAxisSpacing: 16,
              childAspectRatio: 1.5,
            )
          : meowGridDelegate,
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
          wide: _wideView,
          continueWatching: widget.kind == 'continue',
          onPlay: () => playMedia(context, ref, item),
        );
      },
    );
  }

  Widget _empty(GridState state, I18n i18n) {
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
}

/// The page title in the Lumen title size.
class _Title extends StatelessWidget {
  const _Title({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    return Text(
      text,
      maxLines: 1,
      overflow: TextOverflow.ellipsis,
      style: TextStyle(
        color: context.tokens.text,
        fontSize: 20,
        fontWeight: FontWeight.w600,
      ),
    );
  }
}

/// "466 项" or, while filters are on, "12 / 466 项".
class _CountText extends StatelessWidget {
  const _CountText({required this.i18n, this.total, this.filtered});

  final I18n i18n;
  final int? total;
  final int? filtered;

  @override
  Widget build(BuildContext context) {
    final label = filtered != null && total != null
        ? i18n.t('filter.countOf', {'n': filtered, 'total': total})
        : total != null
        ? i18n.t('filter.count', {'n': total})
        : '';
    return Text(
      label,
      style: TextStyle(
        color: LumenPalette.of(context).textTertiary,
        fontSize: 13,
        fontFeatures: const [FontFeature.tabularFigures()],
      ),
    );
  }
}

/// One 38px pill in the toolbar. [active] paints it in the accent tone.
class _ToolbarControl extends StatelessWidget {
  const _ToolbarControl({
    required this.icon,
    required this.label,
    this.trailing,
    this.active = false,
    this.onTap,
  });

  final IconData icon;
  final String label;
  final IconData? trailing;
  final bool active;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      onTap: onTap,
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        child: Container(
          height: LumenSizes.control,
          padding: const EdgeInsets.symmetric(horizontal: LumenSpace.md),
          decoration: BoxDecoration(
            color: active ? p.accentSoft : p.raised,
            borderRadius: LumenRadius.rSm,
            border: Border.all(
              color: active ? p.accent.withValues(alpha: 0.5) : p.hairline,
            ),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, size: 16, color: active ? p.accent : p.textSecondary),
              const SizedBox(width: LumenSpace.sm),
              Text(
                label,
                style: LumenType.body.copyWith(
                  fontSize: 14,
                  color: active ? p.accent : p.textPrimary,
                  fontWeight: active ? FontWeight.w600 : FontWeight.w500,
                ),
              ),
              if (trailing != null) ...[
                const SizedBox(width: LumenSpace.xs),
                Icon(trailing, size: 14, color: p.textTertiary),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

String _sortLabel(I18n i18n, String sort) => switch (sort) {
      'updated' => i18n.t('sort.updated'),
      'year' => i18n.t('sort.year'),
      'rating' => i18n.t('sort.rating'),
      'runtime' => i18n.t('sort.runtime'),
      'lastplayed' => i18n.t('sort.lastPlayed'),
      _ => i18n.t('sort.title'),
    };

/// Sort trigger + menu (the current option is marked; picking persists).
class _SortControl extends StatelessWidget {
  const _SortControl({
    required this.i18n,
    required this.sort,
    required this.onPick,
    required this.allowRuntime,
    required this.allowLastPlayed,
  });

  final I18n i18n;
  final String sort;
  final ValueChanged<String> onPick;
  final bool allowRuntime;
  final bool allowLastPlayed;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return LumenMenuAnchor(
      width: 212,
      trigger: (open) => _ToolbarControl(
        icon: Icons.sort,
        label: _sortLabel(i18n, sort),
        trailing: Icons.keyboard_arrow_down_rounded,
        onTap: open,
      ),
      menu: (close) => Padding(
        padding: const EdgeInsets.all(LumenSpace.xs),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(8, 6, 8, 4),
              child: Text(
                i18n.t('filter.sortBy'),
                style: LumenType.caption.copyWith(color: p.textTertiary),
              ),
            ),
            for (final (value, label) in [
              ('updated', i18n.t('sort.updated')),
              ('title', i18n.t('sort.title')),
              ('year', i18n.t('sort.year')),
              ('rating', i18n.t('sort.rating')),
              if (allowRuntime) ('runtime', i18n.t('sort.runtime')),
              if (allowLastPlayed) ('lastplayed', i18n.t('sort.lastPlayed')),
            ])
              _MenuOption(
                label: label,
                selected: sort == value,
                onTap: () {
                  close();
                  onPick(value);
                },
              ),
          ],
        ),
      ),
    );
  }
}

class _MenuOption extends StatefulWidget {
  const _MenuOption({
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  State<_MenuOption> createState() => _MenuOptionState();
}

class _MenuOptionState extends State<_MenuOption> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: widget.onTap,
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        onEnter: (_) => setState(() => _hover = true),
        onExit: (_) => setState(() => _hover = false),
        child: Container(
          height: 42,
          padding: const EdgeInsets.symmetric(horizontal: LumenSpace.sm),
          decoration: BoxDecoration(
            color: _hover ? p.hairline : Colors.transparent,
            borderRadius: LumenRadius.rXs,
          ),
          child: Row(
            children: [
              Expanded(
                child: Text(
                  widget.label,
                  style: LumenType.body.copyWith(
                    fontSize: 14,
                    color: widget.selected ? p.accent : p.textPrimary,
                    fontWeight: widget.selected
                        ? FontWeight.w600
                        : FontWeight.w400,
                  ),
                ),
              ),
              if (widget.selected)
                Icon(Icons.check, size: 16, color: p.accent),
            ],
          ),
        ),
      ),
    );
  }
}

/// The filter trigger, with an active badge for the number of filters.
class _FilterControl extends StatelessWidget {
  const _FilterControl({
    required this.i18n,
    required this.filters,
    required this.onTap,
  });

  final I18n i18n;
  final _Filters filters;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Stack(
      clipBehavior: Clip.none,
      children: [
        _ToolbarControl(
          icon: Icons.filter_alt_outlined,
          label: i18n.t('filter.title'),
          active: filters.active,
          onTap: onTap,
        ),
        if (filters.count > 0)
          Positioned(top: -4, right: -4, child: _Badge(count: filters.count)),
      ],
    );
  }
}

class _Badge extends StatelessWidget {
  const _Badge({required this.count});

  final int count;

  @override
  Widget build(BuildContext context) {
    return Container(
      constraints: const BoxConstraints(minWidth: 16),
      height: 16,
      padding: const EdgeInsets.symmetric(horizontal: 4),
      decoration: BoxDecoration(
        color: Colors.black.withValues(alpha: 0.55),
        borderRadius: BorderRadius.circular(3),
      ),
      alignment: Alignment.center,
      child: Text(
        '$count',
        style: const TextStyle(
          color: Colors.white,
          fontSize: 9.5,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.4,
        ),
      ),
    );
  }
}

class _ToolbarDivider extends StatelessWidget {
  const _ToolbarDivider();

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 1,
      height: 20,
      margin: const EdgeInsets.symmetric(horizontal: LumenSpace.xs),
      color: context.tokens.border,
    );
  }
}

/// Portrait / wide-card switch, a rounded two-button segment.
class _ViewToggle extends StatelessWidget {
  const _ViewToggle({
    required this.wide,
    required this.i18n,
    required this.onChanged,
  });

  final bool wide;
  final I18n i18n;
  final ValueChanged<bool> onChanged;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      height: LumenSizes.control,
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(
        color: p.raised,
        borderRadius: LumenRadius.rFull,
        border: Border.all(color: p.hairline),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          _ViewButton(
            icon: Icons.grid_view_rounded,
            tooltip: i18n.t('view.portrait'),
            selected: !wide,
            onTap: () => onChanged(false),
          ),
          _ViewButton(
            icon: Icons.view_agenda_outlined,
            tooltip: i18n.t('view.wide'),
            selected: wide,
            onTap: () => onChanged(true),
          ),
        ],
      ),
    );
  }
}

class _ViewButton extends StatelessWidget {
  const _ViewButton({
    required this.icon,
    required this.tooltip,
    required this.selected,
    required this.onTap,
  });

  final IconData icon;
  final String tooltip;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Tooltip(
      message: tooltip,
      child: GestureDetector(
        onTap: onTap,
        child: MouseRegion(
          cursor: SystemMouseCursors.click,
          child: Container(
            width: 34,
            height: 30,
            decoration: BoxDecoration(
              color: selected ? p.overlay : Colors.transparent,
              shape: BoxShape.circle,
            ),
            child: Icon(
              icon,
              size: 17,
              color: selected ? p.textPrimary : p.textSecondary,
            ),
          ),
        ),
      ),
    );
  }
}

/// The filter dialog: short fields in two columns, live result count, reset
/// and done. Changes apply as they are made.
class _FilterDialog extends ConsumerStatefulWidget {
  const _FilterDialog({
    required this.kind,
    required this.sort,
    required this.genres,
    required this.certifications,
    required this.local,
    required this.initial,
    required this.onChanged,
  });

  final String kind;
  final String sort;
  final List<String> genres;
  final List<String> certifications;
  final bool local;
  final _Filters initial;
  final ValueChanged<_Filters> onChanged;

  @override
  ConsumerState<_FilterDialog> createState() => _FilterDialogState();
}

class _FilterDialogState extends ConsumerState<_FilterDialog> {
  late String? _genre = widget.initial.genre;
  late String _year = widget.initial.year;
  late String _rating = widget.initial.rating;
  late bool _favorite = widget.initial.favorite;
  late String _playStatus = widget.initial.playStatus;
  late String _certification = widget.initial.certification;
  int? _sourceId;

  @override
  void initState() {
    super.initState();
    _sourceId = widget.initial.sourceId;
  }

  _Filters get _filters => _Filters(
        genre: _genre,
        year: _year,
        rating: _rating,
        favorite: _favorite,
        playStatus: _playStatus,
        certification: _certification,
        sourceId: _sourceId,
      );

  BrowseQuery get _query {
    final (from, to) = _BrowsePageState._yearRanges[_year] ?? (null, null);
    return BrowseQuery(
      kind: widget.kind,
      sort: widget.sort,
      genre: _genre,
      yearFrom: from,
      yearTo: to,
      ratingMin: _rating == 'all' ? null : double.tryParse(_rating),
      favorite: _favorite,
      playStatus: _playStatus == 'any' ? null : _playStatus,
      certification: _certification.isEmpty ? null : _certification,
      sourceId: _sourceId,
    );
  }

  void _update() {
    widget.onChanged(_filters);
    setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final state = ref.watch(browseGridProvider(_query));
    final count = state.total;
    return Dialog(
      // Same solid sheet as every other dialog (see the theme's dialogTheme).
      backgroundColor: p.overlay,
      child: SizedBox(
        width: 520,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(20, 18, 12, 10),
              child: Row(
                children: [
                  Text(
                    i18n.t('filter.title'),
                    style: LumenType.headline.copyWith(color: p.textPrimary),
                  ),
                  const SizedBox(width: 10),
                  Text(
                    i18n.t('filter.enabled', {'n': _filters.count}),
                    style: LumenType.caption.copyWith(color: p.textSecondary),
                  ),
                  const Spacer(),
                  IconButton(
                    icon: Icon(Icons.close, size: 18, color: p.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
            ),
            Flexible(
              child: SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(20, 4, 20, 8),
                child: Wrap(
                  spacing: 16,
                  runSpacing: 14,
                  children: [
                    SizedBox(
                      width: 230,
                      child: _Field(
                        label: i18n.t('filter.genre'),
                        child: LumenSelect<String>(
                          value: _genre ?? '',
                          options: [
                            ('', i18n.t('filter.allGenres')),
                            for (final g in widget.genres) (g, g),
                          ],
                          onChanged: (value) {
                            _genre = value.isEmpty ? null : value;
                            _update();
                          },
                        ),
                      ),
                    ),
                    SizedBox(
                      width: 230,
                      child: _Field(
                        label: i18n.t('filter.year'),
                        child: LumenSelect<String>(
                          value: _year,
                          options: [
                            ('all', i18n.t('filter.anyYear')),
                            ('2020', i18n.t('filter.decade', {'from': 2020})),
                            ('2010', i18n.t('filter.decade', {'from': 2010})),
                            ('2000', i18n.t('filter.decade', {'from': 2000})),
                            ('1990', i18n.t('filter.decade', {'from': 1990})),
                            ('older', i18n.t('filter.older')),
                          ],
                          onChanged: (value) {
                            _year = value;
                            _update();
                          },
                        ),
                      ),
                    ),
                    SizedBox(
                      width: 230,
                      child: _Field(
                        label: i18n.t('filter.rating'),
                        child: LumenSelect<String>(
                          value: _rating,
                          options: [
                            ('all', i18n.t('filter.anyRating')),
                            ('8', '≥ 8'),
                            ('7', '≥ 7'),
                            ('6', '≥ 6'),
                          ],
                          onChanged: (value) {
                            _rating = value;
                            _update();
                          },
                        ),
                      ),
                    ),
                    SizedBox(
                      width: 230,
                      child: _Field(
                        label: i18n.t('filter.playStatus'),
                        child: LumenSelect<String>(
                          value: _playStatus,
                          options: [
                            ('any', i18n.t('filter.statusAny')),
                            ('unplayed', i18n.t('filter.statusUnplayed')),
                            ('progress', i18n.t('filter.statusProgress')),
                            ('played', i18n.t('filter.statusPlayed')),
                          ],
                          onChanged: (value) {
                            _playStatus = value;
                            _update();
                          },
                        ),
                      ),
                    ),
                    if (widget.local)
                      SizedBox(
                      width: 230,
                      child: _Field(
                        label: i18n.t('filter.certification'),
                        child: LumenSelect<String>(
                          value: _certification,
                          options: [
                            ('', i18n.t('filter.anyCertification')),
                            for (final c in widget.certifications) (c, c),
                          ],
                          onChanged: (value) {
                            _certification = value;
                            _update();
                          },
                        ),
                      ),
                    ),
                    if (widget.local)
                      SizedBox(
                        width: 230,
                        child: _Field(
                          label: i18n.t('filter.source'),
                          child: LumenSelect<String>(
                            value: _sourceId == null ? '' : '$_sourceId',
                            options: [
                              ('', i18n.t('filter.sourceAll')),
                              ('0', i18n.t('filter.sourceLocal')),
                              for (final s in (ref
                                          .watch(mediaSourcesProvider)
                                          .asData
                                          ?.value ??
                                      const <StoredMediaSource>[]))
                                ('${s.id}', s.name),
                            ],
                            onChanged: (value) {
                              _sourceId = value.isEmpty ? null : int.tryParse(value);
                              _update();
                            },
                          ),
                        ),
                      ),
                    SizedBox(
                      width: 230,
                      child: _Field(
                        label: i18n.t('filter.favorite'),
                        child: Align(
                          alignment: Alignment.centerLeft,
                          child: LumenButton(
                            label: i18n.t('filter.favorite'),
                            icon: _favorite
                                ? Icons.favorite
                                : Icons.favorite_border,
                            variant: _favorite
                                ? LumenButtonVariant.primary
                                : LumenButtonVariant.secondary,
                            size: LumenButtonSize.medium,
                            onPressed: () {
                              _favorite = !_favorite;
                              _update();
                            },
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
            Container(
              padding: const EdgeInsets.fromLTRB(20, 12, 20, 18),
              decoration: BoxDecoration(
                border: Border(top: BorderSide(color: p.hairline)),
              ),
              child: Row(
                children: [
                  LumenButton(
                    label: i18n.t('filter.reset'),
                    variant: LumenButtonVariant.ghost,
                    size: LumenButtonSize.medium,
                    onPressed: _filters.active
                        ? () {
                            _genre = null;
                            _year = 'all';
                            _rating = 'all';
                            _favorite = false;
                            _playStatus = 'any';
                            _certification = '';
                            _sourceId = null;
                            _update();
                          }
                        : null,
                  ),
                  const SizedBox(width: 12),
                  Text(
                    count == null
                        ? ''
                        : i18n.t('filter.showing', {'n': count}),
                    style: LumenType.caption.copyWith(color: p.textSecondary),
                  ),
                  const Spacer(),
                  LumenButton(
                    label: i18n.t('filter.done'),
                    size: LumenButtonSize.medium,
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _Field extends StatelessWidget {
  const _Field({required this.label, required this.child});

  final String label;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.only(bottom: 6),
          child: Text(
            label,
            style: LumenType.caption.copyWith(color: p.textSecondary),
          ),
        ),
        child,
      ],
    );
  }
}
