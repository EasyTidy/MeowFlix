import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/providers.dart';

void main() {
  test('a disposing stage page does not clear another active stage page', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final overlay = container.read(stageOverlayProvider.notifier);
    final home = Object();
    final detail = Object();

    // Home mounts at the top, then detail mounts at the top. The outgoing
    // home page finishes its exit transition after detail has claimed the
    // overlay; its cleanup must not turn detail's top bar solid.
    overlay.claim(home, true);
    overlay.claim(detail, true);
    overlay.release(home);

    expect(container.read(stageOverlayProvider), isTrue);

    // Going back: home mounts again while the old detail page is still
    // exiting; detail's cleanup leaves home's overlay alone.
    overlay.claim(home, true);
    overlay.release(detail);

    expect(container.read(stageOverlayProvider), isTrue);
  });

  test('leaving detail restores the home page overlay state', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final overlay = container.read(stageOverlayProvider.notifier);
    final home = Object();
    final detail = Object();

    overlay.claim(home, true);
    overlay.claim(detail, false);
    expect(container.read(stageOverlayProvider), isFalse);

    overlay.release(detail);
    expect(
      container.read(stageOverlayProvider),
      isTrue,
      reason: 'home was still at the top',
    );

    overlay.release(home);
    expect(container.read(stageOverlayProvider), isFalse);
  });

  test('scroll updates from a covered page do not change the visible state',
      () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final overlay = container.read(stageOverlayProvider.notifier);
    final home = Object();
    final detail = Object();

    overlay.claim(home, true);
    overlay.claim(detail, true);
    overlay.update(home, false);
    expect(container.read(stageOverlayProvider), isTrue);

    overlay.release(detail);
    expect(
      container.read(stageOverlayProvider),
      isFalse,
      reason: 'the covered home page had scrolled away from the top',
    );
  });
}
