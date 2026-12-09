import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/settings/general_page.dart';

void main() {
  testWidgets('renders the general form and tracks a dirty edit',
      (tester) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          configProvider.overrideWith(
            (ref) async => const ConfigDocument(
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
            ),
          ),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(Brightness.dark),
          home: const Scaffold(body: GeneralSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('界面与语言'), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    await tester.tap(find.byType(Switch).first);
    await tester.pump();

    expect(find.text('有未保存的修改'), findsOneWidget);
    final save = tester.widget<FilledButton>(find.byType(FilledButton));
    expect(save.onPressed, isNotNull);
  });
}
