import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/agent_page.dart';
import 'package:meowflix_ui/features/settings/settings_widgets.dart';

/// Records every request the page makes and answers the revoke endpoint.
class _FakeClient extends ApiClient {
  _FakeClient() : super(baseUrl: 'http://test/', language: 'zh');

  final List<(String, Object?)> puts = [];
  final List<(String, Object?)> posts = [];

  /// When set, the next POST to that path throws this error.
  final Map<String, Object> postFailures = {};

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    throw StateError('unexpected GET $path');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    final failure = postFailures[path];
    if (failure != null) throw failure;
    if (path == 'api/agent/stream-revoke') {
      return <String, dynamic>{'ok': true} as T;
    }
    throw StateError('unexpected POST $path');
  }

  @override
  Future<T> put<T>(String path, {Object? body}) async {
    puts.add((path, body));
    return <String, dynamic>{'status': 'ok'} as T;
  }
}

class _RunningStatus extends StatusNotifier {
  @override
  DaemonStatus? build() => const DaemonStatus(
    apiLevel: 1,
    version: 'dev',
    state: 'running',
    language: 'zh',
    theme: 'dark',
    nav: 'top',
    raw: {},
  );
}

/// A full agent section shaped like the daemon's config document, minus the
/// stream group (older config files do not carry it yet).
Map<String, dynamic> _agent({Map<String, dynamic>? stream}) => {
  'skills': {'enabled': false},
  'playback': {'enabled': false},
  'include_adult': false,
  'lan': {
    'enabled': false,
    'listen': '0.0.0.0:18097',
    'token': 'MF_abcDEF123',
    'tls_cert': '',
    'tls_key': '',
    'allow_playback': false,
    'allow_stream': false,
    'allowed_origins': ['https://example.com'],
  },
  'stream': ?stream,
};

Future<_FakeClient> _pump(
  WidgetTester tester, {
  Map<String, dynamic>? agent,
}) async {
  tester.view.physicalSize = const Size(1400, 4400);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final client = _FakeClient();
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        apiClientProvider.overrideWithValue(client),
        i18nProvider.overrideWithValue(I18n('zh')),
        configProvider.overrideWith(
          (ref) async => ConfigDocument(
            config: {'agent': agent ?? _agent()},
            exists: true,
            revision: 'r1',
          ),
        ),
        statusProvider.overrideWith(_RunningStatus.new),
        lanAddressProbeProvider.overrideWithValue(() async => ''),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: AgentSettingsPage()),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return client;
}

Finder _inKey(String key, Type type) =>
    find.descendant(of: find.byKey(Key(key)), matching: find.byType(type));

SettingsToggle _toggle(WidgetTester tester, String key) =>
    tester.widget<SettingsToggle>(find.byKey(Key(key)));

String _fieldText(WidgetTester tester, String key) =>
    tester.widget<EditableText>(_inKey(key, EditableText)).controller.text;

Future<void> _tapSwitch(WidgetTester tester, String key) async {
  final finder = _inKey(key, LumenSwitch);
  await tester.scrollUntilVisible(
    finder,
    120,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

Future<void> _enter(WidgetTester tester, String key, String value) async {
  final finder = find.byKey(Key(key));
  await tester.scrollUntilVisible(
    finder,
    120,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.enterText(finder, value);
  await tester.pump();
}

Future<void> _tapSave(WidgetTester tester) async {
  final save = find.widgetWithText(LumenButton, '保存');
  await tester.scrollUntilVisible(
    save,
    200,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.tap(save);
  await tester.pumpAndSettle();
}

Map<String, dynamic> _lastAgent(_FakeClient client) {
  final (path, body) = client.puts.last;
  expect(path, 'api/config');
  final map = body! as Map<String, dynamic>;
  expect(map['revision'], 'r1');
  return map['agent'] as Map<String, dynamic>;
}

const _ttlInvalid = '请输入 1–120 之间的整数';
const _urlInvalid = '请输入以 http:// 或 https:// 开头的地址';
const _localOnly = '此链接只能在本机打开；要给电视/手机等设备播放，请填写对外地址';

void main() {
  testWidgets(
    'stream settings default to off, 15 minutes, no base URL, no IP bind',
    (tester) async {
      await _pump(
        tester,
        agent: {
          'skills': {'enabled': false},
          'playback': {'enabled': false},
          'lan': {'enabled': false, 'listen': '0.0.0.0:18097', 'token': 'MF_x'},
        },
      );

      expect(_toggle(tester, 'agent-stream-enabled').value, isFalse);
      expect(_toggle(tester, 'agent-stream-bind-ip').value, isFalse);
      expect(_toggle(tester, 'agent-allow-stream').value, isFalse);
      expect(_fieldText(tester, 'agent-stream-ttl'), '15');
      expect(_fieldText(tester, 'agent-stream-public-url'), '');
      expect(find.text(_localOnly), findsNothing);
    },
  );

  testWidgets('allow_stream hint reflects independence from allow_playback', (
    tester,
  ) async {
    await _pump(tester, agent: _agent());

    expect(find.textContaining('需同时开启「启用串流链接」与「启用局域网监听」'), findsOneWidget);
    expect(find.textContaining('与「允许局域网播放」相互独立'), findsOneWidget);
    expect(find.textContaining('需同时启用「播放串流链接」'), findsNothing);

    final en = I18n('en').t('settings.agentAllowStreamHint');
    expect(en, contains('"Enable stream links"'));
    expect(en, contains('"Enable LAN listener"'));
    expect(en, contains('independent of "Allow LAN playback"'));
    expect(en, contains('stream_disabled'));
  });

  testWidgets(
    'saved body carries every agent.stream field and keeps the LAN group',
    (tester) async {
      // A config whose stream group is still partial: saving must fill in the
      // defaults instead of sending ttl_minutes: 0 and tripping validation.
      final client = await _pump(
        tester,
        agent: _agent(stream: {'enabled': false}),
      );

      await _tapSwitch(tester, 'agent-stream-enabled');
      await _enter(tester, 'agent-stream-ttl', '30');
      await _enter(
        tester,
        'agent-stream-public-url',
        'https://media.example.com',
      );
      await _tapSwitch(tester, 'agent-stream-bind-ip');
      await _tapSwitch(tester, 'agent-allow-stream');

      expect(_toggle(tester, 'agent-stream-enabled').value, isTrue);
      expect(_fieldText(tester, 'agent-stream-ttl'), '30');
      expect(
        _fieldText(tester, 'agent-stream-public-url'),
        'https://media.example.com',
      );
      expect(_toggle(tester, 'agent-stream-bind-ip').value, isTrue);
      expect(_toggle(tester, 'agent-allow-stream').value, isTrue);

      await _tapSave(tester);
      expect(client.puts, hasLength(1));
      final agent = _lastAgent(client);

      expect(agent['stream'], {
        'enabled': true,
        'public_base_url': 'https://media.example.com',
        'ttl_minutes': 30,
        'bind_client_ip': true,
      });
      final lan = agent['lan'] as Map<String, dynamic>;
      expect(lan['enabled'], isFalse);
      expect(lan['listen'], '0.0.0.0:18097');
      expect(lan['token'], 'MF_abcDEF123');
      expect(lan.containsKey('tls_cert'), isTrue);
      expect(lan.containsKey('tls_key'), isTrue);
      expect(lan['allow_playback'], isFalse);
      expect(lan['allow_stream'], isTrue);
      expect(lan['allowed_origins'], ['https://example.com']);
      expect(agent['skills'], {'enabled': false});
      expect(agent['playback'], {'enabled': false});
    },
  );

  testWidgets(
    'saving an unrelated change still sends complete stream defaults',
    (tester) async {
      final client = await _pump(tester);

      expect(_toggle(tester, 'agent-include-adult').value, isFalse);
      await _tapSwitch(tester, 'agent-include-adult');
      await _tapSave(tester);

      final agent = _lastAgent(client);
      expect(agent['include_adult'], isTrue);
      expect(agent['stream'], {
        'enabled': false,
        'public_base_url': '',
        'ttl_minutes': 15,
        'bind_client_ip': false,
      });
    },
  );

  testWidgets('TTL must be a whole number between 1 and 120', (tester) async {
    final client = await _pump(tester);

    await _enter(tester, 'agent-stream-ttl', '0');
    expect(find.text(_ttlInvalid), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    await _enter(tester, 'agent-stream-ttl', '121');
    expect(find.text(_ttlInvalid), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    await _enter(tester, 'agent-stream-ttl', '30');
    expect(find.text(_ttlInvalid), findsNothing);
    expect(find.text('有未保存的修改'), findsOneWidget);

    // Going invalid again blocks the save instead of writing 30 back.
    await _enter(tester, 'agent-stream-ttl', '121');
    expect(find.text(_ttlInvalid), findsOneWidget);
    await _tapSave(tester);
    expect(client.puts, isEmpty);
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();

    await _enter(tester, 'agent-stream-ttl', '30');
    await _tapSave(tester);
    expect(client.puts, hasLength(1));
    expect(
      (_lastAgent(client)['stream'] as Map<String, dynamic>)['ttl_minutes'],
      30,
    );
  });

  testWidgets('public base URL must be http(s) when set and blocks saving', (
    tester,
  ) async {
    final client = await _pump(tester);

    await _enter(tester, 'agent-stream-public-url', 'ftp://media.example.com');
    expect(find.text(_urlInvalid), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    await _enter(tester, 'agent-stream-public-url', 'media.example.com');
    expect(find.text(_urlInvalid), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    await _tapSwitch(tester, 'agent-stream-enabled');
    // The rebuild the toggle triggers must not discard the invalid edit or
    // clear its error.
    expect(_fieldText(tester, 'agent-stream-public-url'), 'media.example.com');
    expect(find.text(_urlInvalid), findsOneWidget);
    await _tapSave(tester);
    expect(client.puts, isEmpty);
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();

    await _enter(
      tester,
      'agent-stream-public-url',
      'http://192.168.1.10:18097',
    );
    expect(find.text(_urlInvalid), findsNothing);
    expect(find.text('有未保存的修改'), findsOneWidget);
    await _tapSave(tester);
    expect(client.puts, hasLength(1));
    expect(
      (_lastAgent(client)['stream'] as Map<String, dynamic>)['public_base_url'],
      'http://192.168.1.10:18097',
    );
  });

  testWidgets(
    'local_only notice shows while enabled with an empty public URL',
    (tester) async {
      await _pump(tester);

      // Off: no hint even though the URL is empty.
      expect(find.text(_localOnly), findsNothing);

      await _tapSwitch(tester, 'agent-stream-enabled');
      expect(find.text(_localOnly), findsOneWidget);

      await _enter(
        tester,
        'agent-stream-public-url',
        'https://media.example.com',
      );
      expect(find.text(_localOnly), findsNothing);

      await _enter(tester, 'agent-stream-public-url', '');
      expect(find.text(_localOnly), findsOneWidget);

      await _tapSwitch(tester, 'agent-stream-enabled');
      expect(find.text(_localOnly), findsNothing);
    },
  );

  testWidgets(
    'invalid edits survive sibling rebuilds and keep blocking the save',
    (tester) async {
      final client = await _pump(tester);

      await _enter(tester, 'agent-stream-ttl', '0');
      await _enter(
        tester,
        'agent-stream-public-url',
        'ftp://media.example.com',
      );
      expect(find.text(_ttlInvalid), findsOneWidget);
      expect(find.text(_urlInvalid), findsOneWidget);

      // Unrelated switches rebuild the page; the invalid text and its inline
      // errors stay, and the save is still refused.
      await _tapSwitch(tester, 'agent-stream-bind-ip');
      await _tapSwitch(tester, 'agent-allow-stream');
      await _tapSwitch(tester, 'agent-include-adult');
      expect(_fieldText(tester, 'agent-stream-ttl'), '0');
      expect(
        _fieldText(tester, 'agent-stream-public-url'),
        'ftp://media.example.com',
      );
      expect(find.text(_ttlInvalid), findsOneWidget);
      expect(find.text(_urlInvalid), findsOneWidget);
      expect(find.text('有未保存的修改'), findsOneWidget);

      await _tapSave(tester);
      expect(client.puts, isEmpty);
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();

      await _enter(tester, 'agent-stream-ttl', '20');
      await _enter(
        tester,
        'agent-stream-public-url',
        'https://media.example.com',
      );
      expect(find.text(_ttlInvalid), findsNothing);
      expect(find.text(_urlInvalid), findsNothing);
      await _tapSave(tester);
      expect(client.puts, hasLength(1));
      final stream = _lastAgent(client)['stream'] as Map<String, dynamic>;
      expect(stream['ttl_minutes'], 20);
      expect(stream['public_base_url'], 'https://media.example.com');
      expect(stream['bind_client_ip'], isTrue);
      expect(stream['enabled'], isFalse);
    },
  );

  testWidgets('local_only notice toggling does not desync validation state', (
    tester,
  ) async {
    final client = await _pump(tester);

    await _tapSwitch(tester, 'agent-stream-enabled');
    expect(find.text(_localOnly), findsOneWidget);

    // Another edit makes the draft dirty while the URL is invalid.
    await _enter(tester, 'agent-stream-public-url', 'ftp://media.example.com');
    await _tapSwitch(tester, 'agent-include-adult');
    expect(find.text(_urlInvalid), findsOneWidget);

    // Turning stream off removes the notice from the section; the invalid
    // field and its error survive and still block the save.
    await _tapSwitch(tester, 'agent-stream-enabled');
    expect(find.text(_localOnly), findsNothing);
    expect(
      _fieldText(tester, 'agent-stream-public-url'),
      'ftp://media.example.com',
    );
    expect(find.text(_urlInvalid), findsOneWidget);

    await _tapSave(tester);
    expect(client.puts, isEmpty);
    expect(find.text(_urlInvalid), findsWidgets);
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();

    // Fixing the URL lets the save through and clears the error.
    await _enter(
      tester,
      'agent-stream-public-url',
      'https://media.example.com',
    );
    expect(find.text(_urlInvalid), findsNothing);
    await _tapSave(tester);
    expect(client.puts, hasLength(1));
    final agent = _lastAgent(client);
    final stream = agent['stream'] as Map<String, dynamic>;
    expect(stream['public_base_url'], 'https://media.example.com');
    expect(stream['enabled'], isFalse);
    expect(agent['include_adult'], isTrue);
  });

  testWidgets('revoke button confirms and calls POST api/agent/stream-revoke', (
    tester,
  ) async {
    final client = await _pump(tester);

    final revoke = find.byKey(const Key('agent-stream-revoke'));
    await tester.scrollUntilVisible(
      revoke,
      120,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.tap(revoke);
    await tester.pumpAndSettle();
    expect(
      find.descendant(
        of: find.byType(AlertDialog),
        matching: find.text('吊销全部串流链接'),
      ),
      findsOneWidget,
    );

    // Cancel leaves the links alone.
    await tester.tap(find.byKey(const Key('agent-stream-revoke-cancel')));
    await tester.pumpAndSettle();
    expect(client.posts, isEmpty);

    await tester.tap(revoke);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('agent-stream-revoke-ok')));
    await tester.pumpAndSettle();

    expect(client.posts, hasLength(1));
    expect(client.posts.single.$1, 'api/agent/stream-revoke');
    expect(find.text('已吊销全部串流链接'), findsOneWidget);
  });

  testWidgets('revoke failure shows localized copy for every error kind', (
    tester,
  ) async {
    final client = await _pump(tester);
    final revoke = find.byKey(const Key('agent-stream-revoke'));
    await tester.scrollUntilVisible(
      revoke,
      120,
      scrollable: find.byType(Scrollable).first,
    );

    Future<void> attempt(Object failure, String raw) async {
      client.postFailures['api/agent/stream-revoke'] = failure;
      await tester.tap(revoke);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('agent-stream-revoke-ok')));
      await tester.pumpAndSettle();

      expect(find.text('吊销串流链接失败，请稍后重试'), findsOneWidget);
      expect(find.textContaining(raw), findsNothing);
      // Let the SnackBar clear before the next attempt.
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();
    }

    await attempt(
      ApiException(
        statusCode: 500,
        code: 'revoke_failed',
        message: 'could not revoke stream links',
      ),
      'could not revoke stream links',
    );
    await attempt(
      ApiException(
        statusCode: 500,
        code: 'internal',
        message: 'unexpected boom',
      ),
      'unexpected boom',
    );
    await attempt(
      TransportException('connection reset by peer'),
      'connection reset by peer',
    );
    expect(client.posts, hasLength(3));
  });

  testWidgets('watchlog switches default off and save both write gates', (
    tester,
  ) async {
    final client = await _pump(tester);

    expect(_toggle(tester, 'agent-watchlog').value, isFalse);
    expect(_toggle(tester, 'agent-allow-watchlog').value, isFalse);

    await _tapSwitch(tester, 'agent-watchlog');
    await _tapSwitch(tester, 'agent-allow-watchlog');
    await _tapSave(tester);

    final agent = _lastAgent(client);
    expect((agent['watchlog'] as Map<String, dynamic>)['enabled'], isTrue);
    expect((agent['lan'] as Map<String, dynamic>)['allow_watchlog'], isTrue);
  });
}
