import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/mica.dart';
import '../browse/grid_controller.dart';
import '../search/search_page.dart';

/// Floating action bar for the grid's multi-select mode, in the spirit of
/// Emby: the selected count, add-to-collection, combine-versions and cancel.
class MultiSelectBar extends ConsumerWidget {
  const MultiSelectBar({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final selection = ref.watch(multiSelectProvider);
    if (selection == null) return const SizedBox.shrink();
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final canCombine = ref.watch(sourceCapsProvider).versions;

    return Material(
      color: Colors.transparent,
      child: Container(
        padding: const EdgeInsets.symmetric(
          horizontal: LumenSpace.sm,
          vertical: LumenSpace.xs,
        ),
        decoration: BoxDecoration(
          color: p.surface,
          borderRadius: LumenRadius.rFull,
          border: Border.all(color: p.hairline),
          boxShadow: LumenShadow.e2,
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: LumenSpace.md),
              child: Text(
                i18n.t('selection.selected', {'n': selection.length}),
                style: LumenType.label.copyWith(
                  color: p.textPrimary,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
            _BarAction(
              icon: Icons.playlist_add,
              label: i18n.t('selection.addToCollection'),
              onTap: () => _addToCollection(context, ref, selection, i18n),
            ),
            if (canCombine)
              _BarAction(
                icon: Icons.merge_type,
                label: i18n.t('selection.combine'),
                onTap: selection.length < 2
                    ? null
                    : () => _combine(context, ref, selection, i18n),
              ),
            const SizedBox(width: LumenSpace.xs),
            IconButton(
              icon: Icon(Icons.close, size: 18, color: p.textSecondary),
              tooltip: i18n.t('selection.cancel'),
              onPressed: () => ref.read(multiSelectProvider.notifier).clear(),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _addToCollection(
    BuildContext context,
    WidgetRef ref,
    Set<String> ids,
    I18n i18n,
  ) async {
    final source = ref.read(mediaSourceProvider);
    List<MediaItem> collections;
    try {
      collections = await source.collections();
    } on Object catch (error) {
      if (context.mounted) _toast(context, '$error');
      return;
    }
    if (!context.mounted) return;
    if (collections.isEmpty) {
      _toast(context, i18n.t('card.noCollections'));
      return;
    }
    final chosen = await showDialog<MediaItem>(
      context: context,
      builder: (dialogContext) => MicaDialogSurface(
        child: SimpleDialog(
          title: Text(i18n.t('selection.addToCollection')),
          children: [
            for (final collection in collections)
              SimpleDialogOption(
                onPressed: () => Navigator.of(dialogContext).pop(collection),
                child: Text(collection.title),
              ),
          ],
        ),
      ),
    );
    if (chosen == null || !context.mounted) return;
    try {
      for (final id in ids) {
        await source.addToCollection(chosen.id, id);
      }
      ref.read(multiSelectProvider.notifier).clear();
      ref.invalidate(collectionsProvider);
      ref.invalidate(collectionProvider(chosen.id));
      if (context.mounted) {
        _toast(context, i18n.t('selection.added', {'name': chosen.title}));
      }
    } on Object catch (error) {
      if (context.mounted) _toast(context, '$error');
    }
  }

  Future<void> _combine(
    BuildContext context,
    WidgetRef ref,
    Set<String> ids,
    I18n i18n,
  ) async {
    final numeric = ids.map(int.tryParse).whereType<int>().toList();
    if (numeric.length < 2) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => MicaDialogSurface(
        child: AlertDialog(
          title: Text(i18n.t('selection.combine')),
          content: Text(
            i18n.t('selection.combineConfirm', {'n': numeric.length}),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(false),
              child: Text(i18n.t('common.cancel')),
            ),
            FilledButton(
              onPressed: () => Navigator.of(dialogContext).pop(true),
              child: Text(i18n.t('selection.combineAction')),
            ),
          ],
        ),
      ),
    );
    if (confirmed != true || !context.mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/local/combine', body: {'ids': numeric});
      if (!context.mounted) return;
      ref.read(multiSelectProvider.notifier).clear();
      ref.invalidate(browseGridProvider);
      ref.invalidate(searchResultsProvider);
      ref.invalidate(homeFeedProvider);
      ref.invalidate(collectionsProvider);
      ref.invalidate(collectionProvider);
      ref.invalidate(detailProvider);
      _toast(context, i18n.t('selection.combined'));
    } on Object catch (error) {
      if (context.mounted) {
        _toast(context, i18n.t('selection.combineFailed', {'msg': '$error'}));
      }
    }
  }

  static void _toast(BuildContext context, String text) {
    if (!context.mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }
}

class _BarAction extends StatelessWidget {
  const _BarAction({
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return TextButton.icon(
      onPressed: onTap,
      icon: Icon(icon, size: 18),
      label: Text(label),
      style: TextButton.styleFrom(
        foregroundColor: onTap == null ? p.textTertiary : p.textPrimary,
        textStyle: LumenType.label,
        padding: const EdgeInsets.symmetric(horizontal: LumenSpace.md),
      ),
    );
  }
}
