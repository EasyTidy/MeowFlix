import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/theme/page_chrome.dart';

void main() {
  test('routes map to page kinds', () {
    expect(pageKindFor('/home'), PageKind.home);
    expect(pageKindFor('/'), PageKind.home);
    expect(pageKindFor('/movies'), PageKind.list);
    expect(pageKindFor('/genre/动作'), PageKind.list);
    expect(pageKindFor('/item/42'), PageKind.detail);
    expect(pageKindFor('/search?q=x'), PageKind.search);
    expect(pageKindFor('/settings/playback'), PageKind.settings);
    expect(pageKindFor('/unknown'), PageKind.other);
  });
}
