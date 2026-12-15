import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart' hide Page;
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/window/window_shell.dart';
import 'package:meowflix_ui/features/shell/nav_items.dart';
import 'package:meowflix_ui/features/shell/top_nav.dart';

/// Windows draws its own controls, so the bar must carry them.
class _OwnControlsShell implements WindowShell {
  @override
  bool get drawsOwnControls => true;

  @override
  EdgeInsets get titleBarInsets => EdgeInsets.zero;

  @override
  Widget dragArea({required Widget child}) => child;

  @override
  Future<void> minimize() async {}

  @override
  Future<void> toggleMaximize() async {}

  @override
  Future<void> close() async {}

  @override
  Stream<bool> get maximized => const Stream.empty();

  @override
  Future<void> show() async {}
}

class _FixedStatus extends StatusNotifier {
  _FixedStatus(this.value);

  final DaemonStatus value;

  @override
  DaemonStatus? build() => value;
}

void main() {
  testWidgets('window buttons sit at the right edge, clear of the tool icons',
      (tester) async {
    tester.view.physicalSize = const Size(1200, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          windowShellProvider.overrideWithValue(_OwnControlsShell()),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(
            body: TopNav(
              items: [
                NavItem(labelKey: 'nav.home', path: '/home', icon: Icons.home_outlined),
              ],
              location: '/home',
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final close = tester.getRect(find.byIcon(Icons.close));
    final minimises = tester.getRect(find.byIcon(Icons.remove));
    final settings = tester.getRect(find.byIcon(Icons.settings_outlined));
    final library = tester.getRect(find.byIcon(Icons.video_library_outlined));
    // The close button is flush right...
    expect(close.right, greaterThan(1200 - 2));
    // ...and every tool icon stops before the first button starts, instead of
    // being painted underneath it.
    expect(settings.right, lessThan(minimises.left));
    expect(library.right, lessThan(minimises.left));
  });

  testWidgets('shows the three-part version, without the build date',
      (tester) async {
    tester.view.physicalSize = const Size(1200, 800);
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
    );

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          windowShellProvider.overrideWithValue(_OwnControlsShell()),
          statusProvider.overrideWith(() => _FixedStatus(status)),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(
            body: TopNav(
              items: [
                NavItem(labelKey: 'nav.home', path: '/home', icon: Icons.home_outlined),
              ],
              location: '/home',
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('v1.2.3'), findsOneWidget);
    expect(find.text('v1.2.3.20261213'), findsNothing);
  });
}
