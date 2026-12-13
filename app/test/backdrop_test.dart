import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/window/backdrop.dart';

void main() {
  test('Mica requires Windows 11 22H2 (build 22621)', () {
    expect(WindowBackdrop.supportsMicaVersion('Windows 10.0.22621'), isTrue);
    expect(WindowBackdrop.supportsMicaVersion('Windows 11 10.0.26300'), isTrue);
    expect(WindowBackdrop.supportsMicaVersion('Windows 10.0.22000'), isFalse);
    expect(WindowBackdrop.supportsMicaVersion('Windows 10.0.19045'), isFalse);
    expect(WindowBackdrop.supportsMicaVersion('macOS 14.0'), isFalse);
    expect(WindowBackdrop.supportsMicaVersion(''), isFalse);
  });

  test('localised Windows version strings are parsed by build number', () {
    // Dart 3.14 reports these on Chinese Windows; the dots in 10.0 are
    // followed by "(Build ...)" rather than the build number.
    expect(
      WindowBackdrop.supportsMicaVersion('"Windows 11 专业版" 10.0 (Build 26300)'),
      isTrue,
    );
    expect(
      WindowBackdrop.supportsMicaVersion(
        '"Windows 10 家庭中文版" 10.0 (Build 19045)',
      ),
      isFalse,
    );
  });
}
