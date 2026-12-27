import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/emby_server.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/server_page.dart';

const _config = ConfigDocument(
  config: {
    'server': {'enabled': true},
    'ui': {
      'enabled': true,
      'listen': '127.0.0.1:18096',
      'theme': 'auto',
      'language': 'auto',
      'nav': 'top',
      'shell': 'auto',
    },
  },
  exists: true,
  revision: 'r1',
);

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

class _FakeClient extends ApiClient {
  _FakeClient() : super(baseUrl: 'http://test/', language: 'zh');

  List<Map<String, dynamic>> discovered = const [];
  final List<Map<String, dynamic>> tests = [];
  final List<Map<String, dynamic>> saved = [];
  final List<int> activated = [];
  int nextId = 2;

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    if (path == 'api/emby/servers/discover') {
      return {'servers': discovered} as T;
    }
    throw UnimplementedError('GET $path');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    final map = body is Map
        ? Map<String, dynamic>.from(body)
        : <String, dynamic>{};
    if (path == 'api/emby/servers/test') {
      tests.add(map);
      return {
        'ok': true,
        'name': 'Living Room',
        'type': map['type'] ?? 'emby',
        'username': (map['username'] as String? ?? '').isEmpty
            ? 'guest'
            : map['username'],
      } as T;
    }
    if (path == 'api/emby/servers') {
      saved.add(map);
      return {'id': nextId++} as T;
    }
    if (path == 'api/emby/servers/activate') {
      activated.add((body as Map)['id'] as int);
      return <String, dynamic>{'active_id': activated.last} as T;
    }
    throw UnimplementedError('POST $path');
  }
}

Widget _app(
  _FakeClient client, {
  EmbyServers servers = const EmbyServers(),
  bool hasSaved = false,
}) {
  return ProviderScope(
    overrides: [
      apiClientProvider.overrideWithValue(client),
      configProvider.overrideWith((ref) async => _config),
      i18nProvider.overrideWithValue(I18n('zh')),
      statusProvider.overrideWith(_ConnectedStatus.new),
      sourceModeProvider.overrideWith(_FixedSourceMode.new),
      embyServersProvider.overrideWith((ref) async => servers),
      if (!hasSaved)
        mediaSourceProvider.overrideWithValue(const EmptyMediaSource()),
    ],
    child: MaterialApp(
      theme: meowTheme(MeowTheme.darkWarm),
      home: const Scaffold(body: ServerSettingsPage()),
    ),
  );
}

void main() {
  Future<void> pump(WidgetTester tester, Widget app) async {
    tester.view.physicalSize = const Size(1200, 1500);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(app);
    await tester.pumpAndSettle();
  }

  testWidgets('no raw YAML server form; config server shows as a row', (
    tester,
  ) async {
    final client = _FakeClient();
    await pump(
      tester,
      _app(
        client,
        servers: const EmbyServers(
          configAddress: 'http://192.168.31.10:8096',
          configName: 'Sugar-NAS',
          configType: 'emby',
          configUsername: 'Rick',
          configPasswordSet: true,
        ),
      ),
    );

    expect(find.text('媒体服务器'), findsWidgets);
    expect(find.text('自动发现服务器'), findsOneWidget);
    expect(find.text('手动添加'), findsOneWidget);
    expect(find.text('Sugar-NAS'), findsOneWidget);
    expect(find.textContaining('来自配置文件'), findsOneWidget);
    expect(find.text('投屏插件'), findsOneWidget);
    expect(find.text('启用投屏插件'), findsOneWidget);
    // The old config-file editor is gone.
    expect(find.text('配置文件服务器'), findsNothing);
    expect(find.text('API Key'), findsNothing);
  });

  testWidgets('discovered password-free server connects without a dialog', (
    tester,
  ) async {
    final client = _FakeClient()
      ..discovered = [
        {
          'name': 'Living Room',
          'type': 'jellyfin',
          'address': 'http://192.168.1.20:8096',
          'version': '10.9.0',
          'users': [
            {'name': 'guest', 'has_password': false},
          ],
          'no_auth_user': 'guest',
          'needs_auth': false,
        },
      ];
    await pump(tester, _app(client));

    await tester.tap(find.text('自动发现服务器'));
    await tester.pumpAndSettle();
    expect(find.text('Living Room'), findsOneWidget);
    expect(find.textContaining('无需密码，可直接连接'), findsOneWidget);

    await tester.tap(find.widgetWithText(LumenButton, '连接'));
    await tester.pumpAndSettle();

    expect(find.byType(AlertDialog), findsNothing);
    expect(client.tests, hasLength(1));
    expect(client.tests.first['username'], 'guest');
    expect(client.tests.first['password'], '');
    expect(client.saved, hasLength(1));
    expect(client.saved.first['username'], 'guest');
    expect(client.saved.first['name'], 'Living Room');
    // First server becomes the default on the daemon side already.
    expect(client.activated, isEmpty);
    expect(find.text('已连接：Living Room'), findsOneWidget);
  });

  testWidgets(
    'discovered server with password asks for username and password',
    (tester) async {
      final client = _FakeClient()
        ..discovered = [
          {
            'name': 'NAS',
            'type': 'emby',
            'address': 'http://192.168.1.10:8096',
            'users': [
              {'name': 'Rick', 'has_password': true},
            ],
            'needs_auth': true,
          },
        ];
      await pump(tester, _app(client));

      await tester.tap(find.text('自动发现服务器'));
      await tester.pumpAndSettle();
      expect(find.textContaining('需要用户名和密码'), findsOneWidget);

      await tester.tap(find.widgetWithText(LumenButton, '连接'));
      await tester.pumpAndSettle();
      final dialog = find.byType(AlertDialog);
      expect(dialog, findsOneWidget);
      expect(
        find.descendant(of: dialog, matching: find.text('连接服务器')),
        findsOneWidget,
      );
      // Address/type are summarized, not editable fields.
      expect(
        find.descendant(
          of: dialog,
          matching: find.text('http://192.168.1.10:8096 · 需要用户名和密码'),
        ),
        findsOneWidget,
      );
      expect(find.text('Rick'), findsOneWidget);

      await tester.tap(find.text('Rick'));
      await tester.pump();
      final fields = find.descendant(
        of: dialog,
        matching: find.byType(TextField),
      );
      // Username and password only (advanced options are collapsed).
      expect(fields, findsNWidgets(2));
      await tester.enterText(fields.last, 'secret');
      await tester.tap(
        find.descendant(
          of: dialog,
          matching: find.widgetWithText(LumenButton, '连接'),
        ),
      );
      await tester.pumpAndSettle();

      expect(client.tests, hasLength(1));
      expect(client.tests.first['username'], 'Rick');
      expect(client.tests.first['password'], 'secret');
      expect(client.saved, hasLength(1));
      expect(client.saved.first['address'], 'http://192.168.1.10:8096');
      expect(client.saved.first['type'], 'emby');
      expect(find.byType(AlertDialog), findsNothing);
    },
  );
}
