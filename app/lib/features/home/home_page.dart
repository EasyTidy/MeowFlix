import 'dart:async';

import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/ambient.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/message_view.dart';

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
          error: (error, _) => MessageView(
            icon: Icons.cloud_off_outlined,
            text: i18n.t('common.loadFailed'),
            detail: '$error',
            action: TextButton(
              onPressed: () => ref.invalidate(homeFeedProvider),
              child: Text(i18n.t('common.retry')),
            ),
          ),
          data: (feed) => feed.isEmpty
              ? MessageView(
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
  final ScrollController _scroll = ScrollController();
  StateController<bool>? _overlay;
  Timer? _timer;
  int _index = 0;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _overlay = ref.read(stageOverlayProvider.notifier);
    _scroll.addListener(_onScroll);
    // The billboard starts at the window top, behind the transparent top bar.
    WidgetsBinding.instance
        .addPostFrameCallback((_) => _setOverlay(_atTop));
    _schedule();
  }

  bool get _atTop => !_scroll.hasClients || _scroll.offset < 4;

  void _onScroll() => _setOverlay(_atTop);

  void _setOverlay(bool over) {
    if (_overlay?.state != over) _overlay?.state = over;
  }

  @override
  void dispose() {
    // Unmount runs inside the build phase, where Riverpod forbids writing a
    // provider. Defer the reset to a microtask, after the tree settles.
    final overlay = _overlay;
    scheduleMicrotask(() {
      if (overlay != null && overlay.state) overlay.state = false;
    });
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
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
    final mica = ref.watch(micaEnabledProvider);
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
        // LUMEN-SPEC §4.4: hero = clamp(500px, 72vh, 720px).
        final billboard = (constraints.maxHeight * 0.72).clamp(500.0, 720.0);
        return Stack(
          children: [
            Positioned.fill(
              child: ColoredBox(
                color: mica ? tokens.bg.withValues(alpha: 0.62) : tokens.bg,
              ),
            ),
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
              controller: _scroll,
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
                                        tokens.stageScrim.withValues(alpha: 0.55),
                                        tokens.stageScrim.withValues(alpha: 0),
                                      ],
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          if (featured.length > 1)
                            Positioned(
                              left: (MediaQuery.sizeOf(context).width * 0.04)
                                  .clamp(28.0, 68.0),
                              bottom: 16,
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
    final p = LumenPalette.of(context);
    final meta = [
      if (item.year != null) '${item.year}',
      ...item.genres.take(3),
    ];

    return Stack(
      fit: StackFit.expand,
      children: [
        MeowImage(
          ref: item.backdrop ?? item.poster,
          icon: Icons.panorama_outlined,
        ),
        // LUMEN-SPEC §4.2: horizontal veil for the copy block. It ends before
        // the right edge so the artwork keeps its own colour there — a veil
        // that reaches 1.0 washes the whole frame out.
        DecoratedBox(
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.centerLeft,
              end: Alignment.centerRight,
              colors: [
                p.canvas,
                p.canvas.withValues(alpha: 0.90),
                p.canvas.withValues(alpha: 0.52),
                p.canvas.withValues(alpha: 0.06),
                p.canvas.withValues(alpha: 0),
              ],
              stops: const [0, 0.16, 0.38, 0.62, 1],
            ),
          ),
        ),
        // Bottom scrim: only the copy's lower third needs it.
        DecoratedBox(
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [
                p.canvas.withValues(alpha: 0),
                p.canvas.withValues(alpha: 0.88),
              ],
              stops: const [0.52, 1],
            ),
          ),
        ),
        Positioned(
          left: (MediaQuery.sizeOf(context).width * 0.04).clamp(28.0, 68.0),
          right: (MediaQuery.sizeOf(context).width * 0.04).clamp(28.0, 68.0),
          bottom: (MediaQuery.sizeOf(context).height * 0.06).clamp(30.0, 58.0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                item.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: LumenType.display.copyWith(
                  color: p.textPrimary,
                  fontSize: MediaQuery.sizeOf(context).width >= 1000 ? 38 : 32,
                ),
              ),
              if (meta.isNotEmpty || item.rating != null) ...[
                const SizedBox(height: LumenSpace.sm),
                Wrap(
                  crossAxisAlignment: WrapCrossAlignment.center,
                  spacing: LumenSpace.sm,
                  runSpacing: LumenSpace.xxs,
                  children: [
                    if (item.rating != null) LumenRating(rating: item.rating!),
                    for (final part in meta)
                      Text(
                        part,
                        style: LumenType.numeric.copyWith(color: p.textSecondary),
                      ),
                  ],
                ),
              ],
              const SizedBox(height: LumenSpace.lg),
              Row(
                children: [
                  LumenButton(
                    label: item.resumable
                        ? i18n.t('common.resume')
                        : i18n.t('common.play'),
                    icon: Icons.play_arrow_rounded,
                    loading: busy,
                    onPressed: onPlay,
                  ),
                  const SizedBox(width: LumenSpace.md),
                  LumenButton(
                    label: i18n.t('page.detail'),
                    variant: LumenButtonVariant.secondary,
                    onPressed: () => context.go('/item/${item.id}'),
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
    final p = LumenPalette.of(context);
    return Row(
      children: [
        for (var i = 0; i < count; i++)
          AnimatedContainer(
            duration: LumenMotion.base,
            curve: LumenMotion.standard,
            margin: const EdgeInsets.only(right: 6),
            width: i == index ? 16 : 5,
            height: 5,
            decoration: BoxDecoration(
              color: i == index
                  ? p.accent
                  : p.textPrimary.withValues(alpha: 0.28),
              borderRadius: BorderRadius.circular(LumenRadius.xs),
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
    final p = LumenPalette.of(context);
    // Collections have no detail endpoint yet; their card opens the grid.
    final toCollections = shelf.kind == 'collections';
    // PC 内容边距 clamp(28px, 3.2vw, 56px)（规范 §4.4）。
    final edge = (MediaQuery.sizeOf(context).width * 0.032).clamp(28.0, 56.0);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: EdgeInsets.fromLTRB(edge, 26, edge, 14),
          child: Text(
            shelf.title,
            style: LumenType.headline.copyWith(color: p.textPrimary),
          ),
        ),
        SizedBox(
          height: 246,
          child: ListView.separated(
            scrollDirection: Axis.horizontal,
            padding: EdgeInsets.symmetric(horizontal: edge),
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

