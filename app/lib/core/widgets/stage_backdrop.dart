import 'dart:ui' show ImageFilter;

import 'package:material_ui/material_ui.dart';

import '../image/image_cache.dart' show MeowImage;
import '../models/media.dart' show ImageRef;
import '../theme/lumen.dart';

/// The cinematic backdrop shared by the home billboard and the detail page.
///
/// The still fills the page, stays sharp through the copy block, dissolves
/// into a blurred and darkened version behind the content, and is finally
/// covered by the page colour as [scroll] advances. It is theme-aware: the
/// dark theme keeps the still dark under light copy, while the light theme
/// washes it brighter and uses dark copy.
class StageBackdrop extends StatelessWidget {
  const StageBackdrop({
    super.key,
    required this.backdrop,
    this.scroll,
    this.crossFadeKey,
    this.tint,
  });

  final ImageRef backdrop;

  /// Drives the page-colour cover that slides up over the still.
  final ScrollController? scroll;

  /// When set, changing the key cross-fades between stills (billboard slides).
  final Object? crossFadeKey;

  /// Dominant colour of the still when `library.ambient` is `follow`; the
  /// lower fade then runs through the artwork's palette instead of the plain
  /// page colour.
  final Color? tint;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final lightTheme = Theme.of(context).brightness == Brightness.light;
    // Follow the artwork's dominant colour for the long fade, ending on the
    // page colour so the content area still matches the rest of the shell.
    final fadeBase =
        tint == null ? p.canvas : Color.lerp(p.canvas, tint, 0.45)!;

    final still = SizedBox.expand(
      key: crossFadeKey == null ? null : ValueKey(crossFadeKey),
      child: Stack(
        fit: StackFit.expand,
        children: [
          // A blurred copy carries the page downwards: the content rows sit on
          // a soft version of the artwork, so a bright still never cuts across
          // them with hard shapes or an edge.
          ImageFiltered(
            imageFilter: ImageFilter.blur(
              sigmaX: LumenMaterial.blurOverlay,
              sigmaY: LumenMaterial.blurOverlay,
            ),
            child: Transform.scale(
              scale: 1.08,
              child: MeowImage(ref: backdrop, fit: BoxFit.cover),
            ),
          ),
          // The sharp still fades into the blur below the copy block.
          ShaderMask(
            blendMode: BlendMode.dstIn,
            shaderCallback: (rect) => const LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [
                Color(0xFFFFFFFF),
                Color(0xFFFFFFFF),
                Color(0x00FFFFFF),
              ],
              stops: [0, 0.55, 0.78],
            ).createShader(rect),
            child: MeowImage(ref: backdrop, fit: BoxFit.cover),
          ),
        ],
      ),
    );

    return IgnorePointer(
      child: Stack(
        fit: StackFit.expand,
        children: [
          // Sit the still a little higher; the uncovered strip at the bottom
          // is already under the dark gradient.
          Transform.translate(
            offset: const Offset(0, -24),
            child: crossFadeKey == null
                ? still
                : AnimatedSwitcher(
                    duration: const Duration(milliseconds: 650),
                    child: still,
                  ),
          ),
          // Light theme keeps the still bright: a white wash lifts it towards
          // the page and lets dark copy sit on it.
          if (lightTheme)
            DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: [
                    Colors.white.withValues(alpha: 0.10),
                    Colors.white.withValues(alpha: 0.08),
                    Colors.white.withValues(alpha: 0.04),
                    Colors.white.withValues(alpha: 0),
                  ],
                  stops: const [0, 0.45, 0.62, 0.80],
                ),
              ),
            ),
          // Ease-in fall-off: nearly clear through the hero, then deepens so
          // the content sits on the page colour rather than a bright poster.
          DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: [
                  fadeBase.withValues(alpha: 0),
                  fadeBase.withValues(alpha: 0.04),
                  fadeBase.withValues(alpha: 0.12),
                  fadeBase.withValues(alpha: 0.28),
                  fadeBase.withValues(alpha: 0.48),
                  fadeBase.withValues(alpha: 0.68),
                  fadeBase.withValues(alpha: 0.82),
                  fadeBase.withValues(alpha: 0.90),
                  fadeBase.withValues(alpha: 0.95),
                  // Land on the page colour so the fade matches the shelves.
                  p.canvas.withValues(alpha: 0.98),
                ],
                stops: const [
                  0.40,
                  0.48,
                  0.55,
                  0.62,
                  0.68,
                  0.74,
                  0.80,
                  0.86,
                  0.92,
                  1,
                ],
              ),
            ),
          ),
          // The copy veil fades out vertically below the hero so its left edge
          // never stops on a straight line above the content.
          ShaderMask(
            blendMode: BlendMode.dstIn,
            shaderCallback: (rect) => const LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [
                Color(0xFFFFFFFF),
                Color(0xFFFFFFFF),
                Color(0xFBFFFFFF),
                Color(0xF0FFFFFF),
                Color(0xD4FFFFFF),
                Color(0x9CFFFFFF),
                Color(0x4DFFFFFF),
                Color(0x00FFFFFF),
              ],
              stops: [0, 0.55, 0.62, 0.68, 0.74, 0.80, 0.86, 1],
            ).createShader(rect),
            child: DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.centerLeft,
                  end: Alignment.centerRight,
                  colors: [
                    p.canvas,
                    p.canvas.withValues(alpha: 0.90),
                    p.canvas.withValues(alpha: 0.52),
                    p.canvas.withValues(alpha: 0.06),
                    p.canvas.withValues(alpha: 0),
                  ],
                  stops: const [0, 0.16, 0.38, 0.62, 1],
                ),
              ),
            ),
          ),
          // Scrolling slides the page's own background up over the artwork,
          // so the content never runs over a bright still.
          if (scroll != null)
            AnimatedBuilder(
              animation: scroll!,
              builder: (context, _) {
                final t = scroll!.hasClients
                    ? (scroll!.offset / 560).clamp(0.0, 1.0)
                    : 0.0;
                return ColoredBox(color: p.canvas.withValues(alpha: t));
              },
            ),
        ],
      ),
    );
  }
}
