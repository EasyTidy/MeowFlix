import 'dart:async';

import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/media_actions.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/ambient.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/message_view.dart';
import '../../core/widgets/stage_backdrop.dart';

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
  /// Infinite page view: the billboard always moves forward, so wrapping from
  /// the last slide to the first is an ordinary swipe instead of animating
  /// backwards through every page.
  late final PageController _pages = PageController(
    initialPage: widget.feed.featured.length * 1000,
  );
  final ScrollController _scroll = ScrollController();
  StateController<bool>? _overlay;
  Timer? _timer;
  int _index = 0;
  bool _busy = false;

  int get _count => widget.feed.featured.length;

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

  /// Hands the artwork's dominant colour to the shell so the top bar and the
  /// stage fades share it. Deferred: build must not write providers.
  void _publishTint(Color? tint) {
    if (ref.read(stageTintProvider) == tint) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) ref.read(stageTintProvider.notifier).state = tint;
    });
  }

  @override
  void dispose() {
    // Unmount runs inside the build phase, where Riverpod forbids writing a
    // provider. Defer the reset to a microtask, after the tree settles.
    final overlay = _overlay;
    scheduleMicrotask(() {
      // The container may already be gone (tests, hot restart).
      if (overlay == null || !overlay.mounted) return;
      if (overlay.state) overlay.state = false;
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
    if (_count < 2) return;
    _timer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (!mounted || !_pages.hasClients) return;
      _pages.nextPage(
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
    // `library.ambient: follow` samples the artwork and runs the page fades
    // through its dominant colour; `theme` keeps the plain page colours.
    final follow = (ref.watch(statusProvider)?.ambient ?? 'follow') == 'follow';
    final tint = follow && backdrop != null
        ? ref.watch(ambientColorProvider(backdrop)).valueOrNull
        : null;
    _publishTint(tint);

    return LayoutBuilder(
      builder: (context, constraints) {
        // LUMEN-SPEC §4.4: hero = clamp(500px, 72vh, 720px).
        final billboard = (constraints.maxHeight * 0.72).clamp(500.0, 720.0);
        // The billboard's top fade is dark on the dark theme and white on the
        // light one, matching the shared stage backdrop's bright treatment.
        final lightTheme = Theme.of(context).brightness == Brightness.light;
        return Stack(
          children: [
            Positioned.fill(
              child: ColoredBox(
                color: mica ? tokens.bg.withValues(alpha: 0.62) : tokens.bg,
              ),
            ),
            // The featured artwork is the page backdrop, not just the
            // billboard: it runs on behind the shelves and darkens towards the
            // bottom, so the copy and the first row sit on the picture instead
            // of on a black band below it.
            // The featured artwork is the page backdrop, not just the
            // billboard: the shared stage backdrop keeps it running behind the
            // shelves and melts it into the page (see StageBackdrop).
            if (backdrop != null)
              Positioned.fill(
                child: StageBackdrop(
                  backdrop: backdrop,
                  scroll: _scroll,
                  crossFadeKey: backdrop,
                  tint: tint,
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
                            // No itemCount: the view loops forever and the
                            // slide is chosen modulo the featured count.
                            onPageChanged: (page) {
                              setState(() => _index = page % _count);
                              _schedule();
                            },
                            itemBuilder: (context, page) {
                              final item = featured[page % _count];
                              return _Slide(
                                item: item,
                                busy: _busy,
                                i18n: ref.watch(i18nProvider),
                                onPlay: () => _play(item),
                              );
                            },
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
                                        lightTheme
                                            ? Colors.white
                                                .withValues(alpha: 0.55)
                                            : tokens.stageScrim
                                                .withValues(alpha: 0.55),
                                        lightTheme
                                            ? Colors.white.withValues(alpha: 0)
                                            : tokens.stageScrim
                                                .withValues(alpha: 0),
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
                          // Manual switching; the auto-advance restarts from
                          // the new page through onPageChanged.
                          if (featured.length > 1) ...[
                            Positioned(
                              left: 12,
                              top: 0,
                              bottom: 0,
                              child: Center(
                                child: _CarouselArrow(
                                  icon: Icons.chevron_left_rounded,
                                  onTap: () => _pages.previousPage(
                                    duration:
                                        const Duration(milliseconds: 450),
                                    curve: Curves.easeOutCubic,
                                  ),
                                ),
                              ),
                            ),
                            Positioned(
                              right: 12,
                              top: 0,
                              bottom: 0,
                              child: Center(
                                child: _CarouselArrow(
                                  icon: Icons.chevron_right_rounded,
                                  onTap: () => _pages.nextPage(
                                    duration:
                                        const Duration(milliseconds: 450),
                                    curve: Curves.easeOutCubic,
                                  ),
                                ),
                              ),
                            ),
                          ],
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

/// One billboard slide: the title block over the shared page backdrop.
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
        // The artwork and its copy veil live in the page backdrop (see
        // _HomeViewState), so a slide only paints its own copy block.
        Positioned(
          left: (MediaQuery.sizeOf(context).width * 0.04).clamp(28.0, 68.0),
          right: (MediaQuery.sizeOf(context).width * 0.04).clamp(28.0, 68.0),
          bottom: (MediaQuery.sizeOf(context).height * 0.06).clamp(30.0, 58.0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              // The daemon only supplies artwork for matched titles; otherwise
              // the plain name keeps the billboard complete.
              if (item.logo != null)
                Semantics(
                  label: item.title,
                  image: true,
                  child: ConstrainedBox(
                    constraints: BoxConstraints(
                      maxWidth: MediaQuery.sizeOf(context).width * 0.45,
                      maxHeight: 96,
                    ),
                    child: MeowImage(
                      ref: item.logo,
                      height: 76,
                      fit: BoxFit.contain,
                    ),
                  ),
                )
              else
                Text(
                  item.title,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.display.copyWith(
                    color: p.textPrimary,
                    fontSize:
                        MediaQuery.sizeOf(context).width >= 1000 ? 38 : 32,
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
                        style: LumenType.numeric.copyWith(
                          color: p.textSecondary,
                        ),
                      ),
                  ],
                ),
              ],
              if ((item.overview ?? '').isNotEmpty) ...[
                const SizedBox(height: LumenSpace.sm),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 620),
                  child: Text(
                    item.overview!,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: LumenType.body.copyWith(
                      color: p.textPrimary.withValues(alpha: 0.85),
                    ),
                  ),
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

/// Round chevron over the billboard artwork; dark glass so it works on both
/// bright and dark stills.
class _CarouselArrow extends StatefulWidget {
  const _CarouselArrow({required this.icon, required this.onTap});

  final IconData icon;
  final VoidCallback onTap;

  @override
  State<_CarouselArrow> createState() => _CarouselArrowState();
}

class _CarouselArrowState extends State<_CarouselArrow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          width: 36,
          height: 36,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: Colors.black.withValues(alpha: _hover ? 0.55 : 0.30),
            border: Border.all(
              color: Colors.white.withValues(alpha: _hover ? 0.30 : 0.16),
            ),
          ),
          child: Icon(widget.icon, size: 22, color: Colors.white),
        ),
      ),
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

class _Shelf extends ConsumerWidget {
  const _Shelf({required this.shelf});

  final HomeShelf shelf;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final p = LumenPalette.of(context);
    // A collection card opens that collection's own page and has nothing to
    // play; every other shelf plays in place on hover.
    final toCollections = shelf.kind == 'collections';
    // Continuing episodes get the 16:9 card（规范 §3.7）.
    final wide = shelf.kind == 'continue';
    final cellWidth = wide ? 236.0 : 138.0;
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
          height: wide ? 176 : 246,
          child: ListView.separated(
            scrollDirection: Axis.horizontal,
            padding: EdgeInsets.symmetric(horizontal: edge),
            itemCount: shelf.items.length,
            separatorBuilder: (_, __) => const SizedBox(width: 14),
            itemBuilder: (context, index) {
              final item = shelf.items[index];
              return SizedBox(
                width: cellWidth,
                child: MediaCard(
                  item: item,
                  imageWidth: cellWidth,
                  wide: wide,
                  onPlay: toCollections
                      ? null
                      : () => playMedia(context, ref, item),
                  // A collection card opens that collection, not the list.
                  onTap: toCollections
                      ? () => context.go('/collection/${item.id}')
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

