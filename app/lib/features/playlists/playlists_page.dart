import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/models/playlist.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/message_view.dart';
import 'playlist_dialogs.dart';
import 'playlist_providers.dart';

/// Named playlists: create, rename, delete, reorder items and play a list from
/// any item onward.
class PlaylistsPage extends ConsumerStatefulWidget {
  const PlaylistsPage({super.key});

  @override
  ConsumerState<PlaylistsPage> createState() => _PlaylistsPageState();
}

class _PlaylistsPageState extends ConsumerState<PlaylistsPage> {
  int? _selectedId;

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _create(I18n i18n) async {
    final name = await showPlaylistNameDialog(
      context,
      title: i18n.t('playlists.new'),
    );
    if (name == null || !mounted) return;
    try {
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>(
            'api/local/playlists',
            body: {'name': name},
          );
      final raw = json['playlist'];
      final created = raw is Map<String, dynamic>
          ? MediaPlaylist.fromJson(raw)
          : null;
      ref.invalidate(playlistsProvider);
      if (created != null && created.id > 0) {
        setState(() => _selectedId = created.id);
      }
    } on Object catch (error) {
      _toast(i18n.t('playlists.actionFailed', {'msg': friendlyError(error)}));
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      ref.invalidate(playlistsProvider);
      ref.invalidate(playlistDetailProvider);
    });
    final async = ref.watch(playlistsProvider);

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 16),
      child: async.when(
        loading: () => const Center(
          child: SizedBox(
            width: 22,
            height: 22,
            child: CircularProgressIndicator(strokeWidth: 2),
          ),
        ),
        error: (error, _) => MessageView(
          icon: Icons.cloud_off_outlined,
          text: i18n.t('common.loadFailed'),
          detail: friendlyError(error),
          action: TextButton(
            onPressed: () => ref.invalidate(playlistsProvider),
            child: Text(i18n.t('common.retry')),
          ),
        ),
        data: (playlists) {
          int? currentId;
          if (_selectedId != null &&
              playlists.any((p) => p.id == _selectedId)) {
            currentId = _selectedId;
          } else if (playlists.isNotEmpty) {
            currentId = playlists.first.id;
          }
          return Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(
                width: 260,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            i18n.t('page.playlists'),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: LumenType.headline.copyWith(
                              color: p.textPrimary,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        LumenButton(
                          label: i18n.t('playlists.new'),
                          icon: Icons.add,
                          variant: LumenButtonVariant.secondary,
                          size: LumenButtonSize.compact,
                          onPressed: () => _create(i18n),
                        ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    Expanded(
                      child: playlists.isEmpty
                          ? _EmptyHint(
                              icon: Icons.queue_music,
                              title: i18n.t('playlists.empty'),
                              detail: i18n.t('playlists.emptyHint'),
                            )
                          : ListView.separated(
                              itemCount: playlists.length,
                              separatorBuilder: (_, _) =>
                                  const SizedBox(height: 6),
                              itemBuilder: (context, index) {
                                final playlist = playlists[index];
                                return _PlaylistTile(
                                  playlist: playlist,
                                  selected: playlist.id == currentId,
                                  i18n: i18n,
                                  onTap: () => setState(
                                    () => _selectedId = playlist.id,
                                  ),
                                );
                              },
                            ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 24),
              Expanded(
                child: currentId == null
                    ? _EmptyHint(
                        icon: Icons.queue_music,
                        title: i18n.t('playlists.empty'),
                        detail: i18n.t('playlists.emptyHint'),
                      )
                    : _PlaylistDetailView(playlistId: currentId),
              ),
            ],
          );
        },
      ),
    );
  }
}

class _PlaylistTile extends StatelessWidget {
  const _PlaylistTile({
    required this.playlist,
    required this.selected,
    required this.i18n,
    required this.onTap,
  });

  final MediaPlaylist playlist;
  final bool selected;
  final I18n i18n;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          decoration: BoxDecoration(
            color: selected ? p.accentSoft : Colors.transparent,
            borderRadius: LumenRadius.rSm,
            border: Border.all(
              color: selected
                  ? p.accent.withValues(alpha: 0.38)
                  : p.hairline,
            ),
          ),
          child: Row(
            children: [
              Icon(
                Icons.queue_music,
                size: 18,
                color: selected ? p.accent : p.textSecondary,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      playlist.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: LumenType.label.copyWith(
                        color: p.textPrimary,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      i18n.t('playlists.count', {'n': playlist.count}),
                      style: LumenType.caption.copyWith(
                        color: p.textTertiary,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _EmptyHint extends StatelessWidget {
  const _EmptyHint({
    required this.icon,
    required this.title,
    required this.detail,
  });

  final IconData icon;
  final String title;
  final String detail;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 28, color: p.textTertiary),
            const SizedBox(height: 10),
            Text(
              title,
              textAlign: TextAlign.center,
              style: LumenType.title.copyWith(color: p.textPrimary),
            ),
            const SizedBox(height: 4),
            Text(
              detail,
              textAlign: TextAlign.center,
              style: LumenType.body.copyWith(color: p.textSecondary),
            ),
          ],
        ),
      ),
    );
  }
}

class _PlaylistDetailView extends ConsumerStatefulWidget {
  const _PlaylistDetailView({required this.playlistId});

  final int playlistId;

  @override
  ConsumerState<_PlaylistDetailView> createState() =>
      _PlaylistDetailViewState();
}

class _PlaylistDetailViewState extends ConsumerState<_PlaylistDetailView> {
  bool _busy = false;

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _play(MediaItem item) async {
    try {
      await ref
          .read(mediaSourceProvider)
          .play(item.id, playlistId: '${widget.playlistId}');
    } on Object catch (error) {
      _toast(friendlyError(error));
    }
  }

  Future<void> _refresh() async {
    ref.invalidate(playlistDetailProvider(widget.playlistId));
    ref.invalidate(playlistsProvider);
  }

  Future<void> _move(MediaPlaylistDetail detail, int index, int delta) async {
    if (_busy) return;
    final target = index + delta;
    if (target < 0 || target >= detail.items.length) return;
    final ids = [for (final item in detail.items) int.parse(item.id)];
    final tmp = ids[index];
    ids[index] = ids[target];
    ids[target] = tmp;
    setState(() => _busy = true);
    try {
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/local/playlists/${widget.playlistId}/order',
            body: {'item_ids': ids},
          );
      await _refresh();
    } on Object catch (error) {
      final i18n = ref.read(i18nProvider);
      _toast(i18n.t('playlists.actionFailed', {'msg': friendlyError(error)}));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _remove(MediaItem item) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await ref
          .read(apiClientProvider)
          .delete<void>('api/local/playlists/${widget.playlistId}/items/${item.id}');
      await _refresh();
    } on Object catch (error) {
      final i18n = ref.read(i18nProvider);
      _toast(i18n.t('playlists.actionFailed', {'msg': friendlyError(error)}));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _rename(MediaPlaylist playlist) async {
    final i18n = ref.read(i18nProvider);
    final name = await showPlaylistNameDialog(
      context,
      title: i18n.t('playlists.rename'),
      initial: playlist.name,
    );
    if (name == null || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/local/playlists/${widget.playlistId}',
            body: {'name': name},
          );
      await _refresh();
    } on Object catch (error) {
      _toast(i18n.t('playlists.actionFailed', {'msg': friendlyError(error)}));
    }
  }

  Future<void> _delete(MediaPlaylist playlist) async {
    final i18n = ref.read(i18nProvider);
    final p = LumenPalette.of(context);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        backgroundColor: p.overlay,
        title: Text(i18n.t('playlists.delete')),
        content: Text(
          i18n.t('playlists.deleteConfirm', {'name': playlist.name}),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: Text(
              i18n.t('common.delete'),
              style: TextStyle(color: p.danger),
            ),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<void>('api/local/playlists/${widget.playlistId}');
      await _refresh();
    } on Object catch (error) {
      _toast(i18n.t('playlists.actionFailed', {'msg': friendlyError(error)}));
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    ref.listen<int>(libraryRevisionProvider, (_, _) => _refresh());
    final async = ref.watch(playlistDetailProvider(widget.playlistId));

    return async.when(
      loading: () => const Center(
        child: SizedBox(
          width: 22,
          height: 22,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      ),
      error: (error, _) => MessageView(
        icon: Icons.cloud_off_outlined,
        text: i18n.t('common.loadFailed'),
        detail: friendlyError(error),
        action: TextButton(
          onPressed: _refresh,
          child: Text(i18n.t('common.retry')),
        ),
      ),
      data: (detail) {
        if (detail == null) {
          return _EmptyHint(
            icon: Icons.queue_music,
            title: i18n.t('playlists.empty'),
            detail: i18n.t('playlists.emptyHint'),
          );
        }
        final items = detail.items;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        detail.playlist.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.headline.copyWith(
                          color: p.textPrimary,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        i18n.t('playlists.count', {'n': items.length}),
                        style: LumenType.caption.copyWith(
                          color: p.textTertiary,
                        ),
                      ),
                    ],
                  ),
                ),
                LumenButton(
                  label: i18n.t('playlists.playAll'),
                  icon: Icons.play_arrow_rounded,
                  size: LumenButtonSize.medium,
                  onPressed: _busy || items.isEmpty
                      ? null
                      : () => _play(items.first),
                ),
                const SizedBox(width: 6),
                LumenIconButton(
                  icon: Icons.drive_file_rename_outline,
                  tooltip: i18n.t('playlists.rename'),
                  onTap: _busy ? null : () => _rename(detail.playlist),
                ),
                LumenIconButton(
                  icon: Icons.delete_outline,
                  tooltip: i18n.t('playlists.delete'),
                  onTap: _busy ? null : () => _delete(detail.playlist),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Expanded(
              child: items.isEmpty
                  ? _EmptyHint(
                      icon: Icons.queue_music,
                      title: i18n.t('playlists.itemsEmpty'),
                      detail: i18n.t('playlists.itemsEmptyHint'),
                    )
                  : ListView.separated(
                      itemCount: items.length,
                      separatorBuilder: (_, _) => Divider(
                        height: 1,
                        color: p.hairline,
                      ),
                      itemBuilder: (context, index) => _row(
                        detail,
                        items[index],
                        index,
                        i18n,
                        p,
                      ),
                    ),
            ),
          ],
        );
      },
    );
  }

  Widget _row(
    MediaPlaylistDetail detail,
    MediaItem item,
    int index,
    I18n i18n,
    LumenPalette p,
  ) {
    final meta = [
      if (item.year != null) '${item.year}',
      if (item.season != null && item.episode != null)
        i18n.t('detail.seasonEpisode', {'s': item.season, 'e': item.episode}),
    ].join(' · ');
    return InkWell(
      onTap: () => context.go('/item/${item.id}'),
      hoverColor: p.hairline,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 8),
        child: Row(
          children: [
            SizedBox(
              width: 30,
              child: Text(
                '${index + 1}',
                textAlign: TextAlign.center,
                style: LumenType.numeric.copyWith(color: p.textTertiary),
              ),
            ),
            const SizedBox(width: 8),
            ClipRRect(
              borderRadius: LumenRadius.rSm,
              child: SizedBox(
                width: 96,
                height: 54,
                child: MeowImage(
                  ref: item.still ?? item.backdrop ?? item.poster,
                  width: 96,
                ),
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    item.title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: LumenType.label.copyWith(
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
                      style: LumenType.caption.copyWith(
                        color: p.textTertiary,
                      ),
                    ),
                  ],
                ],
              ),
            ),
            LumenIconButton(
              icon: Icons.play_arrow_rounded,
              tooltip: i18n.t('playlists.playFromHere'),
              onTap: _busy ? null : () => _play(item),
            ),
            LumenIconButton(
              icon: Icons.keyboard_arrow_up,
              tooltip: i18n.t('playlists.moveUp'),
              onTap: _busy || index == 0
                  ? null
                  : () => _move(detail, index, -1),
            ),
            LumenIconButton(
              icon: Icons.keyboard_arrow_down,
              tooltip: i18n.t('playlists.moveDown'),
              onTap: _busy || index == detail.items.length - 1
                  ? null
                  : () => _move(detail, index, 1),
            ),
            LumenIconButton(
              icon: Icons.close,
              tooltip: i18n.t('playlists.remove'),
              onTap: _busy ? null : () => _remove(item),
            ),
          ],
        ),
      ),
    );
  }
}
