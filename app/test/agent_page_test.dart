import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/settings/agent_page.dart';

/// The machine the test pretends to run on.
const _lanIp = '192.168.1.50';

ConfigDocument _config({required bool lan, String token = 'MF_abcDEF123'}) {
  return ConfigDocument(
    config: {
      'agent': {
        'skills': {'enabled': false},
        'playback': {'enabled': false},
        'lan': {
          'enabled': lan,
          'listen': '0.0.0.0:18097',
          'token': token,
        },
      },
    },
    exists: true,
    revision: 'r1',
  );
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
    raw: {
      'exe': r'D:\Apps\MeowFlix\meowflix.exe',
      'config_path': r'D:\Data\meowflix.yaml',
    },
  );
}

/// Opens the AI access page and returns the clipboard writes it makes.
Future<List<String>> _pump(
  WidgetTester tester, {
  required bool lan,
  String token = 'MF_abcDEF123',
}) async {
  tester.view.physicalSize = const Size(1400, 2200);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final writes = <String>[];
  tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
    SystemChannels.platform,
    (call) async {
      if (call.method == 'Clipboard.setData') {
        final args = call.arguments as Map;
        writes.add(args['text'] as String);
      }
      return null;
    },
  );
  addTearDown(
    () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      SystemChannels.platform,
      null,
    ),
  );

  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        configProvider.overrideWith((ref) async => _config(lan: lan, token: token)),
        statusProvider.overrideWith(_RunningStatus.new),
        lanAddressProbeProvider.overrideWithValue(() async => _lanIp),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: AgentSettingsPage()),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return writes;
}

Future<Map<String, dynamic>> _copyServer(
  WidgetTester tester,
  List<String> writes,
) async {
  final copy = find.text('复制 JSON');
  await tester.scrollUntilVisible(
    copy,
    120,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.tap(copy);
  await tester.pumpAndSettle();
  await tester.pump(const Duration(seconds: 5));
  expect(writes, hasLength(1));
  final json = jsonDecode(writes.single) as Map<String, dynamic>;
  return (json['mcpServers'] as Map<String, dynamic>)['meowflix']
      as Map<String, dynamic>;
}

void main() {
  testWidgets('with the LAN listener off the JSON is this machine\'s stdio',
      (tester) async {
    final writes = await _pump(tester, lan: false);
    final server = await _copyServer(tester, writes);
    expect(server['command'], r'D:\Apps\MeowFlix\meowflix.exe');
    expect(server['args'], ['mcp', '--config', r'D:\Data\meowflix.yaml']);
    expect(server.containsKey('url'), isFalse);
  });

  testWidgets('with the LAN listener on the JSON is the LAN endpoint and token',
      (tester) async {
    final writes = await _pump(tester, lan: true);
    // The endpoint reads out with the real address, not a placeholder.
    expect(find.text('http://$_lanIp:18097/mcp'), findsOneWidget);
    final server = await _copyServer(tester, writes);
    expect(server['type'], 'http');
    expect(server['url'], 'http://$_lanIp:18097/mcp');
    expect(
      (server['headers'] as Map<String, dynamic>)['Authorization'],
      'Bearer MF_abcDEF123',
    );
    expect(server.containsKey('command'), isFalse);
  });
}
