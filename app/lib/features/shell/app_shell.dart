import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/page_chrome.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';
import 'now_playing_bar.dart';
import 'side_nav.dart';
import 'status_banner.dart';
import 'title_bar.dart';
import 'top_nav.dart';

/// The frame every page is drawn in: navigation, title bar, status banner and
/// the now-playing strip. It reads [pageChromeProvider] and nothing else
/// decides the frame's appearance.
class AppShell extends ConsumerWidget {
  const AppShell({super.key, required this.location, required this.child});

  final String location;
  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final chrome = ref.watch(pageChromeProvider(location));
    final tokens = context.tokens;
    final items = navItems(ref);

    return Scaffold(
      backgroundColor: tokens.bg,
      body: Column(
        children: [
          const TitleBar(),
          const StatusBanner(),
          Expanded(
            child: chrome.isSide
                ? Row(
                    children: [
                      SideNav(items: items, location: location),
                      Expanded(child: _content(chrome, child)),
                    ],
                  )
                : Column(
                    children: [
                      TopNav(items: items, location: location),
                      Expanded(child: _content(chrome, child)),
                    ],
                  ),
          ),
          const NowPlayingBar(),
        ],
      ),
    );
  }

  Widget _content(PageChrome chrome, Widget child) {
    // Detail and settings pages manage their own scrolling.
    if (chrome.page == PageKind.detail || chrome.page == PageKind.settings) {
      return child;
    }
    return child;
  }
}
