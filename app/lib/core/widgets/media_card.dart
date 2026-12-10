import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/i18n.dart';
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

  Future<void> _showMenu() async {
    final i18n = ref.read(i18nProvider);
    List<MediaItem> collections = const [];
    try {
      collections = await ref.read(mediaSourceProvider).collections();
    } on Object {
      // A source without collections still gets the detail row.
    }
    if (!mounted) return;
    await showDialog<void>(
      context: context,
      builder: (dialogContext) => _CardMenuDialog(
        title: widget.item.title,
        collections: collections,
        i18n: i18n,
        onOpenDetail: () {
          Navigator.of(dialogContext).pop();
          context.go('/item/${widget.item.id}');
        },
        onAddTo: (collection) async {
          Navigator.of(dialogContext).pop();
          try {
            await ref
                .read(mediaSourceProvider)
                .addToCollection(collection.id, widget.item.id);
            _toast(i18n.t('card.addedToCollection', {'name': collection.title}));
          } on Object catch (error) {
            _toast('$error');
          }
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final subtitle = [
      if (widget.item.year != null) '${widget.item.year}',
      if (widget.item.season != null && widget.item.episode != null)
        i18n.t('detail.seasonEpisode', {
          's': widget.item.season,
          'e': widget.item.episode,
        }),
    ].join(' · ');

    final open = widget.onTap ?? () => context.go('/item/${widget.item.id}');
    if (widget.wide) {
      return LumenWideCard(
        title: widget.item.title,
        subtitle: subtitle.isEmpty ? null : subtitle,
        ref: widget.item.still ?? widget.item.backdrop ?? widget.item.poster,
        progress: widget.item.progress,
        played: _played,
        favorite: _favorite,
        imageWidth: widget.imageWidth,
        remaining: _remaining(widget.item),
        onTap: open,
        onPlay: widget.onPlay,
        onToggleWatched: _toggleWatched,
        onToggleFavorite: _toggleFavorite,
        onMenu: _showMenu,
      );
    }
    return LumenPosterCard(
      title: widget.item.title,
      subtitle: subtitle.isEmpty ? null : subtitle,
      ref: widget.item.poster ?? widget.item.still,
      progress: widget.item.progress,
      played: _played,
      favorite: _favorite,
      imageWidth: widget.imageWidth,
      onTap: open,
      onPlay: widget.onPlay,
      onToggleWatched: _toggleWatched,
      onToggleFavorite: _toggleFavorite,
      onMenu: _showMenu,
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

/// The card's overflow menu: detail plus adding the movie to one of the
/// hand-built collections. Kept as a dialog rather than a floating menu so it
/// works from inside the grid's scroll area.
class _CardMenuDialog extends StatelessWidget {
  const _CardMenuDialog({
    required this.title,
    required this.collections,
    required this.i18n,
    required this.onOpenDetail,
    required this.onAddTo,
  });

  final String title;
  final List<MediaItem> collections;
  final I18n i18n;
  final VoidCallback onOpenDetail;
  final void Function(MediaItem collection) onAddTo;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Dialog(
      backgroundColor: Colors.transparent,
      child: Container(
        width: 380,
        padding: const EdgeInsets.all(LumenSpace.lg),
        decoration: BoxDecoration(
          color: p.surface,
          borderRadius: LumenRadius.rLg,
          border: Border.all(color: p.hairline),
        ),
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
              onTap: onOpenDetail,
            ),
            const SizedBox(height: LumenSpace.lg),
            Text(
              i18n.t('card.addToCollection'),
              style: LumenType.caption.copyWith(color: p.textTertiary),
            ),
            const SizedBox(height: LumenSpace.xs),
            if (collections.isEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: LumenSpace.sm),
                child: Text(
                  i18n.t('card.noCollections'),
                  style: LumenType.body.copyWith(color: p.textSecondary),
                ),
              )
            else
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 240),
                child: ListView(
                  shrinkWrap: true,
                  children: [
                    for (final collection in collections)
                      _MenuRow(
                        icon: Icons.collections_bookmark_outlined,
                        label: collection.title,
                        onTap: () => onAddTo(collection),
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
