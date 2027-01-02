import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/emby_server.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/general_page.dart';
import 'package:meowflix_ui/features/settings/library_page.dart';
import 'package:meowflix_ui/features/settings/nav_page.dart';
import 'package:meowflix_ui/features/settings/settings_page.dart';
import 'package:meowflix_ui/features/settings/settings_widgets.dart';

const _config = ConfigDocument(
  config: {
    'ui': {
      'enabled': true,
      'listen': '127.0.0.1:18096',
      'theme': 'auto',
      'language': 'auto',
      'nav': 'top',
      'shell': 'auto',
    },
    'log': {
      'level': 'info',
      'file': './meowflix.log',
      'mask_sensitive': true,
    },
    'tray': {'enabled': false, 'icon': 'classic'},
  },
  exists: true,
  revision: 'r1',
);

Widget _scope(Widget child) {
  return ProviderScope(
    overrides: [
      configProvider.overrideWith((ref) async => _config),
      i18nProvider.overrideWithValue(I18n('zh')),
    ],
    child: child,
  );
}

/// The same `/settings` + `/settings/:tab` shape as the app router, without
/// the shell around it.
GoRouter _router() {
  return GoRouter(
    initialLocation: '/settings',
    routes: [
      GoRoute(
        path: '/onboarding',
        builder: (_, _) => const SizedBox.shrink(),
      ),
      GoRoute(
        path: '/settings',
        builder: (_, _) => const Scaffold(body: SettingsPage()),
        routes: [
          GoRoute(
            path: ':tab',
            builder: (_, state) => Scaffold(
              body: SettingsPage(tab: state.pathParameters['tab']),
            ),
          ),
        ],
      ),
    ],
  );
}

Future<GoRouter> _pumpSettings(WidgetTester tester) async {
  tester.view.physicalSize = const Size(1200, 1400);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  final router = _router();
  addTearDown(router.dispose);
  await tester.pumpWidget(
    _scope(
      MaterialApp.router(
        theme: meowTheme(MeowTheme.darkWarm),
        routerConfig: router,
      ),
    ),
  );
  await tester.pumpAndSettle();
  return router;
}

String _location(GoRouter router) =>
    router.routerDelegate.currentConfiguration.uri.path;

/// A daemon that has authenticated with the media server.
class _ConnectedStatus extends StatusNotifier {
  @override
  DaemonStatus? build() => const DaemonStatus(
        apiLevel: 1,
        version: 'dev',
        state: 'running',
        language: 'zh',
        theme: 'dark',
        nav: 'top',
        connected: true,
      );
}

class _FixedSourceMode extends SourceModeNotifier {
  @override
  SourceMode build() => SourceMode.lib;
}

class _OfflineStatus extends StatusNotifier {
  @override
  DaemonStatus? build() => null;
}

void main() {
  testWidgets('the settings home lists every category as a card, not a form',
      (tester) async {
    await _pumpSettings(tester);

    for (final title in ['常规', '播放', '媒体服务器', '刮削', 'Trakt', '媒体库', '更新', '关于']) {
      expect(find.text(title), findsOneWidget, reason: title);
    }
    expect(find.text('界面、语言、日志与系统托盘'), findsOneWidget);
    // The home no longer opens the first category inline.
    expect(find.text('界面与语言'), findsNothing);
  });

  testWidgets('tapping the quick casting card description opens onboarding',
      (tester) async {
    final router = await _pumpSettings(tester);

    expect(find.text('快速投放'), findsOneWidget);
    await tester.tap(find.text('连接 Emby 或 Jellyfin，选择投放播放器'));
    await tester.pumpAndSettle();

    expect(_location(router), '/onboarding');
  });

  testWidgets('a category card opens its page and back returns to the cards',
      (tester) async {
    final router = await _pumpSettings(tester);

    await tester.tap(find.text('常规'));
    await tester.pumpAndSettle();

    expect(_location(router), '/settings/general');
    expect(find.text('界面与语言'), findsOneWidget);

    await tester.tap(find.byTooltip('返回'));
    await tester.pumpAndSettle();

    expect(_location(router), '/settings');
    expect(find.text('界面与语言'), findsNothing);
    expect(find.text('界面、语言、日志与系统托盘'), findsOneWidget);
  });

  testWidgets('renders the general form and tracks a dirty edit',
      (tester) async {
    await tester.pumpWidget(
      _scope(
        MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: GeneralSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('界面与语言'), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    await tester.tap(find.byType(LumenSwitch).first);
    await tester.pump();

    expect(find.text('有未保存的修改'), findsOneWidget);
    final save = tester.widget<LumenButton>(
      find.widgetWithText(LumenButton, '保存'),
    );
    expect(save.onPressed, isNotNull);
  });

  group('SettingsField', () {
    const control = Key('control');

    Future<void> pumpRow(WidgetTester tester, double width) {
      return tester.pumpWidget(
        MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: Scaffold(
            body: Align(
              alignment: Alignment.topLeft,
              child: SizedBox(
                width: width,
                child: const SettingsField(
                  label: '主题',
                  child: SizedBox(key: control, height: 38),
                ),
              ),
            ),
          ),
        ),
      );
    }

    testWidgets('puts the control to the right of the label when wide',
        (tester) async {
      await pumpRow(tester, 800);

      final label = tester.getRect(find.text('主题'));
      final box = tester.getRect(find.byKey(control));
      expect(box.left, greaterThan(label.right));
      expect(box.right, 800);
      expect(box.center.dy, closeTo(label.center.dy, 1));
    });

    testWidgets('stacks the control under the label when narrow',
        (tester) async {
      await pumpRow(tester, 360);

      final label = tester.getRect(find.text('主题'));
      final box = tester.getRect(find.byKey(control));
      expect(box.top, greaterThanOrEqualTo(label.bottom));
    });
  });

  testWidgets('the source card reports a config-file server as connected',
      (tester) async {
    tester.view.physicalSize = const Size(1200, 1400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final router = _router();
    addTearDown(router.dispose);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          configProvider.overrideWith((ref) async => _config),
          i18nProvider.overrideWithValue(I18n('zh')),
          statusProvider.overrideWith(_ConnectedStatus.new),
          sourceModeProvider.overrideWith(_FixedSourceMode.new),
          // A server typed into the settings form lives in the config file, not
          // in the saved-server table this endpoint lists.
          embyServersProvider.overrideWith(
            (ref) async =>
                const EmbyServers(configAddress: 'https://emby.example.com'),
          ),
        ],
        child: MaterialApp.router(
          theme: meowTheme(MeowTheme.darkWarm),
          routerConfig: router,
        ),
      ),
    );
    await tester.pumpAndSettle();
    router.go('/settings/emby');
    await tester.pumpAndSettle();

    expect(
      find.text('配置文件：https://emby.example.com · 已连接'),
      findsOneWidget,
    );
    expect(find.textContaining('· 未连接'), findsNothing);
  });

  testWidgets('nav entries and home shelves reorder by grip, not by arrows',
      (tester) async {
    tester.view.physicalSize = const Size(1100, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final container = ProviderContainer(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        configProvider.overrideWith((ref) async => _config),
        statusProvider.overrideWith(_OfflineStatus.new),
        localGenreCountsProvider.overrideWith((ref) async => const []),
        localShelvesProvider.overrideWith((ref) async => const {}),
        localGenresProvider.overrideWith((ref) async => const []),
      ],
    );
    addTearDown(container.dispose);

    Future<void> pump(Widget page) async {
      await tester.pumpWidget(
        UncontrolledProviderScope(
          container: container,
          child: MaterialApp(
            theme: meowTheme(MeowTheme.darkWarm),
            home: Scaffold(body: page),
          ),
        ),
      );
      await tester.pumpAndSettle();
    }

    await pump(const NavSettingsPage());
    expect(find.byIcon(Icons.keyboard_arrow_up), findsNothing);
    // Five entries reorder (including playlists); home and search stay pinned.
    expect(find.byIcon(Icons.drag_indicator), findsNWidgets(5));

    await pump(const LibrarySettingsPage());
    expect(find.byIcon(Icons.keyboard_arrow_up), findsNothing);
    // Continue, recent, favorites, collections and top rated.
    expect(find.byIcon(Icons.drag_indicator), findsNWidgets(5));
  });

  testWidgets('the genre picker flips above the trigger near the window bottom',
      (tester) async {
    // A short window reproduces the reported case: the picker is the last
    // field on the page, so a fixed downward panel has no room and is clipped.
    tester.view.physicalSize = const Size(1100, 620);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final container = ProviderContainer(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        configProvider.overrideWith((ref) async => _config),
        statusProvider.overrideWith(_OfflineStatus.new),
        localGenreCountsProvider.overrideWith((ref) async => [
          for (var i = 0; i < 20; i++) (name: '类型$i', count: 100 - i),
        ]),
      ],
    );
    addTearDown(container.dispose);

    await tester.pumpWidget(
      UncontrolledProviderScope(
        container: container,
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: NavSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // The picker is the last field on the page. At this height the ListView
    // has not built it yet, so scroll to the end before looking for it.
    final trigger = find.text('选择类型');
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -10000));
    await tester.pumpAndSettle();
    expect(trigger, findsOneWidget);
    final triggerRect = tester.getRect(trigger);

    await tester.tap(trigger);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));

    final field = find.byWidgetPredicate(
      (w) => w is TextField && w.decoration?.hintText == '筛选类型',
    );
    expect(field, findsOneWidget);
    // The filter field must sit above the trigger so the list stays on screen.
    expect(tester.getRect(field).bottom, lessThan(triggerRect.top));
  });
}
