import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/media_card.dart';
import '../collections/collection_page.dart';
import 'grid_controller.dart';

/// Grid pages: recently added, movies, TV, genre and collections. Items load
/// lazily in pages of 60 and the library event refreshes them in place.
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

  BrowseQuery get _query => BrowseQuery(
        kind: widget.kind,
        genre: widget.genre ?? (widget.kind == 'genre' ? widget.titleText : null),
      );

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

  @override
  Widget build(BuildContext context) {
    if (widget.kind == 'collections') {
      return const CollectionsView();
    }
    final i18n = ref.watch(i18nProvider);

    // A scan finished or the library changed: re-fetch the first page.
    ref.listen<int>(libraryRevisionProvider, (_, __) {
      ref.read(browseGridProvider(_query).notifier).refresh();
    });

    final state = ref.watch(browseGridProvider(_query));

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _Header(
            title: widget.titleText ?? i18n.t(widget.titleKey),
            count: state.total,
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
        return _Message(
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
      return _Message(
        icon: Icons.movie_filter_outlined,
        text: i18n.t('grid.empty'),
        detail: i18n.t('grid.emptyHint'),
      );
    }

    return GridView.builder(
      controller: _scroll,
      padding: const EdgeInsets.only(bottom: 24),
      gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
        maxCrossAxisExtent: 180,
        mainAxisSpacing: 18,
        crossAxisSpacing: 14,
        childAspectRatio: 2 / 3.45,
      ),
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
        return MediaCard(item: state.items[index]);
      },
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

class _Message extends StatelessWidget {
  const _Message({
    required this.icon,
    required this.text,
    this.detail,
    this.action,
  });

  final IconData icon;
  final String text;
  final String? detail;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 40, color: tokens.muted),
          const SizedBox(height: 12),
          Text(text, style: TextStyle(color: tokens.text, fontSize: 15)),
          if (detail != null) ...[
            const SizedBox(height: 6),
            Text(
              detail!,
              maxLines: 3,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: TextStyle(color: tokens.muted, fontSize: 12),
            ),
          ],
          if (action != null) ...[const SizedBox(height: 8), action!],
        ],
      ),
    );
  }
}
