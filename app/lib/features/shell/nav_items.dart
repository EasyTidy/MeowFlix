import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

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

/// The navigation entries the active source supports. Entries come from
/// capabilities, not from the source's name.
List<NavItem> navItems(WidgetRef ref) {
  final caps = ref.watch(sourceCapsProvider);
  return [
    const NavItem(labelKey: 'nav.home', path: '/home', icon: Icons.home_outlined, exact: true),
    const NavItem(labelKey: 'nav.movies', path: '/movies', icon: Icons.movie_outlined),
    const NavItem(labelKey: 'nav.tv', path: '/tv', icon: Icons.live_tv_outlined),
    if (caps.collections)
      const NavItem(
        labelKey: 'nav.collections',
        path: '/collections',
        icon: Icons.collections_bookmark_outlined,
      ),
    const NavItem(labelKey: 'nav.recent', path: '/recent', icon: Icons.history),
    // The top bar shows these two as icons on the right; the side bar has no
    // toolbar of its own, so it keeps them as entries.
    const NavItem(labelKey: 'nav.search', path: '/search', icon: Icons.search),
    const NavItem(labelKey: 'nav.settings', path: '/settings', icon: Icons.settings_outlined),
  ];
}
