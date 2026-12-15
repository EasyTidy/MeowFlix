import 'package:material_ui/material_ui.dart';

/// The logo styles the daemon ships (`tray.icon`: classic | line | night |
/// screen | dev). The desktop shell mirrors the tray icon so the two never
/// disagree; a development build reports "dev".
const brandLogoStyles = ['classic', 'line', 'night', 'screen', 'dev'];

/// The asset for [style], falling back to the default logo for anything the
/// daemon reports that this build does not know about.
String brandLogoAsset(String style) =>
    'assets/logos/logo-${brandLogoStyles.contains(style) ? style : brandLogoStyles.first}.png';

/// The project logo. The four styles carry their own shape and background, so
/// nothing is clipped here; the caller only picks the size.
class BrandLogo extends StatelessWidget {
  const BrandLogo({super.key, this.size = 16, this.style = 'classic'});

  final double size;
  final String style;

  @override
  Widget build(BuildContext context) {
    return Image.asset(
      brandLogoAsset(style),
      width: size,
      height: size,
      filterQuality: FilterQuality.medium,
    );
  }
}
