import 'dart:math' as math;

import 'package:go_router/go_router.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';

/// Bottom-right progress bubble for scans, identification, metadata repair
/// and artwork backfill. The daemon pushes `scrape` events, so it follows
/// work started anywhere and stays visible while the user browses elsewhere.
///
/// The motion matches the old web page's bubble: it floats gently, the accent
/// ring pulses, and a small arc spins inside it.
class ScanBubble extends ConsumerWidget {
  const ScanBubble({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(scrapeStatusProvider);
    if (status == null || !status.active) return const SizedBox.shrink();

    final i18n = ref.watch(i18nProvider);
    final String phase;
    final String detail;
    final double progress;

    if (status.repairRunning) {
      progress = status.repairTotal > 0
          ? (status.repairDone / status.repairTotal).clamp(0.0, 1.0)
          : 0;
      phase = i18n.t('settings.repairRunning');
      detail = [
        '${status.repairDone}/${status.repairTotal}',
        i18n.t('settings.repairFixed', {'n': '${status.repairFixed}'}),
        if (status.repairCurrent.isNotEmpty) status.repairCurrent,
      ].join(' · ');
    } else if (status.identifyRunning) {
      progress = status.identifyTotal > 0
          ? (status.identifyDone / status.identifyTotal).clamp(0.0, 1.0)
          : 0;
      phase = i18n.t('settings.identifyRunning');
      detail = [
        '${status.identifyDone}/${status.identifyTotal}',
        if (status.identifyCurrent.isNotEmpty) status.identifyCurrent,
      ].join(' · ');
    } else if (!status.running && status.artwork.running) {
      progress = status.artwork.progress;
      phase = i18n.t('settings.artworkRunning');
      detail = '${status.artwork.done}/${status.artwork.total}';
    } else {
      progress = status.progress;
      phase = switch (status.phase) {
        'match' => i18n.t('settings.phase.match'),
        'write' => i18n.t('settings.phase.write'),
        'scan' => i18n.t('settings.phase.scan'),
        'nfo' => i18n.t('settings.phase.nfo'),
        _ => i18n.t('settings.scanRunning'),
      };
      detail = status.phase == 'scan' && status.total == 0
          ? i18n.t('settings.dirsScanned', {'n': '${status.dirs}'})
          : [
              '${status.done}/${status.total}',
              '${(progress * 100).round()}%',
              if (status.current.isNotEmpty) status.current,
            ].join(' · ');
    }

    return _ActiveBubble(
      phase: phase,
      detail: detail,
      progress: progress,
      tooltip: i18n.t('shell.viewScanProgress'),
      onTap: () => context.go('/settings/scrape'),
    );
  }
}

class _ActiveBubble extends StatefulWidget {
  const _ActiveBubble({
    required this.phase,
    required this.detail,
    required this.progress,
    required this.tooltip,
    required this.onTap,
  });

  final String phase;
  final String detail;
  final double progress;
  final String tooltip;
  final VoidCallback onTap;

  @override
  State<_ActiveBubble> createState() => _ActiveBubbleState();
}

class _ActiveBubbleState extends State<_ActiveBubble>
    with TickerProviderStateMixin {
  late final AnimationController _float = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 2800),
  )..repeat();
  late final AnimationController _pulse = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1800),
  )..repeat(reverse: true);
  late final AnimationController _spin = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 850),
  )..repeat();

  bool _hover = false;
  bool _reduceMotion = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final reduce = MediaQuery.disableAnimationsOf(context);
    if (reduce == _reduceMotion) return;
    _reduceMotion = reduce;
    if (reduce) {
      _float.stop();
      _pulse.stop();
      _spin.stop();
    } else {
      _float.repeat();
      _pulse.repeat(reverse: true);
      _spin.repeat();
    }
  }

  @override
  void dispose() {
    _float.dispose();
    _pulse.dispose();
    _spin.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Tooltip(
      message: widget.tooltip,
      child: AnimatedBuilder(
        animation: Listenable.merge([_float, _pulse, _spin]),
        builder: (context, _) {
          // 0 at rest, −6 px at the middle of the cycle, with zero velocity at
          // both ends so the loop has no visible seam.
          final bob = _reduceMotion
              ? 0.0
              : -3 + 3 * math.cos(2 * math.pi * _float.value);
          final pulse = _reduceMotion ? 0.5 : _pulse.value;
          final spin = _reduceMotion ? 0.0 : _spin.value;
          return Transform.translate(
            offset: Offset(0, bob),
            child: MouseRegion(
              cursor: SystemMouseCursors.click,
              onEnter: (_) => setState(() => _hover = true),
              onExit: (_) => setState(() => _hover = false),
              child: GestureDetector(
                onTap: widget.onTap,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 380),
                  child: Container(
                    padding: const EdgeInsets.fromLTRB(8, 8, 16, 8),
                    decoration: BoxDecoration(
                      color: p.surface.withValues(alpha: 0.92),
                      borderRadius: LumenRadius.rFull,
                      border: Border.all(
                        color: _hover ? p.accent : p.hairline,
                      ),
                      boxShadow: LumenShadow.e2,
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        SizedBox(
                          width: 38,
                          height: 38,
                          child: Stack(
                            alignment: Alignment.center,
                            children: [
                              Transform.scale(
                                scale: 0.92 + 0.14 * pulse,
                                child: Container(
                                  width: 38,
                                  height: 38,
                                  decoration: BoxDecoration(
                                    shape: BoxShape.circle,
                                    boxShadow: [
                                      BoxShadow(
                                        color: p.accent.withValues(
                                          alpha: 0.20 + 0.35 * pulse,
                                        ),
                                        blurRadius: 16,
                                        spreadRadius: 2,
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                              CustomPaint(
                                size: const Size.square(38),
                                painter: _ScanRingPainter(
                                  progress: widget.progress,
                                  spin: spin,
                                  track: p.hairlineStrong,
                                  accent: p.accent,
                                  inner: p.surface,
                                ),
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(width: 10),
                        Flexible(
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                widget.phase,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: LumenType.label.copyWith(
                                  color: p.textPrimary,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              const SizedBox(height: 2),
                              Text(
                                widget.detail,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: LumenType.caption.copyWith(
                                  color: p.textSecondary,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _ScanRingPainter extends CustomPainter {
  _ScanRingPainter({
    required this.progress,
    required this.spin,
    required this.track,
    required this.accent,
    required this.inner,
  });

  final double progress;
  final double spin;
  final Color track;
  final Color accent;
  final Color inner;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final radius = size.shortestSide / 2 - 2;

    canvas.drawCircle(
      center,
      radius,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 3
        ..color = track,
    );
    if (progress > 0) {
      canvas.drawArc(
        Rect.fromCircle(center: center, radius: radius),
        -math.pi / 2,
        2 * math.pi * progress.clamp(0.0, 1.0),
        false,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = 3
          ..strokeCap = StrokeCap.round
          ..color = accent,
      );
    }
    final innerRadius = radius - 5;
    canvas.drawCircle(center, innerRadius, Paint()..color = inner);
    canvas.drawArc(
      Rect.fromCircle(center: center, radius: innerRadius),
      -math.pi / 2 + spin * 2 * math.pi,
      math.pi * 0.55,
      false,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2
        ..strokeCap = StrokeCap.round
        ..color = accent,
    );
  }

  @override
  bool shouldRepaint(covariant _ScanRingPainter old) =>
      old.progress != progress ||
      old.spin != spin ||
      old.track != track ||
      old.accent != accent ||
      old.inner != inner;
}
