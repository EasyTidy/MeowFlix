// Lumen 小件：徽标 / 评分 / 开关 / 滑杆 / 海报卡 / 骨架屏
//
// 这些是"缝合"控件，单独拿出来是为了让海报墙、详情页不必重复写样式。

import 'package:material_ui/material_ui.dart';

import '../theme/lumen_tokens.dart';
import '../theme/lumen_theme.dart';

/// 角标：4K / HDR / 新 / 会员。描边款，不抢画面。
class LumenBadge extends StatelessWidget {
  const LumenBadge(this.label, {super.key, this.tone = LumenBadgeTone.outline});

  final String label;
  final LumenBadgeTone tone;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final (bg, fg, border) = switch (tone) {
      LumenBadgeTone.outline => (Colors.transparent, p.textSecondary, p.hairlineStrong),
      LumenBadgeTone.gold => (p.accentSoft, p.accent, Colors.transparent),
      LumenBadgeTone.solid => (Colors.black.withValues(alpha: 0.55), Colors.white, Colors.transparent),
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(3),
        border: Border.all(color: border, width: 1),
      ),
      child: Text(label,
          style: LumenType.caption.copyWith(
              fontSize: 9.5,
              height: 1.25,
              letterSpacing: 0.7,
              fontWeight: FontWeight.w700,
              color: fg)),
    );
  }
}

enum LumenBadgeTone { outline, gold, solid }

/// 评分：一颗金星 + 数字，后面跟灰色满分。不用五颗星，海报墙太吵。
class LumenRating extends StatelessWidget {
  const LumenRating(
      {super.key, required this.score, this.max = 10, this.compact = false});

  final double score;
  final num max;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(Icons.star_rounded, size: compact ? 13 : 15, color: p.accent),
        const SizedBox(width: 3),
        Text(score.toStringAsFixed(1),
            style: (compact ? LumenType.caption : LumenType.numeric).copyWith(
                color: p.textPrimary, fontWeight: FontWeight.w600)),
        if (!compact)
          Text(' / $max',
              style: LumenType.caption.copyWith(color: p.textTertiary)),
      ],
    );
  }
}

/// 开关：38×22，轨道选中金色，拇指白色带 1px 阴影。
class LumenSwitch extends StatelessWidget {
  const LumenSwitch({super.key, required this.value, required this.onChanged});

  final bool value;
  final ValueChanged<bool> onChanged;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      onTap: () => onChanged(!value),
      child: AnimatedContainer(
        duration: LumenMotion.base,
        curve: LumenMotion.emphasized,
        width: 40,
        height: 24,
        padding: const EdgeInsets.all(2),
        decoration: BoxDecoration(
          color: value ? p.accent : p.overlay,
          borderRadius: LumenRadius.rFull,
          border: Border.all(color: value ? p.accent : p.hairlineStrong),
        ),
        child: AnimatedAlign(
          duration: LumenMotion.base,
          curve: LumenMotion.emphasized,
          alignment: value ? Alignment.centerRight : Alignment.centerLeft,
          child: Container(
            width: 20,
            height: 20,
            decoration: const BoxDecoration(
              color: Colors.white,
              shape: BoxShape.circle,
              boxShadow: LumenShadow.e1,
            ),
          ),
        ),
      ),
    );
  }
}

/// 播放进度：已看金色、缓冲灰白、剩余暗。
class LumenProgressBar extends StatelessWidget {
  const LumenProgressBar({
    super.key,
    required this.value,
    this.buffered = 0,
    this.height = 3,
    this.showKnob = false,
  });

  final double value;
  final double buffered;
  final double height;
  final bool showKnob;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return LayoutBuilder(
      builder: (context, c) {
        final w = c.maxWidth;
        return SizedBox(
          height: showKnob ? height + 8 : height,
          child: Stack(
            alignment: Alignment.centerLeft,
            children: [
              Container(
                height: height,
                decoration: BoxDecoration(
                  color: p.textPrimary.withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(2),
                ),
              ),
              Container(
                width: w * buffered.clamp(0, 1),
                height: height,
                decoration: BoxDecoration(
                  color: p.textPrimary.withValues(alpha: 0.32),
                  borderRadius: BorderRadius.circular(2),
                ),
              ),
              Container(
                width: w * value.clamp(0, 1),
                height: height,
                decoration: BoxDecoration(
                  color: p.accent,
                  borderRadius: BorderRadius.circular(2),
                ),
              ),
              if (showKnob)
                Positioned(
                  left: (w * value.clamp(0, 1)) - 6,
                  child: Container(
                    width: 12,
                    height: 12,
                    decoration: BoxDecoration(
                      color: p.accent,
                      shape: BoxShape.circle,
                      boxShadow: LumenShadow.e1,
                    ),
                  ),
                ),
            ],
          ),
        );
      },
    );
  }
}

/// 海报卡：2:3 比例、圆角 14、底部渐变标题、右上角角标。
/// hover 时整体上浮 2px 并加深阴影（桌面/web 才有 hover）。
class LumenPosterCard extends StatefulWidget {
  const LumenPosterCard({
    super.key,
    required this.title,
    this.meta,
    this.imageUrl,
    this.badges = const [],
    this.progress,
    this.onTap,
    this.width = LumenSizes.posterWidth,
  });

  final String title;
  final String? meta;
  final String? imageUrl;
  final List<String> badges;
  final double? progress;
  final VoidCallback? onTap;
  final double width;

  @override
  State<LumenPosterCard> createState() => _LumenPosterCardState();
}

class _LumenPosterCardState extends State<LumenPosterCard> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.base,
          curve: LumenMotion.standard,
          width: widget.width,
          transform: Matrix4.translationValues(0, _hover ? -2 : 0, 0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              AspectRatio(
                aspectRatio: LumenSizes.posterRatio,
                child: ClipRRect(
                  borderRadius: LumenRadius.rMd,
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      if (widget.imageUrl != null)
                        Image.network(widget.imageUrl!, fit: BoxFit.cover)
                      else
                        Container(color: p.raised),
                      // 底部压暗，标题叠在海报外，这里只做角标
                      if (widget.badges.isNotEmpty)
                        Positioned(
                          left: 8,
                          top: 8,
                          child: Row(
                            children: [
                              for (final b in widget.badges)
                                Padding(
                                  padding: const EdgeInsets.only(right: 4),
                                  child: LumenBadge(b, tone: LumenBadgeTone.solid),
                                ),
                            ],
                          ),
                        ),
                      if (widget.progress != null)
                        Align(
                          alignment: Alignment.bottomCenter,
                          child: LumenProgressBar(value: widget.progress!, height: 2),
                        ),
                    ],
                  ),
                ),
              ),
              const SizedBox(height: LumenSpace.sm),
              Text(widget.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.label.copyWith(
                      fontSize: 13.5,
                      color: _hover ? p.accent : p.textPrimary)),
              if (widget.meta != null) ...[
                const SizedBox(height: 2),
                Text(widget.meta!,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: LumenType.caption.copyWith(color: p.textTertiary)),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

/// 骨架屏：海报加载中，一道 1.6s 循环的斜向高光。
class LumenSkeleton extends StatefulWidget {
  const LumenSkeleton({
    super.key,
    this.width = double.infinity,
    this.height = 180,
    this.radius = LumenRadius.md,
  });

  final double width;
  final double height;
  final double radius;

  @override
  State<LumenSkeleton> createState() => _LumenSkeletonState();
}

class _LumenSkeletonState extends State<LumenSkeleton>
    with SingleTickerProviderStateMixin {
  late final _c = AnimationController(
      vsync: this, duration: const Duration(milliseconds: 1600))
    ..repeat();

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return AnimatedBuilder(
      animation: _c,
      builder: (context, _) {
        final t = _c.value;
        return Container(
          width: widget.width,
          height: widget.height,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(widget.radius),
            gradient: LinearGradient(
              begin: Alignment(-1 + 2 * t, 0),
              end: Alignment(0.2 + 2 * t, 0),
              colors: [p.raised, p.overlay, p.raised],
              stops: const [0.35, 0.5, 0.65],
            ),
          ),
        );
      },
    );
  }
}