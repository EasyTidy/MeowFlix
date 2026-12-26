import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/bootstrap/bootstrap.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/events/event_stream.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';

final _eventControllerProvider = Provider<EventStreamController>(
  (ref) => EventStreamController(ref, ref.watch(sessionProvider)),
  dependencies: [
    sessionProvider,
    configProvider,
    homeFeedProvider,
    localShelvesProvider,
    detailProvider,
  ],
);

/// Counts how often the home feed is refetched after a config event.
class _CountingSource extends EmptyMediaSource {
  int homeCalls = 0;

  @override
  Future<HomeFeed> home() async {
    homeCalls++;
    return HomeFeed.empty;
  }
}

void main() {
  test('config events invalidate the home feed', () async {
    final source = _CountingSource();
    final session = Session(
      client: ApiClient(baseUrl: 'http://test/', language: 'zh'),
      baseUrl: 'http://test/',
      apiLevel: 1,
      configPath: '',
    );
    final container = ProviderContainer(
      overrides: [
        sessionProvider.overrideWithValue(session),
        mediaSourceProvider.overrideWithValue(source),
      ],
    );
    addTearDown(container.dispose);

    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 1);

    final controller = container.read(_eventControllerProvider);
    controller.dispatch(const DaemonEvent('config', {}));
    await Future<void>.delayed(Duration.zero);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 2);
  });
}
