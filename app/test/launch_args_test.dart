import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/bootstrap/bootstrap.dart';

void main() {
  test('parses --dev for an isolated development window', () {
    final dev = LaunchArgs.parse(['--config', 'meowflix-dev.yaml', '--dev']);
    expect(dev.dev, isTrue);
    expect(dev.configPath, 'meowflix-dev.yaml');

    final release = LaunchArgs.parse(['--config', 'meowflix.yaml']);
    expect(release.dev, isFalse);
  });
}
