import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../models/media.dart';
import 'lumen.dart';

/// One poster cell. Shared by the grid pages and the home shelves; the Lumen
/// card keeps the 2:3 ratio, radius 14, outside title and 2px progress bar in
/// one place. The poster fills whatever height the parent gives it.
class MediaCard extends StatelessWidget {
  const MediaCard({
    super.key,
    required this.item,
    this.imageWidth = 180,
    this.onTap,
  });

  final MediaItem item;

  /// Logical width used as the decode hint; bigger cells ask for bigger bytes.
  final double imageWidth;

  /// Defaults to opening the detail page.
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final subtitle = [
      if (item.year != null) '${item.year}',
      if (item.season != null && item.episode != null)
        'S${item.season}E${item.episode}',
    ].join(' · ');

    return LumenPosterCard(
      title: item.title,
      subtitle: subtitle.isEmpty ? null : subtitle,
      ref: item.poster ?? item.still,
      progress: item.progress,
      played: item.played,
      imageWidth: imageWidth,
      onTap: onTap ?? () => context.go('/item/${item.id}'),
    );
  }
}
