import 'dart:ui' show ImageFilter;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../providers.dart';
import '../theme/lumen.dart';

/// Frosts the page behind a dialog so its translucent surface reads as glass
/// over the window's Mica material. Inert when Mica is off or unsupported,
/// where the dialog stays a plain opaque sheet.
///
/// The blur is a sibling behind [child] rather than an ancestor, so the
/// dialog's own Material and its shadow are not clipped by the filter.
class MicaDialogSurface extends ConsumerWidget {
  const MicaDialogSurface({
    super.key,
    required this.child,
    this.borderRadius = LumenRadius.rLg,
  });

  final Widget child;
  final BorderRadius borderRadius;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (!ref.watch(micaEnabledProvider)) return child;
    return Stack(
      children: [
        Positioned.fill(
          child: ClipRRect(
            borderRadius: borderRadius,
            child: BackdropFilter(
              filter: ImageFilter.blur(
                sigmaX: LumenMaterial.blurNav,
                sigmaY: LumenMaterial.blurNav,
              ),
              child: const SizedBox.expand(),
            ),
          ),
        ),
        child,
      ],
    );
  }
}
