import 'dart:async';

import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/ambient.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/media_card.dart';

/// The home page: a billboard that cycles through the featured items, the
/// colour sampled from the current backdrop, and the daemon-built shelves.
class HomePage extends ConsumerWidget {
  const HomePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    // A finished scan changes the billboard and every shelf.
    ref.listen<int>(libraryRevisionProvider, (_, __) {
      ref.invalidate(homeFeedProvider);
    });

    return ref.watch(homeFeedProvider).when(
          loading: () => const Center(
            child: SizedBox(
              width: 24,
              height: 24,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
          ),
          error: (error, _) => _Message(
            icon: Icons.cloud_off_outlined,
            text: i18n.t('common.loadFailed'),
            detail: '$error',
            action: TextButton(
              onPressed: () => ref.invalidate(homeFeedProvider),
              child: Text(i18n.t('common.retry')),
            ),
          ),
          data: (feed) => feed.isEmpty
              ? _Message(
                  icon: Icons.movie_filter_outlined,
                  text: i18n.t('home.empty'),
                  detail: i18n.t('home.emptyHint'),
                )
              : _HomeView(feed: feed),
        );
  }
}

class _HomeView extends ConsumerStatefulWidget {
  const _HomeView({required this.feed});

  final HomeFeed feed;

  @override
  ConsumerState<_HomeView> createState() => _HomeViewState();
}

class _HomeViewState extends ConsumerState<_HomeView> {
  final PageController _pages = PageController();
  Timer? _timer;
  int _index = 0;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _schedule();
  }

  @override
  void dispose() {
    _timer?.cancel();
    _pages.dispose();
    super.dispose();
  }

  /// Advances every 8s, which is slow enough to read the title. One slide
  /// needs no timer at all.
  void _schedule() {
    _timer?.cancel();
    if (widget.feed.featured.length < 2) return;
    _timer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (!mounted || !_pages.hasClients) return;
      final next = (_index + 1) % widget.feed.featured.length;
      _pages.animateToPage(
        next,
        duration: const Duration(milliseconds: 650),
        curve: Curves.easeOutCubic,
      );
    });
  }

  Future<void> _play(MediaItem item) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await ref
          .read(mediaSourceProvider)
          .play(item.id, fromStart: !item.resumable);
    } catch (error) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$error')));
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final feed = widget.feed;
    final featured = feed.featured;
    final current = featured.isEmpty
        ? null
        : featured[_index.clamp(0, featured.length - 1)];
    final backdrop = current?.backdrop ?? current?.poster;
    // `ambient: follow` samples the artwork; dark/light keep the flat page.
    final tint = feed.ambient == 'follow' && backdrop != null
        ? ref.watch(ambientColorProvider(backdrop)).valueOrNull
        : null;

    return LayoutBuilder(
      builder: (context, constraints) {
        final billboard = (constraints.maxHeight * 0.6).clamp(300.0, 560.0);
        return Stack(
          children: [
            Positioned.fill(child: ColoredBox(color: tokens.bg)),
            if (tint != null)
              Positioned.fill(
                child: IgnorePointer(
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: [
                          tint.withValues(alpha: 0.22),
                          tint.withValues(alpha: 0),
                        ],
                        stops: const [0, 0.6],
                      ),
                    ),
                  ),
                ),
              ),
            CustomScrollView(
              slivers: [
                if (featured.isNotEmpty)
                  SliverToBoxAdapter(
                    child: SizedBox(
                      height: billboard,
                      child: Stack(
                        children: [
                          PageView.builder(
                            controller: _pages,
                            itemCount: featured.length,
                            onPageChanged: (index) {
                              setState(() => _index = index);
                              _schedule();
                            },
                            itemBuilder: (context, index) => _Slide(
                              item: featured[index],
                              busy: _busy,
                              i18n: ref.watch(i18nProvider),
                              onPlay: () => _play(featured[index]),
                            ),
                          ),
                          if (feed.topFade)
                            Positioned(
                              top: 0,
                              left: 0,
                              right: 0,
                              height: 90,
                              child: IgnorePointer(
                                child: DecoratedBox(
                                  decoration: BoxDecoration(
                                    gradient: LinearGradient(
                                      begin: Alignment.topCenter,
                                      end: Alignment.bottomCenter,
                                      colors: [
                                        tokens.bg.withValues(alpha: 0.75),
                                        tokens.bg.withValues(alpha: 0),
                                      ],
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          if (featured.length > 1)
                            Positioned(
                              left: 40,
                              bottom: 26,
                              child: _Dots(
                                count: featured.length,
                                index: _index,
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                SliverList.builder(
                  itemCount: feed.shelves.length,
                  itemBuilder: (context, index) =>
                      _Shelf(shelf: feed.shelves[index]),
                ),
                const SliverToBoxAdapter(child: SizedBox(height: 28)),
              ],
            ),
          ],
        );
      },
    );
  }
}

/// One billboard slide: artwork, the two fades that make the copy readable, and
/// the title block.
class _Slide extends StatelessWidget {
  const _Slide({
    required this.item,
    required this.busy,
    required this.onPlay,
    required this.i18n,
  });

  final MediaItem item;
  final bool busy;
  final VoidCallback onPlay;
  final I18n i18n;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final meta = [
      if (item.year != null) '${item.year}',
      if (item.rating != null) '★ ${item.rating!.toStringAsFixed(1)}',
      ...item.genres.take(3),
    ];

    return Stack(
      fit: StackFit.expand,
      children: [
        MeowImage(
          ref: item.backdrop ?? item.poster,
          icon: Icons.panorama_outlined,
        ),
        // Left vignette so white copy stays readable over bright artwork.
        DecoratedBox(
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.centerLeft,
              end: Alignment.centerRight,
              colors: [
                tokens.bg.withValues(alpha: 0.92),
                tokens.bg.withValues(alpha: 0.45),
                tokens.bg.withValues(alpha: 0),
              ],
              stops: const [0, 0.45, 1],
            ),
          ),
        ),
        // Bottom fade into the shelves.
        DecoratedBox(
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [
                tokens.bg.withValues(alpha: 0),
                tokens.bg.withValues(alpha: 0.35),
                tokens.bg,
              ],
              stops: const [0.4, 0.78, 1],
            ),
          ),
        ),
        Positioned(
          left: 40,
          right: 40,
          bottom: 64,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                item.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.text,
                  fontSize: 34,
                  fontWeight: FontWeight.w700,
                  height: 1.1,
                ),
              ),
              if (meta.isNotEmpty) ...[
                const SizedBox(height: 10),
                Text(
                  meta.join(' · '),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: tokens.muted, fontSize: 13),
                ),
              ],
              const SizedBox(height: 18),
              Row(
                children: [
                  FilledButton.icon(
                    onPressed: busy ? null : onPlay,
                    style: FilledButton.styleFrom(
                      backgroundColor: MeowTokens.accent,
                      foregroundColor: Colors.white,
                      padding: const EdgeInsets.symmetric(
                        horizontal: 22,
                        vertical: 14,
                      ),
                    ),
                    icon: const Icon(Icons.play_arrow_rounded, size: 20),
                    label: Text(
                      item.resumable
                          ? i18n.t('common.resume')
                          : i18n.t('common.play'),
                    ),
                  ),
                  const SizedBox(width: 12),
                  OutlinedButton(
                    onPressed: () => context.go('/item/${item.id}'),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: tokens.text,
                      side: BorderSide(color: tokens.border),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 18,
                        vertical: 14,
                      ),
                    ),
                    child: Text(i18n.t('page.detail')),
                  ),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _Dots extends StatelessWidget {
  const _Dots({required this.count, required this.index});

  final int count;
  final int index;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Row(
      children: [
        for (var i = 0; i < count; i++)
          AnimatedContainer(
            duration: const Duration(milliseconds: 250),
            margin: const EdgeInsets.only(right: 6),
            width: i == index ? 18 : 6,
            height: 6,
            decoration: BoxDecoration(
              color: i == index ? MeowTokens.accent : tokens.chipHover,
              borderRadius: BorderRadius.circular(3),
            ),
          ),
      ],
    );
  }
}

class _Shelf extends StatelessWidget {
  const _Shelf({required this.shelf});

  final HomeShelf shelf;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    // Collections have no detail endpoint yet; their card opens the grid.
    final toCollections = shelf.kind == 'collections';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(32, 22, 32, 10),
          child: Text(
            shelf.title,
            style: TextStyle(
              color: tokens.text,
              fontSize: 17,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
        SizedBox(
          height: 246,
          child: ListView.separated(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.symmetric(horizontal: 32),
            itemCount: shelf.items.length,
            separatorBuilder: (_, __) => const SizedBox(width: 14),
            itemBuilder: (context, index) {
              final item = shelf.items[index];
              return SizedBox(
                width: 138,
                child: MediaCard(
                  item: item,
                  imageWidth: 138,
                  onTap: toCollections
                      ? () => context.go('/collections')
                      : null,
                ),
              );
            },
          ),
        ),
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
