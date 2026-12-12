import 'dart:ui' show ImageFilter;

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/page_chrome.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';
import 'now_playing_bar.dart';
import 'multi_select_bar.dart';
import 'scan_bubble.dart';
import 'side_nav.dart';
import 'status_banner.dart';
import 'title_bar.dart';
import 'top_nav.dart';

/// The frame every page is drawn in: navigation, title bar, status banner and
/// the now-playing strip. It reads [pageChromeProvider] and nothing else
/// decides the frame's appearance.
class AppShell extends ConsumerWidget {
  const AppShell({
    super.key,
    required this.location,
    required this.uri,
    required this.child,
  });

  final String location;

  /// Full URI (path and query) of the current route, for the back trail.
  final String uri;
  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    // Record where we are for the back button; navigation replaces the route
    // stack, so there is no navigator history to read.
    final history = ref.read(navHistoryProvider.notifier);
    WidgetsBinding.instance.addPostFrameCallback((_) => history.visit(uri));
    final chrome = ref.watch(pageChromeProvider(location));
    final tokens = context.tokens;
    final items = navItems(ref);
    final mica = ref.watch(micaEnabledProvider);

    final hasStage =
        chrome.page == PageKind.home || chrome.page == PageKind.detail;
    // Home and detail put their artwork under the top bar while at the top;
    // scrolling returns the bar to its solid paper background.
    final overStage =
        hasStage && !chrome.isSide && ref.watch(stageOverlayProvider);

    // In top mode the bar is the title strip too: the brand, the window
    // buttons and the drag region all live in [TopNav], so only side mode
    // still needs a separate [TitleBar].
    Widget strip({required bool overStage, required bool frosted}) => Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const StatusBanner(),
            TopNav(
              items: items,
              location: location,
              overStage: overStage,
              frosted: frosted,
            ),
          ],
        );

    final Widget body;
    if (chrome.isSide) {
      body = Column(
        children: [
          TitleBar(location: location),
          const StatusBanner(),
          Expanded(
            child: Row(
              children: [
                SideNav(items: items, location: location),
                Expanded(child: _content(context, chrome, child, mica)),
              ],
            ),
          ),
        ],
      );
    } else if (hasStage) {
      // Keep the artwork at y=0 in both states so scrolling does not shift the
      // page when the bar turns solid; the bar covers it instead.
      final bar = strip(overStage: overStage, frosted: !overStage);
      body = Stack(
        children: [
          Positioned.fill(child: _content(context, chrome, child, mica)),
          Positioned(
            top: 0,
            left: 0,
            right: 0,
            child: overStage
                ? DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: [
                          // Dark stills get a dark scrim; the light theme's
                          // bright stills take a white wash so the dark chrome
                          // stays readable.
                          Theme.of(context).brightness == Brightness.light
                              ? Colors.white.withValues(alpha: 0.6)
                              : tokens.stageScrim.withValues(alpha: 0.5),
                          Theme.of(context).brightness == Brightness.light
                              ? Colors.white.withValues(alpha: 0)
                              : tokens.stageScrim.withValues(alpha: 0),
                        ],
                      ),
                    ),
                    child: bar,
                  )
                // Once scrolled, the artwork passing underneath is frosted
                // instead of hidden, so the bar keeps the page's colour.
                : ClipRect(
                    child: BackdropFilter(
                      filter: ImageFilter.blur(
                        sigmaX: LumenMaterial.blurNav,
                        sigmaY: LumenMaterial.blurNav,
                      ),
                      child: bar,
                    ),
                  ),
          ),
        ],
      );
    } else {
      body = Column(
        children: [
          strip(overStage: false, frosted: false),
          Expanded(child: _content(context, chrome, child, mica)),
        ],
      );
    }

    return Scaffold(
      // Mica paints behind the window; the shells above it are translucent.
      backgroundColor: mica ? Colors.transparent : tokens.bg,
      body: Stack(
        children: [
          Positioned.fill(child: body),
          // The bar floats over the page instead of taking a strip off it.
          const Positioned(
            left: 0,
            right: 0,
            bottom: 0,
            child: NowPlayingBar(),
          ),
          // Sits above the now-playing strip, visible from every page.
          Positioned(
            right: LumenSpace.xl,
            bottom: MeowTokens.nowBarH + LumenSpace.md,
            child: const ScanBubble(),
          ),
          // The grid's multi-select actions float at the top, Emby-style.
          const Positioned(
            left: 0,
            right: 0,
            top: 10,
            child: Center(child: MultiSelectBar()),
          ),
        ],
      ),
    );
  }

  /// Plain pages sit on a translucent paper sheet over Mica. Home and detail
  /// already paint their own 62% sheet over the artwork, so they are left as
  /// is. Detail and settings pages manage their own scrolling.
  Widget _content(
    BuildContext context,
    PageChrome chrome,
    Widget child,
    bool mica,
  ) {
    if (!mica ||
        chrome.page == PageKind.home ||
        chrome.page == PageKind.detail) {
      return child;
    }
    final p = LumenPalette.of(context);
    return ColoredBox(
      color: p.canvas.withValues(alpha: LumenMaterial.micaPageAlpha),
      child: child,
    );
  }
}
