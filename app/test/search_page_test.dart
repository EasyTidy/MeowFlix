import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart' hide Page;
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/search/search_page.dart';

class _SearchSource extends EmptyMediaSource {
  final List<String> queries = [];

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    queries.add(query.search ?? '');
    return const Page<MediaItem>(
      items: [
        MediaItem(id: '1', title: '星际穿越', type: 'movie', year: 2014),
      ],
      total: 1,
    );
  }

  @override
  Uri imageUrl(ImageRef ref, {int? width}) =>
      Uri.parse('http://test/${ref.path}');
}

/// No bytes: the poster cell paints its placeholder instead of dialling out.
class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

Future<_SearchSource> _pump(WidgetTester tester, String? query) async {
  final source = _SearchSource();
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        mediaSourceProvider.overrideWithValue(source),
        app.imageCacheProvider.overrideWithValue(_EmptyCache()),
        i18nProvider.overrideWithValue(I18n('zh')),
      ],
      child: MaterialApp(
        theme: meowTheme(Brightness.dark),
        home: Scaffold(body: SearchPage(query: query)),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return source;
}

void main() {
  testWidgets('shows a prompt before a query and renders matches',
      (tester) async {
    final source = await _pump(tester, '星际');
    expect(find.byType(TextField), findsOneWidget);
    expect(find.text('星际穿越'), findsOneWidget);
    expect(source.queries, ['星际']);

    // The field starts with the query from the address.
    final field = tester.widget<TextField>(find.byType(TextField));
    expect(field.controller!.text, '星际');
  });

  testWidgets('an empty query asks for input and makes no request',
      (tester) async {
    final source = await _pump(tester, null);
    expect(find.text('输入关键词开始搜索'), findsOneWidget);
    expect(source.queries, isEmpty);
  });
}
