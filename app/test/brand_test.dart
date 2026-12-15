import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/brand.dart';

void main() {
  test('maps every daemon logo style to its own asset', () {
    for (final style in brandLogoStyles) {
      expect(brandLogoAsset(style), 'assets/logos/logo-$style.png');
    }
  });

  test('falls back to the default logo for an unknown style', () {
    expect(brandLogoAsset(''), 'assets/logos/logo-classic.png');
    expect(brandLogoAsset('kawaii'), 'assets/logos/logo-classic.png');
  });

  testWidgets('BrandLogo paints the asset for the style it was given',
      (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Center(child: BrandLogo(size: 24, style: 'night')),
      ),
    );

    final image = tester.widget<Image>(find.byType(Image));
    expect((image.image as AssetImage).assetName, 'assets/logos/logo-night.png');
    expect(tester.getSize(find.byType(Image)), const Size(24, 24));
  });
}
