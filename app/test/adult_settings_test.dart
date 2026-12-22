import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/media_source.dart';
import 'package:meowflix_ui/core/models/scrape.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/agent_page.dart';
import 'package:meowflix_ui/features/settings/scrape_page.dart';
import 'package:meowflix_ui/features/settings/settings_widgets.dart';
import 'package:meowflix_ui/features/settings/sources_page.dart';

/// Records writes and answers the list endpoints the pages read on open.
class _FakeClient extends ApiClient {
  _FakeClient() : super(baseUrl: 'http://test/', language: 'zh');

  List<Map<String, dynamic>> sources = const [];
  final List<(String, Object?)> puts = [];
  final List<(String, Object?)> posts = [];

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    if (path == 'api/local/sources') {
      return {'sources': sources} as T;
    }
    if (path == 'api/local/sources/managed-openlist') {
      return <String, dynamic>{} as T;
    }
    if (path.endsWith('/browse')) {
      return {'entries': <Map<String, dynamic>>[]} as T;
    }
    throw StateError('unexpected GET $path');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    if (path == 'api/local/sources' || path == 'api/local/sources/test') {
      return {'id': 2} as T;
    }
    throw StateError('unexpected POST $path');
  }

  @override
  Future<T> put<T>(String path, {Object? body}) async {
    puts.add((path, body));
    return {'status': 'ok'} as T;
  }
}

class _FixedScrapeStatus extends ScrapeStatusNotifier {
  _FixedScrapeStatus(this.value);

  final ScrapeStatus value;

  @override
  ScrapeStatus? build() => value;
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

void _size(WidgetTester tester, Size size) {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
}

Widget _shell(Widget page) {
  return MaterialApp(
    theme: meowTheme(MeowTheme.darkWarm),
    home: Scaffold(body: page),
  );
}

// ---------------------------------------------------------------------------
// Scrape settings page: adult scraping section.
// ---------------------------------------------------------------------------

Future<_FakeClient> _pumpScrapePage(
  WidgetTester tester, {
  Map<String, dynamic> scrape = const {},
}) async {
  _size(tester, const Size(1400, 3800));
  final client = _FakeClient();
  final doc = ConfigDocument(
    config: {'scrape': scrape},
    exists: true,
    revision: 'r1',
  );
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        apiClientProvider.overrideWithValue(client),
        configProvider.overrideWith((ref) async => doc),
        scrapeSettingsProvider.overrideWith(
          (ref) async => const ScrapeSettings(keySet: true),
        ),
        librariesProvider.overrideWith((ref) async => const []),
        scrapeItemsProvider('unmatched').overrideWith((ref) async => const []),
        scrapeStatusProvider.overrideWith(
          () => _FixedScrapeStatus(const ScrapeStatus(tmdb: true)),
        ),
      ],
      child: _shell(const ScrapeSettingsPage()),
    ),
  );
  await tester.pumpAndSettle();
  return client;
}

Finder _switchIn(String key) => find.descendant(
  of: find.byKey(Key(key)),
  matching: find.byType(LumenSwitch),
);

SettingsToggle _toggle(WidgetTester tester, String key) =>
    tester.widget<SettingsToggle>(find.byKey(Key(key)));

LumenButton _button(WidgetTester tester, String key) =>
    tester.widget<LumenButton>(find.byKey(Key(key)));

void main() {
  group('scrape settings — adult scraping', () {
    testWidgets('adult scraping is off by default and its fields are hidden', (
      tester,
    ) async {
      await _pumpScrapePage(tester);

      expect(_toggle(tester, 'adult-scrape-enabled').value, isFalse);
      expect(find.byKey(const Key('adult-provider')), findsNothing);
      expect(find.byKey(const Key('adult-api-base')), findsNothing);
      expect(find.byKey(const Key('adult-api-key')), findsNothing);
      expect(find.byKey(const Key('adult-providers')), findsNothing);
      expect(find.byKey(const Key('adult-sites')), findsNothing);
      expect(find.byKey(const Key('adult-template')), findsNothing);
      expect(find.byKey(const Key('adult-timeout')), findsNothing);
      expect(find.byKey(const Key('adult-concurrency')), findsNothing);
      // Nothing changed yet, so the section's save button stays disabled.
      expect(_button(tester, 'adult-scrape-save').onPressed, isNull);
    });

    testWidgets('enabling asks for 18+ confirmation and cancel keeps the draft', (
      tester,
    ) async {
      final client = await _pumpScrapePage(tester);

      await tester.tap(_switchIn('adult-scrape-enabled'));
      await tester.pumpAndSettle();

      // The confirmation carries the age notice and the disclaimer.
      expect(find.byType(AlertDialog), findsOneWidget);
      expect(find.textContaining('18'), findsWidgets);
      expect(find.textContaining('请遵守当地法律与来源条款'), findsOneWidget);

      await tester.tap(find.byKey(const Key('adult-confirm-cancel')));
      await tester.pumpAndSettle();

      expect(find.byType(AlertDialog), findsNothing);
      expect(_toggle(tester, 'adult-scrape-enabled').value, isFalse);
      expect(find.byKey(const Key('adult-provider')), findsNothing);
      // Cancel left the draft untouched: still clean, nothing sent.
      expect(_button(tester, 'adult-scrape-save').onPressed, isNull);
      expect(client.puts, isEmpty);
    });

    testWidgets('confirming reveals the controls and saves scrape.adult', (
      tester,
    ) async {
      final client = await _pumpScrapePage(tester);

      await tester.tap(_switchIn('adult-scrape-enabled'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('adult-confirm-ok')));
      await tester.pumpAndSettle();

      expect(_toggle(tester, 'adult-scrape-enabled').value, isTrue);
      for (final key in const [
        'adult-provider',
        'adult-api-base',
        'adult-api-key',
        'adult-providers',
        'adult-language',
        'adult-sites',
        'adult-template',
        'adult-timeout',
        'adult-concurrency',
      ]) {
        expect(find.byKey(Key(key)), findsOneWidget, reason: key);
      }
      // Confirming wrote enabled=true into the draft.
      expect(_button(tester, 'adult-scrape-save').onPressed, isNotNull);

      // Metatube needs an API base; the hint shows and save is refused.
      await tester.tap(find.byKey(const Key('adult-provider')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Metatube'));
      await tester.pumpAndSettle();
      expect(find.text('Metatube / Custom 需要填写服务地址'), findsWidgets);
      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, isEmpty);

      await tester.enterText(
        find.byKey(const Key('adult-api-base')),
        'https://metadata.example',
      );
      await tester.enterText(
        find.byKey(const Key('adult-api-key')),
        'secret-token',
      );
      await tester.enterText(
        find.byKey(const Key('adult-providers')),
        'FANZA, MGS',
      );
      await tester.enterText(
        find.byKey(const Key('adult-sites')),
        '{"site1": "https://site1.example"}',
      );
      await tester.enterText(
        find.byKey(const Key('adult-template')),
        '{"path": "/v1/movies"}',
      );
      await tester.enterText(find.byKey(const Key('adult-timeout')), '20');
      await tester.enterText(find.byKey(const Key('adult-concurrency')), '2');
      await tester.enterText(find.byKey(const Key('adult-language')), 'ja-JP');
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();

      expect(client.puts, hasLength(1));
      expect(client.puts.single.$1, 'api/config');
      final body = client.puts.single.$2! as Map<String, dynamic>;
      expect(body['revision'], 'r1');
      final adult =
          (body['scrape'] as Map<String, dynamic>)['adult']
              as Map<String, dynamic>;
      expect(adult['enabled'], isTrue);
      expect(adult['provider'], 'metatube');
      expect(adult['api_base'], 'https://metadata.example');
      expect(adult['api_key'], 'secret-token');
      expect(adult['providers'], ['FANZA', 'MGS']);
      expect(adult['language'], 'ja-JP');
      expect(adult['sites'], {'site1': 'https://site1.example'});
      expect(adult['template'], '{"path": "/v1/movies"}');
      expect(adult['timeout_seconds'], 20);
      expect(adult['concurrency'], 2);

      // Clean after the save landed.
      expect(_button(tester, 'adult-scrape-save').onPressed, isNull);
    });

    testWidgets('invalid JSON and out-of-range numbers show hints and block save', (
      tester,
    ) async {
      final client = await _pumpScrapePage(tester);
      await tester.tap(_switchIn('adult-scrape-enabled'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('adult-confirm-ok')));
      await tester.pumpAndSettle();

      // TMDB needs no API base.
      await tester.tap(find.byKey(const Key('adult-provider')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('TMDB'));
      await tester.pumpAndSettle();

      await tester.enterText(find.byKey(const Key('adult-sites')), '{oops');
      await tester.pump();
      expect(find.text('JSON 格式错误'), findsOneWidget);
      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, isEmpty);

      await tester.enterText(
        find.byKey(const Key('adult-sites')),
        '{"site1": "ftp://site1.example"}',
      );
      await tester.pump();
      expect(find.text('站点地址必须以 http:// 或 https:// 开头'), findsOneWidget);

      await tester.enterText(find.byKey(const Key('adult-sites')), '{}');
      await tester.enterText(find.byKey(const Key('adult-providers')), '[1, 2]');
      await tester.pump();
      expect(find.text('站点列表只能是非空字符串数组'), findsOneWidget);
      await tester.enterText(find.byKey(const Key('adult-providers')), '');
      await tester.pump();

      await tester.enterText(find.byKey(const Key('adult-timeout')), '99');
      await tester.pump();
      expect(find.text('请输入 1–60 之间的整数'), findsOneWidget);
      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, isEmpty);
      await tester.enterText(find.byKey(const Key('adult-timeout')), '15');

      await tester.enterText(find.byKey(const Key('adult-concurrency')), '9');
      await tester.pump();
      expect(find.text('请输入 1–4 之间的整数'), findsOneWidget);
      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, isEmpty);
      await tester.enterText(find.byKey(const Key('adult-concurrency')), '1');
      await tester.pump();

      // Valid again: the save goes through.
      expect(find.text('JSON 格式错误'), findsNothing);
      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, hasLength(1));
      final body = client.puts.single.$2! as Map<String, dynamic>;
      final adult =
          (body['scrape'] as Map<String, dynamic>)['adult']
              as Map<String, dynamic>;
      expect(adult['provider'], 'tmdb');
      expect(adult['timeout_seconds'], 15);
      expect(adult['concurrency'], 1);
    });

    testWidgets('turning it off needs no confirmation and saves enabled=false', (
      tester,
    ) async {
      final client = await _pumpScrapePage(
        tester,
        scrape: {
          'adult': {
            'enabled': true,
            'provider': 'tmdb',
            'timeout_seconds': 15,
            'concurrency': 1,
          },
        },
      );
      expect(_toggle(tester, 'adult-scrape-enabled').value, isTrue);
      expect(find.byKey(const Key('adult-provider')), findsOneWidget);

      await tester.tap(_switchIn('adult-scrape-enabled'));
      await tester.pumpAndSettle();

      expect(find.byType(AlertDialog), findsNothing);
      expect(_toggle(tester, 'adult-scrape-enabled').value, isFalse);
      expect(find.byKey(const Key('adult-provider')), findsNothing);
      expect(_button(tester, 'adult-scrape-save').onPressed, isNotNull);

      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, hasLength(1));
      final body = client.puts.single.$2! as Map<String, dynamic>;
      final adult =
          (body['scrape'] as Map<String, dynamic>)['adult']
              as Map<String, dynamic>;
      expect(adult['enabled'], isFalse);
      // The rest of the adult config is kept when switching off.
      expect(adult['provider'], 'tmdb');
      expect(adult['timeout_seconds'], 15);
      expect(adult['concurrency'], 1);
    });

    testWidgets('api_base must be an http(s) URL', (tester) async {
      final client = await _pumpScrapePage(tester);
      await tester.tap(_switchIn('adult-scrape-enabled'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('adult-confirm-ok')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('adult-provider')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Custom'));
      await tester.pumpAndSettle();

      await tester.enterText(
        find.byKey(const Key('adult-api-base')),
        'ftp://metadata.example',
      );
      await tester.pump();
      expect(find.text('服务地址必须以 http:// 或 https:// 开头'), findsWidgets);
      await tester.tap(find.byKey(const Key('adult-scrape-save')));
      await tester.pumpAndSettle();
      expect(client.puts, isEmpty);
    });
  });

  // -------------------------------------------------------------------------
  // Media sources: adult flag.
  // -------------------------------------------------------------------------

  group('media sources — adult flag', () {
    test('model reads adult and defaults to false when omitted', () {
      final adult = StoredMediaSource.fromJson(const {
        'id': 1,
        'kind': 'local',
        'name': 'Adult',
        'config_json': '{}',
        'enabled': true,
        'adult': true,
      });
      expect(adult.adult, isTrue);

      final normal = StoredMediaSource.fromJson(const {
        'id': 2,
        'kind': 'local',
        'name': 'Movies',
        'config_json': '{}',
        'enabled': true,
      });
      expect(normal.adult, isFalse);
    });

    Future<_FakeClient> pumpSources(
      WidgetTester tester, {
      required bool adult,
    }) async {
      _size(tester, const Size(1200, 2000));
      final client = _FakeClient()
        ..sources = [
          {
            'id': 1,
            'kind': 'local',
            'name': 'NAS',
            'config_json': '{"kind":"local","root":"Z:\\\\Movies"}',
            'enabled': true,
            if (adult) 'adult': true,
          },
        ];
      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            i18nProvider.overrideWithValue(I18n('zh')),
            apiClientProvider.overrideWithValue(client),
          ],
          child: _shell(const SourcesSettingsPage()),
        ),
      );
      await tester.pumpAndSettle();
      return client;
    }

    testWidgets('edit dialog ticks 成人内容库 and sends adult on save', (
      tester,
    ) async {
      final client = await pumpSources(tester, adult: false);

      await tester.tap(find.text('编辑'));
      await tester.pumpAndSettle();
      expect(find.text('成人内容库'), findsOneWidget);
      expect(tester.widget<LumenSwitch>(find.byKey(const Key('source-adult'))).value, isFalse);

      await tester.tap(find.byKey(const Key('source-adult')));
      await tester.pumpAndSettle();
      expect(tester.widget<LumenSwitch>(find.byKey(const Key('source-adult'))).value, isTrue);

      await tester.tap(find.widgetWithText(LumenButton, '保存'));
      await tester.pumpAndSettle();

      expect(client.puts, hasLength(1));
      expect(client.puts.single.$1, 'api/local/sources/1');
      final body = client.puts.single.$2! as Map<String, dynamic>;
      expect(body['adult'], isTrue);
      expect(body['name'], 'NAS');
      expect(body['enabled'], isTrue);
    });

    testWidgets('editing an adult source keeps adult=true without touching it', (
      tester,
    ) async {
      final client = await pumpSources(tester, adult: true);

      await tester.tap(find.text('编辑'));
      await tester.pumpAndSettle();
      expect(tester.widget<LumenSwitch>(find.byKey(const Key('source-adult'))).value, isTrue);

      // Only change the name; the adult boolean must still be sent explicitly
      // or the daemon's whole-row save would reset it to 0.
      await tester.enterText(find.byType(LumenTextField).first, 'NAS 2');
      await tester.tap(find.widgetWithText(LumenButton, '保存'));
      await tester.pumpAndSettle();

      expect(client.puts, hasLength(1));
      final body = client.puts.single.$2! as Map<String, dynamic>;
      expect(body['adult'], isTrue);
    });

    testWidgets('browser pick keeps adult=true on its PUT', (tester) async {
      final client = await pumpSources(tester, adult: true);

      await tester.tap(find.text('浏览'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('选择当前目录'));
      await tester.pumpAndSettle();

      expect(client.puts, hasLength(1));
      expect(client.puts.single.$1, 'api/local/sources/1');
      final body = client.puts.single.$2! as Map<String, dynamic>;
      expect(body['adult'], isTrue);
    });
  });

  // -------------------------------------------------------------------------
  // AI access: include_adult.
  // -------------------------------------------------------------------------

  group('agent settings — include_adult', () {
    Future<_FakeClient> pumpAgent(WidgetTester tester) async {
      _size(tester, const Size(1400, 2400));
      final client = _FakeClient();
      final doc = ConfigDocument(
        config: {
          'agent': {
            'skills': {'enabled': false},
            'playback': {'enabled': false},
            'lan': {'enabled': false, 'listen': '0.0.0.0:18097', 'token': 'MF_x'},
          },
        },
        exists: true,
        revision: 'r1',
      );
      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            i18nProvider.overrideWithValue(I18n('zh')),
            apiClientProvider.overrideWithValue(client),
            configProvider.overrideWith((ref) async => doc),
            statusProvider.overrideWith(_RunningStatus.new),
            lanAddressProbeProvider.overrideWithValue(() async => ''),
          ],
          child: _shell(const AgentSettingsPage()),
        ),
      );
      await tester.pumpAndSettle();
      return client;
    }

    testWidgets('include_adult is off by default and saves agent.include_adult', (
      tester,
    ) async {
      final client = await pumpAgent(tester);

      expect(_toggle(tester, 'agent-include-adult').value, isFalse);
      expect(find.textContaining('成人内容默认不对 AI 展示'), findsOneWidget);

      await tester.tap(_switchIn('agent-include-adult'));
      await tester.pumpAndSettle();
      expect(_toggle(tester, 'agent-include-adult').value, isTrue);

      await tester.tap(find.widgetWithText(LumenButton, '保存'));
      await tester.pumpAndSettle();

      expect(client.puts, hasLength(1));
      expect(client.puts.single.$1, 'api/config');
      final body = client.puts.single.$2! as Map<String, dynamic>;
      expect(body['revision'], 'r1');
      final agent = body['agent'] as Map<String, dynamic>;
      expect(agent['include_adult'], isTrue);
      // Existing agent groups are kept alongside the new flag.
      expect(agent['skills'], {'enabled': false});
      expect(agent['playback'], {'enabled': false});
      expect((agent['lan'] as Map<String, dynamic>)['token'], 'MF_x');
    });
  });
}
