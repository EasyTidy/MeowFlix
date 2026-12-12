import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../features/local/edit_images_dialog.dart';
import '../../features/local/edit_metadata_dialog.dart';
import '../../features/settings/scrape_match_dialog.dart';
import '../models/media.dart';
import '../providers.dart';
import '../theme/lumen.dart';
import 'lumen.dart';

/// One media cell. Shared by the grid pages and the home shelves; the Lumen
/// card keeps the title outside the artwork and the progress bar in one place.
/// [wide] switches from the 2:3 poster to the 16:9 continue-watching card.
///
/// The hover actions (watched / favourite / menu) write through the current
/// media source and update optimistically; the library event later confirms.
class MediaCard extends ConsumerStatefulWidget {
  const MediaCard({
    super.key,
    required this.item,
    this.imageWidth = 180,
    this.wide = false,
    this.onTap,
    this.onPlay,
  });

  final MediaItem item;

  /// Logical width used as the decode hint; bigger cells ask for bigger bytes.
  final double imageWidth;

  /// 16:9 instead of 2:3; used by the continue-watching shelf.
  final bool wide;

  /// Defaults to opening the detail page.
  final VoidCallback? onTap;

  /// Shows a play button over the artwork on hover; null hides it.
  final VoidCallback? onPlay;

  @override
  ConsumerState<MediaCard> createState() => _MediaCardState();
}

class _MediaCardState extends ConsumerState<MediaCard> {
  late bool _played = widget.item.played;
  late bool _favorite = widget.item.favorite;
  bool _busy = false;
  bool _menuOpen = false;

  @override
  void didUpdateWidget(MediaCard old) {
    super.didUpdateWidget(old);
    // Adopt the server's values when a library event refreshes the model,
    // unless a toggle of ours is still in flight.
    if (old.item.id != widget.item.id) {
      _played = widget.item.played;
      _favorite = widget.item.favorite;
    } else if (!_busy) {
      _played = widget.item.played;
      _favorite = widget.item.favorite;
    }
  }

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _toggleWatched() async {
    if (_busy) return;
    final next = !_played;
    setState(() {
      _played = next;
      _busy = true;
    });
    try {
      await ref
          .read(mediaSourceProvider)
          .setWatched(widget.item.id, next);
    } on Object catch (error) {
      if (mounted) setState(() => _played = !next);
      _toast('$error');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _toggleFavorite() async {
    if (_busy) return;
    final next = !_favorite;
    setState(() {
      _favorite = next;
      _busy = true;
    });
    try {
      await ref
          .read(mediaSourceProvider)
          .setFavorite(widget.item.id, next);
    } on Object catch (error) {
      if (mounted) setState(() => _favorite = !next);
      _toast('$error');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// Scraper endpoints take a numeric local-library id. Emby ids are not
  /// guaranteed to be numeric, so the menu only offers these actions locally.
  int? get _localId => int.tryParse(widget.item.id);

  Future<void> _postScrape(
    String path,
    Map<String, dynamic> body,
    String message,
  ) async {
    try {
      await ref.read(apiClientProvider).post<void>(path, body: body);
      ref.invalidate(scrapeItemsProvider);
      _toast(message);
    } on Object catch (error) {
      _toast('$error');
    }
  }

  Future<void> _identify() async {
    final id = _localId;
    if (id == null || !mounted) return;
    final tmdbId = await showScrapeMatchDialog(context, title: widget.item.title);
    if (tmdbId == null || !mounted) return;
    await _postScrape(
      'api/scrape/match',
      {'id': id, 'tmdb_id': tmdbId},
      ref.read(i18nProvider).t('settings.matchQueued'),
    );
  }

  Future<void> _refreshMetadata() async {
    final id = _localId;
    if (id == null) return;
    await _postScrape(
      'api/scrape/refresh',
      {'id': id},
      ref.read(i18nProvider).t('settings.refreshQueued'),
    );
  }

  Future<void> _addTo(MediaItem collection) async {
    final i18n = ref.read(i18nProvider);
    try {
      await ref
          .read(mediaSourceProvider)
          .addToCollection(collection.id, widget.item.id);
      _toast(i18n.t('card.addedToCollection', {'name': collection.title}));
    } on Object catch (error) {
      _toast('$error');
    }
  }

  /// The menu's "add to collection" row: pick the collection in a dialog
  /// instead of listing every collection inside the overflow menu.
  Future<void> _pickCollection() async {
    final i18n = ref.read(i18nProvider);
    List<MediaItem> collections;
    try {
      collections = await ref.read(mediaSourceProvider).collections();
    } on Object catch (error) {
      _toast(i18n.t('card.collectionsFailed', {'msg': '$error'}));
      return;
    }
    if (!mounted) return;
    if (collections.isEmpty) {
      _toast(i18n.t('card.noCollections'));
      return;
    }
    final chosen = await showDialog<MediaItem>(
      context: context,
      builder: (dialogContext) => SimpleDialog(
        title: Text(i18n.t('card.addToCollection')),
        children: [
          for (final collection in collections)
            SimpleDialogOption(
              onPressed: () => Navigator.of(dialogContext).pop(collection),
              child: Text(collection.title),
            ),
        ],
      ),
    );
    if (chosen != null) await _addTo(chosen);
  }

  Future<void> _editMetadata() async {
    await showEditMetadataDialog(context, widget.item);
  }

  Future<void> _editImages() async {
    await showEditImagesDialog(context, widget.item);
  }

  /// The ⋯ menu, shown anchored to the button (Emby-style).
  Widget _menu(VoidCallback close) => _CardMenu(
        title: widget.item.title,
        close: close,
        canScrape: _localId != null,
        onOpenDetail: () => context.go('/item/${widget.item.id}'),
        onMultiSelect: () =>
            ref.read(multiSelectProvider.notifier).start(widget.item.id),
        onIdentify: _identify,
        onRefreshMetadata: _refreshMetadata,
        onEditMetadata: _editMetadata,
        onEditImages: _editImages,
        onAddToCollection: _pickCollection,
      );

  void _onMenuOpenChanged(bool open) {
    if (_menuOpen == open) return;
    setState(() => _menuOpen = open);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final subtitle = widget.item.itemCount != null &&
            widget.item.type == 'collection'
        ? i18n.t('card.itemCount', {'n': widget.item.itemCount})
        : [
            if (widget.item.year != null) '${widget.item.year}',
            if (widget.item.season != null && widget.item.episode != null)
              i18n.t('detail.seasonEpisode', {
                's': widget.item.season,
                'e': widget.item.episode,
              }),
          ].join(' · ');

    final open = widget.onTap ?? () => context.go('/item/${widget.item.id}');
    final selection = ref.watch(multiSelectProvider);
    final selecting = selection != null;
    final selected = selecting && selection.contains(widget.item.id);
    final onTap = selecting
        ? () => ref.read(multiSelectProvider.notifier).toggle(widget.item.id)
        : open;
    final onPlay = selecting ? null : widget.onPlay;
    final onToggleWatched = selecting ? null : _toggleWatched;
    final onToggleFavorite = selecting ? null : _toggleFavorite;
    final onMenu = selecting ? null : _menu;

    final Widget card;
    if (widget.wide) {
      card = LumenWideCard(
        title: widget.item.title,
        subtitle: subtitle.isEmpty ? null : subtitle,
        ref: widget.item.still ?? widget.item.backdrop ?? widget.item.poster,
        progress: widget.item.progress,
        played: _played,
        favorite: _favorite,
        imageWidth: widget.imageWidth,
        remaining: _remaining(widget.item),
        onTap: onTap,
        onPlay: onPlay,
        onToggleWatched: onToggleWatched,
        onToggleFavorite: onToggleFavorite,
        onMenu: onMenu,
        forceActionsVisible: selecting ? false : _menuOpen,
        onMenuOpenChanged: _onMenuOpenChanged,
      );
    } else {
      card = LumenPosterCard(
        title: widget.item.title,
        subtitle: subtitle.isEmpty ? null : subtitle,
        ref: widget.item.poster ?? widget.item.still,
        progress: widget.item.progress,
        played: _played,
        favorite: _favorite,
        imageWidth: widget.imageWidth,
        onTap: onTap,
        onPlay: onPlay,
        onToggleWatched: onToggleWatched,
        onToggleFavorite: onToggleFavorite,
        onMenu: onMenu,
        forceActionsVisible: selecting ? false : _menuOpen,
        onMenuOpenChanged: _onMenuOpenChanged,
      );
    }
    if (!selecting) return card;
    return _withSelection(context, card, selected);
  }

  /// Multi-select chrome: a rounded border and a tick in the poster corner.
  Widget _withSelection(BuildContext context, Widget card, bool selected) {
    final p = LumenPalette.of(context);
    return Stack(
      children: [
        card,
        Positioned.fill(
          child: IgnorePointer(
            child: DecoratedBox(
              decoration: BoxDecoration(
                borderRadius: LumenRadius.rMd,
                border: Border.all(
                  color: selected ? p.accent : p.hairlineStrong,
                  width: 2,
                ),
              ),
            ),
          ),
        ),
        Positioned(
          top: 8,
          left: 8,
          child: IgnorePointer(
            child: Container(
              width: 22,
              height: 22,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color:
                    selected ? p.accent : p.surface.withValues(alpha: 0.86),
                border: Border.all(
                  color: selected ? p.accent : p.hairlineStrong,
                ),
              ),
              child: selected
                  ? Icon(Icons.check, size: 15, color: p.onAccent)
                  : null,
            ),
          ),
        ),
      ],
    );
  }

  /// "1:02:03" / "42:10", or null when the daemon did not report a duration.
  static String? _remaining(MediaItem item) {
    final position = item.positionSeconds;
    final duration = item.durationSeconds;
    if (position == null || duration == null || duration <= 0) return null;
    final left = duration - position;
    if (left <= 0) return null;
    final hours = left ~/ 3600;
    final minutes = (left % 3600) ~/ 60;
    final seconds = left % 60;
    final ss = seconds.toString().padLeft(2, '0');
    if (hours > 0) {
      return '$hours:${minutes.toString().padLeft(2, '0')}:$ss';
    }
    return '$minutes:$ss';
  }
}

/// The card's overflow menu content, shown anchored to the ⋯ button
/// (Emby-style). Every action closes the menu before running.
class _CardMenu extends ConsumerWidget {
  const _CardMenu({
    required this.title,
    required this.close,
    required this.canScrape,
    required this.onOpenDetail,
    required this.onMultiSelect,
    required this.onIdentify,
    required this.onRefreshMetadata,
    required this.onEditMetadata,
    required this.onEditImages,
    required this.onAddToCollection,
  });

  final String title;
  final VoidCallback close;
  final bool canScrape;
  final VoidCallback onOpenDetail;
  final VoidCallback onMultiSelect;
  final VoidCallback onIdentify;
  final VoidCallback onRefreshMetadata;
  final VoidCallback onEditMetadata;
  final VoidCallback onEditImages;
  final VoidCallback onAddToCollection;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    return Padding(
      padding: const EdgeInsets.all(LumenSpace.lg),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: LumenType.title.copyWith(color: p.textPrimary),
          ),
          const SizedBox(height: LumenSpace.md),
          _MenuRow(
            icon: Icons.info_outline,
            label: i18n.t('page.detail'),
            onTap: () {
              close();
              onOpenDetail();
            },
          ),
          const SizedBox(height: LumenSpace.sm),
          _MenuRow(
            icon: Icons.checklist,
            label: i18n.t('card.multiSelect'),
            onTap: () {
              close();
              onMultiSelect();
            },
          ),
          if (canScrape) ...[
            const SizedBox(height: LumenSpace.sm),
            _MenuRow(
              icon: Icons.travel_explore_outlined,
              label: i18n.t('card.identify'),
              onTap: () {
                close();
                onIdentify();
              },
            ),
            const SizedBox(height: LumenSpace.sm),
            _MenuRow(
              icon: Icons.autorenew_outlined,
              label: i18n.t('card.refreshMetadata'),
              onTap: () {
                close();
                onRefreshMetadata();
              },
            ),
            const SizedBox(height: LumenSpace.sm),
            _MenuRow(
              icon: Icons.edit_outlined,
              label: i18n.t('card.editMetadata'),
              onTap: () {
                close();
                onEditMetadata();
              },
            ),
            const SizedBox(height: LumenSpace.sm),
            _MenuRow(
              icon: Icons.image_outlined,
              label: i18n.t('card.editImages'),
              onTap: () {
                close();
                onEditImages();
              },
            ),
          ],
          const SizedBox(height: LumenSpace.lg),
          _MenuRow(
            icon: Icons.playlist_add,
            label: i18n.t('card.addToCollection'),
            onTap: () {
              close();
              onAddToCollection();
            },
          ),
        ],
      ),
    );
  }
}

class _MenuRow extends StatefulWidget {
  const _MenuRow({
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  State<_MenuRow> createState() => _MenuRowState();
}

class _MenuRowState extends State<_MenuRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: Container(
          margin: const EdgeInsets.symmetric(vertical: 2),
          padding: const EdgeInsets.symmetric(
            horizontal: LumenSpace.sm,
            vertical: LumenSpace.sm,
          ),
          decoration: BoxDecoration(
            color: _hover ? p.hairline : Colors.transparent,
            borderRadius: LumenRadius.rSm,
          ),
          child: Row(
            children: [
              Icon(widget.icon, size: 18, color: p.textSecondary),
              const SizedBox(width: LumenSpace.sm),
              Expanded(
                child: Text(
                  widget.label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.label.copyWith(color: p.textPrimary),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
