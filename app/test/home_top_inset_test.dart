import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/home/home_page.dart';

void main() {
  test('top bar space is reserved only without a billboard in top-nav mode', () {
    expect(homeTopInset(hasFeatured: false, navTop: true), MeowTokens.barH);
    expect(homeTopInset(hasFeatured: true, navTop: true), 0);
    expect(homeTopInset(hasFeatured: false, navTop: false), 0);
    expect(homeTopInset(hasFeatured: true, navTop: false), 0);
  });
}
