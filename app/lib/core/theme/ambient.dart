import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../image/image_cache.dart';
import '../models/media.dart';
import '../providers.dart'
    show effectiveThemeProvider, mediaSourceProvider, sessionProvider;

/// Samples the colour the page fades into behind an artwork.
///
/// The old page did this on a canvas: downscale the backdrop, average the
/// pixels, then keep only the hue at a fixed dark (or light) lightness. The
/// raw average of a dark film still is nearly black, which made "follow
/// artwork" look like nothing was happening; normalising in HSL keeps the
/// artwork's hue while giving the fade enough presence to see.
///
/// Near-black (letterbox bars) and near-white (title artwork) pixels are
/// skipped; mid-tones count the most, so a bright sky does not wash the hue
/// out.
Color? ambientColorFromRgba(
  Uint8List pixels, {
  required int width,
  required int height,
  int stride = 4,
  bool light = false,
}) {
  if (width <= 0 || height <= 0 || stride < 3) return null;
  var r = 0.0, g = 0.0, b = 0.0, weight = 0.0;
  for (var y = 0; y < height; y++) {
    for (var x = 0; x < width; x++) {
      final i = (y * width + x) * stride;
      if (i + 2 >= pixels.length) break;
      final pr = pixels[i] / 255.0;
      final pg = pixels[i + 1] / 255.0;
      final pb = pixels[i + 2] / 255.0;
      final luma = 0.2126 * pr + 0.7152 * pg + 0.0722 * pb;
      if (luma < 0.05 || luma > 0.97) continue;
      final w = 1 - (luma - 0.45).abs();
      r += pr * w;
      g += pg * w;
      b += pb * w;
      weight += w;
    }
  }
  if (weight == 0) return null;
  final average = Color.fromARGB(
    255,
    (r / weight * 255).round().clamp(0, 255),
    (g / weight * 255).round().clamp(0, 255),
    (b / weight * 255).round().clamp(0, 255),
  );
  // Mute the hue and pin the lightness, like the old page's ambient palette.
  final hsl = HSLColor.fromColor(average);
  return hsl
      .withSaturation((hsl.saturation * 0.6).clamp(0.10, 0.32))
      .withLightness(light ? 0.88 : 0.185)
      .toColor();
}

/// The sampled colour of one artwork, cached per image.
///
/// The daemon already hands out a sized proxy URL, so this hits the same bytes
/// the visible backdrop loads: no second download for the same picture.
final ambientColorProvider =
    FutureProvider.family<Color?, ImageRef>((ref, image) async {
  final source = ref.watch(mediaSourceProvider);
  final cache = ref.watch(imageCacheProvider);
  final light =
      ref.watch(effectiveThemeProvider).brightness == Brightness.light;
  final uri = source.imageUrl(image);
  final bytes = await cache.load(uri);
  if (bytes == null || bytes.isEmpty) return null;
  try {
    // 40px is enough for an average and keeps decoding off the frame budget.
    final codec = await ui.instantiateImageCodec(bytes, targetWidth: 40);
    final frame = await codec.getNextFrame();
    final width = frame.image.width;
    final height = frame.image.height;
    final data =
        await frame.image.toByteData(format: ui.ImageByteFormat.rawRgba);
    frame.image.dispose();
    codec.dispose();
    if (data == null) return null;
    return ambientColorFromRgba(
      data.buffer.asUint8List(),
      width: width,
      height: height,
      light: light,
    );
  } catch (_) {
    // A broken image must not take the page down; fall back to the plain bg.
    return null;
  }
  // Declared explicitly: the app overrides sessionProvider in main(), and
  // Riverpod refuses to read a provider underneath an overridden ancestor
  // unless the dependency is spelled out here.
}, dependencies: [
  mediaSourceProvider,
  imageCacheProvider,
  sessionProvider,
  effectiveThemeProvider,
]);
