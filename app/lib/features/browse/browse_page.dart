import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/media_actions.dart';
import '../../core/models/media.dart';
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
  });

  final String? genre;
  final String year;
  final String rating;
  final bool favorite;

  int get count =>
      (genre != null ? 1 : 0) +
      (year != 'all' ? 1 : 0) +
      (rating != 'all' ? 1 : 0) +
      (favorite ? 1 : 0);

  bool get active => count > 0;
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

  /// Filter state for the Movies/TV toolbar; genre pages fix it in the URL.
  _Filters _filters = const _Filters();
  bool _listView = false;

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
    final (from, to) = _yearRanges[_filters.year] ?? (null, null);
    return BrowseQuery(
      kind: widget.kind,
      sort: sort,
      genre: _filters.genre,
      yearFrom: from,
      yearTo: to,
      ratingMin:
          _filters.rating == 'all' ? null : double.tryParse(_filters.rating),
      favorite: _filters.favorite,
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
  void _applyFilters(_Filters filters) {
    setState(() => _filters = filters);
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  void _applySort(String sort) {
    ref.read(browseSortProvider.notifier).set(sort);
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  Future<void> _openFilters(
    I18n i18n,
    String sort,
    List<String> genres,
  ) async {
    await showDialog<void>(
      context: context,
      builder: (_) => _FilterDialog(
        kind: widget.kind,
        sort: sort,
        genres: genres,
        initial: _filters,
        onChanged: _applyFilters,
      ),
    );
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
              );
              final toolbar = Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _FilterControl(
                    i18n: i18n,
                    filters: _filters,
                    onTap: () => _openFilters(i18n, sort, genres),
                  ),
                  const SizedBox(width: 8),
                  _ToolbarDivider(),
                  const SizedBox(width: 8),
                  _ViewToggle(
                    list: _listView,
                    i18n: i18n,
                    onChanged: (list) => setState(() => _listView = list),
                  ),
                  const SizedBox(width: 12),
                  _CountText(
                    i18n: i18n,
                    total: total,
                    filtered: _filters.active ? state.total : null,
                  ),
                ],
              );
              if (constraints.maxWidth >= 1000) {
                return Row(
                  children: [
                    title,
                    const SizedBox(width: 12),
                    sortCtl,
                    const Spacer(),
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
          Expanded(
            child: _listView
                ? _ListView(
                    state: state,
                    i18n: i18n,
                    scroll: _scroll,
                    onRetry: () =>
                        ref.read(browseGridProvider(_query).notifier).refresh(),
                  )
                : _gridBody(state, i18n),
          ),
        ],
      ),
    );
  }

  Widget _gridBody(GridState state, I18n i18n) {
    if (state.items.isEmpty) return _empty(state, i18n);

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
      _ => i18n.t('sort.title'),
    };

/// Sort trigger + menu (the current option is marked; picking persists).
class _SortControl extends StatelessWidget {
  const _SortControl({
    required this.i18n,
    required this.sort,
    required this.onPick,
  });

  final I18n i18n;
  final String sort;
  final ValueChanged<String> onPick;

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

/// Grid / list switch, a rounded two-button segment.
class _ViewToggle extends StatelessWidget {
  const _ViewToggle({
    required this.list,
    required this.i18n,
    required this.onChanged,
  });

  final bool list;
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
            tooltip: i18n.t('view.grid'),
            selected: !list,
            onTap: () => onChanged(false),
          ),
          _ViewButton(
            icon: Icons.view_list_rounded,
            tooltip: i18n.t('view.list'),
            selected: list,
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
    required this.initial,
    required this.onChanged,
  });

  final String kind;
  final String sort;
  final List<String> genres;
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

  _Filters get _filters => _Filters(
        genre: _genre,
        year: _year,
        rating: _rating,
        favorite: _favorite,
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
      // The filter sheet sits over a busy poster grid; the theme's 86%
      // translucent dialog let the artwork bleed through too strongly.
      backgroundColor: p.surface,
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

/// The list view: one row per item with poster, title, meta and stats.
class _ListView extends StatelessWidget {
  const _ListView({
    required this.state,
    required this.i18n,
    required this.scroll,
    required this.onRetry,
  });

  final GridState state;
  final I18n i18n;
  final ScrollController scroll;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    if (state.items.isEmpty) {
      if (state.loading) {
        return const Center(child: CircularProgressIndicator(strokeWidth: 2));
      }
      if (state.error != null) {
        return MessageView(
          icon: Icons.cloud_off_outlined,
          text: i18n.t('common.loadFailed'),
          detail: state.error,
          action: TextButton(onPressed: onRetry, child: Text(i18n.t('common.retry'))),
        );
      }
      return MessageView(
        icon: Icons.movie_filter_outlined,
        text: i18n.t('grid.empty'),
        detail: i18n.t('grid.emptyHint'),
      );
    }
    return ListView.builder(
      controller: scroll,
      padding: const EdgeInsets.only(bottom: 24, top: 4),
      itemCount: state.items.length + (state.loading ? 1 : 0),
      itemBuilder: (context, index) {
        if (index >= state.items.length) {
          return const Padding(
            padding: EdgeInsets.all(24),
            child: Center(
              child: SizedBox(
                width: 22,
                height: 22,
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
            ),
          );
        }
        return _ListRow(item: state.items[index], i18n: i18n);
      },
    );
  }
}

class _ListRow extends StatefulWidget {
  const _ListRow({required this.item, required this.i18n});

  final MediaItem item;
  final I18n i18n;

  @override
  State<_ListRow> createState() => _ListRowState();
}

class _ListRowState extends State<_ListRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final item = widget.item;
    final meta = [
      if (item.year != null) '${item.year}',
      ...item.genres.take(2),
    ].join(' · ');
    final runtime = item.runtimeMinutes;
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () => context.go('/item/${item.id}'),
        child: Container(
          height: 72,
          padding: const EdgeInsets.symmetric(horizontal: 10),
          decoration: BoxDecoration(
            color: _hover ? p.surface : Colors.transparent,
            borderRadius: LumenRadius.rSm,
          ),
          child: Row(
            children: [
              ClipRRect(
                borderRadius: LumenRadius.rXs,
                child: MeowImage(
                  ref: item.poster ?? item.still,
                  width: 48,
                  height: 68,
                ),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      item.title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: LumenType.body.copyWith(
                        color: p.textPrimary,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    if (meta.isNotEmpty) ...[
                      const SizedBox(height: 2),
                      Text(
                        meta,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.caption.copyWith(color: p.textTertiary),
                      ),
                    ],
                  ],
                ),
              ),
              if (item.rating case final rating?) ...[
                Icon(Icons.star_rounded, size: 15, color: p.star),
                const SizedBox(width: 4),
                Text(
                  rating.toStringAsFixed(1),
                  style: LumenType.numeric.copyWith(color: p.textSecondary),
                ),
                const SizedBox(width: 16),
              ],
              if (item.progress > 0)
                Container(
                  width: 72,
                  height: 3,
                  decoration: BoxDecoration(
                    color: p.textPrimary.withValues(alpha: 0.14),
                    borderRadius: BorderRadius.circular(2),
                  ),
                  alignment: Alignment.centerLeft,
                  child: FractionallySizedBox(
                    widthFactor: item.progress,
                    child: Container(
                      decoration: BoxDecoration(
                        color: p.accent,
                        borderRadius: BorderRadius.circular(2),
                      ),
                    ),
                  ),
                ),
              if (runtime != null && runtime > 0) ...[
                const SizedBox(width: 14),
                Text(
                  widget.i18n.t('detail.minutes', {'n': runtime}),
                  style: LumenType.numeric.copyWith(color: p.textSecondary),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
