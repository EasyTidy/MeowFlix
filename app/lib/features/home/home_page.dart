import 'dart:async';

import 'package:flutter/gestures.dart' show GestureBinding, PointerScrollEvent;
import 'package:flutter/services.dart' show HardwareKeyboard;
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/media_actions.dart';
import '../../core/models/api_error.dart';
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
    ref.listen<int>(libraryRevisionProvider, (_, _) {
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
                  action: Wrap(
                    spacing: 8,
                    children: [
                      TextButton(
                        onPressed: () => context.go('/onboarding?from=home'),
                        child: Text(i18n.t('settings.serverConnectTitle')),
                      ),
                      TextButton(
                        onPressed: () => context.go('/settings/library'),
                        child: Text(i18n.t('cast.addLibrary')),
                      ),
                    ],
                  ),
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
  final Object _overlayOwner = Object();
  StageOverlayNotifier? _overlay;
  Timer? _timer;
  int _index = 0;
  bool _busy = false;
  bool _hoverLeft = false;
  bool _hoverRight = false;

  int get _count => widget.feed.featured.length;

  @override
  void initState() {
    super.initState();
    _overlay = ref.read(stageOverlayProvider.notifier);
    _scroll.addListener(_onScroll);
    // The billboard starts at the window top, behind the transparent top bar.
    WidgetsBinding.instance
        .addPostFrameCallback((_) => _claimOverlay(_atTop));
    _schedule();
  }

  bool get _atTop => !_scroll.hasClients || _scroll.offset < 4;

  void _onScroll() => _updateOverlay(_atTop);

  void _claimOverlay(bool over) => _overlay?.claim(_overlayOwner, over);

  void _updateOverlay(bool over) => _overlay?.update(_overlayOwner, over);

  /// Hands the artwork's dominant colour to the shell so the top bar and the
  /// stage fades share it. Deferred: build must not write providers.
  void _publishTint(Color? tint) {
    if (ref.read(stageTintProvider) == tint) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) ref.read(stageTintProvider.notifier).set(tint);
    });
  }

  @override
  void dispose() {
    // Unmount runs inside the build phase, where Riverpod forbids writing a
    // provider. Defer the reset to a microtask, after the tree settles.
    final overlay = _overlay;
    final owner = _overlayOwner;
    scheduleMicrotask(() {
      // The container may already be gone (tests, hot restart); release() is a
      // no-op for a missing owner or unmounted notifier.
      overlay?.release(owner);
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
            .showSnackBar(SnackBar(content: Text(friendlyError(error))));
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
        ? ref.watch(ambientColorProvider(backdrop)).value
        : null;
    // With "follow artwork" the page itself is tinted, so the shelves below
    // the billboard sit on the artwork's colour instead of plain black.
    final pageColor = tint ?? tokens.bg;
    // Shelves fade into exactly what the page paints behind them: the tint,
    // and the same 62% alpha when mica lets the window backdrop through.
    final shelfFade = mica ? pageColor.withValues(alpha: 0.62) : pageColor;
    final navTop = (ref.watch(statusProvider)?.nav ?? 'top') != 'side';
    final topInset = homeTopInset(hasFeatured: featured.isNotEmpty, navTop: navTop);
    _publishTint(tint);

    return LayoutBuilder(
      builder: (context, constraints) {
        // LUMEN-SPEC §4.4: hero = clamp(500px, 72vh, 720px). Lowered to 60vh
        // so the continue-watching title peeks above the fold.
        final billboard = (constraints.maxHeight * 0.60).clamp(460.0, 660.0);
        // The billboard's top fade is dark on the dark theme and white on the
        // light one, matching the shared stage backdrop's bright treatment.
        final lightTheme = Theme.of(context).brightness == Brightness.light;
        return Stack(
          children: [
            Positioned.fill(
              child: ColoredBox(
                color: mica
                    ? pageColor.withValues(alpha: 0.62)
                    : pageColor,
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
                if (topInset > 0)
                  SliverToBoxAdapter(child: SizedBox(height: topInset)),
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
                                                .withValues(alpha: 0.35)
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
                          // the new page through onPageChanged. The arrows only
                          // appear while the pointer is near their edge.
                          if (featured.length > 1) ...[
                            Positioned(
                              left: 0,
                              top: 0,
                              bottom: 0,
                              width: 64,
                              child: Align(
                                alignment: Alignment.centerLeft,
                                child: SizedBox(
                                  width: 64,
                                  height: 96,
                                  child: MouseRegion(
                                    opaque: true,
                                    onEnter: (_) =>
                                        setState(() => _hoverLeft = true),
                                    onExit: (_) =>
                                        setState(() => _hoverLeft = false),
                                    child: Align(
                                      alignment: Alignment.centerLeft,
                                      child: Padding(
                                        padding:
                                            const EdgeInsets.only(left: 6),
                                        child: _CarouselArrow(
                                          icon: Icons.chevron_left_rounded,
                                          visible: _hoverLeft,
                                          onTap: () => _pages.previousPage(
                                            duration: const Duration(
                                              milliseconds: 450,
                                            ),
                                            curve: Curves.easeOutCubic,
                                          ),
                                        ),
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                            Positioned(
                              right: 0,
                              top: 0,
                              bottom: 0,
                              width: 64,
                              child: Align(
                                alignment: Alignment.centerRight,
                                child: SizedBox(
                                  width: 64,
                                  height: 96,
                                  child: MouseRegion(
                                    opaque: true,
                                    onEnter: (_) =>
                                        setState(() => _hoverRight = true),
                                    onExit: (_) =>
                                        setState(() => _hoverRight = false),
                                    child: Align(
                                      alignment: Alignment.centerRight,
                                      child: Padding(
                                        padding:
                                            const EdgeInsets.only(right: 6),
                                        child: _CarouselArrow(
                                          icon: Icons.chevron_right_rounded,
                                          visible: _hoverRight,
                                          onTap: () => _pages.nextPage(
                                            duration: const Duration(
                                              milliseconds: 450,
                                            ),
                                            curve: Curves.easeOutCubic,
                                          ),
                                        ),
                                      ),
                                    ),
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
                  itemBuilder: (context, index) => _Shelf(
                    shelf: feed.shelves[index],
                    fadeColor: shelfFade,
                  ),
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

/// mm:ss (or h:mm:ss) for the hero's resume label.
String _formatClock(int seconds) {
  final hours = seconds ~/ 3600;
  final minutes = (seconds % 3600) ~/ 60;
  final rest = seconds % 60;
  final ss = rest.toString().padLeft(2, '0');
  if (hours > 0) {
    return '$hours:${minutes.toString().padLeft(2, '0')}:$ss';
  }
  return '$minutes:$ss';
}

/// Space reserved under the overlaying top bar when the home page has no
/// billboard: the first shelf header must not slide under the brand bar.
double homeTopInset({required bool hasFeatured, required bool navTop}) =>
    !hasFeatured && navTop ? MeowTokens.barH : 0;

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
                        ? i18n.t('common.resumeAt', {
                            'time': _formatClock(item.positionSeconds ?? 0),
                          })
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
  const _CarouselArrow({
    required this.icon,
    required this.onTap,
    this.visible = true,
  });

  final IconData icon;
  final VoidCallback onTap;

  /// Faded out (and click-through) until the pointer is near this side.
  final bool visible;

  @override
  State<_CarouselArrow> createState() => _CarouselArrowState();
}

class _CarouselArrowState extends State<_CarouselArrow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    return IgnorePointer(
      ignoring: !widget.visible,
      child: AnimatedOpacity(
        opacity: widget.visible ? 1 : 0,
        duration: LumenMotion.fast,
        curve: LumenMotion.standard,
        child: MouseRegion(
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

class _Shelf extends ConsumerStatefulWidget {
  const _Shelf({required this.shelf, required this.fadeColor});

  final HomeShelf shelf;

  /// The page colour the shelf sits on. With `library.ambient: follow` the
  /// home page is tinted by the artwork, so the right-edge fade must run to
  /// this colour; fading to the palette canvas painted a black smudge over the
  /// last card's caption that read as a trailing shadow.
  final Color fadeColor;

  @override
  ConsumerState<_Shelf> createState() => _ShelfState();
}

class _ShelfState extends ConsumerState<_Shelf> {
  final _scroll = ScrollController();
  bool _canLeft = false;
  bool _canRight = false;
  bool _hover = false;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_syncArrows);
  }

  @override
  void dispose() {
    _scroll.removeListener(_syncArrows);
    _scroll.dispose();
    super.dispose();
  }

  void _syncArrows() {
    if (!mounted || !_scroll.hasClients) return;
    final position = _scroll.position;
    final left = position.pixels > 0.5;
    final right = position.pixels < position.maxScrollExtent - 0.5;
    if (left != _canLeft || right != _canRight) {
      setState(() {
        _canLeft = left;
        _canRight = right;
      });
    }
  }

  void _page(double direction) {
    if (!_scroll.hasClients) return;
    final position = _scroll.position;
    final target = (position.pixels +
            position.viewportDimension * 0.85 * direction)
        .clamp(0.0, position.maxScrollExtent);
    _scroll.animateTo(
      target,
      duration: LumenMotion.slow,
      curve: LumenMotion.emphasized,
    );
  }

  /// The shelf's "全部 ›" lands on the list that matches this row's rule.
  void _openAll(BuildContext context) {
    final shelf = widget.shelf;
    final path = switch (shelf.kind) {
      'continue' => '/continue',
      'recent' => '/recent',
      'favorites' => '/all?favorite=1',
      'collections' => '/collections',
      'genre' => '/genre/${Uri.encodeComponent(shelf.genre ?? shelf.title)}'
          '?sort=updated',
      'top' => '/all?sort=rating&dir=desc',
      _ => '/all',
    };
    context.go(path);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final shelf = widget.shelf;
    // A collection card opens that collection's own page and has nothing to
    // play; every other shelf plays in place on hover.
    final toCollections = shelf.kind == 'collections';
    // Continuing episodes get the 16:9 card（规范 §3.7：PC 286 宽）. The media
    // server names its resume rows "resume"/"nextup", so those count too —
    // otherwise server mode showed posters where the local library shows
    // stills.
    final wide = shelf.kind == 'continue' ||
        shelf.kind == 'resume' ||
        shelf.kind == 'nextup';
    final cellWidth = wide ? 286.0 : 150.0;
    // PC 内容边距 clamp(28px, 3.2vw, 56px)（规范 §4.4）。
    final edge = (MediaQuery.sizeOf(context).width * 0.032).clamp(28.0, 56.0);
    final rowHeight = wide ? 200.0 : 264.0;
    final i18n = ref.watch(i18nProvider);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: EdgeInsets.fromLTRB(edge, 26, edge, 14),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.baseline,
            textBaseline: TextBaseline.alphabetic,
            children: [
              Text(
                shelf.title,
                style: LumenType.headline.copyWith(color: p.textPrimary),
              ),
              if (shelf.rule != null && shelf.rule!.isNotEmpty) ...[
                const SizedBox(width: 12),
                Text(
                  shelf.rule!,
                  style: LumenType.caption.copyWith(color: p.textTertiary),
                ),
              ],
              const Spacer(),
              if (shelf.total != null)
                Text(
                  i18n.t(
                    shelf.kind == 'collections'
                        ? 'home.shelfCountItems'
                        : 'home.shelfCount',
                    {'n': shelf.total},
                  ),
                  style: LumenType.caption.copyWith(
                    color: p.textTertiary,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
              const SizedBox(width: 14),
              _AllLink(
                label: i18n.t('home.all'),
                onTap: () => _openAll(context),
              ),
            ],
          ),
        ),
        SizedBox(
          height: rowHeight,
          child: LayoutBuilder(
            builder: (context, constraints) {
              // The arrows depend on the laid-out widths; refresh after every
              // frame so a window resize also reveals or hides them.
              WidgetsBinding.instance.addPostFrameCallback(
                (_) => _syncArrows(),
              );
              return MouseRegion(
                onEnter: (_) => setState(() => _hover = true),
                onExit: (_) => setState(() => _hover = false),
                child: Stack(
                  children: [
                    Listener(
                      // Plain vertical wheel belongs to the page. On desktop
                      // mice, Shift + wheel is the explicit way to scroll a
                      // shelf sideways (trackpads already send horizontal dx
                      // natively); claim the signal so the page does not also
                      // scroll vertically.
                      onPointerSignal: (event) {
                        if (event is! PointerScrollEvent ||
                            !HardwareKeyboard.instance.isShiftPressed ||
                            event.scrollDelta.dy == 0) {
                          return;
                        }
                        GestureBinding.instance.pointerSignalResolver.register(
                          event,
                          (resolved) {
                            if (!mounted || !_scroll.hasClients) return;
                            final delta =
                                (resolved as PointerScrollEvent).scrollDelta.dy;
                            final pos = _scroll.position;
                            final target = (pos.pixels + delta)
                                .clamp(0.0, pos.maxScrollExtent);
                            if (target != pos.pixels) _scroll.jumpTo(target);
                          },
                        );
                      },
                      child: ListView.separated(
                        controller: _scroll,
                        scrollDirection: Axis.horizontal,
                        padding: EdgeInsets.symmetric(horizontal: edge),
                        itemCount: shelf.items.length,
                        separatorBuilder: (_, _) => const SizedBox(width: 16),
                        itemBuilder: (context, index) {
                          final item = shelf.items[index];
                          return SizedBox(
                            width: cellWidth,
                            child: MediaCard(
                              item: item,
                              imageWidth: cellWidth,
                              wide: wide,
                              continueWatching: shelf.kind == 'continue',
                              onPlay: toCollections
                                  ? null
                                  : () => playMedia(context, ref, item),
                              // A collection card opens that collection, not
                              // the list.
                              onTap: toCollections
                                  ? () => context.go('/collection/${item.id}')
                                  : null,
                            ),
                          );
                        },
                      ),
                    ),
                    // Right-edge fade: a hard cutoff reads as a bug; fading
                    // into "there is more" does not. It ends in the page
                    // colour, so it never darkens the caption underneath.
                    if (_canRight)
                      Positioned(
                        top: 0,
                        bottom: 0,
                        right: 0,
                        width: 96,
                        child: IgnorePointer(
                          child: DecoratedBox(
                            decoration: BoxDecoration(
                              gradient: LinearGradient(
                                begin: Alignment.centerRight,
                                end: Alignment.centerLeft,
                                colors: [
                                  widget.fadeColor,
                                  widget.fadeColor.withValues(alpha: 0),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    if (_canLeft)
                      Positioned(
                        left: 6,
                        top: (rowHeight - 34) / 2,
                        child: IgnorePointer(
                          ignoring: !_hover,
                          child: AnimatedOpacity(
                            opacity: _hover ? 1 : 0,
                            duration: LumenMotion.fast,
                            curve: LumenMotion.standard,
                            child: _ShelfArrow(
                              icon: Icons.chevron_left_rounded,
                              onTap: () => _page(-1),
                            ),
                          ),
                        ),
                      ),
                    if (_canRight)
                      Positioned(
                        right: 6,
                        top: (rowHeight - 34) / 2,
                        child: IgnorePointer(
                          ignoring: !_hover,
                          child: AnimatedOpacity(
                            opacity: _hover ? 1 : 0,
                            duration: LumenMotion.fast,
                            curve: LumenMotion.standard,
                            child: _ShelfArrow(
                              icon: Icons.chevron_right_rounded,
                              onTap: () => _page(1),
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}

/// "全部 ›" on a shelf header: textSecondary that turns accent on hover.
class _AllLink extends StatefulWidget {
  const _AllLink({required this.label, required this.onTap});

  final String label;
  final VoidCallback onTap;

  @override
  State<_AllLink> createState() => _AllLinkState();
}

class _AllLinkState extends State<_AllLink> {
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
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              widget.label,
              style: LumenType.label.copyWith(
                color: _hover ? p.accent : p.textSecondary,
                fontWeight: FontWeight.w500,
              ),
            ),
            const SizedBox(width: 2),
            Icon(
              Icons.chevron_right_rounded,
              size: 16,
              color: _hover ? p.accent : p.textSecondary,
            ),
          ],
        ),
      ),
    );
  }
}

/// Page-step arrows over a horizontal shelf. A raised round button so it stays
/// readable on both the page background and the artwork underneath.
class _ShelfArrow extends StatefulWidget {
  const _ShelfArrow({required this.icon, required this.onTap});

  final IconData icon;
  final VoidCallback onTap;

  @override
  State<_ShelfArrow> createState() => _ShelfArrowState();
}

class _ShelfArrowState extends State<_ShelfArrow> {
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
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          width: 34,
          height: 34,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: _hover ? p.raised : p.overlay.withValues(alpha: 0.88),
            border: Border.all(color: p.hairlineStrong),
            boxShadow: LumenShadow.e1,
          ),
          child: Icon(
            widget.icon,
            size: 20,
            color: _hover ? p.accent : p.textPrimary,
          ),
        ),
      ),
    );
  }
}

