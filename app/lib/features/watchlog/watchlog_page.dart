import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/api_error.dart';
import '../../core/source/media_source.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/message_view.dart';
import 'watchlog_api.dart';
import 'watchlog_edit_dialog.dart';
import 'watchlog_models.dart';

/// External watch log: titles watched at cinemas or on streaming services.
/// Independent from the local media library.
class WatchlogPage extends ConsumerStatefulWidget {
  const WatchlogPage({super.key});

  @override
  ConsumerState<WatchlogPage> createState() => _WatchlogPageState();
}

class _WatchlogPageState extends ConsumerState<WatchlogPage> {
  WatchlogFilter _filter = const WatchlogFilter();
  final _search = TextEditingController();

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  void _toast(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(message)));
  }

  Future<void> _create() async {
    await showWatchlogEditDialog(
      context,
      onSubmit: (body) async {
        await ref.read(watchlogApiProvider).create(body);
        ref.invalidate(watchlogListProvider);
      },
    );
  }

  Future<void> _edit(ExternalWatch w) async {
    await showWatchlogEditDialog(
      context,
      initial: w,
      onSubmit: (body) async {
        await ref.read(watchlogApiProvider).update(w.id, body);
        ref.invalidate(watchlogListProvider);
      },
    );
  }

  Future<void> _toggleFavorite(ExternalWatch w) async {
    try {
      await ref.read(watchlogApiProvider).update(w.id, {
        'favorite': !w.favorite,
      });
      ref.invalidate(watchlogListProvider);
    } on Object catch (error) {
      _toast(friendlyError(error));
    }
  }

  void _openLibrary(ExternalWatch w) {
    if (w.localMatches.isEmpty) return;
    ref.read(sourceModeProvider.notifier).set(SourceMode.local);
    context.go('/item/${w.localMatches.first}');
  }

  Future<void> _delete(ExternalWatch w) async {
    final i18n = ref.read(i18nProvider);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        backgroundColor: LumenPalette.of(context).overlay,
        title: Text(i18n.t('watchlog.deleteConfirmTitle')),
        content: Text(i18n.t('watchlog.deleteConfirmBody', {'title': w.title})),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          TextButton(
            key: const Key('watchlog-delete-confirm'),
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('common.delete')),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    try {
      await ref.read(watchlogApiProvider).delete(w.id);
      ref.invalidate(watchlogListProvider);
    } on Object catch (error) {
      _toast(friendlyError(error));
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final async = ref.watch(watchlogListProvider(_filter));

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  i18n.t('page.watchlog'),
                  style: LumenType.headline.copyWith(color: p.textPrimary),
                ),
              ),
              LumenButton(
                key: const Key('watchlog-add'),
                label: i18n.t('watchlog.add'),
                icon: Icons.add,
                variant: LumenButtonVariant.primary,
                size: LumenButtonSize.compact,
                onPressed: _create,
              ),
            ],
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              SizedBox(
                width: 280,
                child: LumenTextField(
                  key: const Key('watchlog-search'),
                  controller: _search,
                  hint: i18n.t('watchlog.searchHint'),
                  onChanged: (v) =>
                      setState(() => _filter = _filter.copyWith(query: v)),
                ),
              ),
              const SizedBox(width: 12),
              ChoiceChip(
                key: const Key('watchlog-filter-favorite'),
                label: Text(i18n.t('watchlog.favorite')),
                selected: _filter.favorite == true,
                onSelected: (selected) => setState(
                  () => _filter = _filter.copyWith(
                    favorite: selected ? true : null,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              for (final kind in const [
                '',
                'cinema',
                'streaming',
                'tv',
                'other',
              ])
                Padding(
                  padding: const EdgeInsets.only(right: 6),
                  child: ChoiceChip(
                    key: Key('watchlog-venue-${kind.isEmpty ? 'all' : kind}'),
                    label: Text(switch (kind) {
                      'cinema' => i18n.t('watchlog.venueCinema'),
                      'streaming' => i18n.t('watchlog.venueStreaming'),
                      'tv' => i18n.t('watchlog.venueTv'),
                      'other' => i18n.t('watchlog.venueOther'),
                      _ => i18n.t('watchlog.venueAll'),
                    }),
                    selected: _filter.venueKind == kind,
                    onSelected: (_) => setState(
                      () => _filter = _filter.copyWith(venueKind: kind),
                    ),
                  ),
                ),
            ],
          ),
          const SizedBox(height: 8),
          async.when(
            loading: () => const Expanded(
              child: Center(
                child: SizedBox(
                  width: 22,
                  height: 22,
                  child: CircularProgressIndicator(strokeWidth: 2),
                ),
              ),
            ),
            error: (error, _) => Expanded(
              child: MessageView(
                icon: Icons.cloud_off_outlined,
                text: i18n.t('common.loadFailed'),
                detail: friendlyError(error),
                action: TextButton(
                  onPressed: () => ref.invalidate(watchlogListProvider),
                  child: Text(i18n.t('common.retry')),
                ),
              ),
            ),
            data: (data) {
              final year = DateTime.now().year;
              final thisYear = data.items
                  .where((w) => w.watchedAt.startsWith('$year-'))
                  .length;
              final cinema = data.items
                  .where(
                    (w) =>
                        w.venueKind == 'cinema' &&
                        w.watchedAt.startsWith('$year-'),
                  )
                  .length;
              return Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Padding(
                      padding: const EdgeInsets.only(bottom: 10),
                      child: Text(
                        '${i18n.t('watchlog.stats', {'count': thisYear, 'cinema': cinema})}'
                        ' · ${i18n.t('watchlog.count', {'total': data.total})}',
                        style: LumenType.caption.copyWith(
                          color: p.textTertiary,
                        ),
                      ),
                    ),
                    Expanded(
                      child: data.items.isEmpty
                          ? Center(
                              child: Column(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  Icon(
                                    Icons.local_movies_outlined,
                                    size: 40,
                                    color: p.textTertiary,
                                  ),
                                  const SizedBox(height: 12),
                                  Text(
                                    i18n.t('watchlog.empty'),
                                    style: LumenType.title.copyWith(
                                      color: p.textPrimary,
                                    ),
                                  ),
                                  const SizedBox(height: 6),
                                  Text(
                                    i18n.t('watchlog.emptyHint'),
                                    style: LumenType.body.copyWith(
                                      color: p.textSecondary,
                                    ),
                                  ),
                                ],
                              ),
                            )
                          : ListView.separated(
                              itemCount: data.items.length,
                              separatorBuilder: (_, _) =>
                                  const SizedBox(height: 8),
                              itemBuilder: (context, index) {
                                final w = data.items[index];
                                return _WatchlogCard(
                                  watch: w,
                                  i18n: i18n,
                                  onFavorite: () => _toggleFavorite(w),
                                  onEdit: () => _edit(w),
                                  onDelete: () => _delete(w),
                                  onOpenLibrary: () => _openLibrary(w),
                                );
                              },
                            ),
                    ),
                  ],
                ),
              );
            },
          ),
        ],
      ),
    );
  }
}

class _WatchlogCard extends StatelessWidget {
  const _WatchlogCard({
    required this.watch,
    required this.i18n,
    required this.onFavorite,
    required this.onEdit,
    required this.onDelete,
    required this.onOpenLibrary,
  });

  final ExternalWatch watch;
  final I18n i18n;
  final VoidCallback onFavorite;
  final VoidCallback onEdit;
  final VoidCallback onDelete;
  final VoidCallback onOpenLibrary;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: p.surface,
        borderRadius: LumenRadius.rMd,
        border: Border.all(color: p.hairline),
      ),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Flexible(
                      child: Text(
                        watch.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.title.copyWith(color: p.textPrimary),
                      ),
                    ),
                    if (watch.year > 0) ...[
                      const SizedBox(width: 8),
                      Text(
                        '${watch.year}',
                        style: LumenType.body.copyWith(color: p.textSecondary),
                      ),
                    ],
                    if (watch.isAdult) ...[
                      const SizedBox(width: 8),
                      LumenBadge(i18n.t('watchlog.adult')),
                    ],
                    if (watch.localMatches.isNotEmpty) ...[
                      const SizedBox(width: 8),
                      Tooltip(
                        message: i18n.t('watchlog.openInLibrary'),
                        child: MouseRegion(
                          cursor: SystemMouseCursors.click,
                          child: GestureDetector(
                            key: Key('watchlog-in-library-${watch.id}'),
                            behavior: HitTestBehavior.opaque,
                            onTap: onOpenLibrary,
                            child: LumenBadge(i18n.t('watchlog.inLibrary')),
                          ),
                        ),
                      ),
                    ],
                  ],
                ),
                const SizedBox(height: 6),
                Wrap(
                  spacing: 12,
                  runSpacing: 4,
                  children: [
                    if (watch.watchedAt.isNotEmpty)
                      Text(
                        watch.watchedAt,
                        style: LumenType.caption.copyWith(
                          color: p.textSecondary,
                        ),
                      ),
                    if (watch.venue.isNotEmpty)
                      Text(
                        watch.venue,
                        style: LumenType.caption.copyWith(
                          color: p.textSecondary,
                        ),
                      ),
                    if (watch.rating > 0)
                      Text(
                        watch.rating.toStringAsFixed(1),
                        style: LumenType.caption.copyWith(
                          color: p.textSecondary,
                        ),
                      ),
                  ],
                ),
                if (watch.note.isNotEmpty) ...[
                  const SizedBox(height: 6),
                  Text(
                    watch.note,
                    style: LumenType.caption.copyWith(color: p.textTertiary),
                  ),
                ],
              ],
            ),
          ),
          IconButton(
            key: Key('watchlog-favorite-${watch.id}'),
            onPressed: onFavorite,
            tooltip: i18n.t(
              watch.favorite ? 'watchlog.unfavorite' : 'watchlog.favorite',
            ),
            icon: Icon(
              watch.favorite ? Icons.star_rounded : Icons.star_border_rounded,
              color: watch.favorite ? p.accent : p.textTertiary,
            ),
          ),
          IconButton(
            key: Key('watchlog-edit-${watch.id}'),
            onPressed: onEdit,
            tooltip: i18n.t('watchlog.editAction'),
            icon: Icon(Icons.edit_outlined, color: p.textSecondary),
          ),
          IconButton(
            key: Key('watchlog-delete-${watch.id}'),
            onPressed: onDelete,
            tooltip: i18n.t('common.delete'),
            icon: Icon(Icons.delete_outline, color: p.textSecondary),
          ),
        ],
      ),
    );
  }
}
