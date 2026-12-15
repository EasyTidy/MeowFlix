import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/trakt.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/settings/trakt_page.dart';

class _FixedTraktStatus extends TraktStatusNotifier {
  _FixedTraktStatus(this.value);

  final TraktStatus value;

  @override
  TraktStatus? build() => value;
}

Future<void> _pump(WidgetTester tester, TraktStatus status) async {
  tester.view.physicalSize = const Size(1200, 1600);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        traktStatusProvider.overrideWith(() => _FixedTraktStatus(status)),
        i18nProvider.overrideWithValue(I18n('zh')),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: TraktSettingsPage()),
      ),
    ),
  );
  // The pending state deliberately shows an animated progress indicator, so
  // pumpAndSettle would never finish.
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 100));
}

void main() {
  testWidgets('shows the pending device code and authorization link',
      (tester) async {
    await _pump(
      tester,
      const TraktStatus(
        configured: true,
        clientSecretSet: true,
        deviceCode: 'dev',
        userCode: 'ABCD',
        verificationUrl: 'https://trakt.tv/activate',
      ),
    );

    expect(find.text('等待在浏览器中完成授权…'), findsOneWidget);
    expect(find.text('ABCD'), findsOneWidget);
    expect(find.text('授权码'), findsOneWidget);
    expect(find.text('打开授权页面'), findsOneWidget);
  });

  testWidgets('a connected account offers disconnect', (tester) async {
    await _pump(
      tester,
      const TraktStatus(configured: true, connected: true),
    );

    expect(find.text('已连接'), findsOneWidget);
    expect(find.text('断开连接'), findsOneWidget);
  });
}
