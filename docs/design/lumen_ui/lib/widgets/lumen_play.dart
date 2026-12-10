// Lumen 播放族：HeroPlayButton / MiniPlay / ContinueWatchingCard / PlayerBar
//
// 播放是这个 App 里唯一值得"发光"的控件，所以：
// · 金色实心 + 一圈进度环 + 极轻的呼吸光晕；
// · 按下缩 0.94，松开回弹用 emphasized 曲线（略带回弹，仅此一处）；
// · 进度环从正上方 12 点开始顺时针走。

import 'dart:math' as math;
import 'dart:ui' show ImageFilter;

import 'package:material_ui/material_ui.dart';

import '../theme/lumen_tokens.dart';
import '../theme/lumen_theme.dart';

class HeroPlayButton extends StatefulWidget {
  const HeroPlayButton({
    super.key,
    this.onTap,
    this.playing = false,
    this.progress = 0, // 0~1，已观看进度
    this.size = LumenSizes.heroPlay,
  });

  final VoidCallback? onTap;
  final bool playing;
  final double progress;
  final double size;

  @override
  State<HeroPlayButton> createState() => _HeroPlayButtonState();
}

class _HeroPlayButtonState extends State<HeroPlayButton> {
  bool _down = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final ringW = widget.size * 0.045;
    final ringGap = widget.size * 0.085;
    final inner = widget.size - (ringGap + ringW) * 2;

    return Semantics(
      button: true,
      label: widget.playing ? '暂停' : '播放',
      child: GestureDetector(
        onTapDown: (_) => setState(() => _down = true),
        onTapCancel: () => setState(() => _down = false),
        onTapUp: (_) {
          setState(() => _down = false);
          widget.onTap?.call();
        },
        child: AnimatedScale(
          scale: _down ? 0.94 : 1,
          duration: const Duration(milliseconds: 180),
          curve: LumenMotion.emphasized,
          child: SizedBox(
            width: widget.size,
            height: widget.size,
            child: Stack(
              alignment: Alignment.center,
              children: [
                // 进度轨 + 进度环
                SizedBox.expand(
                  child: CustomPaint(
                    painter: _RingPainter(
                      progress: widget.progress,
                      track: p.textPrimary.withValues(alpha: 0.18),
                      head: p.accent,
                      stroke: ringW,
                    ),
                  ),
                ),
                // 金色圆面
                Container(
                  width: inner,
                  height: inner,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: p.accent,
                    boxShadow: LumenShadow.accentGlow,
                    gradient: RadialGradient(
                      center: const Alignment(-0.3, -0.5),
                      radius: 1.1,
                      colors: [
                        Colors.white.withValues(alpha: 0.28),
                        Colors.transparent,
                      ],
                      stops: const [0, 0.7],
                    ),
                  ),
                  child: AnimatedSwitcher(
                    duration: LumenMotion.base,
                    transitionBuilder: (child, anim) => ScaleTransition(
                      scale: anim,
                      child: FadeTransition(opacity: anim, child: child),
                    ),
                    child: Icon(
                      widget.playing ? Icons.pause_rounded : Icons.play_arrow_rounded,
                      key: ValueKey(widget.playing),
                      size: inner * 0.5,
                      color: LumenColors.onAccent,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _RingPainter extends CustomPainter {
  _RingPainter({
    required this.progress,
    required this.track,
    required this.head,
    required this.stroke,
  });

  final double progress;
  final Color track;
  final Color head;
  final double stroke;

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    final c = rect.center;
    final r = size.shortestSide / 2 - stroke / 2;

    final trackPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke
      ..color = track;
    canvas.drawCircle(c, r, trackPaint);

    if (progress <= 0) return;
    final arcPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke
      ..strokeCap = StrokeCap.round
      ..color = head;
    canvas.drawArc(
      Rect.fromCircle(center: c, radius: r),
      -math.pi / 2,
      2 * math.pi * progress.clamp(0, 1),
      false,
      arcPaint,
    );
  }

  @override
  bool shouldRepaint(_RingPainter old) =>
      old.progress != progress || old.track != track || old.head != head;
}

/// 海报卡右上角的半透明小播放键，hover 才明显。
class MiniPlayButton extends StatelessWidget {
  const MiniPlayButton({super.key, this.onTap, this.size = LumenSizes.miniPlay});

  final VoidCallback? onTap;
  final double size;

  @override
  Widget build(BuildContext context) {
    return ClipOval(
      child: BackdropFilter(
        filter: blurFilter(LumenMaterial.blurCard),
        child: Material(
          color: Colors.black.withValues(alpha: 0.42),
          child: InkWell(
            onTap: onTap,
            child: SizedBox(
              width: size,
              height: size,
              child: const Icon(Icons.play_arrow_rounded,
                  color: Colors.white, size: 22),
            ),
          ),
        ),
      ),
    );
  }
}

/// 继续观看卡：横向 16:9 缩略图 + 2px 金色进度 + 剩余时间。
class ContinueWatchingCard extends StatelessWidget {
  const ContinueWatchingCard({
    super.key,
    required this.title,
    required this.subtitle,
    required this.progress,
    this.thumbnailUrl,
    this.onTap,
    this.width = 236,
  });

  final String title;
  final String subtitle;
  final double progress;
  final String? thumbnailUrl;
  final VoidCallback? onTap;
  final double width;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      onTap: onTap,
      child: SizedBox(
        width: width,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            AspectRatio(
              aspectRatio: 16 / 9,
              child: ClipRRect(
                borderRadius: LumenRadius.rMd,
                child: Stack(
                  fit: StackFit.expand,
                  children: [
                    if (thumbnailUrl != null)
                      Image.network(thumbnailUrl!, fit: BoxFit.cover)
                    else
                      Container(color: p.raised),
                    // 底部遮罩，保证白字可读
                    const DecoratedBox(
                      decoration: BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: [Colors.transparent, Color(0xB3000000)],
                          stops: [0.45, 1],
                        ),
                      ),
                    ),
                    const Center(child: MiniPlayButton(size: 44)),
                    // 进度条贴着底边
                    Align(
                      alignment: Alignment.bottomCenter,
                      child: LinearProgressIndicator(
                        value: progress,
                        minHeight: 2,
                        backgroundColor: Colors.white.withValues(alpha: 0.22),
                        valueColor: AlwaysStoppedAnimation(p.accent),
                      ),
                    ),
                  ],
                ),
              ),
            ),
            const SizedBox(height: LumenSpace.md),
            Text(title,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: LumenType.label.copyWith(color: p.textPrimary, fontSize: 14)),
            const SizedBox(height: 3),
            Text(subtitle,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: LumenType.caption.copyWith(color: p.textTertiary)),
          ],
        ),
      ),
    );
  }
}

// BackdropFilter 需要 ImageFilter，单独抽出来避免每个文件重复 import。
ImageFilter blurFilter(double sigma) => ImageFilter.blur(sigmaX: sigma, sigmaY: sigma);