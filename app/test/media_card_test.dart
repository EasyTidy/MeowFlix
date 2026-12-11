import 'dart:typed_data';
import 'dart:ui' show PointerDeviceKind;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/media_card.dart';

class _MenuSource extends EmptyMediaSource {
  @override
  Future<List<MediaItem>> collections() async => const [
        MediaItem(id: 'c1', title: '我的合集', type: 'collection'),
      ];
}

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

void main() {
  testWidgets('the card ⋯ opens an anchored menu, not a centered dialog',
      (tester) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          mediaSourceProvider.overrideWithValue(_MenuSource()),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(
            body: Center(
              child: SizedBox(
                width: 200,
                height: 320,
                child: MediaCard(item: MediaItem(id: '5', title: '本地影片')),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // Reveal the hover-only actions, then open the overflow menu.
    final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await mouse.addPointer(location: tester.getCenter(find.byType(MediaCard)));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(Icons.more_horiz));
    await tester.pumpAndSettle();

    // Emby-style anchored dropdown: no centered Dialog, and the collections
    // load inline inside the menu.
    expect(find.byType(Dialog), findsNothing);
    expect(find.text('加入合集'), findsOneWidget);
    expect(find.text('我的合集'), findsOneWidget);
  });
}
