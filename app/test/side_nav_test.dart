import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/shell/nav_items.dart';
import 'package:meowflix_ui/features/shell/side_nav.dart';

const _items = [
  NavItem(
    labelKey: 'nav.home',
    path: '/home',
    icon: Icons.home_outlined,
    exact: true,
  ),
  NavItem(labelKey: 'nav.movies', path: '/movies', icon: Icons.movie_outlined),
  NavItem(labelKey: 'nav.tv', path: '/tv', icon: Icons.live_tv_outlined),
  NavItem(
    labelKey: 'nav.collections',
    path: '/collections',
    icon: Icons.collections_bookmark_outlined,
  ),
  NavItem(labelKey: 'nav.recent', path: '/recent', icon: Icons.history),
  NavItem(labelKey: 'nav.search', path: '/search', icon: Icons.search),
  NavItem(
    labelKey: 'nav.settings',
    path: '/settings',
    icon: Icons.settings_outlined,
  ),
];

Future<void> _pump(
  WidgetTester tester,
  String location, {
  bool collapsed = false,
}) async {
  tester.view.physicalSize = const Size(1200, 800);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final container = ProviderContainer(
    overrides: [i18nProvider.overrideWithValue(I18n('zh'))],
  );
  addTearDown(container.dispose);
  if (collapsed) container.read(sideNavCollapsedProvider.notifier).toggle();

  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: Scaffold(
          body: SizedBox(
            height: 800,
            child: SideNav(items: _items, location: location),
          ),
        ),
      ),
    ),
  );
}

void main() {
  testWidgets('rail has a search field, library header and bottom settings', (
    tester,
  ) async {
    await _pump(tester, '/recent');

    expect(find.text('媒体库'), findsOneWidget);
    expect(find.text('搜索标题、演员…'), findsOneWidget);
    // Search is the field at the top, not a regular entry.
    expect(find.text('搜索'), findsNothing);
    expect(find.text('设置'), findsOneWidget);

    final home = tester.getTopLeft(find.text('首页')).dy;
    final recent = tester.getTopLeft(find.text('最近观看')).dy;
    final movies = tester.getTopLeft(find.text('电影')).dy;
    final collections = tester.getTopLeft(find.text('合集')).dy;
    final settings = tester.getTopLeft(find.text('设置')).dy;
    expect(home, lessThan(recent));
    expect(recent, lessThan(movies));
    expect(movies, lessThan(collections));
    expect(settings, greaterThan(collections));

    // The section label lines up with the icons, not the entry fill.
    final header = tester.getTopLeft(find.text('媒体库')).dx;
    final icon = tester.getTopLeft(find.byIcon(Icons.home_outlined)).dx;
    expect(header, closeTo(icon, 0.5));
  });

  testWidgets('the active entry carries the accent bar, the others do not', (
    tester,
  ) async {
    await _pump(tester, '/recent');

    expect(
      find.descendant(
        of: find.byKey(const ValueKey('side-nav-/recent')),
        matching: find.byKey(const Key('side-nav-active-bar')),
      ),
      findsOneWidget,
    );
    expect(
      find.descendant(
        of: find.byKey(const ValueKey('side-nav-/movies')),
        matching: find.byKey(const Key('side-nav-active-bar')),
      ),
      findsNothing,
    );

    // The fill spans the full row, so there is no gap above or below it.
    final fill = tester.getSize(
      find.descendant(
        of: find.byKey(const ValueKey('side-nav-/recent')),
        matching: find.byKey(const ValueKey('side-nav-fill')),
      ),
    );
    expect(fill.height, 42);
  });

  testWidgets(
    'collapsed rail keeps icons only and the search icon expands it',
    (tester) async {
      await _pump(tester, '/home', collapsed: true);

      expect(find.text('媒体库'), findsNothing);
      expect(find.text('首页'), findsNothing);
      expect(find.text('设置'), findsNothing);
      expect(find.byIcon(Icons.home_outlined), findsOneWidget);
      expect(find.byTooltip('首页'), findsOneWidget);
      expect(tester.getSize(find.byKey(const Key('side-nav-rail'))).width, 72);

      // The search icon is the way back out of the collapsed state.
      await tester.tap(find.byKey(const Key('side-nav-search-icon')));
      await tester.pumpAndSettle();

      expect(find.text('搜索标题、演员…'), findsOneWidget);
      expect(find.text('媒体库'), findsOneWidget);
      expect(tester.getSize(find.byKey(const Key('side-nav-rail'))).width, 224);
    },
  );
}
