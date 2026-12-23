import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/playback_page.dart';
import 'package:meowflix_ui/features/settings/settings_widgets.dart';

class _FakeClient extends ApiClient {
  _FakeClient({List<Map<String, dynamic>>? clips})
    : clips = clips ?? [],
      super(baseUrl: 'http://test/', language: 'zh');

  List<Map<String, dynamic>> clips;
  final calls = <(String method, String path, Object? body)>[];

  @override
  Future<T> request<T>(
    String method,
    String path, {
    Map<String, dynamic>? query,
    Object? body,
  }) async {
    calls.add((method, path, body));
    if (method == 'GET' && path == 'api/cinema/clips') {
      return <String, dynamic>{'items': clips, 'total': clips.length} as T;
    }
    if (method == 'PUT' && path == 'api/config') {
      return <String, dynamic>{'status': 'ok'} as T;
    }
    if (method == 'PATCH' && path.startsWith('api/cinema/clips/')) {
      final id = int.parse(path.split('/').last);
      final patch = Map<String, dynamic>.from(body! as Map);
      clips = [
        for (final c in clips)
          if (c['id'] == id) {...c, ...patch} else c,
      ];
      return <String, dynamic>{'status': 'ok'} as T;
    }
    if (method == 'DELETE' && path.startsWith('api/cinema/clips/')) {
      final id = int.parse(path.split('/').last);
      clips = clips.where((c) => c['id'] != id).toList();
      return <String, dynamic>{'deleted': true} as T;
    }
    if (method == 'POST' && path == 'api/cinema/clips/rescan') {
      return <String, dynamic>{'status': 'ok'} as T;
    }
    throw StateError('unexpected $method $path');
  }
}

Map<String, dynamic> _config({
  Map<String, dynamic>? cinema,
  bool adultScraping = false,
}) => {
  'players': {'default': 'builtin'},
  'playback': {
    'path_check': false,
    'one_instance': false,
    if (cinema != null) 'cinema': cinema,
  },
  'scrape': {
    'adult': {'enabled': adultScraping},
  },
};

Future<_FakeClient> _pump(
  WidgetTester tester,
  Map<String, dynamic> config, {
  List<Map<String, dynamic>>? clips,
  String revision = 'r1',
}) async {
  tester.view.physicalSize = const Size(1400, 4200);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  final client = _FakeClient(clips: clips);
  await tester.pumpWidget(
    ProviderScope(
      key: UniqueKey(),
      overrides: [
        apiClientProvider.overrideWithValue(client),
        i18nProvider.overrideWithValue(I18n('zh')),
        configProvider.overrideWith(
          (ref) async =>
              ConfigDocument(config: config, exists: true, revision: 'r1'),
        ),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: PlaybackSettingsPage()),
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

Future<void> _scrollTo(WidgetTester tester, Finder finder) async {
  await tester.scrollUntilVisible(
    finder,
    160,
    scrollable: find.byType(Scrollable).first,
  );
}

Future<void> _tapSwitch(WidgetTester tester, String key) async {
  final finder = _inKey(key, LumenSwitch);
  await _scrollTo(tester, finder);
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

Future<void> _enter(WidgetTester tester, String key, String value) async {
  final finder = find.byKey(Key(key));
  await _scrollTo(tester, finder);
  await tester.enterText(finder, value);
  await tester.pump();
}

Future<void> _tapSave(WidgetTester tester) async {
  final save = find.widgetWithText(LumenButton, '保存');
  await _scrollTo(tester, save);
  await tester.tap(save);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('cinema defaults and saving playback.cinema fields', (
    tester,
  ) async {
    final client = await _pump(tester, _config());

    expect(_toggle(tester, 'cinema-enabled').value, isFalse);
    expect(_fieldText(tester, 'cinema-pre-roll-min'), '1');
    expect(_fieldText(tester, 'cinema-pre-roll-max'), '2');
    expect(_toggle(tester, 'cinema-exclude-current').value, isTrue);
    expect(_fieldText(tester, 'cinema-max-clip-minutes'), '5');
    expect(_fieldText(tester, 'cinema-no-repeat-recent'), '20');
    expect(_toggle(tester, 'cinema-include-adult').value, isFalse);

    await _tapSwitch(tester, 'cinema-enabled');
    await _tapSwitch(tester, 'cinema-exclude-current');
    final extras = find.byKey(const Key('cinema-source-extras'));
    await _scrollTo(tester, extras);
    await tester.tap(extras);
    await tester.pump();
    await _enter(tester, 'cinema-pre-roll-max', '3');
    await _enter(tester, 'cinema-folder', '/media/trailers');
    await _enter(tester, 'cinema-max-clip-minutes', '4');
    await _enter(tester, 'cinema-no-repeat-recent', '10');
    await _tapSave(tester);

    final put = client.calls.where((c) => c.$1 == 'PUT').toList();
    expect(put, hasLength(1));
    final body = Map<String, dynamic>.from(put.single.$3! as Map);
    final playback = Map<String, dynamic>.from(body['playback'] as Map);
    final cinema = Map<String, dynamic>.from(playback['cinema'] as Map);
    expect(cinema['enabled'], isTrue);
    expect(cinema['pre_roll_min'], 1);
    expect(cinema['pre_roll_max'], 3);
    expect(cinema['sources'], ['trailers', 'featurettes', 'extras']);
    expect(cinema['folder'], '/media/trailers');
    expect(cinema['exclude_current'], isFalse);
    expect(cinema['max_clip_minutes'], 4);
    expect(cinema['no_repeat_recent'], 10);
    expect(cinema['include_adult'], isFalse);
  });

  testWidgets('adult clips toggle only enables with adult scraping on', (
    tester,
  ) async {
    await _pump(tester, _config(adultScraping: false));
    expect(_toggle(tester, 'cinema-include-adult').value, isFalse);
    await _tapSwitch(tester, 'cinema-include-adult');
    expect(_toggle(tester, 'cinema-include-adult').value, isFalse);

    final client = await _pump(
      tester,
      _config(adultScraping: true),
      revision: 'r2',
    );
    await _tapSwitch(tester, 'cinema-include-adult');
    expect(_toggle(tester, 'cinema-include-adult').value, isTrue);
    await _tapSave(tester);
    final put = client.calls.where((c) => c.$1 == 'PUT').toList();
    final body = Map<String, dynamic>.from(put.single.$3! as Map);
    final cinema = Map<String, dynamic>.from(
      (body['playback'] as Map)['cinema'] as Map,
    );
    expect(cinema['include_adult'], isTrue);
  });

  testWidgets('clip pool lists clips and edits/deletes/rescans them', (
    tester,
  ) async {
    final client = await _pump(
      tester,
      _config(),
      clips: [
        {
          'id': 1,
          'item_id': 5,
          'path': '/media/trailers/a.mkv',
          'clip_kind': 'trailer',
          'title': 'Trailer A',
          'duration_seconds': 60,
          'private': false,
          'adult': false,
        },
        {
          'id': 2,
          'item_id': 0,
          'path': '/extra/bonus.mkv',
          'clip_kind': 'extra',
          'title': 'Bonus',
          'duration_seconds': 90,
          'private': false,
          'adult': false,
        },
      ],
    );

    expect(find.text('Trailer A'), findsOneWidget);
    expect(find.text('Bonus'), findsOneWidget);
    expect(find.textContaining('条目 #5'), findsOneWidget);

    final delete1 = find.byKey(const Key('cinema-clip-delete-1'));
    await _scrollTo(tester, delete1);
    await tester.tap(delete1);
    await tester.pumpAndSettle();
    expect(
      client.calls.any((c) => c.$1 == 'DELETE' && c.$2 == 'api/cinema/clips/1'),
      isTrue,
    );
    expect(find.text('Trailer A'), findsNothing);

    final adult2 = find.byKey(const Key('cinema-clip-adult-2'));
    await _scrollTo(tester, adult2);
    await tester.tap(adult2);
    await tester.pumpAndSettle();
    final patchAdult = client.calls.lastWhere((c) => c.$1 == 'PATCH');
    expect(patchAdult.$2, 'api/cinema/clips/2');
    expect(Map<String, dynamic>.from(patchAdult.$3! as Map)['adult'], isTrue);

    final private2 = find.byKey(const Key('cinema-clip-private-2'));
    await _scrollTo(tester, private2);
    await tester.tap(private2);
    await tester.pumpAndSettle();
    final patchPrivate = client.calls.lastWhere((c) => c.$1 == 'PATCH');
    expect(
      Map<String, dynamic>.from(patchPrivate.$3! as Map)['private'],
      isTrue,
    );

    final rescan = find.byKey(const Key('cinema-clips-rescan'));
    await _scrollTo(tester, rescan);
    await tester.tap(rescan);
    await tester.pumpAndSettle();
    expect(
      client.calls.any(
        (c) => c.$1 == 'POST' && c.$2 == 'api/cinema/clips/rescan',
      ),
      isTrue,
    );
  });
}
