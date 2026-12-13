import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/media_actions.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/meow_grid.dart';
import '../../core/widgets/message_view.dart';

/// The Collections grid. Collections are pseudo items (a name and artwork);
/// tapping one opens its own page.
class CollectionsView extends ConsumerWidget {
  const CollectionsView({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      ref.invalidate(collectionsProvider);
    });
    final async = ref.watch(collectionsProvider);
    final editable = ref.watch(mediaSourceProvider).caps.collectionEdit;

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              _Header(
                title: i18n.t('page.collections'),
                count: async.value?.length,
              ),
              const Spacer(),
              if (editable)
                LumenButton(
                  label: i18n.t('collection.new'),
                  icon: Icons.add,
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.compact,
                  onPressed: () => _create(context, ref, i18n),
                ),
            ],
          ),
          const SizedBox(height: 12),
          Expanded(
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
                detail: '$error',
                action: TextButton(
                  onPressed: () => ref.invalidate(collectionsProvider),
                  child: Text(i18n.t('common.retry')),
                ),
              ),
              data: (items) {
                if (items.isEmpty) {
                  return MessageView(
                    icon: Icons.collections_bookmark_outlined,
                    text: i18n.t('grid.empty'),
                    detail: i18n.t('grid.emptyHint'),
                  );
                }
                return _grid(
                  items,
                  onTap: (item) => context.go('/collection/${item.id}'),
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  Future<void> _create(
    BuildContext context,
    WidgetRef ref,
    I18n i18n,
  ) async {
    final name = await showDialog<String>(
      context: context,
      builder: (_) => _NameDialog(
        title: i18n.t('collection.new'),
        hint: i18n.t('collection.nameHint'),
        confirm: i18n.t('common.save'),
        cancel: i18n.t('common.cancel'),
      ),
    );
    if (name == null || !context.mounted) return;
    final source = ref.read(mediaSourceProvider);
    final created = await source.createCollection(name);
    ref.invalidate(collectionsProvider);
    if (context.mounted) context.go('/collection/${created.id}');
  }
}

/// One collection: its movies in release order, or the members of a hand-built
/// box set in the order they were added.
class CollectionPage extends ConsumerWidget {
  const CollectionPage({super.key, required this.id});

  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      ref.invalidate(collectionProvider(id));
    });
    final async = ref.watch(collectionProvider(id));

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
        detail: '$error',
        action: TextButton(
          onPressed: () => ref.invalidate(collectionProvider(id)),
          child: Text(i18n.t('common.retry')),
        ),
      ),
      data: (collection) {
        if (collection == null) {
          return MessageView(
            icon: Icons.search_off_outlined,
            text: i18n.t('detail.notFound'),
          );
        }
        final editable = collection.editable;
        return Padding(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  _Header(
                    title: collection.collection.title,
                    count: collection.items.length,
                  ),
                  const Spacer(),
                  if (editable) ...[
                    LumenButton(
                      label: i18n.t('collection.addItems'),
                      icon: Icons.add,
                      variant: LumenButtonVariant.secondary,
                      size: LumenButtonSize.compact,
                      onPressed: () => _addItems(context, ref, i18n),
                    ),
                    const SizedBox(width: 6),
                    LumenIconButton(
                      icon: Icons.drive_file_rename_outline,
                      tooltip: i18n.t('collection.rename'),
                      onTap: () => _rename(context, ref, i18n, collection),
                    ),
                    LumenIconButton(
                      icon: Icons.delete_outline,
                      tooltip: i18n.t('collection.delete'),
                      onTap: () => _delete(context, ref, i18n, collection),
                    ),
                  ],
                ],
              ),
              const SizedBox(height: 12),
              Expanded(
                child: collection.items.isEmpty
                    ? MessageView(
                        icon: Icons.movie_outlined,
                        text: editable
                            ? i18n.t('collection.empty')
                            : i18n.t('grid.empty'),
                      )
                    : _grid(
                        collection.items,
                        onPlay: (item) => playMedia(context, ref, item),
                        onRemove:
                            editable ? (item) => _remove(ref, item) : null,
                        removeTooltip: i18n.t('collection.remove'),
                      ),
              ),
            ],
          ),
        );
      },
    );
  }

  Future<void> _remove(WidgetRef ref, MediaItem item) async {
    await ref.read(mediaSourceProvider).removeFromCollection(id, item.id);
    ref.invalidate(collectionProvider(id));
    ref.invalidate(collectionsProvider);
  }

  Future<void> _addItems(
    BuildContext context,
    WidgetRef ref,
    I18n i18n,
  ) async {
    await showDialog<void>(
      context: context,
      builder: (_) => _AddItemsDialog(
        title: i18n.t('collection.addItems'),
        hint: i18n.t('collection.searchHint'),
        empty: i18n.t('grid.empty'),
        cancel: i18n.t('common.cancel'),
        onPick: (item) async {
          await ref.read(mediaSourceProvider).addToCollection(id, item.id);
          ref.invalidate(collectionProvider(id));
          ref.invalidate(collectionsProvider);
        },
      ),
    );
  }

  Future<void> _rename(
    BuildContext context,
    WidgetRef ref,
    I18n i18n,
    MediaCollection collection,
  ) async {
    final name = await showDialog<String>(
      context: context,
      builder: (_) => _NameDialog(
        title: i18n.t('collection.rename'),
        hint: i18n.t('collection.nameHint'),
        confirm: i18n.t('common.save'),
        cancel: i18n.t('common.cancel'),
        initial: collection.collection.title,
      ),
    );
    if (name == null) return;
    await ref.read(mediaSourceProvider).renameCollection(id, name);
    ref.invalidate(collectionProvider(id));
    ref.invalidate(collectionsProvider);
  }

  Future<void> _delete(
    BuildContext context,
    WidgetRef ref,
    I18n i18n,
    MediaCollection collection,
  ) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (_) => _ConfirmDialog(
        title: i18n.t('collection.delete'),
        message: i18n.t('collection.deleteConfirm', {
          'name': collection.collection.title,
        }),
        confirm: i18n.t('common.delete'),
        cancel: i18n.t('common.cancel'),
      ),
    );
    if (ok != true || !context.mounted) return;
    await ref.read(mediaSourceProvider).deleteCollection(id);
    ref.invalidate(collectionsProvider);
    if (context.mounted) context.go('/collections');
  }
}

Widget _grid(
  List<MediaItem> items, {
  void Function(MediaItem)? onTap,
  void Function(MediaItem)? onPlay,
  void Function(MediaItem)? onRemove,
  String? removeTooltip,
}) {
  return GridView.builder(
    padding: const EdgeInsets.only(bottom: 24),
    gridDelegate: meowGridDelegate,
    itemCount: items.length,
    itemBuilder: (context, index) {
      final item = items[index];
      final card = MediaCard(
        item: item,
        onTap: onTap == null ? null : () => onTap(item),
        onPlay: onPlay == null ? null : () => onPlay(item),
      );
      if (onRemove == null) return card;
      // Hover-only remove button so a box set can be pruned without leaving the
      // page.
      return Stack(
        children: [
          card,
          Positioned(
            top: 4,
            right: 4,
            child: LumenIconButton(
              icon: Icons.close,
              tooltip: removeTooltip,
              onTap: () => onRemove(item),
            ),
          ),
        ],
      );
    },
  );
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
          Text('$count', style: TextStyle(color: tokens.muted, fontSize: 13)),
        ],
      ],
    );
  }
}

/// Asks for a collection name; returns null on cancel.
class _NameDialog extends StatefulWidget {
  const _NameDialog({
    required this.title,
    required this.hint,
    required this.confirm,
    required this.cancel,
    this.initial = '',
  });

  final String title;
  final String hint;
  final String confirm;
  final String cancel;
  final String initial;

  @override
  State<_NameDialog> createState() => _NameDialogState();
}

class _NameDialogState extends State<_NameDialog> {
  late final _controller = TextEditingController(text: widget.initial);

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
    final tokens = context.tokens;
    return AlertDialog(
      backgroundColor: LumenPalette.of(context).overlay,
      title: Text(widget.title, style: TextStyle(color: tokens.text)),
      content: SizedBox(
        width: 360,
        child: LumenTextField(
          controller: _controller,
          hint: widget.hint,
          autofocus: true,
          onSubmitted: (_) => _submit(),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text(widget.cancel),
        ),
        ValueListenableBuilder<TextEditingValue>(
          valueListenable: _controller,
          builder: (context, value, _) => TextButton(
            onPressed: value.text.trim().isEmpty ? null : _submit,
            child: Text(widget.confirm),
          ),
        ),
      ],
    );
  }
}

class _ConfirmDialog extends StatelessWidget {
  const _ConfirmDialog({
    required this.title,
    required this.message,
    required this.confirm,
    required this.cancel,
  });

  final String title;
  final String message;
  final String confirm;
  final String cancel;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return AlertDialog(
      backgroundColor: LumenPalette.of(context).overlay,
      title: Text(title, style: TextStyle(color: tokens.text)),
      content: SizedBox(
        width: 360,
        child: Text(message, style: TextStyle(color: tokens.muted)),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: Text(cancel),
        ),
        TextButton(
          onPressed: () => Navigator.of(context).pop(true),
          child: Text(confirm, style: TextStyle(color: tokens.err)),
        ),
      ],
    );
  }
}

/// Searches the library and adds whatever is tapped. Stays open so several
/// movies can be queued up in one go.
class _AddItemsDialog extends ConsumerStatefulWidget {
  const _AddItemsDialog({
    required this.title,
    required this.hint,
    required this.empty,
    required this.cancel,
    required this.onPick,
  });

  final String title;
  final String hint;
  final String empty;
  final String cancel;
  final Future<void> Function(MediaItem item) onPick;

  @override
  ConsumerState<_AddItemsDialog> createState() => _AddItemsDialogState();
}

class _AddItemsDialogState extends ConsumerState<_AddItemsDialog> {
  final _controller = TextEditingController();
  List<MediaItem> _results = const [];
  bool _loading = false;
  final _added = <String>{};

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _search(String value) async {
    final q = value.trim();
    if (q.isEmpty) {
      setState(() => _results = const []);
      return;
    }
    setState(() => _loading = true);
    try {
      final source = ref.read(mediaSourceProvider);
      final found = await source.search(q);
      if (mounted) setState(() => _results = found);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _pick(MediaItem item) async {
    if (_added.contains(item.id)) return;
    await widget.onPick(item);
    if (mounted) setState(() => _added.add(item.id));
  }

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return AlertDialog(
      backgroundColor: LumenPalette.of(context).overlay,
      title: Text(widget.title, style: TextStyle(color: tokens.text)),
      content: SizedBox(
        width: 480,
        height: 420,
        child: Column(
          children: [
            LumenTextField(
              controller: _controller,
              hint: widget.hint,
              autofocus: true,
              onSubmitted: _search,
            ),
            const SizedBox(height: 12),
            Expanded(
              child: _loading
                  ? const Center(
                      child: SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      ),
                    )
                  : _results.isEmpty
                      ? Center(
                          child: Text(
                            widget.empty,
                            style: TextStyle(color: tokens.muted, fontSize: 13),
                          ),
                        )
                      : ListView.builder(
                          itemCount: _results.length,
                          itemBuilder: (context, index) {
                            final item = _results[index];
                            final added = _added.contains(item.id);
                            return ListTile(
                              dense: true,
                              title: Text(
                                item.title,
                                style: TextStyle(color: tokens.text),
                              ),
                              subtitle: item.year == null
                                  ? null
                                  : Text(
                                      '${item.year}',
                                      style: TextStyle(color: tokens.muted),
                                    ),
                              trailing: added
                                  ? Icon(Icons.check,
                                      size: 18, color: tokens.muted)
                                  : const Icon(Icons.add, size: 18),
                              onTap: added ? null : () => _pick(item),
                            );
                          },
                        ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text(widget.cancel),
        ),
      ],
    );
  }
}
