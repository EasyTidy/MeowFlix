import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../image/image_cache.dart';
import '../models/media.dart';
import '../theme/tokens.dart';

/// One poster cell. Shared by the grid pages and the home shelves, so the
/// progress bar, the truncation and the click target stay identical.
///
/// The poster fills whatever height the parent gives it: a grid cell sizes the
/// card, a shelf wraps it in a fixed [SizedBox].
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
    final tokens = context.tokens;
    final subtitle = [
      if (item.year != null) '${item.year}',
      if (item.season != null && item.episode != null)
        'S${item.season}E${item.episode}',
    ].join(' · ');

    return InkWell(
      borderRadius: BorderRadius.circular(8),
      onTap: onTap ?? () => context.go('/item/${item.id}'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: ClipRRect(
              borderRadius: BorderRadius.circular(8),
              child: Stack(
                fit: StackFit.expand,
                children: [
                  MeowImage(ref: item.poster ?? item.still, width: imageWidth),
                  if (item.played)
                    Positioned(
                      top: 6,
                      right: 6,
                      child: Container(
                        padding: const EdgeInsets.all(2),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: 0.55),
                          shape: BoxShape.circle,
                        ),
                        child: const Icon(
                          Icons.check,
                          size: 12,
                          color: Colors.white,
                        ),
                      ),
                    ),
                  if (item.progress > 0)
                    Positioned(
                      left: 0,
                      right: 0,
                      bottom: 0,
                      child: LinearProgressIndicator(
                        value: item.progress,
                        minHeight: 3,
                        backgroundColor: Colors.black26,
                        valueColor: const AlwaysStoppedAnimation(
                          MeowTokens.accent,
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            item.title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: tokens.text, fontSize: 13),
          ),
          if (subtitle.isNotEmpty)
            Text(
              subtitle,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: tokens.muted, fontSize: 11),
            ),
        ],
      ),
    );
  }
}
