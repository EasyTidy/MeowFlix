import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/settings/about_page.dart';

class _FixedStatus extends StatusNotifier {
  _FixedStatus(this.value);

  final DaemonStatus value;

  @override
  DaemonStatus? build() => value;
}

void main() {
  testWidgets('shows the status card and the log tail', (tester) async {
    tester.view.physicalSize = const Size(1200, 1800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    const status = DaemonStatus(
      apiLevel: 1,
      version: 'v1.2.3',
      state: 'running',
      language: 'zh',
      theme: 'dark',
      nav: 'top',
      connected: true,
      raw: {'config_path': 'C:\\meowflix.yaml'},
    );

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          statusProvider.overrideWith(() => _FixedStatus(status)),
          logProvider.overrideWith((ref) async => 'line1\nline2'),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: AboutSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('v1.2.3'), findsOneWidget);
    expect(find.text('最近日志'), findsOneWidget);
    expect(find.textContaining('line1'), findsOneWidget);
  });

  testWidgets('shows the three-part version and the build date separately',
      (tester) async {
    tester.view.physicalSize = const Size(1200, 1800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    const status = DaemonStatus(
      apiLevel: 1,
      version: 'v1.2.3.20261213',
      state: 'running',
      language: 'zh',
      theme: 'dark',
      nav: 'top',
      raw: {
        'config_path': 'C:\\meowflix.yaml',
        'build_date': '2026-12-13T18:04:05Z',
      },
    );

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          statusProvider.overrideWith(() => _FixedStatus(status)),
          logProvider.overrideWith((ref) async => ''),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: AboutSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('v1.2.3'), findsOneWidget);
    expect(find.text('v1.2.3.20261213'), findsNothing);
    expect(find.text('构建时间'), findsOneWidget);
    expect(find.text('2026-12-13T18:04:05Z'), findsOneWidget);
  });
}
