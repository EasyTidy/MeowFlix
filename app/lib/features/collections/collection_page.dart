import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/media_card.dart';

const _gridDelegate = SliverGridDelegateWithMaxCrossAxisExtent(
  maxCrossAxisExtent: 180,
  mainAxisSpacing: 18,
  crossAxisSpacing: 14,
  childAspectRatio: 2 / 3.45,
);

/// The Collections grid. Collections are pseudo items (a name and artwork);
/// tapping one opens its own page.
class CollectionsView extends ConsumerWidget {
  const CollectionsView({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    ref.listen<int>(libraryRevisionProvider, (_, __) {
      ref.invalidate(collectionsProvider);
    });
    final async = ref.watch(collectionsProvider);

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _Header(
            title: i18n.t('page.collections'),
            count: async.valueOrNull?.length,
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
              error: (error, _) => _Message(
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
                  return _Message(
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
}

/// One collection: its movies in release order.
class CollectionPage extends ConsumerWidget {
  const CollectionPage({super.key, required this.id});

  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    ref.listen<int>(libraryRevisionProvider, (_, __) {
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
      error: (error, _) => _Message(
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
          return _Message(
            icon: Icons.search_off_outlined,
            text: i18n.t('detail.notFound'),
          );
        }
        return Padding(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _Header(
                title: collection.collection.title,
                count: collection.items.length,
              ),
              const SizedBox(height: 12),
              Expanded(
                child: collection.items.isEmpty
                    ? _Message(
                        icon: Icons.movie_outlined,
                        text: i18n.t('grid.empty'),
                      )
                    : _grid(collection.items),
              ),
            ],
          ),
        );
      },
    );
  }
}

Widget _grid(List<MediaItem> items, {void Function(MediaItem)? onTap}) {
  return GridView.builder(
    padding: const EdgeInsets.only(bottom: 24),
    gridDelegate: _gridDelegate,
    itemCount: items.length,
    itemBuilder: (context, index) {
      final item = items[index];
      return MediaCard(
        item: item,
        onTap: onTap == null ? null : () => onTap(item),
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
