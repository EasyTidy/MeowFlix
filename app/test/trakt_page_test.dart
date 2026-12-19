import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/trakt.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/trakt_page.dart';

class _FixedTraktStatus extends TraktStatusNotifier {
  _FixedTraktStatus(this.value);

  final TraktStatus value;

  @override
  TraktStatus? build() => value;
}

class _RecordingClient extends ApiClient {
  _RecordingClient({required this.status, required this.startURL})
      : super(baseUrl: 'http://test/', language: 'zh');

  final TraktStatus status;
  final String startURL;
  final List<(String, Object?)> posts = [];

  Map<String, dynamic> _statusJson(TraktStatus s) => {
        'configured': s.configured,
        'connected': s.connected,
        'client_id': s.clientId,
        'client_secret_set': s.clientSecretSet,
        'builtin_available': s.builtinAvailable,
        'using_builtin': s.usingBuiltin,
        'redirect_uri': s.redirectUri,
      };

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    throw StateError('network disabled in widget tests');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    if (path == 'api/trakt/auth/start') {
      return <String, dynamic>{
        'url': startURL,
        'redirect_uri': status.redirectUri.isNotEmpty
            ? status.redirectUri
            : defaultTraktRedirectUri,
      } as T;
    }
    if (path == 'api/trakt/settings') {
      final map = body is Map ? body : const <String, dynamic>{};
      final clientId = map['client_id'] as String? ?? '';
      final secret = map['client_secret'] as String? ?? '';
      final custom = clientId.isNotEmpty;
      return _statusJson(TraktStatus(
        configured: true,
        connected: status.connected,
        clientId: custom ? clientId : '',
        clientSecretSet: secret.isNotEmpty || status.clientSecretSet,
        builtinAvailable: status.builtinAvailable,
        usingBuiltin: status.builtinAvailable && !custom,
        redirectUri: status.redirectUri,
      )) as T;
    }
    if (path == 'api/trakt/disconnect') {
      return _statusJson(TraktStatus(
        configured: status.configured,
        builtinAvailable: status.builtinAvailable,
        usingBuiltin: status.usingBuiltin,
        redirectUri: status.redirectUri,
      )) as T;
    }
    return <String, dynamic>{} as T;
  }
}

Future<List<String>> _mockLauncher() async {
  const channel = MethodChannel('plugins.flutter.io/url_launcher');
  final launched = <String>[];
  TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
      .setMockMethodCallHandler(channel, (call) async {
    if (call.method == 'launch') {
      final args = call.arguments as Map<Object?, Object?>;
      launched.add(args['url'] as String? ?? '');
      return true;
    }
    return null;
  });
  addTearDown(
    () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null),
  );
  return launched;
}

Future<void> _pump(
  WidgetTester tester,
  TraktStatus status,
  ApiClient client,
) async {
  tester.view.physicalSize = const Size(1200, 1600);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        traktStatusProvider.overrideWith(() => _FixedTraktStatus(status)),
        apiClientProvider.overrideWithValue(client),
        i18nProvider.overrideWithValue(I18n('zh')),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: TraktSettingsPage()),
      ),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 100));
}

void main() {
  testWidgets('built-in connect opens the authorization URL', (tester) async {
    final launched = await _mockLauncher();
    const status = TraktStatus(
      configured: true,
      builtinAvailable: true,
      usingBuiltin: true,
      redirectUri: defaultTraktRedirectUri,
    );
    const authUrl =
        'https://auth.trakt.tv/oauth/authorize?response_type=code&client_id=test-client-id&code_challenge_method=S256';
    final client = _RecordingClient(status: status, startURL: authUrl);
    await _pump(tester, status, client);

    expect(find.text('正在使用 MeowFlix 内置应用，无需填写 Client ID'), findsOneWidget);
    expect(find.text(defaultTraktRedirectUri), findsOneWidget);

    await tester.tap(find.widgetWithText(LumenButton, '连接 Trakt'));
    await tester.pumpAndSettle();

    expect(
      client.posts.map((p) => p.$1).toList(),
      ['api/trakt/settings', 'api/trakt/auth/start'],
    );
    expect(client.posts.first.$2, {'client_id': '', 'client_secret': ''});
    expect(launched, [authUrl]);
    expect(find.text('等待浏览器授权…'), findsOneWidget);
  });

  testWidgets('custom client id can be saved', (tester) async {
    await _mockLauncher();
    const status = TraktStatus(
      configured: true,
      builtinAvailable: true,
      usingBuiltin: true,
      redirectUri: defaultTraktRedirectUri,
    );
    final client = _RecordingClient(
      status: status,
      startURL: 'https://auth.trakt.tv/oauth/authorize?x=1',
    );
    await _pump(tester, status, client);

    await tester.tap(find.byType(LumenSwitch));
    await tester.pump();
    expect(find.text('Client ID'), findsOneWidget);
    expect(find.text('Client Secret（可选，旧应用）'), findsOneWidget);

    await tester.enterText(find.byType(TextField).first, 'custom-id');
    await tester.pump();
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    expect(client.posts.length, 1);
    final (path, body) = client.posts.single;
    expect(path, 'api/trakt/settings');
    expect(body, {'client_id': 'custom-id', 'client_secret': ''});
  });

  testWidgets('custom mode requires a client id before saving or connecting', (
    tester,
  ) async {
    await _mockLauncher();
    const status = TraktStatus(
      configured: true,
      builtinAvailable: true,
      usingBuiltin: true,
      redirectUri: defaultTraktRedirectUri,
    );
    final client = _RecordingClient(
      status: status,
      startURL: 'https://auth.trakt.tv/oauth/authorize?x=1',
    );
    await _pump(tester, status, client);

    await tester.tap(find.byType(LumenSwitch));
    await tester.pump();
    await tester.tap(find.widgetWithText(LumenButton, '保存'));
    await tester.pump();
    expect(client.posts, isEmpty);
    expect(find.text('请输入自定义 Client ID'), findsOneWidget);

    await tester.tap(find.widgetWithText(LumenButton, '连接 Trakt'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(client.posts, isEmpty);
    expect(find.text('请输入自定义 Client ID'), findsOneWidget);

    await tester.enterText(find.byType(TextField).first, 'custom-id');
    await tester.pump();
    expect(find.text('请输入自定义 Client ID'), findsNothing);
  });

  testWidgets('a connected account offers disconnect', (tester) async {
    const status = TraktStatus(
      configured: true,
      connected: true,
      builtinAvailable: true,
      usingBuiltin: true,
      redirectUri: defaultTraktRedirectUri,
    );
    final client = _RecordingClient(status: status, startURL: '');
    await _pump(tester, status, client);

    expect(find.text('已连接'), findsOneWidget);
    expect(find.text('断开连接'), findsOneWidget);
  });
}
