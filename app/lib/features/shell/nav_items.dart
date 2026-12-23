import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/models/status.dart';
import '../../core/providers.dart';

/// One entry in the navigation bar.
class NavItem {
  const NavItem({
    required this.labelKey,
    required this.path,
    required this.icon,
    this.exact = false,
  });

  /// Translation key (`nav.movies`); rendered through [I18n.t].
  final String labelKey;
  final String path;
  final IconData icon;

  /// Only highlight on an exact path match (home).
  final bool exact;

  bool isActive(String location) =>
      exact ? location == path : location.startsWith(path);
}

/// Pages opened on top of the main sections get a back arrow in the chrome.
/// The shelf lists reached from the home page ("全部" on 继续观看, 最近添加,
/// 合集, a genre shelf or 高分推荐) are inner pages too: without the arrow the
/// only way back was the home entry in the navigation.
bool isInnerPage(String location) =>
    location.startsWith('/item/') ||
    location.startsWith('/collection/') ||
    location.startsWith('/search') ||
    location.startsWith('/all') ||
    location.startsWith('/continue') ||
    location.startsWith('/recent') ||
    location.startsWith('/collections') ||
    location.startsWith('/genre/');

/// The route stack is replaced on every navigation, so the recorded trail is
/// the only reliable answer to "where did I come from". Falls back to the
/// navigator and finally home.
void goBack(BuildContext context, WidgetRef ref) {
  final target = ref.read(navHistoryProvider.notifier).takeBack();
  if (target != null) {
    context.go(target);
    return;
  }
  if (context.canPop()) {
    context.pop();
    return;
  }
  context.go('/home');
}

/// The navigation entries the active source supports. Entries come from
/// capabilities, not from the source's name.
List<NavItem> navItems(WidgetRef ref) {
  final caps = ref.watch(sourceCapsProvider);
  return [
    const NavItem(
      labelKey: 'nav.home',
      path: '/home',
      icon: Icons.home_outlined,
      exact: true,
    ),
    const NavItem(
      labelKey: 'nav.movies',
      path: '/movies',
      icon: Icons.movie_outlined,
    ),
    const NavItem(
      labelKey: 'nav.tv',
      path: '/tv',
      icon: Icons.live_tv_outlined,
    ),
    if (caps.collections)
      const NavItem(
        labelKey: 'nav.collections',
        path: '/collections',
        icon: Icons.collections_bookmark_outlined,
      ),
    if (caps.libraryManage)
      const NavItem(
        labelKey: 'nav.playlists',
        path: '/playlists',
        icon: Icons.queue_music,
      ),
    const NavItem(
      labelKey: 'nav.watchlog',
      path: '/watchlog',
      icon: Icons.bookmark_added_outlined,
    ),
    const NavItem(labelKey: 'nav.recent', path: '/recent', icon: Icons.history),
    // The top bar shows these two as icons on the right; the side bar has no
    // toolbar of its own, so it keeps them as entries (nav.search decides
    // whether the search entry is replaced by the rail's search field).
    const NavItem(labelKey: 'nav.search', path: '/search', icon: Icons.search),
    const NavItem(
      labelKey: 'nav.settings',
      path: '/settings',
      icon: Icons.settings_outlined,
    ),
  ];
}

/// Applies `nav.items` (order and on/off switches) to [items]. Home stays
/// pinned first and is never turned off; an entry the daemon does not list
/// keeps its default place after the configured ones.
List<NavItem> arrangedNavItems(List<NavItem> items, List<NavEntry> entries) {
  final byPath = {for (final item in items) item.path: item};
  final out = <NavItem>[];
  if (byPath['/home'] case final home?) out.add(home);
  for (final entry in entries) {
    if (!entry.on || entry.path == '/home') continue;
    final item = byPath[entry.path];
    if (item != null) out.add(item);
  }
  for (final item in items) {
    if (item.path == '/home') continue;
    if (entries.any((e) => e.path == item.path)) continue;
    out.add(item);
  }
  return out;
}
