import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/features/detail/skip_markers_dialog.dart';

void main() {
  test('formatSkipTime and parseSkipTime round-trip', () {
    expect(formatSkipTime(null), '');
    expect(formatSkipTime(42), '0:42');
    expect(formatSkipTime(132), '2:12');
    expect(formatSkipTime(3723), '1:02:03');
    expect(parseSkipTime(''), isNull);
    expect(parseSkipTime('  '), isNull);
    expect(parseSkipTime('90'), 90);
    expect(parseSkipTime('2:12'), 132);
    expect(parseSkipTime('1:02:03'), 3723);
    expect(() => parseSkipTime('abc'), throwsFormatException);
    expect(() => parseSkipTime('-1'), throwsFormatException);
  });

  test('NowPlaying parses skip status', () {
    final np = NowPlaying.fromJson({
      'item_id': '1',
      'title': 'Show',
      'position': 50.0,
      'duration': 1000.0,
      'skip': {
        'intro_start': 42,
        'intro_end': 132,
        'outro_start': 2520,
        'outro_end': 2640,
        'active': 'intro',
      },
    });
    expect(np.skip, isNotNull);
    expect(np.skip!.introStart, 42);
    expect(np.skip!.introEnd, 132);
    expect(np.skip!.outroStart, 2520);
    expect(np.skip!.active, 'intro');
    expect(np.skip!.hasMarkers, isTrue);

    final plain = NowPlaying.fromJson({'item_id': '2'});
    expect(plain.skip, isNull);
  });
}
