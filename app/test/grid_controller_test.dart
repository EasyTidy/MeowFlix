import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/features/browse/grid_controller.dart';

/// Serves a fixed-size library page by page, recording how many requests the
/// grid made.
class _FakeSource implements MediaSource {
  _FakeSource(this.total);

  final int total;
  int calls = 0;
  final List<ItemQuery> queries = [];

  @override
  SourceCapabilities get caps => const SourceCapabilities();

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    calls++;
    queries.add(query);
    final start = query.offset;
    final end = (start + query.limit).clamp(0, total);
    return Page<MediaItem>(
      items: [
        for (var i = start; i < end; i++)
          MediaItem(id: '$i', title: 'Item $i'),
      ],
      total: total,
      offset: start,
    );
  }

  @override
  Future<HomeFeed> home() async => HomeFeed.empty;

  @override
  Future<MediaItem?> item(String id) async => null;

  @override
  Future<MediaDetail?> detail(String id) async => null;

  @override
  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId}) async =>
      const [];

  @override
  Future<List<MediaItem>> collections() async => const [];

  @override
  Future<MediaCollection?> collection(String id) async => null;

  @override
  Future<MediaInfo> mediaInfo(String id, {String? path}) async =>
      const MediaInfo();

  @override
  Future<List<MediaItem>> search(
    String query, {
    bool byPerson = false,
    Set<String> kinds = allMediaKinds,
  }) async =>
      const [];

  @override
  Future<MediaItem> createCollection(String name) async =>
      throw UnsupportedError('unused');

  @override
  Future<void> renameCollection(String id, String name) async =>
      throw UnsupportedError('unused');

  @override
  Future<void> deleteCollection(String id) async =>
      throw UnsupportedError('unused');

  @override
  Future<void> addToCollection(String id, String itemId) async =>
      throw UnsupportedError('unused');

  @override
  Future<void> removeFromCollection(String id, String itemId) async =>
      throw UnsupportedError('unused');

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    bool fromHere = false,
    String? playlistId,
    String? path,
    int audio = 0,
  }) async {}

  @override
  Future<void> playstate(String command, {double position = 0}) async {}

  @override
  Future<void> setWatched(String id, bool watched) async {}

  @override
  Future<void> clearProgress(String id) async {}

  @override
  Future<void> setFavorite(String id, bool favorite) async {}

  @override
  Future<void> deleteItem(String id) async {}

  @override
  Uri imageUrl(ImageRef ref, {int? width}) => Uri.parse('http://localhost/x');
}

void main() {
  ProviderContainer containerFor(MediaSource source) {
    final container = ProviderContainer(
      overrides: [mediaSourceProvider.overrideWithValue(source)],
    );
    addTearDown(container.dispose);
    return container;
  }

  const query = BrowseQuery(kind: 'movies');

  test('loads the first page when the grid is built', () async {
    final source = _FakeSource(150);
    final container = containerFor(source);

    container.read(browseGridProvider(query));
    await pumpEventQueue();

    final state = container.read(browseGridProvider(query));
    expect(state.items.length, 60);
    expect(state.total, 150);
    expect(state.loading, isFalse);
    expect(source.calls, 1);
    expect(source.queries.single.offset, 0);
  });

  test('appends pages until the total is reached', () async {
    final source = _FakeSource(150);
    final container = containerFor(source);
    final notifier = container.read(browseGridProvider(query).notifier);

    await pumpEventQueue();
    await notifier.loadMore();
    expect(container.read(browseGridProvider(query)).items.length, 120);

    await notifier.loadMore();
    final state = container.read(browseGridProvider(query));
    expect(state.items.length, 150);
    expect(state.exhausted, isTrue);

    // One more call must not hit the endpoint.
    final before = source.calls;
    await notifier.loadMore();
    expect(source.calls, before);
  });

  test('accumulates a 5,000 item library in 84 requests', () async {
    final source = _FakeSource(5000);
    final container = containerFor(source);
    final notifier = container.read(browseGridProvider(query).notifier);

    await pumpEventQueue();
    var guard = 0;
    while (!container.read(browseGridProvider(query)).exhausted) {
      await notifier.loadMore();
      if (++guard > 200) fail('loadMore did not converge');
    }

    final state = container.read(browseGridProvider(query));
    expect(state.items.length, 5000);
    expect(state.total, 5000);
    expect(source.calls, 84);
  });

  test('queues a refresh that arrives during an in-flight page', () async {
    final source = _SlowSource();
    final container = containerFor(source);
    final provider = browseGridProvider(query);
    final sub = container.listen(provider, (_, _) {});
    addTearDown(sub.close);

    // build() starts the first page in a microtask.
    await pumpEventQueue();
    expect(source.requests, hasLength(1));

    // The library event arrives while that request is still pending.
    await container.read(provider.notifier).refresh();
    source.requests[0].complete(
      const Page<MediaItem>(
        items: [MediaItem(id: 'old', title: 'old')],
        total: 1,
      ),
    );

    // The queued refresh must start a second request instead of being lost.
    await pumpEventQueue();
    expect(source.requests.length, 2);
    source.requests[1].complete(
      const Page<MediaItem>(
        items: [MediaItem(id: 'new', title: 'new')],
        total: 1,
      ),
    );
    await pumpEventQueue();

    expect(container.read(provider).items.single.id, 'new');
  });

  test('reloads when the active media source changes', () async {
    final local = _FakeSource(0);
    final server = _FakeSource(3);
    final second = NotifierProvider<_SwapNotifier, bool>(_SwapNotifier.new);
    final container = ProviderContainer(
      overrides: [
        mediaSourceProvider.overrideWith(
          (ref) => ref.watch(second) ? server : local,
        ),
      ],
    );
    addTearDown(container.dispose);

    final provider = browseGridProvider(query);
    final sub = container.listen(provider, (_, _) {});
    addTearDown(sub.close);
    container.read(provider);
    await pumpEventQueue();
    expect(container.read(provider).items, isEmpty);
    expect(local.calls, 1);

    container.read(second.notifier).toggle();
    await pumpEventQueue();

    final state = container.read(provider);
    expect(state.items, hasLength(3));
    expect(server.calls, 1);
  });

  test('keeps items and reports the error when a page fails', () async {
    final source = _FailingSource();
    final container = containerFor(source);

    container.read(browseGridProvider(query));
    await pumpEventQueue();

    final state = container.read(browseGridProvider(query));
    expect(state.items, isEmpty);
    expect(state.error, contains('boom'));
  });
}

class _SwapNotifier extends Notifier<bool> {
  @override
  bool build() => false;

  void toggle() => state = !state;
}

class _SlowSource extends _FakeSource {
  _SlowSource() : super(0);

  final List<Completer<Page<MediaItem>>> requests = [];

  @override
  Future<Page<MediaItem>> items(ItemQuery query) {
    final completer = Completer<Page<MediaItem>>();
    requests.add(completer);
    return completer.future;
  }
}

class _FailingSource extends _FakeSource {
  _FailingSource() : super(0);

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    throw Exception('boom');
  }
}
