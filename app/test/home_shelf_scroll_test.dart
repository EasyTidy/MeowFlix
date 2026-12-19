import 'dart:typed_data';

import 'package:flutter/gestures.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/home/home_page.dart';

class _NullCache extends app.ImageCache {
  _NullCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _HomeSource extends EmptyMediaSource {
  _HomeSource(this.feed);

  final HomeFeed feed;

  @override
  Future<HomeFeed> home() async => feed;
}

HomeFeed _feed() => HomeFeed(
      ambient: 'theme',
      topFade: false,
      shelves: [
        for (var s = 0; s < 2; s++)
          HomeShelf(
            kind: 'recent',
            title: '最近添加',
            total: 20,
            items: [
              for (var i = 0; i < 20; i++)
                MediaItem(id: '$s-$i', title: 'Title $s-$i', year: 2020),
            ],
          ),
      ],
    );

Future<(ScrollableState, ScrollableState)> _pumpHome(WidgetTester tester) async {
  tester.view.physicalSize = const Size(800, 350);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final container = ProviderContainer(
    overrides: [
      i18nProvider.overrideWithValue(I18n('zh')),
      mediaSourceProvider.overrideWithValue(_HomeSource(_feed())),
      app.imageCacheProvider.overrideWithValue(_NullCache()),
    ],
  );
  addTearDown(container.dispose);
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: HomePage()),
      ),
    ),
  );
  await tester.pumpAndSettle();

  final shelfScrollable = tester.stateList<ScrollableState>(
    find.byWidgetPredicate(
      (w) => w is Scrollable && w.axisDirection == AxisDirection.right,
    ),
  ).first;
  final pageScrollable = tester.stateList<ScrollableState>(
    find.byWidgetPredicate(
      (w) => w is Scrollable && w.axisDirection == AxisDirection.down,
    ),
  ).first;
  return (shelfScrollable, pageScrollable);
}

Future<void> _wheel(WidgetTester tester, Offset at, Offset delta) async {
  tester.binding.handlePointerEvent(
    PointerScrollEvent(position: at, scrollDelta: delta),
  );
  await tester.pump();
}

void main() {
  testWidgets('plain vertical wheel over a shelf scrolls the page', (
    tester,
  ) async {
    final (shelf, page) = await _pumpHome(tester);
    final shelfCenter = tester.getCenter(find.byType(ListView).first);
    expect(shelf.position.pixels, 0);
    expect(page.position.pixels, 0);

    await _wheel(tester, shelfCenter, const Offset(0, 120));
    expect(shelf.position.pixels, 0, reason: 'shelf must not hijack plain wheel');
    expect(page.position.pixels, greaterThan(0));
  });

  testWidgets('horizontal trackpad wheel scrolls the shelf natively', (
    tester,
  ) async {
    final (shelf, page) = await _pumpHome(tester);
    final shelfCenter = tester.getCenter(find.byType(ListView).first);

    await _wheel(tester, shelfCenter, const Offset(120, 0));
    expect(shelf.position.pixels, greaterThan(0));
    expect(page.position.pixels, 0);
  });

  testWidgets('Shift + vertical wheel scrolls the shelf sideways', (
    tester,
  ) async {
    final (shelf, page) = await _pumpHome(tester);
    final shelfCenter = tester.getCenter(find.byType(ListView).first);

    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pump();
    await _wheel(tester, shelfCenter, const Offset(0, 120));
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pump();

    expect(shelf.position.pixels, greaterThan(0));
    expect(page.position.pixels, 0, reason: 'Shift+wheel is claimed by the shelf');
  });
}
