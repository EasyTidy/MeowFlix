import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/models/playlist.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'playlist_providers.dart';

/// Ask for a playlist name; returns the trimmed name or null on cancel.
Future<String?> showPlaylistNameDialog(
  BuildContext context, {
  required String title,
  String initial = '',
}) {
  return showDialog<String>(
    context: context,
    builder: (_) => _PlaylistNameDialog(title: title, initial: initial),
  );
}

class _PlaylistNameDialog extends ConsumerStatefulWidget {
  const _PlaylistNameDialog({required this.title, required this.initial});

  final String title;
  final String initial;

  @override
  ConsumerState<_PlaylistNameDialog> createState() =>
      _PlaylistNameDialogState();
}

class _PlaylistNameDialogState extends ConsumerState<_PlaylistNameDialog> {
  late final TextEditingController _controller = TextEditingController(
    text: widget.initial,
  );

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _submit() {
    final name = _controller.text.trim();
    if (name.isEmpty) return;
    Navigator.of(context).pop(name);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    return AlertDialog(
      backgroundColor: p.overlay,
      title: Text(widget.title),
      content: SizedBox(
        width: 360,
        child: LumenTextField(
          controller: _controller,
          hint: i18n.t('playlists.nameHint'),
          autofocus: true,
          onSubmitted: (_) => _submit(),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text(i18n.t('common.cancel')),
        ),
        ValueListenableBuilder<TextEditingValue>(
          valueListenable: _controller,
          builder: (context, value, _) => TextButton(
            onPressed: value.text.trim().isEmpty ? null : _submit,
            child: Text(i18n.t('common.save')),
          ),
        ),
      ],
    );
  }
}

/// Present the user's playlists and add [item] to the chosen one (or a newly
/// created one). When there are no playlists yet the dialog opens directly on
/// the new-playlist name field instead of stacking a second dialog.
Future<String?> showAddToPlaylistDialog(
  BuildContext context,
  MediaItem item,
) {
  return showDialog<String>(
    context: context,
    builder: (_) => _AddToPlaylistDialog(item: item),
  );
}

class _AddToPlaylistDialog extends ConsumerStatefulWidget {
  const _AddToPlaylistDialog({required this.item});

  final MediaItem item;

  @override
  ConsumerState<_AddToPlaylistDialog> createState() =>
      _AddToPlaylistDialogState();
}

class _AddToPlaylistDialogState extends ConsumerState<_AddToPlaylistDialog> {
  late Future<List<MediaPlaylist>> _future;
  final TextEditingController _nameCtrl = TextEditingController();
  bool _creating = false;
  bool _hasPlaylists = false;
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _future = _load();
    _future.then(
      (playlists) {
        if (!mounted) return;
        setState(() {
          _hasPlaylists = playlists.isNotEmpty;
          if (playlists.isEmpty) _creating = true;
        });
      },
      onError: (_) {},
    );
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    super.dispose();
  }

  Future<List<MediaPlaylist>> _load() async {
    final json = await ref
        .read(apiClientProvider)
        .get<Map<String, dynamic>>('api/local/playlists');
    final raw = json['items'];
    return raw is List
        ? raw
              .whereType<Map<String, dynamic>>()
              .map(MediaPlaylist.fromJson)
              .where((p) => p.id > 0)
              .toList()
        : const [];
  }

  void _reload() {
    setState(() {
      _future = _load();
      _error = null;
    });
  }

  Future<void> _add(MediaPlaylist playlist) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final itemID = int.parse(widget.item.id);
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/local/playlists/${playlist.id}/items',
            body: {'item_id': itemID},
          );
      ref.invalidate(playlistsProvider);
      ref.invalidate(playlistDetailProvider(playlist.id));
      if (mounted) Navigator.of(context).pop(playlist.name);
    } on Object catch (error) {
      if (mounted) {
        setState(() {
          _busy = false;
          _error = friendlyError(error);
        });
      }
    }
  }

  Future<void> _createAndAdd() async {
    if (_busy) return;
    final i18n = ref.read(i18nProvider);
    final name = _nameCtrl.text.trim();
    if (name.isEmpty) {
      setState(() => _error = i18n.t('playlists.nameRequired'));
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final client = ref.read(apiClientProvider);
      final created = await client.post<Map<String, dynamic>>(
        'api/local/playlists',
        body: {'name': name},
      );
      final raw = created['playlist'];
      final playlist = raw is Map<String, dynamic>
          ? MediaPlaylist.fromJson(raw)
          : MediaPlaylist(id: 0, name: name);
      if (playlist.id <= 0) throw StateError('playlist id missing');
      await client.post<void>(
        'api/local/playlists/${playlist.id}/items',
        body: {'item_id': int.parse(widget.item.id)},
      );
      ref.invalidate(playlistsProvider);
      ref.invalidate(playlistDetailProvider(playlist.id));
      if (mounted) Navigator.of(context).pop(playlist.name);
    } on Object catch (error) {
      if (mounted) {
        setState(() {
          _busy = false;
          _error = friendlyError(error);
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    return AlertDialog(
      backgroundColor: p.overlay,
      title: Text(
        i18n.t(_creating ? 'playlists.new' : 'playlists.addToPlaylist'),
      ),
      content: SizedBox(
        width: 400,
        child: _creating ? _createView(i18n, p) : _listView(i18n, p),
      ),
      actions: _creating
          ? [
              if (_hasPlaylists)
                TextButton(
                  onPressed: _busy
                      ? null
                      : () => setState(() {
                          _creating = false;
                          _error = null;
                        }),
                  child: Text(i18n.t('common.back')),
                ),
              TextButton(
                onPressed: _busy ? null : () => Navigator.of(context).pop(),
                child: Text(i18n.t('common.cancel')),
              ),
              ValueListenableBuilder<TextEditingValue>(
                valueListenable: _nameCtrl,
                builder: (context, value, _) => TextButton(
                  onPressed: _busy || value.text.trim().isEmpty
                      ? null
                      : _createAndAdd,
                  child: Text(i18n.t('common.save')),
                ),
              ),
            ]
          : [
              TextButton(
                onPressed: _busy ? null : () => Navigator.of(context).pop(),
                child: Text(i18n.t('common.cancel')),
              ),
            ],
    );
  }

  Widget _createView(I18n i18n, LumenPalette p) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        LumenTextField(
          controller: _nameCtrl,
          hint: i18n.t('playlists.nameHint'),
          autofocus: true,
          onSubmitted: (_) => _createAndAdd(),
        ),
        if (_error case final error?) ...[
          const SizedBox(height: LumenSpace.sm),
          Text(
            error,
            style: LumenType.caption.copyWith(color: p.danger),
          ),
        ],
      ],
    );
  }

  Widget _listView(I18n i18n, LumenPalette p) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 300),
          child: FutureBuilder<List<MediaPlaylist>>(
            future: _future,
            builder: (context, snapshot) {
              if (snapshot.connectionState != ConnectionState.done) {
                return const SizedBox(
                  height: 120,
                  child: Center(
                    child: SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  ),
                );
              }
              if (snapshot.hasError) {
                return SizedBox(
                  height: 120,
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: [
                      Text(
                        friendlyError(snapshot.error!),
                        textAlign: TextAlign.center,
                        style: LumenType.body.copyWith(color: p.danger),
                      ),
                      const SizedBox(height: LumenSpace.sm),
                      LumenButton(
                        label: i18n.t('common.reload'),
                        variant: LumenButtonVariant.secondary,
                        size: LumenButtonSize.medium,
                        onPressed: _reload,
                      ),
                    ],
                  ),
                );
              }
              final playlists = snapshot.data ?? const <MediaPlaylist>[];
              if (playlists.isEmpty) {
                return const SizedBox(height: 20);
              }
              return ListView(
                shrinkWrap: true,
                children: [
                  for (final playlist in playlists)
                    ListTile(
                      dense: true,
                      enabled: !_busy,
                      leading: Icon(Icons.queue_music, color: p.textSecondary),
                      title: Text(
                        playlist.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                      subtitle: Text(
                        i18n.t('playlists.count', {'n': playlist.count}),
                      ),
                      onTap: _busy ? null : () => _add(playlist),
                    ),
                ],
              );
            },
          ),
        ),
        if (_error case final error?) ...[
          const SizedBox(height: LumenSpace.sm),
          Text(
            i18n.t('playlists.actionFailed', {'msg': error}),
            style: LumenType.caption.copyWith(color: p.danger),
          ),
        ],
        const SizedBox(height: LumenSpace.md),
        Align(
          alignment: Alignment.centerLeft,
          child: LumenButton(
            label: i18n.t('playlists.createAndAdd'),
            icon: Icons.add,
            variant: LumenButtonVariant.secondary,
            size: LumenButtonSize.medium,
            onPressed: _busy
                ? null
                : () => setState(() {
                    _creating = true;
                    _error = null;
                  }),
          ),
        ),
      ],
    );
  }
}
