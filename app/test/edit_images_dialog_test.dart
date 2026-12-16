import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/local/edit_images_dialog.dart';

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _FailingClient extends ApiClient {
  _FailingClient(this.error) : super(baseUrl: 'http://test/', language: 'zh');

  final Object error;

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    throw error;
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    throw error;
  }
}

class _StillsClient extends ApiClient {
  _StillsClient() : super(baseUrl: 'http://test/', language: 'zh');

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    return <String, dynamic>{
      'posters': [
        {'path': '/still1.jpg', 'url': '/img1'},
        {'path': '/still2.jpg', 'url': '/img2'},
      ],
      'backdrops': <Map<String, dynamic>>[],
      'poster': '/still1.jpg',
      'backdrop': '',
    } as T;
  }
}

Future<void> _openDialog(
  WidgetTester tester,
  ApiClient client, {
  MediaItem item = const MediaItem(id: '7', title: '未匹配影片'),
}) async {
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        apiClientProvider.overrideWithValue(client),
        app.imageCacheProvider.overrideWithValue(_EmptyCache()),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: Builder(
          builder: (context) => Scaffold(
            body: Center(
              child: ElevatedButton(
                onPressed: () => showEditImagesDialog(context, item),
                child: const Text('open'),
              ),
            ),
          ),
        ),
      ),
    ),
  );
  await tester.tap(find.text('open'));
  await tester.pumpAndSettle();
}

LumenButton _button(WidgetTester tester, String label) =>
    tester.widget<LumenButton>(find.widgetWithText(LumenButton, label));

void main() {
  testWidgets(
    'unmatched item shows a friendly message without reload or save',
    (tester) async {
      await _openDialog(
        tester,
        _FailingClient(
          ApiException(
            statusCode: 422,
            code: 'not_matched',
            message: '该条目尚未匹配，无法获取 TMDB 图像，请先手动匹配该条目',
          ),
        ),
      );

      expect(find.text('该条目尚未匹配，无法获取 TMDB 图像，请先手动匹配该条目'), findsOneWidget);
      expect(find.textContaining('ApiException'), findsNothing);
      expect(find.text('重新加载'), findsNothing);
      expect(_button(tester, '保存').onPressed, isNull);
    },
  );

  testWidgets('transient fetch error strips the wrapper and offers reload', (
    tester,
  ) async {
    await _openDialog(
      tester,
      _FailingClient(
        ApiException(
          statusCode: 422,
          code: 'invalid',
          message: '未配置 TMDB API Key',
        ),
      ),
    );

    expect(find.text('未配置 TMDB API Key'), findsOneWidget);
    expect(find.textContaining('ApiException'), findsNothing);
    expect(find.text('重新加载'), findsOneWidget);
    expect(_button(tester, '保存').onPressed, isNull);
  });

  testWidgets('episode dialog labels candidates as stills', (tester) async {
    await _openDialog(
      tester,
      _StillsClient(),
      item: const MediaItem(
        id: '9',
        title: '第一集',
        type: 'episode',
        season: 1,
        episode: 1,
      ),
    );

    expect(find.text('剧照'), findsOneWidget);
    expect(find.text('海报'), findsNothing);
    expect(find.text('背景图'), findsNothing);
    expect(_button(tester, '保存').onPressed, isNotNull);
  });
}
