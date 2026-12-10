import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/providers.dart';

void main() {
  test('parses the config document fields and sections', () {
    final doc = ConfigDocument.fromJson(const {
      'config': {
        'ui': {'enabled': true, 'theme': 'dark'},
      },
      'exists': true,
      'revision': 'r1',
    });
    expect(doc.exists, isTrue);
    expect(doc.revision, 'r1');
    expect(doc.section('ui')['theme'], 'dark');
    expect(doc.section('missing'), isEmpty);
  });

  test('a pushed config document skips the HTTP fetch', () async {
    final container = ProviderContainer();
    addTearDown(container.dispose);

    const doc = ConfigDocument(
      config: {
        'ui': {'enabled': true},
      },
      exists: true,
      revision: 'pushed',
    );
    container.read(configDocProvider.notifier).apply(doc);

    // apiClientProvider would throw (no session override); reaching it would
    // fail this test, so success proves the pushed document was used.
    final got = await container.read(configProvider.future);
    expect(got.revision, 'pushed');
    expect(got.section('ui')['enabled'], isTrue);
  });
}
