import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../image/image_cache.dart';
import '../models/media.dart';
import '../theme/tokens.dart';

/// One poster cell, following `.card` in 12-ui-component-design: 2:3 poster
/// with a 10px radius, 13px/600 title, 12px muted figures, and a 2px lift on
/// hover (220ms, ease-out).
class MediaCard extends StatefulWidget {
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
  State<MediaCard> createState() => _MediaCardState();
}

class _MediaCardState extends State<MediaCard> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final item = widget.item;
    final tokens = context.tokens;
    final figures = <String>[
      if (item.year != null) '${item.year}',
      if (item.season != null && item.episode != null)
        'S${item.season}E${item.episode}',
    ];

    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: InkWell(
        borderRadius: BorderRadius.circular(MeowTokens.radiusMd),
        onTap: widget.onTap ?? () => context.go('/item/${item.id}'),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: TweenAnimationBuilder<double>(
                tween: Tween(end: _hover ? -2 : 0),
                duration: MeowTokens.durShort,
                curve: MeowTokens.easeOut,
                builder: (context, offset, child) =>
                    Transform.translate(offset: Offset(0, offset), child: child),
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(MeowTokens.radiusMd),
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      MeowImage(
                        ref: item.poster ?? item.still,
                        width: widget.imageWidth,
                      ),
                      if (item.played)
                        Positioned(
                          top: 8,
                          right: 8,
                          child: Container(
                            width: 22,
                            height: 22,
                            decoration: BoxDecoration(
                              color: tokens.bg,
                              shape: BoxShape.circle,
                            ),
                            child: Icon(Icons.check, size: 13, color: tokens.text),
                          ),
                        ),
                      if (item.progress > 0)
                        Positioned(
                          left: 0,
                          right: 0,
                          bottom: 0,
                          child: ClipRRect(
                            borderRadius:
                                BorderRadius.circular(MeowTokens.radiusSm),
                            child: LinearProgressIndicator(
                              value: item.progress,
                              minHeight: 3,
                              backgroundColor: tokens.chip,
                              valueColor: const AlwaysStoppedAnimation(
                                MeowTokens.accent,
                              ),
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
            ),
            const SizedBox(height: MeowTokens.spaceXs),
            Text(
              item.title,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.text,
                fontSize: MeowTokens.textSm,
                fontWeight: FontWeight.w600,
              ),
            ),
            if (figures.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Row(
                  children: [
                    for (var i = 0; i < figures.length; i++) ...[
                      if (i > 0) const SizedBox(width: MeowTokens.spaceXs),
                      Text(
                        figures[i],
                        style: TextStyle(
                          color: tokens.muted,
                          fontSize: MeowTokens.textXs,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                      ),
                    ],
                  ],
                ),
              ),
          ],
        ),
      ),
    );
  }
}
