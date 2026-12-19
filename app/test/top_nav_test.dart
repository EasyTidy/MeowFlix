import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart' hide Page;
import 'dart:typed_data';

import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/emby_server.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/window/window_shell.dart';
import 'package:meowflix_ui/features/shell/nav_items.dart';
import 'package:meowflix_ui/features/shell/top_nav.dart';

/// No native window in tests: the bar must not need window_manager.
class _FakeShell implements WindowShell {
  @override
  bool get drawsOwnControls => false;

  @override
  EdgeInsets get titleBarInsets => EdgeInsets.zero;

  @override
  Widget dragArea({required Widget child}) => child;

  @override
  Future<void> minimize() async {}

  @override
  Future<void> toggleMaximize() async {}

  @override
  Future<void> close() async {}

  @override
  Stream<bool> get maximized => const Stream.empty();

  @override
  Future<void> show() async {}
}

const _items = [
  NavItem(labelKey: 'nav.home', path: '/home', icon: Icons.home_outlined, exact: true),
  NavItem(labelKey: 'nav.movies', path: '/movies', icon: Icons.movie_outlined),
  NavItem(labelKey: 'nav.tv', path: '/tv', icon: Icons.live_tv_outlined),
  NavItem(labelKey: 'nav.collections', path: '/collections', icon: Icons.collections_bookmark_outlined),
  NavItem(labelKey: 'nav.recent', path: '/recent', icon: Icons.history),
  NavItem(labelKey: 'nav.search', path: '/search', icon: Icons.search),
  NavItem(labelKey: 'nav.settings', path: '/settings', icon: Icons.settings_outlined),
];

const _servers = EmbyServers(
  servers: [
    EmbyServer(id: 1, name: '客厅', address: 'http://a'),
    EmbyServer(id: 2, name: '书房', address: 'http://b'),
  ],
  activeId: 1,
  currentId: 1,
);

class _FixedStatus extends StatusNotifier {
  _FixedStatus(this.value);

  final DaemonStatus value;

  @override
  DaemonStatus? build() => value;
}

class _NullCache extends app.ImageCache {
  _NullCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

Future<ProviderContainer> _pump(
  WidgetTester tester, {
  SourceMode mode = SourceMode.local,
  EmbyServers servers = _servers,
  MediaSource? mediaSource,
  DaemonStatus? status,
}) async {
  tester.view.physicalSize = const Size(1200, 800);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final container = ProviderContainer(
    overrides: [
      windowShellProvider.overrideWithValue(_FakeShell()),
      i18nProvider.overrideWithValue(I18n('zh')),
      embyServersProvider.overrideWith((ref) async => servers),
      mediaSourceProvider.overrideWithValue(
        mediaSource ?? const EmptyMediaSource(),
      ),
      app.imageCacheProvider.overrideWithValue(_NullCache()),
      if (status != null)
        statusProvider.overrideWith(() => _FixedStatus(status)),
    ],
  );
  addTearDown(container.dispose);
  container.read(sourceModeProvider.notifier).state = mode;

  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(
          body: TopNav(items: _items, location: '/home'),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return container;
}

void main() {
  testWidgets('brand sits left, navigation is centred on the window, tools right',
      (tester) async {
    await _pump(tester);

    // Brand flush left.
    expect(find.text('MeowFlix'), findsOneWidget);
    expect(tester.getTopLeft(find.text('MeowFlix')).dx, lessThan(80));

    // The centre group's middle is the window's middle (1200 / 2), not the
    // middle of the space the brand and the tools leave behind.
    final centre = tester.getCenter(find.byKey(const ValueKey('top-nav-center')));
    expect(centre.dx, closeTo(600, 1));

    // Tools hug the right edge.
    final settings = tester.getRect(find.byIcon(Icons.settings_outlined));
    expect(settings.right, greaterThan(1200 * 0.85));
  });

  testWidgets('search and settings are icons rather than navigation entries',
      (tester) async {
    await _pump(tester);

    expect(find.byIcon(Icons.search), findsOneWidget);
    expect(find.byIcon(Icons.settings_outlined), findsOneWidget);
    // The nav row itself no longer spells them out.
    expect(find.text('搜索'), findsNothing);
    expect(find.text('设置'), findsNothing);
  });

  testWidgets('the library button lists the local index and every server',
      (tester) async {
    final container = await _pump(tester);

    await tester.tap(find.byIcon(Icons.video_library_outlined));
    await tester.pumpAndSettle();

    expect(find.text('本地媒体库'), findsOneWidget);
    expect(find.text('客厅'), findsOneWidget);
    expect(find.text('书房'), findsOneWidget);

    // The card hangs from the button towards the inside of the window: it must
    // not run off the right edge.
    final card = tester.getRect(find.text('书房'));
    expect(card.right, lessThan(1200));
    expect(card.top, greaterThan(TopNav.height));

    await tester.tap(find.text('本地媒体库'));
    await tester.pumpAndSettle();

    expect(container.read(sourceModeProvider), SourceMode.local);
    expect(find.text('客厅'), findsNothing);
  });

  testWidgets('the source menu names the config server', (tester) async {
    await _pump(
      tester,
      servers: const EmbyServers(
        servers: [],
        configAddress: 'http://192.168.1.2:8096',
        configName: '客厅服务器',
        configType: 'emby',
      ),
    );
    await tester.tap(find.byIcon(Icons.video_library_outlined));
    await tester.pumpAndSettle();

    expect(find.text('客厅服务器'), findsOneWidget);
    expect(find.text('http://192.168.1.2:8096'), findsNothing);
  });

  testWidgets('the source icon falls back to the server type badge',
      (tester) async {
    await _pump(
      tester,
      mode: SourceMode.lib,
      mediaSource: const EmptyMediaSource(),
    );
    await tester.pumpAndSettle();

    expect(find.text('E'), findsOneWidget);
  });

  testWidgets('picking a server pins the media server as the source',
      (tester) async {
    final container = await _pump(tester);

    await tester.tap(find.byIcon(Icons.video_library_outlined));
    await tester.pumpAndSettle();
    // Already the current server: no switch request, only the pinned mode.
    await tester.tap(find.text('客厅'));
    await tester.pumpAndSettle();

    expect(container.read(sourceModeProvider), SourceMode.lib);
  });

  testWidgets('nav.items switches hide entries and set their order in the top '
      'bar', (tester) async {
    await _pump(
      tester,
      status: const DaemonStatus(
        apiLevel: 1,
        version: 'dev',
        state: 'running',
        language: 'zh',
        theme: 'dark',
        nav: 'top',
        navItems: [
          NavEntry(path: '/tv', on: true),
          NavEntry(path: '/movies', on: false),
          NavEntry(path: '/collections', on: true),
          NavEntry(path: '/recent', on: true),
        ],
      ),
    );

    expect(find.text('电影'), findsNothing);
    expect(find.text('首页'), findsOneWidget);
    expect(find.text('剧集'), findsOneWidget);
    expect(find.text('合集'), findsOneWidget);
    expect(find.text('最近添加'), findsOneWidget);
    final home = tester.getCenter(find.text('首页')).dx;
    final tv = tester.getCenter(find.text('剧集')).dx;
    final collections = tester.getCenter(find.text('合集')).dx;
    final recent = tester.getCenter(find.text('最近添加')).dx;
    expect(home, lessThan(tv));
    expect(tv, lessThan(collections));
    expect(collections, lessThan(recent));
  });

  testWidgets('nav.search is a side-rail switch and leaves the top bar alone',
      (tester) async {
    await _pump(
      tester,
      status: const DaemonStatus(
        apiLevel: 1,
        version: 'dev',
        state: 'running',
        language: 'zh',
        theme: 'dark',
        nav: 'top',
        navSearch: false,
      ),
    );

    // The search tool icon stays; it is not turned into a row entry.
    expect(find.byIcon(Icons.search), findsOneWidget);
    expect(find.text('搜索'), findsNothing);
  });

  test('shelf lists reached from home count as inner pages', () {
    // Every "全部" link on the home page opens one of these; without the back
    // arrow the only way out was the home entry in the navigation.
    for (final location in [
      '/continue',
      '/recent',
      '/all',
      '/all?favorite=1',
      '/collections',
      '/genre/%E5%8A%A8%E4%BD%9C',
      '/item/12',
      '/collection/3',
      '/search?q=abc',
    ]) {
      expect(isInnerPage(location), isTrue, reason: location);
    }
    // Top-level sections keep their plain header.
    for (final location in ['/home', '/movies', '/tv', '/settings']) {
      expect(isInnerPage(location), isFalse, reason: location);
    }
  });
}
