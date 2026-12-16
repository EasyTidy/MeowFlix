import 'dart:typed_data';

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
import 'package:meowflix_ui/features/playlists/playlist_dialogs.dart';
import 'package:meowflix_ui/features/playlists/playlists_page.dart';

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _RecordingSource extends EmptyMediaSource {
  final plays = <(String, bool, String?)>[];

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    bool fromHere = false,
    String? playlistId,
    String? path,
    int audio = 0,
  }) async {
    plays.add((id, fromHere, playlistId));
  }
}

class _PlaylistClient extends ApiClient {
  _PlaylistClient() : super(baseUrl: 'http://test/', language: 'zh');

  final List<String> paths = [];
  final List<(String, Object?)> posts = [];
  final List<(String, Object?)> puts = [];
  final List<String> deletes = [];

  Map<String, dynamic> get _itemA => {
    'id': 11,
    'type': 'Movie',
    'name': '第一部',
    'year': 2001,
    'primary_url': '/api/local/image?size=w342&path=%2Fa.jpg&v=2',
  };
  Map<String, dynamic> get _itemB => {
    'id': 12,
    'type': 'Movie',
    'name': '第二部',
    'year': 2002,
    'primary_url': '/api/local/image?size=w342&path=%2Fb.jpg&v=2',
  };

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    paths.add(path);
    if (path == 'api/local/playlists') {
      return {
        'items': [
          {'id': 1, 'name': '稍后看', 'count': 2},
        ],
        'total': 1,
      } as T;
    }
    if (path == 'api/local/playlists/1') {
      return {
        'playlist': {'id': 1, 'name': '稍后看', 'count': 2},
        'items': [_itemA, _itemB],
      } as T;
    }
    throw StateError('unexpected GET $path');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    if (path == 'api/local/playlists/1/items') {
      return {'status': 'ok', 'added': true} as T;
    }
    throw StateError('unexpected POST $path');
  }

  @override
  Future<T> put<T>(String path, {Object? body}) async {
    puts.add((path, body));
    return {'status': 'ok'} as T;
  }

  @override
  Future<T> delete<T>(String path) async {
    deletes.add(path);
    return {'status': 'ok'} as T;
  }
}

class _EmptyPlaylistClient extends _PlaylistClient {
  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    paths.add(path);
    if (path == 'api/local/playlists') {
      return {'items': <Map<String, dynamic>>[], 'total': 0} as T;
    }
    throw StateError('unexpected GET $path');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    if (path == 'api/local/playlists') {
      return {
        'playlist': {'id': 9, 'name': '我的新列表', 'count': 0},
      } as T;
    }
    if (path == 'api/local/playlists/9/items') {
      return {'status': 'ok', 'added': true} as T;
    }
    throw StateError('unexpected POST $path');
  }
}

void main() {
  testWidgets('playlist page shows items and plays from a chosen item', (
    tester,
  ) async {
    final source = _RecordingSource();
    tester.view.physicalSize = const Size(1200, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          apiClientProvider.overrideWithValue(_PlaylistClient()),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          mediaSourceProvider.overrideWithValue(source),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: PlaylistsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('稍后看'), findsWidgets);
    expect(find.text('第一部'), findsOneWidget);
    expect(find.text('第二部'), findsOneWidget);
    expect(find.text('全部播放'), findsOneWidget);
    expect(find.byTooltip('由此开始全部播放'), findsNWidgets(2));

    await tester.tap(find.byTooltip('由此开始全部播放').at(1));
    await tester.pumpAndSettle();
    expect(source.plays, [('12', false, '1')]);
  });

  testWidgets('reorder sends the new item order', (tester) async {
    final client = _PlaylistClient();
    tester.view.physicalSize = const Size(1200, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          apiClientProvider.overrideWithValue(client),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          mediaSourceProvider.overrideWithValue(_RecordingSource()),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: PlaylistsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('下移').first);
    await tester.pumpAndSettle();
    expect(client.puts.length, 1);
    expect(client.puts.first.$1, 'api/local/playlists/1/order');
    expect(client.puts.first.$2, {
      'item_ids': [12, 11],
    });
  });

  testWidgets('add-to-playlist dialog adds the item to a chosen playlist', (
    tester,
  ) async {
    final client = _PlaylistClient();
    String? picked;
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
                child: TextButton(
                  onPressed: () async {
                    picked = await showAddToPlaylistDialog(
                      context,
                      const MediaItem(id: '11', title: '第一部'),
                    );
                  },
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
    expect(find.text('稍后看'), findsOneWidget);
    await tester.tap(find.text('稍后看'));
    await tester.pumpAndSettle();
    expect(picked, '稍后看');
    expect(client.posts.length, 1);
    expect(client.posts.first.$1, 'api/local/playlists/1/items');
    expect(client.posts.first.$2, {'item_id': 11});
  });

  testWidgets('with no playlists the dialog opens the name field directly', (
    tester,
  ) async {
    final client = _EmptyPlaylistClient();
    String? picked;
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
                child: TextButton(
                  onPressed: () async {
                    picked = await showAddToPlaylistDialog(
                      context,
                      const MediaItem(id: '11', title: '第一部'),
                    );
                  },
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
    expect(find.byType(AlertDialog), findsOneWidget);
    expect(find.text('新建播放列表'), findsOneWidget);
    await tester.enterText(find.byType(EditableText), '我的新列表');
    await tester.pump();
    await tester.tap(find.text('保存'));
    await tester.pumpAndSettle();

    expect(picked, '我的新列表');
    expect(client.posts.map((p) => p.$1).toList(), [
      'api/local/playlists',
      'api/local/playlists/9/items',
    ]);
  });
}
