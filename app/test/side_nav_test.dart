import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/models/status.dart';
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

class _FixedStatus extends StatusNotifier {
  _FixedStatus(this.value);

  final DaemonStatus? value;

  @override
  DaemonStatus? build() => value;
}

DaemonStatus _status({
  List<NavEntry> navItems = const [],
  List<String> navGenres = const [],
  bool navSearch = true,
}) =>
    DaemonStatus(
      apiLevel: 1,
      version: 'dev',
      state: 'running',
      language: 'zh',
      theme: 'dark',
      nav: 'side',
      navItems: navItems,
      navGenres: navGenres,
      navSearch: navSearch,
      // The source segment and the server list only appear with the media
      // server enabled; the rail's tests run without a session.
      raw: const {
        'emby': {'enabled': false},
      },
    );

Future<void> _pump(
  WidgetTester tester,
  String location, {
  bool collapsed = false,
  DaemonStatus? status,
  bool genres = false,
}) async {
  tester.view.physicalSize = const Size(1200, 800);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final container = ProviderContainer(
    overrides: [
      i18nProvider.overrideWithValue(I18n('zh')),
      if (status != null) statusProvider.overrideWith(() => _FixedStatus(status)),
      sourceCapsProvider.overrideWithValue(SourceCapabilities(genres: genres)),
    ],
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
    final recent = tester.getTopLeft(find.text('最近添加')).dy;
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

  testWidgets('nav.items sets the rail order and hides switched-off entries', (
    tester,
  ) async {
    await _pump(
      tester,
      '/home',
      status: _status(
        navItems: const [
          NavEntry(path: '/tv', on: true),
          NavEntry(path: '/movies', on: true),
          NavEntry(path: '/recent', on: false),
          NavEntry(path: '/collections', on: true),
        ],
      ),
    );

    expect(find.text('最近添加'), findsNothing);
    final tv = tester.getTopLeft(find.text('剧集')).dy;
    final movies = tester.getTopLeft(find.text('电影')).dy;
    expect(tv, lessThan(movies));
  });

  testWidgets('search off returns the search entry and genres render', (
    tester,
  ) async {
    await _pump(
      tester,
      '/home',
      status: _status(navSearch: false, navGenres: const ['动作', '剧情']),
      genres: true,
    );

    expect(find.text('搜索标题、演员…'), findsNothing);
    expect(find.text('搜索'), findsOneWidget);
    expect(find.text('类型'), findsOneWidget);
    expect(find.text('动作'), findsOneWidget);
    expect(find.text('剧情'), findsOneWidget);
  });
}
