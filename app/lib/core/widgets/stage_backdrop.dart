import 'dart:async';
import 'dart:ui' as ui;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../image/image_cache.dart' show MeowImage, imageCacheProvider;
import '../models/media.dart' show ImageRef;
import '../providers.dart' show mediaSourceProvider;
import '../theme/lumen.dart';

/// The cinematic backdrop shared by the home billboard and the detail page.
///
/// The still fills the page, stays sharp through the copy block, dissolves
/// into a blurred and darkened version behind the content, and is finally
/// covered by the page colour as [scroll] advances. It is theme-aware: the
/// dark theme keeps the still dark under light copy, while the light theme
/// washes it brighter and uses dark copy.
///
/// Memory note (docs/zh-CN/13-ui-memory-footprint.md): rendering the blur and
/// the alpha ramps with `ImageFiltered` + `ShaderMask` on the live tree created
/// three full-window offscreen layers (~750 MB of GPU/shared memory on
/// Impeller/GLES). Instead, the blurred + alpha-ramped copy is baked once into
/// a ~360 px wide image off-screen and the text veil into a 128×128 image; both
/// are simply stretched by the painter. The result looks the same but the
/// window-sized saveLayers are gone.
class StageBackdrop extends ConsumerStatefulWidget {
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
  ConsumerState<StageBackdrop> createState() => _StageBackdropState();
}

class _StageBackdropState extends ConsumerState<StageBackdrop> {
  /// Blurred copy with the "sharp at the top, transparent by 78%" alpha ramp
  /// already baked in. At ~360 px wide its whole point is that it is cheap;
  /// it is stretched over the window by [RawImage].
  ui.Image? _soft;
  ImageRef? _softRef;
  double? _softWidth;

  /// Which artwork a bake is currently in flight for, so repeated dependency
  /// updates (resizes, theme animation) do not stack identical work.
  ImageRef? _loadingRef;
  double? _loadingWidth;

  /// The copy veil (horizontal canvas gradient × vertical fade) baked into a
  /// small image. It replaces the second full-window `ShaderMask`.
  ui.Image? _veil;
  Color? _veilColor;
  double? _veilStrength;

  int _generation = 0;

  /// Baked artwork width in physical pixels. The stretch factor is high, but
  /// the layer is blurred by definition, so the upscale is invisible.
  static const int _softWidthPx = 360;
  static const int _veilPx = 128;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final canvas = LumenPalette.of(context).canvas;
    // The dark theme wants a deep black veil; the same opacity as a near-white
    // veil would wash the artwork out, so the light theme runs it thinner.
    final strength =
        Theme.of(context).brightness == Brightness.light ? 0.62 : 1.0;
    if (_veilColor != canvas || _veilStrength != strength) {
      _veilColor = canvas;
      _veilStrength = strength;
      final old = _veil;
      _veil = _bakeVeil(canvas, strength);
      _disposeLater(old);
    }
    _refreshSoft();
  }

  @override
  void didUpdateWidget(StageBackdrop oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.backdrop != widget.backdrop) _refreshSoft();
  }

  @override
  void dispose() {
    _generation++;
    _soft?.dispose();
    _veil?.dispose();
    super.dispose();
  }

  void _refreshSoft() {
    final target = widget.backdrop;
    final screen = MediaQuery.sizeOf(context);
    final sameWidth = _softWidth != null &&
        (_softWidth! - screen.width).abs() < 12;
    if (target == _softRef && _soft != null && sameWidth) return;
    if (target == _loadingRef &&
        _loadingWidth != null &&
        (_loadingWidth! - screen.width).abs() < 12) {
      return;
    }

    _loadingRef = target;
    _loadingWidth = screen.width;
    final generation = ++_generation;
    _bakeSoft(target, screen).then((image) {
      if (!mounted || generation != _generation) {
        image?.dispose();
        return;
      }
      if (image == null) {
        if (_loadingRef == target) {
          _loadingRef = null;
          _loadingWidth = null;
        }
        return;
      }
      final old = _soft;
      setState(() {
        _soft = image;
        _softRef = target;
        _softWidth = screen.width;
        _loadingRef = null;
        _loadingWidth = null;
      });
      _disposeLater(old);
    });
  }

  /// Decodes the artwork small, blurs it and bakes a vertical alpha ramp into
  /// the result. Both operations happen on a 360 px canvas, so the offscreen
  /// allocation is measured in kilobytes instead of window-sized bytes.
  Future<ui.Image?> _bakeSoft(ImageRef imageRef, Size screen) async {
    final source = ref.read(mediaSourceProvider);
    final uri = source.imageUrl(imageRef, width: _softWidthPx);
    final bytes = await ref.read(imageCacheProvider).load(uri);
    if (bytes == null) return null;

    final codec =
        await ui.instantiateImageCodec(bytes, targetWidth: _softWidthPx);
    final frame = await codec.getNextFrame();
    codec.dispose();
    final decoded = frame.image;

    final width = _softWidthPx;
    final height =
        (width * screen.height / screen.width).round().clamp(1, 2048);
    final rect = Rect.fromLTWH(0, 0, width.toDouble(), height.toDouble());
    // Keep the on-screen blur amount roughly equal to the old sigma 32 at a
    // ~1280 px wide window.
    final sigma =
        (LumenMaterial.blurOverlay * width / screen.width).clamp(4.0, 18.0);

    // Pass 1: blur. The layer is larger than the final image and is cropped by
    // toImage, so the filter never samples transparent pixels at the edge
    // (the old tree got the same headroom from Transform.scale(1.08)).
    final margin = sigma * 4;
    final bleed = Rect.fromLTRB(
      -margin,
      -margin,
      width + margin,
      height + margin,
    );
    final blurRecorder = ui.PictureRecorder();
    final blurCanvas = Canvas(blurRecorder);
    blurCanvas.saveLayer(
      bleed,
      Paint()..imageFilter = ui.ImageFilter.blur(sigmaX: sigma, sigmaY: sigma),
    );
    paintImage(
      canvas: blurCanvas,
      rect: bleed,
      image: decoded,
      fit: BoxFit.cover,
      filterQuality: FilterQuality.low,
    );
    blurCanvas.restore();
    final blurPicture = blurRecorder.endRecording();
    final blurred = await blurPicture.toImage(width, height);
    blurPicture.dispose();
    decoded.dispose();

    // Pass 2: the sharp still used to be masked down to nothing by 78%;
    // baking the inverse ramp into the blurred copy over the (unmasked) sharp
    // image is the same cross-fade without the ShaderMask layer. This mask is
    // applied after the blur so the dissolve band stays as crisp as before.
    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder);
    canvas.saveLayer(rect, Paint());
    canvas.drawImageRect(
      blurred,
      Rect.fromLTWH(0, 0, blurred.width.toDouble(), blurred.height.toDouble()),
      rect,
      Paint(),
    );
    canvas.drawRect(
      rect,
      Paint()
        ..blendMode = BlendMode.dstIn
        ..shader = ui.Gradient.linear(
          Offset.zero,
          Offset(0, height.toDouble()),
          const [Color(0x00000000), Color(0x00000000), Color(0xFFFFFFFF)],
          const [0.0, 0.55, 0.78],
        ),
    );
    canvas.restore();

    final picture = recorder.endRecording();
    final image = await picture.toImage(width, height);
    picture.dispose();
    blurred.dispose();
    return image;
  }

  /// Product of the horizontal canvas gradient and its vertical fade-out.
  /// A linear gradient cannot express the product, so it is rasterised once
  /// into a small image whenever the page colour changes.
  ui.Image _bakeVeil(Color color, double strength) {
    const extent = 128.0;
    const rect = Rect.fromLTRB(0, 0, extent, extent);
    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder);
    canvas.saveLayer(rect, Paint());
    canvas.drawRect(
      rect,
      Paint()
        ..shader = ui.Gradient.linear(
          Offset.zero,
          const Offset(extent, 0),
          [
            color.withValues(alpha: strength),
            color.withValues(alpha: 0.90 * strength),
            color.withValues(alpha: 0.52 * strength),
            color.withValues(alpha: 0.06 * strength),
            color.withValues(alpha: 0),
          ],
          const [0.0, 0.16, 0.38, 0.62, 1.0],
        ),
    );
    canvas.drawRect(
      rect,
      Paint()
        ..blendMode = BlendMode.dstIn
        ..shader = ui.Gradient.linear(
          Offset.zero,
          const Offset(0, extent),
          const [
            Color(0xFFFFFFFF),
            Color(0xFFFFFFFF),
            Color(0xFBFFFFFF),
            Color(0xF0FFFFFF),
            Color(0xD4FFFFFF),
            Color(0x9CFFFFFF),
            Color(0x4DFFFFFF),
            Color(0x00000000),
          ],
          const [0.0, 0.55, 0.62, 0.68, 0.74, 0.80, 0.86, 1.0],
        ),
    );
    canvas.restore();
    final picture = recorder.endRecording();
    final image = picture.toImageSync(_veilPx, _veilPx);
    picture.dispose();
    return image;
  }

  /// Disposes a replaced image after any in-flight cross-fade has finished;
  /// disposing it immediately would trip the outgoing `AnimatedSwitcher` child.
  static void _disposeLater(ui.Image? image) {
    if (image == null) return;
    Timer(const Duration(milliseconds: 1200), image.dispose);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final lightTheme = Theme.of(context).brightness == Brightness.light;
    // Follow the artwork's dominant colour for the long fade, ending on the
    // page colour so the content area still matches the rest of the shell.
    final tint = widget.tint;
    final fadeBase =
        tint == null ? p.canvas : Color.lerp(p.canvas, tint, 0.45)!;

    // During a billboard cross-fade the outgoing slide keeps its own baked
    // copy; only paint this one when it belongs to the current artwork.
    final soft = _softRef == widget.backdrop ? _soft : null;

    final still = SizedBox.expand(
      key: widget.crossFadeKey == null
          ? null
          : ValueKey(widget.crossFadeKey),
      child: Stack(
        fit: StackFit.expand,
        children: [
          // Sharp still. It is no longer masked: the baked copy fades in on
          // top of it from 55% and is fully opaque by 78%.
          MeowImage(ref: widget.backdrop, fit: BoxFit.cover),
          if (soft != null)
            RawImage(
              image: soft,
              fit: BoxFit.fill,
              filterQuality: FilterQuality.low,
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
            child: widget.crossFadeKey == null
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
                    Colors.white.withValues(alpha: 0.05),
                    Colors.white.withValues(alpha: 0.04),
                    Colors.white.withValues(alpha: 0.02),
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
          // The copy veil, baked into a small image instead of a full-window
          // ShaderMask. It fades out vertically below the hero so its left
          // edge never stops on a straight line above the content.
          if (_veil != null)
            Positioned.fill(
              child: RawImage(
                image: _veil,
                fit: BoxFit.fill,
                filterQuality: FilterQuality.low,
              ),
            ),
          // Scrolling slides the page's own background up over the artwork,
          // so the content never runs over a bright still.
          if (widget.scroll != null)
            AnimatedBuilder(
              animation: widget.scroll!,
              builder: (context, _) {
                final t = widget.scroll!.hasClients
                    ? (widget.scroll!.offset / 560).clamp(0.0, 1.0)
                    : 0.0;
                return ColoredBox(color: p.canvas.withValues(alpha: t));
              },
            ),
        ],
      ),
    );
  }
}
