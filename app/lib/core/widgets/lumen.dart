import 'dart:math' as math;
import 'dart:ui' show FontFeature, ImageFilter;

import 'package:material_ui/material_ui.dart';

import '../image/image_cache.dart';
import '../models/media.dart';
import '../theme/lumen.dart';

/// LUMEN-SPEC §3 的自绘控件。全部从 [LumenPalette] 取色，明暗模式共用一个
/// 结构；不用 ElevatedButton / Card / PopupMenuButton 的 Material 默认样式。

enum LumenButtonVariant { primary, secondary, ghost, danger }

/// 规范 §2.4 的三档：48 / 38 / 32，左右内边距 20 / 16 / 12。
/// medium 与输入框、下拉同高（[LumenSizes.control]），表单里只用这一档。
enum LumenButtonSize {
  large(LumenSizes.buttonHeight, LumenSpace.xl, 15, 18, LumenRadius.rMd),
  medium(LumenSizes.control, LumenSpace.lg, 14, 16, LumenRadius.rSm),
  compact(LumenSizes.buttonCompact, LumenSpace.md, 13, 16, LumenRadius.rSm);

  const LumenButtonSize(
    this.height,
    this.padding,
    this.fontSize,
    this.iconSize,
    this.radius,
  );

  final double height;
  final double padding;
  final double fontSize;
  final double iconSize;
  final BorderRadius radius;
}

/// 按钮必须有顶部 16% 白高光，否则铜金会显成棕色（规范 §6 #1）。
class LumenButton extends StatefulWidget {
  const LumenButton({
    super.key,
    required this.label,
    this.icon,
    this.iconColor,
    this.variant = LumenButtonVariant.primary,
    this.size = LumenButtonSize.large,
    this.onPressed,
    this.loading = false,
  });

  final String label;
  final IconData? icon;
  final Color? iconColor;
  final LumenButtonVariant variant;
  final LumenButtonSize size;
  final VoidCallback? onPressed;
  final bool loading;

  @override
  State<LumenButton> createState() => _LumenButtonState();
}

class _LumenButtonState extends State<LumenButton> {
  bool _hover = false;
  bool _pressed = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final disabled = widget.onPressed == null || widget.loading;
    final primary = widget.variant == LumenButtonVariant.primary;
    final danger = widget.variant == LumenButtonVariant.danger;

    final bg = switch (widget.variant) {
      LumenButtonVariant.primary =>
        disabled ? p.raised : (_pressed ? p.accentPressed : p.accent),
      LumenButtonVariant.secondary =>
        _hover && !disabled ? p.overlay : p.raised,
      LumenButtonVariant.ghost => Colors.transparent,
      LumenButtonVariant.danger => p.dangerSoft,
    };
    final fg = switch (widget.variant) {
      LumenButtonVariant.primary => disabled ? p.textTertiary : p.onAccent,
      LumenButtonVariant.danger => p.danger,
      LumenButtonVariant.ghost => disabled ? p.textTertiary : p.textSecondary,
      LumenButtonVariant.secondary => disabled ? p.textTertiary : p.textPrimary,
    };

    final size = widget.size;
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: disabled ? null : widget.onPressed,
        onTapDown: disabled ? null : (_) => setState(() => _pressed = true),
        onTapUp: disabled ? null : (_) => setState(() => _pressed = false),
        onTapCancel: () => setState(() => _pressed = false),
        child: AnimatedScale(
          scale: _pressed && !disabled ? 0.97 : 1,
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          child: AnimatedContainer(
            duration: LumenMotion.fast,
            curve: LumenMotion.standard,
            height: size.height,
            // 裁到圆角里，高光才能铺满整颗按钮而不是只盖住文字那一段。
            clipBehavior: Clip.antiAlias,
            decoration: BoxDecoration(
              color: bg,
              borderRadius: size.radius,
              border: Border.all(
                color: danger
                    ? p.danger.withValues(alpha: 0.28)
                    : (primary ? Colors.transparent : p.hairline),
              ),
              boxShadow: primary && !disabled ? LumenShadow.e1 : null,
            ),
            child: Stack(
              alignment: Alignment.center,
              children: [
                if (primary && !disabled)
                  const Positioned.fill(
                    child: DecoratedBox(
                      decoration: BoxDecoration(gradient: LumenMaterial.sheen),
                    ),
                  ),
                Padding(
                  padding: EdgeInsets.symmetric(horizontal: size.padding),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (widget.loading)
                        SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(
                            strokeWidth: 2,
                            valueColor: AlwaysStoppedAnimation(fg),
                          ),
                        )
                      else if (widget.icon != null)
                        Icon(
                          widget.icon,
                          size: size.iconSize,
                          color: widget.iconColor ?? fg,
                        ),
                      if (widget.icon != null || widget.loading)
                        const SizedBox(width: LumenSpace.sm),
                      Text(
                        widget.label,
                        maxLines: 1,
                        style: LumenType.body.copyWith(
                          color: fg,
                          fontSize: size.fontSize,
                          fontWeight: FontWeight.w600,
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
    );
  }
}

/// 44×44 热区，图标 20；选中用 accentSoft + accent（规范 §3.2）。
class LumenIconButton extends StatefulWidget {
  const LumenIconButton({
    super.key,
    required this.icon,
    this.tooltip,
    this.selected = false,
    this.onTap,
  });

  final IconData icon;
  final String? tooltip;
  final bool selected;
  final VoidCallback? onTap;

  @override
  State<LumenIconButton> createState() => _LumenIconButtonState();
}

class _LumenIconButtonState extends State<LumenIconButton> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    // onTap 为空即禁用：不响应悬停，图标降到 textTertiary（不用透明度）。
    final enabled = widget.onTap != null;
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: Container(
          width: LumenSizes.iconButton,
          height: LumenSizes.iconButton,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: widget.selected
                ? p.accentSoft
                : (_hover && enabled ? p.hairline : Colors.transparent),
            shape: BoxShape.circle,
          ),
          child: Tooltip(
            message: widget.tooltip ?? '',
            child: Icon(
              widget.icon,
              size: 20,
              color: widget.selected
                  ? p.accent
                  : (enabled ? p.textSecondary : p.textTertiary),
            ),
          ),
        ),
      ),
    );
  }
}

/// Hero 播放键：76/88px、进度环从 12 点起、pressed 用 emphasized 回弹。
/// 这是全 App 唯一允许 emphasized 曲线的按压反馈（规范 §3.5）。
class LumenHeroPlay extends StatefulWidget {
  const LumenHeroPlay({
    super.key,
    required this.progress,
    required this.playing,
    required this.onTap,
    this.large = false,
  });

  final double progress;
  final bool playing;
  final VoidCallback onTap;
  final bool large;

  @override
  State<LumenHeroPlay> createState() => _LumenHeroPlayState();
}

class _LumenHeroPlayState extends State<LumenHeroPlay> {
  bool _pressed = false;
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final size = widget.large ? LumenSizes.heroPlayLarge : LumenSizes.heroPlay;
    final inset = size == LumenSizes.heroPlayLarge ? 12.0 : 10.0;
    // The glow follows the theme's accent: gold in the dark theme, indigo in
    // the light one, so the button does not keep a gold halo around a blue
    // face.
    final glow = <BoxShadow>[
      BoxShadow(
        color: p.accent.withValues(alpha: 0.25),
        blurRadius: 28,
        offset: const Offset(0, 8),
      ),
      const BoxShadow(
        color: Color(0x66000000),
        blurRadius: 12,
        offset: Offset(0, 4),
      ),
      if (_hover)
        BoxShadow(
          color: p.accent.withValues(alpha: 0.15),
          blurRadius: 40,
          spreadRadius: 3,
        ),
    ];

    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        onTapDown: (_) => setState(() => _pressed = true),
        onTapUp: (_) => setState(() => _pressed = false),
        onTapCancel: () => setState(() => _pressed = false),
        child: AnimatedScale(
          scale: _pressed ? 0.94 : 1,
          duration: const Duration(milliseconds: 180),
          curve: LumenMotion.emphasized,
          child: SizedBox(
            width: size,
            height: size,
            child: Stack(
              alignment: Alignment.center,
              children: [
                CustomPaint(
                  size: Size.square(size),
                  painter: _PlayRingPainter(
                    progress: widget.progress.clamp(0.0, 1.0),
                    track: p.textPrimary.withValues(alpha: 0.18),
                    progressColor: p.accent,
                  ),
                ),
                Container(
                  width: size - inset * 2,
                  height: size - inset * 2,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: p.accent,
                    boxShadow: glow,
                    gradient: const RadialGradient(
                      center: Alignment(-0.2, -0.28),
                      colors: [Color(0x73FFFFFF), Color(0x00FFFFFF)],
                      stops: [0, 0.62],
                    ),
                  ),
                  child: AnimatedSwitcher(
                    duration: LumenMotion.base,
                    switchInCurve: LumenMotion.standard,
                    switchOutCurve: LumenMotion.standard,
                    child: Icon(
                      widget.playing ? Icons.pause : Icons.play_arrow,
                      key: ValueKey(widget.playing),
                      size: (size - inset * 2) * 0.5,
                      color: p.onAccent,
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

class _PlayRingPainter extends CustomPainter {
  _PlayRingPainter({
    required this.progress,
    required this.track,
    required this.progressColor,
  });

  final double progress;
  final Color track;
  final Color progressColor;

  @override
  void paint(Canvas canvas, Size size) {
    const stroke = 3.4;
    final center = size.center(Offset.zero);
    final rect = Rect.fromCircle(
      center: center,
      radius: (size.width - stroke) / 2,
    );
    final paint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke
      ..strokeCap = StrokeCap.round;
    paint.color = track;
    canvas.drawArc(rect, -math.pi / 2, math.pi * 2, false, paint);
    if (progress > 0) {
      paint.color = progressColor;
      canvas.drawArc(rect, -math.pi / 2, math.pi * 2 * progress, false, paint);
    }
  }

  @override
  bool shouldRepaint(_PlayRingPainter old) =>
      old.progress != progress ||
      old.track != track ||
      old.progressColor != progressColor;
}

/// 三层进度条：轨道 14% → 缓冲 30% → 已看 accent（规范 §3.8）。
class LumenProgress extends StatelessWidget {
  const LumenProgress({
    super.key,
    required this.value,
    this.buffered = 0,
    this.inline = false,
    this.onSeek,
    this.onSeekEnd,
  });

  final double value;
  final double buffered;
  final bool inline;
  final ValueChanged<double>? onSeek;
  final ValueChanged<double>? onSeekEnd;

  double _fractionAt(BuildContext context, double dx) {
    final width = context.size?.width ?? 1;
    return (dx / width).clamp(0.0, 1.0);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final height = inline ? LumenSizes.progressInline : LumenSizes.progress;
    final v = value.clamp(0.0, 1.0);
    final bar = LayoutBuilder(
      builder: (context, constraints) => Stack(
        children: [
          Positioned.fill(
            child: Container(
              decoration: BoxDecoration(
                color: p.textPrimary.withValues(alpha: 0.14),
                borderRadius: BorderRadius.circular(height / 2),
              ),
            ),
          ),
          if (buffered > 0)
            Positioned(
              left: 0,
              top: 0,
              bottom: 0,
              width: constraints.maxWidth * buffered.clamp(0.0, 1.0),
              child: Container(
                decoration: BoxDecoration(
                  color: p.textPrimary.withValues(alpha: 0.30),
                  borderRadius: BorderRadius.circular(height / 2),
                ),
              ),
            ),
          Positioned(
            left: 0,
            top: 0,
            bottom: 0,
            width: constraints.maxWidth * v,
            child: Container(
              decoration: BoxDecoration(
                color: p.accent,
                borderRadius: BorderRadius.circular(height / 2),
              ),
            ),
          ),
          if (onSeek != null && constraints.maxWidth > 0)
            Positioned(
              left: constraints.maxWidth * v - 6,
              top: (height - 12) / 2,
              width: 12,
              height: 12,
              child: Container(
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

    if (onSeek == null) return SizedBox(height: height, child: bar);
    return SizedBox(
      height: 16,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTapDown: (d) => onSeek!(_fractionAt(context, d.localPosition.dx)),
        onTapUp: (d) =>
            onSeekEnd?.call(_fractionAt(context, d.localPosition.dx)),
        onHorizontalDragUpdate: (d) =>
            onSeek!(_fractionAt(context, d.localPosition.dx)),
        onHorizontalDragEnd: (d) =>
            onSeekEnd?.call(_fractionAt(context, d.localPosition.dx)),
        child: Center(
          child: SizedBox(height: height, child: bar),
        ),
      ),
    );
  }
}

/// 一颗星 + 数字，不用五颗星（规范 §3.13）。
class LumenRating extends StatelessWidget {
  const LumenRating({super.key, required this.rating, this.compact = false});

  final double rating;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Row(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        Icon(Icons.star_rounded, size: compact ? 13 : 15, color: p.star),
        const SizedBox(width: 3),
        Text(
          rating.toStringAsFixed(1),
          style: LumenType.numeric.copyWith(
            color: p.star,
            fontWeight: FontWeight.w600,
            fontSize: compact ? 12 : 13,
          ),
        ),
        if (!compact) ...[
          const SizedBox(width: 2),
          Text(
            '/ 10',
            style: LumenType.caption.copyWith(color: p.textTertiary),
          ),
        ],
      ],
    );
  }
}

enum LumenBadgeTone { outline, gold, solid }

class LumenBadge extends StatelessWidget {
  const LumenBadge(this.label, {super.key, this.tone = LumenBadgeTone.outline});

  final String label;
  final LumenBadgeTone tone;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final (bg, fg, border) = switch (tone) {
      LumenBadgeTone.outline => (
        Colors.transparent,
        p.textSecondary,
        p.hairlineStrong,
      ),
      LumenBadgeTone.gold => (p.accentSoft, p.accent, Colors.transparent),
      LumenBadgeTone.solid => (
        Colors.black.withValues(alpha: 0.55),
        Colors.white,
        Colors.transparent,
      ),
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(3),
        border: Border.all(color: border),
      ),
      child: Text(
        label,
        style: TextStyle(
          color: fg,
          fontSize: 9.5,
          height: 1.3,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.7,
        ),
      ),
    );
  }
}

/// 分段控件：滑块是同一个 widget 移动过去，不是背景色淡入（规范 §3.3）。
class LumenSegmented<T> extends StatelessWidget {
  const LumenSegmented({
    super.key,
    required this.values,
    required this.labelOf,
    required this.selected,
    required this.onChanged,
    this.dense = false,
  });

  final List<T> values;
  final String Function(T value) labelOf;
  final T selected;
  final ValueChanged<T> onChanged;
  final bool dense;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final height = dense ? LumenSizes.segmentedDense : LumenSizes.segmented;
    final index = values.indexOf(selected);
    return LayoutBuilder(
      builder: (context, constraints) {
        final segment = (constraints.maxWidth - 6) / values.length;
        return Container(
          height: height,
          decoration: BoxDecoration(
            color: p.raised,
            borderRadius: LumenRadius.rFull,
            border: Border.all(color: p.hairline),
          ),
          clipBehavior: Clip.antiAlias,
          child: Stack(
            children: [
              AnimatedPositioned(
                left: 3 + (index < 0 ? 0 : index * segment),
                top: 3,
                bottom: 3,
                width: segment,
                duration: LumenMotion.base,
                curve: LumenMotion.emphasized,
                child: Container(
                  decoration: BoxDecoration(
                    color: p.overlay,
                    borderRadius: LumenRadius.rFull,
                    border: Border.all(color: p.hairline),
                    boxShadow: LumenShadow.e1,
                  ),
                ),
              ),
              for (var i = 0; i < values.length; i++)
                Positioned(
                  left: 3 + i * segment,
                  top: 0,
                  bottom: 0,
                  width: segment,
                  child: GestureDetector(
                    onTap: () => onChanged(values[i]),
                    child: Center(
                      child: Text(
                        labelOf(values[i]),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.label.copyWith(
                          color: i == index ? p.textPrimary : p.textSecondary,
                          fontWeight: i == index
                              ? FontWeight.w600
                              : FontWeight.w500,
                        ),
                      ),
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

/// 40×24 开关，拇指位移 200ms emphasized。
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
          border: value ? null : Border.all(color: p.hairlineStrong),
        ),
        child: AnimatedAlign(
          duration: LumenMotion.base,
          curve: LumenMotion.emphasized,
          alignment: value ? Alignment.centerRight : Alignment.centerLeft,
          child: Container(
            width: 20,
            height: 20,
            decoration: BoxDecoration(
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

/// 表单控件的外框：38 高、圆角 10、raised 底。静默 1px hairline，悬停
/// hairlineStrong，激活 1.5px accent + 4px 硬环（规范 §3.9 的状态矩阵）。
///
/// 描边画在前景层，粗细变化不会把内容挤动半个像素；光环留在背景层，
/// 否则 0 模糊的阴影会整片盖在文字上。
class _LumenControlFrame extends StatelessWidget {
  const _LumenControlFrame({
    required this.active,
    required this.hover,
    required this.padding,
    required this.child,
    this.height = LumenSizes.control,
  });

  final bool active;
  final bool hover;
  final EdgeInsets padding;
  final Widget child;

  /// Null lets a multi-line field grow past the single-line control height.
  final double? height;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final glass = LumenGlass.of(context);
    // Over Mica the control is a faint wash on top of the card instead of a
    // solid raised block, so the material still reads through it.
    final fill = glass.enabled
        ? (hover && !active ? glass.controlFillHover : glass.controlFill)
        : p.raised;
    final border = glass.enabled
        ? glass.controlBorder
        : (hover ? p.hairlineStrong : p.hairline);
    return AnimatedContainer(
      duration: LumenMotion.fast,
      curve: LumenMotion.standard,
      height: height,
      padding: padding,
      decoration: BoxDecoration(
        color: fill,
        borderRadius: LumenRadius.rSm,
        boxShadow: [
          BoxShadow(
            color: p.accent.withValues(alpha: active ? 0.30 : 0),
            spreadRadius: active ? 4 : 0,
          ),
        ],
      ),
      foregroundDecoration: BoxDecoration(
        borderRadius: LumenRadius.rSm,
        border: Border.all(
          color: active ? p.accent : border,
          width: active ? 1.5 : 1,
        ),
      ),
      child: child,
    );
  }
}

/// 表单里的文字统一 14；比规范的 15 小一档，配 38 高的控件。
TextStyle _controlText(Color color) =>
    LumenType.body.copyWith(fontSize: 14, height: 1.4, color: color);

/// 单行输入框。外框自绘，Material 的 `InputDecoration` 只留下文字和占位。
/// 密码类字段（[obscure]）右侧带一个显示/隐藏开关。
class LumenTextField extends StatefulWidget {
  const LumenTextField({
    super.key,
    this.controller,
    this.hint,
    this.obscure = false,
    this.autofocus = false,
    this.maxLines = 1,
    this.minLines,
    this.onChanged,
    this.onSubmitted,
  });

  final TextEditingController? controller;
  final String? hint;
  final bool obscure;
  final bool autofocus;

  /// More than one line grows the control; used by the metadata editor.
  final int maxLines;
  final int? minLines;
  final ValueChanged<String>? onChanged;
  final ValueChanged<String>? onSubmitted;

  @override
  State<LumenTextField> createState() => _LumenTextFieldState();
}

class _LumenTextFieldState extends State<LumenTextField> {
  final _focus = FocusNode();
  bool _hover = false;
  late bool _obscured = widget.obscure;

  @override
  void initState() {
    super.initState();
    _focus.addListener(_onFocusChanged);
  }

  void _onFocusChanged() => setState(() {});

  @override
  void dispose() {
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.text,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        // 点到内边距也要能聚焦，不然框的边缘一圈点了没反应。
        behavior: HitTestBehavior.opaque,
        onTap: _focus.requestFocus,
        child: _LumenControlFrame(
          active: _focus.hasFocus,
          hover: _hover,
          height: widget.maxLines > 1 ? null : LumenSizes.control,
          padding: EdgeInsets.only(
            left: LumenSpace.md,
            right: widget.obscure ? LumenSpace.xs : LumenSpace.md,
            top: widget.maxLines > 1 ? LumenSpace.sm : 0,
            bottom: widget.maxLines > 1 ? LumenSpace.sm : 0,
          ),
          child: Row(
            children: [
              Expanded(
                child: TextField(
                  focusNode: _focus,
                  controller: widget.controller,
                  obscureText: _obscured,
                  enableSuggestions: !widget.obscure,
                  autocorrect: false,
                  autofocus: widget.autofocus,
                  maxLines: widget.maxLines,
                  minLines: widget.minLines,
                  textAlignVertical: widget.maxLines > 1
                      ? TextAlignVertical.top
                      : TextAlignVertical.center,
                  onChanged: widget.onChanged,
                  onSubmitted: widget.onSubmitted,
                  cursorColor: p.accent,
                  cursorWidth: 1.5,
                  style: _controlText(p.textPrimary),
                  // 主题里的 InputDecoration 带描边和 16 的内边距，这里逐项
                  // 关掉；只写 border 不够，enabled/focused 会从主题补回来。
                  decoration: InputDecoration(
                    isCollapsed: true,
                    filled: false,
                    contentPadding: EdgeInsets.zero,
                    border: InputBorder.none,
                    enabledBorder: InputBorder.none,
                    focusedBorder: InputBorder.none,
                    disabledBorder: InputBorder.none,
                    errorBorder: InputBorder.none,
                    focusedErrorBorder: InputBorder.none,
                    hintText: widget.hint,
                    hintStyle: _controlText(p.textTertiary),
                  ),
                ),
              ),
              if (widget.obscure)
                GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: () => setState(() => _obscured = !_obscured),
                  child: MouseRegion(
                    cursor: SystemMouseCursors.basic,
                    child: SizedBox(
                      width: 30,
                      height: 30,
                      child: Icon(
                        _obscured
                            ? Icons.visibility_off_outlined
                            : Icons.visibility_outlined,
                        size: 16,
                        color: p.textTertiary,
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// 下拉选择（规范 §3.11）。菜单与触发器**同宽**，贴在下方 8px；下方放不下
/// 就向上弹。不用 Material 的 DropdownButton：它的菜单行高 48、宽度跟着
/// 父容器走，点开会比触发器大一圈。
///
/// [options] 是「存储值，显示文案」的列表。
class LumenSelect<T> extends StatefulWidget {
  const LumenSelect({
    super.key,
    required this.value,
    required this.options,
    required this.onChanged,
  });

  final T value;
  final List<(T, String)> options;
  final ValueChanged<T> onChanged;

  @override
  State<LumenSelect<T>> createState() => _LumenSelectState<T>();
}

class _LumenSelectState<T> extends State<LumenSelect<T>> {
  static const _rowHeight = 36.0;
  static const _menuInset = LumenSpace.xs;
  static const _gap = LumenSpace.sm;

  final _link = LayerLink();
  final _portal = OverlayPortalController();
  final _focus = FocusNode();
  bool _hover = false;
  bool _focusRing = false;
  // 打开时为了让 Esc 生效会 focus 触发器；鼠标点开的那次 focus 不该留下金色外环，
  // 否则选完值控件一直是"亮"的。
  bool _focusFromPointer = false;

  // 打开时量一次：菜单宽度、朝向和可用高度都取决于触发器当时的位置。
  double _menuWidth = 0;
  double _menuMaxHeight = 0;
  bool _opensUp = false;

  bool get _open => _portal.isShowing;

  @override
  void dispose() {
    _focus.dispose();
    super.dispose();
  }

  void _toggle({bool keyboard = false}) =>
      _open ? _close(keepRing: keyboard) : _show(keyboard: keyboard);

  void _show({bool keyboard = false}) {
    final trigger = context.findRenderObject()! as RenderBox;
    final overlay =
        Overlay.of(context, rootOverlay: true).context.findRenderObject()!
            as RenderBox;
    final top = trigger.localToGlobal(Offset.zero, ancestor: overlay).dy;
    final below = overlay.size.height - top - trigger.size.height - _gap * 2;
    final above = top - _gap * 2;
    final wanted = math.min(
      widget.options.length * _rowHeight + _menuInset * 2,
      overlay.size.height * 0.42,
    );
    final up = below < wanted && above > below;
    setState(() {
      _menuWidth = trigger.size.width;
      _opensUp = up;
      _menuMaxHeight = math.min(
        wanted,
        math.max(up ? above : below, _rowHeight),
      );
      _focusFromPointer = !keyboard;
    });
    _focus.requestFocus();
    _portal.show();
  }

  /// [keepRing] 保留焦点外环：Esc 收起时键盘用户还在这个控件上，需要可见焦点。
  void _close({bool keepRing = false}) {
    if (!_open) return;
    _portal.hide();
    if (!mounted) return;
    setState(() {
      if (!keepRing) {
        _focusRing = false;
        _focusFromPointer = false;
      }
    });
  }

  void _pick(T value) {
    _close();
    if (value != widget.value) widget.onChanged(value);
  }

  String get _label {
    for (final (value, label) in widget.options) {
      if (value == widget.value) return label;
    }
    return '';
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final open = _open;

    final trigger = FocusableActionDetector(
      focusNode: _focus,
      mouseCursor: SystemMouseCursors.basic,
      onShowHoverHighlight: (v) => setState(() => _hover = v),
      onShowFocusHighlight: (v) => setState(() {
        _focusRing = v;
        if (!v) _focusFromPointer = false;
      }),
      actions: {
        ActivateIntent: CallbackAction<ActivateIntent>(
          onInvoke: (_) => _toggle(keyboard: true),
        ),
        DismissIntent: CallbackAction<DismissIntent>(
          onInvoke: (_) => _close(keepRing: true),
        ),
      },
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: _toggle,
        child: _LumenControlFrame(
          active: open || (_focusRing && !_focusFromPointer),
          hover: _hover,
          padding: const EdgeInsets.only(
            left: LumenSpace.md,
            right: LumenSpace.sm,
          ),
          child: Row(
            children: [
              Expanded(
                child: Text(
                  _label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: _controlText(p.textPrimary),
                ),
              ),
              const SizedBox(width: LumenSpace.xs),
              // 箭头翻转 180°，展开时变 accent。
              AnimatedRotation(
                turns: open ? 0.5 : 0,
                duration: LumenMotion.base,
                curve: LumenMotion.emphasized,
                child: Icon(
                  Icons.keyboard_arrow_down_rounded,
                  size: 18,
                  color: open ? p.accent : p.textSecondary,
                ),
              ),
            ],
          ),
        ),
      ),
    );

    return OverlayPortal(
      controller: _portal,
      // 挂到根 Overlay：菜单可以盖过壳层的导航栏，点导航栏也算"点了外面"。
      overlayLocation: OverlayChildLocation.rootOverlay,
      overlayChildBuilder: (context) => Stack(
        children: [
          Positioned.fill(
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTap: _close,
            ),
          ),
          CompositedTransformFollower(
            link: _link,
            showWhenUnlinked: false,
            targetAnchor: _opensUp ? Alignment.topLeft : Alignment.bottomLeft,
            followerAnchor: _opensUp ? Alignment.bottomLeft : Alignment.topLeft,
            offset: Offset(0, _opensUp ? -_gap : _gap),
            child: _LumenSelectMenu<T>(
              width: _menuWidth,
              maxHeight: _menuMaxHeight,
              rowHeight: _rowHeight,
              inset: _menuInset,
              opensUp: _opensUp,
              options: widget.options,
              current: widget.value,
              onPick: _pick,
            ),
          ),
        ],
      ),
      child: CompositedTransformTarget(link: _link, child: trigger),
    );
  }
}

class _LumenSelectMenu<T> extends StatefulWidget {
  const _LumenSelectMenu({
    required this.width,
    required this.maxHeight,
    required this.rowHeight,
    required this.inset,
    required this.opensUp,
    required this.options,
    required this.current,
    required this.onPick,
  });

  final double width;
  final double maxHeight;
  final double rowHeight;
  final double inset;
  final bool opensUp;
  final List<(T, String)> options;
  final T current;
  final ValueChanged<T> onPick;

  @override
  State<_LumenSelectMenu<T>> createState() => _LumenSelectMenuState<T>();
}

class _LumenSelectMenuState<T> extends State<_LumenSelectMenu<T>>
    with SingleTickerProviderStateMixin {
  // 200ms 淡入 + 朝触发器方向收 4px。
  late final _controller = AnimationController(
    vsync: this,
    duration: LumenMotion.base,
  )..forward();
  late final _fade = CurvedAnimation(
    parent: _controller,
    curve: LumenMotion.standard,
  );

  @override
  void dispose() {
    _fade.dispose();
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return AnimatedBuilder(
      animation: _fade,
      builder: (context, child) => Opacity(
        opacity: _fade.value,
        child: Transform.translate(
          offset: Offset(0, (1 - _fade.value) * (widget.opensUp ? 4 : -4)),
          child: child,
        ),
      ),
      child: Container(
        width: widget.width,
        constraints: BoxConstraints(maxHeight: widget.maxHeight),
        clipBehavior: Clip.antiAlias,
        decoration: BoxDecoration(
          color: p.overlay,
          borderRadius: LumenRadius.rSm,
          border: Border.all(color: p.hairline),
          boxShadow: LumenShadow.e3,
        ),
        child: SingleChildScrollView(
          padding: EdgeInsets.symmetric(vertical: widget.inset),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (final (value, label) in widget.options)
                _LumenSelectRow(
                  label: label,
                  height: widget.rowHeight,
                  inset: widget.inset,
                  selected: value == widget.current,
                  onTap: () => widget.onPick(value),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _LumenSelectRow extends StatefulWidget {
  const _LumenSelectRow({
    required this.label,
    required this.height,
    required this.inset,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final double height;
  final double inset;
  final bool selected;
  final VoidCallback onTap;

  @override
  State<_LumenSelectRow> createState() => _LumenSelectRowState();
}

class _LumenSelectRowState extends State<_LumenSelectRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          height: widget.height,
          margin: EdgeInsets.symmetric(horizontal: widget.inset),
          // 外边距 + 内边距 = 12，文字与触发器里的当前值左对齐。
          padding: EdgeInsets.symmetric(
            horizontal: LumenSpace.md - widget.inset,
          ),
          decoration: BoxDecoration(
            // 用文字色打 6% 的底：明暗两套都看得见（白 5% 在浅色下是隐形的）。
            color: p.textPrimary.withValues(alpha: _hover ? 0.06 : 0),
            borderRadius: LumenRadius.rXs,
          ),
          child: Row(
            children: [
              Expanded(
                child: Text(
                  widget.label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style:
                      _controlText(widget.selected ? p.accent : p.textPrimary)
                          .copyWith(
                            fontWeight: widget.selected
                                ? FontWeight.w600
                                : FontWeight.w400,
                          ),
                ),
              ),
              if (widget.selected)
                Icon(Icons.check_rounded, size: 16, color: p.accent),
            ],
          ),
        ),
      ),
    );
  }
}

/// 48 高搜索胶囊；带底座，压在亮画面上也读得清（规范 §3.10）。
class LumenSearchField extends StatelessWidget {
  const LumenSearchField({
    super.key,
    required this.hint,
    this.onTap,
    this.showShortcut = true,
  });

  final String hint;
  final VoidCallback? onTap;
  final bool showShortcut;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      onTap: onTap,
      child: Container(
        height: LumenSizes.searchHeight,
        padding: const EdgeInsets.symmetric(horizontal: LumenSpace.lg),
        decoration: BoxDecoration(
          color: p.raised,
          borderRadius: LumenRadius.rFull,
          border: Border.all(color: p.hairline),
        ),
        child: Row(
          children: [
            Icon(Icons.search, size: 19, color: p.textTertiary),
            const SizedBox(width: LumenSpace.sm),
            Expanded(
              child: Text(
                hint,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: LumenType.body.copyWith(
                  color: p.textTertiary,
                  fontSize: 14.5,
                ),
              ),
            ),
            if (showShortcut)
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                decoration: BoxDecoration(
                  borderRadius: LumenRadius.rXs,
                  border: Border.all(color: p.hairlineStrong),
                ),
                child: Text(
                  '⌘K',
                  style: LumenType.caption.copyWith(letterSpacing: 0.5),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// 1.6s 流光骨架；占位尺寸必须与最终一致，否则加载完会跳。
class LumenSkeleton extends StatefulWidget {
  const LumenSkeleton({super.key, required this.width, required this.height});

  final double width;
  final double height;

  @override
  State<LumenSkeleton> createState() => _LumenSkeletonState();
}

class _LumenSkeletonState extends State<LumenSkeleton>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1600),
  )..repeat();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return AnimatedBuilder(
      animation: _controller,
      builder: (context, _) {
        final t = CurvedAnimation(
          parent: _controller,
          curve: LumenMotion.standard,
        ).value;
        return Container(
          width: widget.width,
          height: widget.height,
          decoration: BoxDecoration(
            borderRadius: LumenRadius.rMd,
            gradient: LinearGradient(
              begin: Alignment(-1 + t * 2, 0),
              end: Alignment(t * 2, 0),
              colors: [p.raised, p.overlay, p.raised],
              stops: const [0.3, 0.5, 0.7],
            ),
          ),
        );
      },
    );
  }
}

/// Anchors a dropdown menu to a trigger widget, opening below it (or above
/// when the space below is too short). Dismisses on outside tap and Escape.
/// Mirrors [LumenSelect]'s overlay mechanics so the menu can rise above the
/// shell chrome; the caller supplies content via [menu], which is built lazily
/// and receives a [close] callback.
class LumenMenuAnchor extends StatefulWidget {
  const LumenMenuAnchor({
    super.key,
    required this.trigger,
    required this.menu,
    this.width = 280,
    this.onOpenChanged,
  });

  /// Builds the trigger; the [open] callback must be wired to its tap.
  final Widget Function(VoidCallback open) trigger;

  /// Builds the menu content; built only while open.
  final Widget Function(VoidCallback close) menu;

  final double width;

  /// Notified when the menu opens or closes, so callers can keep the anchor
  /// (e.g. a hover-revealed trigger) alive while the menu is shown.
  final ValueChanged<bool>? onOpenChanged;

  @override
  State<LumenMenuAnchor> createState() => _LumenMenuAnchorState();
}

class _LumenMenuAnchorState extends State<LumenMenuAnchor> {
  static const _gap = LumenSpace.sm;
  static const _maxMenuHeight = 440.0;

  final _link = LayerLink();
  final _portal = OverlayPortalController();
  final _focus = FocusNode();
  bool _opensUp = false;
  double _menuMaxHeight = _maxMenuHeight;
  double _menuDx = 0;

  bool get _open => _portal.isShowing;

  @override
  void dispose() {
    _focus.dispose();
    super.dispose();
  }

  void _show() {
    final trigger = context.findRenderObject()! as RenderBox;
    final overlay =
        Overlay.of(context, rootOverlay: true).context.findRenderObject()!
            as RenderBox;
    final origin = trigger.localToGlobal(Offset.zero, ancestor: overlay);
    final top = origin.dy;
    final below = overlay.size.height - top - trigger.size.height - _gap * 2;
    final above = top - _gap * 2;
    final up = below < _maxMenuHeight && above > below;
    // Keep the menu inside the window: a card in the last column would
    // otherwise open a menu that is clipped by the right edge.
    const margin = 12.0;
    var dx = 0.0;
    if (origin.dx + widget.width + margin > overlay.size.width) {
      dx = overlay.size.width - margin - widget.width - origin.dx;
    }
    setState(() {
      _opensUp = up;
      _menuDx = dx;
      _menuMaxHeight = math.min(
        _maxMenuHeight,
        math.max(up ? above : below, 120.0),
      );
    });
    _focus.requestFocus();
    _portal.show();
    widget.onOpenChanged?.call(true);
  }

  void _close() {
    if (!_open) return;
    _portal.hide();
    _focus.unfocus();
    widget.onOpenChanged?.call(false);
  }

  @override
  Widget build(BuildContext context) {
    return OverlayPortal(
      controller: _portal,
      overlayLocation: OverlayChildLocation.rootOverlay,
      overlayChildBuilder: (context) => Stack(
        children: [
          Positioned.fill(
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTap: _close,
            ),
          ),
          CompositedTransformFollower(
            link: _link,
            showWhenUnlinked: false,
            targetAnchor: _opensUp ? Alignment.topLeft : Alignment.bottomLeft,
            followerAnchor: _opensUp ? Alignment.bottomLeft : Alignment.topLeft,
            offset: Offset(_menuDx, _opensUp ? -_gap : _gap),
            child: _menuContainer(context),
          ),
        ],
      ),
      child: CompositedTransformTarget(
        link: _link,
        child: FocusableActionDetector(
          focusNode: _focus,
          actions: {
            DismissIntent: CallbackAction<DismissIntent>(
              onInvoke: (_) => _close(),
            ),
          },
          child: widget.trigger(_show),
        ),
      ),
    );
  }

  Widget _menuContainer(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      width: widget.width,
      constraints: BoxConstraints(maxHeight: _menuMaxHeight),
      clipBehavior: Clip.antiAlias,
      decoration: BoxDecoration(
        color: p.overlay,
        borderRadius: LumenRadius.rSm,
        border: Border.all(color: p.hairline),
        boxShadow: LumenShadow.e3,
      ),
      child: SingleChildScrollView(child: widget.menu(_close)),
    );
  }
}

/// Hover-only card actions in the artwork's top-right corner: watched,
/// favourite and the overflow menu. Each button is skipped when its callback
/// is null, and owns its tap so it never opens the card's detail page.
class LumenCardActions extends StatelessWidget {
  const LumenCardActions({
    super.key,
    required this.visible,
    required this.played,
    required this.favorite,
    this.onToggleWatched,
    this.onToggleFavorite,
    this.onMenu,
    this.onMenuOpenChanged,
  });

  final bool visible;
  final bool played;
  final bool favorite;
  final VoidCallback? onToggleWatched;
  final VoidCallback? onToggleFavorite;

  /// Builds the overflow menu's content; shown anchored to the ⋯ button.
  final Widget Function(VoidCallback close)? onMenu;

  /// Notified when the overflow menu opens or closes.
  final ValueChanged<bool>? onMenuOpenChanged;

  @override
  Widget build(BuildContext context) {
    final items = <Widget>[
      if (onToggleWatched != null)
        _CardActionButton(
          icon: played ? Icons.check_circle : Icons.check_circle_outline,
          active: played,
          onTap: onToggleWatched!,
        ),
      if (onToggleFavorite != null)
        _CardActionButton(
          icon: favorite ? Icons.favorite : Icons.favorite_border,
          active: favorite,
          onTap: onToggleFavorite!,
        ),
      if (onMenu != null)
        LumenMenuAnchor(
          width: 320,
          trigger: (open) => _CardActionButton(
            icon: Icons.more_horiz,
            active: false,
            onTap: open,
          ),
          menu: onMenu!,
          onOpenChanged: onMenuOpenChanged,
        ),
    ];
    if (items.isEmpty) return const SizedBox.shrink();
    return IgnorePointer(
      ignoring: !visible,
      child: AnimatedOpacity(
        opacity: visible ? 1 : 0,
        duration: LumenMotion.fast,
        curve: LumenMotion.standard,
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            for (var i = 0; i < items.length; i++) ...[
              if (i > 0) const SizedBox(width: 6),
              items[i],
            ],
          ],
        ),
      ),
    );
  }
}

class _CardActionButton extends StatelessWidget {
  const _CardActionButton({
    required this.icon,
    required this.active,
    required this.onTap,
  });

  final IconData icon;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: onTap,
        child: Container(
          width: 28,
          height: 28,
          alignment: Alignment.center,
          decoration: const BoxDecoration(
            shape: BoxShape.circle,
            color: Color(0x8C000000),
          ),
          child: Icon(icon, size: 16, color: active ? p.accent : Colors.white),
        ),
      ),
    );
  }
}

/// 2:3 海报卡：圆角 14，标题在图外，贴底 2px 进度（规范 §3.15）。
/// 给了 [onPlay] 时，悬停会浮出迷你播放键（规范 §3.6）。
class LumenPosterCard extends StatefulWidget {
  const LumenPosterCard({
    super.key,
    required this.title,
    this.subtitle,
    this.ref,
    this.progress = 0,
    this.played = false,
    this.favorite = false,
    this.imageWidth = 180,
    this.onTap,
    this.onPlay,
    this.onToggleWatched,
    this.onToggleFavorite,
    this.onMenu,
    this.forceActionsVisible = false,
    this.onMenuOpenChanged,
  });

  final String title;
  final String? subtitle;
  final ImageRef? ref;
  final double progress;
  final bool played;
  final bool favorite;
  final double imageWidth;
  final VoidCallback? onTap;

  /// Plays the item without leaving the card; null hides the hover button.
  final VoidCallback? onPlay;

  /// Hover-only card actions; null hides the matching button.
  final VoidCallback? onToggleWatched;
  final VoidCallback? onToggleFavorite;

  /// Builds the overflow menu's content; shown anchored to the ⋯ button.
  final Widget Function(VoidCallback close)? onMenu;

  /// Keeps the hover actions visible even when the pointer leaves the card,
  /// so the overflow menu's anchor stays alive while it is open.
  final bool forceActionsVisible;

  /// Notified when the overflow menu opens or closes.
  final ValueChanged<bool>? onMenuOpenChanged;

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
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          transform: Matrix4.translationValues(0, _hover ? -2 : 0, 0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: ClipRRect(
                  borderRadius: LumenRadius.rMd,
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      Container(color: p.raised),
                      MeowImage(ref: widget.ref, width: widget.imageWidth),
                      const DecoratedBox(
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.topCenter,
                            end: Alignment.bottomCenter,
                            colors: [Color(0x00000000), Color(0x99000000)],
                            stops: [0.55, 1],
                          ),
                        ),
                      ),
                      if (widget.played)
                        const Positioned(
                          top: LumenSpace.sm,
                          left: LumenSpace.sm,
                          child: LumenBadge('✓', tone: LumenBadgeTone.solid),
                        ),
                      Positioned(
                        top: LumenSpace.sm,
                        right: LumenSpace.sm,
                        child: LumenCardActions(
                          visible: _hover || widget.forceActionsVisible,
                          played: widget.played,
                          favorite: widget.favorite,
                          onToggleWatched: widget.onToggleWatched,
                          onToggleFavorite: widget.onToggleFavorite,
                          onMenu: widget.onMenu,
                          onMenuOpenChanged: widget.onMenuOpenChanged,
                        ),
                      ),
                      if (widget.onPlay != null)
                        Positioned.fill(
                          child: Center(
                            child: LumenHoverPlay(
                              visible: _hover,
                              onTap: widget.onPlay!,
                            ),
                          ),
                        ),
                      if (widget.progress > 0)
                        Positioned(
                          left: 0,
                          right: 0,
                          bottom: 0,
                          child: LumenProgress(
                            value: widget.progress,
                            inline: true,
                          ),
                        ),
                    ],
                  ),
                ),
              ),
              const SizedBox(height: LumenSpace.sm),
              Text(
                widget.title,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: LumenType.label.copyWith(
                  fontSize: 13.5,
                  color: _hover ? p.accent : p.textPrimary,
                ),
              ),
              if (widget.subtitle != null && widget.subtitle!.isNotEmpty)
                Text(
                  widget.subtitle!,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.caption.copyWith(color: p.textTertiary),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// 16:9 继续观看卡：圆角 14，居中迷你播放键，右下角剩余时间，贴底进度
/// （规范 §3.7）。
class LumenWideCard extends StatefulWidget {
  const LumenWideCard({
    super.key,
    required this.title,
    this.subtitle,
    this.ref,
    this.progress = 0,
    this.played = false,
    this.favorite = false,
    this.imageWidth = 236,
    this.remaining,
    this.onTap,
    this.onPlay,
    this.onToggleWatched,
    this.onToggleFavorite,
    this.onMenu,
    this.forceActionsVisible = false,
    this.onMenuOpenChanged,
  });

  final String title;
  final String? subtitle;
  final ImageRef? ref;
  final double progress;
  final bool played;
  final bool favorite;
  final double imageWidth;

  /// Already formatted remaining time; null hides the label.
  final String? remaining;
  final VoidCallback? onTap;
  final VoidCallback? onPlay;

  /// Hover-only card actions; null hides the matching button.
  final VoidCallback? onToggleWatched;
  final VoidCallback? onToggleFavorite;

  /// Builds the overflow menu's content; shown anchored to the ⋯ button.
  final Widget Function(VoidCallback close)? onMenu;

  /// Keeps the hover actions visible even when the pointer leaves the card,
  /// so the overflow menu's anchor stays alive while it is open.
  final bool forceActionsVisible;

  /// Notified when the overflow menu opens or closes.
  final ValueChanged<bool>? onMenuOpenChanged;

  @override
  State<LumenWideCard> createState() => _LumenWideCardState();
}

class _LumenWideCardState extends State<LumenWideCard> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          transform: Matrix4.translationValues(0, _hover ? -2 : 0, 0),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: ClipRRect(
                  borderRadius: LumenRadius.rMd,
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      Container(color: p.raised),
                      MeowImage(ref: widget.ref, width: widget.imageWidth),
                      const DecoratedBox(
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.topCenter,
                            end: Alignment.bottomCenter,
                            colors: [Color(0x00000000), Color(0xB3000000)],
                            stops: [0.45, 1],
                          ),
                        ),
                      ),
                      if (widget.played)
                        const Positioned(
                          top: LumenSpace.sm,
                          left: LumenSpace.sm,
                          child: LumenBadge('✓', tone: LumenBadgeTone.solid),
                        ),
                      Positioned(
                        top: LumenSpace.sm,
                        right: LumenSpace.sm,
                        child: LumenCardActions(
                          visible: _hover || widget.forceActionsVisible,
                          played: widget.played,
                          favorite: widget.favorite,
                          onToggleWatched: widget.onToggleWatched,
                          onToggleFavorite: widget.onToggleFavorite,
                          onMenu: widget.onMenu,
                          onMenuOpenChanged: widget.onMenuOpenChanged,
                        ),
                      ),
                      if (widget.onPlay != null)
                        Positioned.fill(
                          child: Center(
                            child: LumenHoverPlay(
                              visible: _hover,
                              size: 44,
                              onTap: widget.onPlay!,
                            ),
                          ),
                        ),
                      if (widget.remaining != null)
                        Positioned(
                          right: LumenSpace.sm,
                          bottom: LumenSpace.sm,
                          child: Text(
                            widget.remaining!,
                            style: LumenType.caption.copyWith(
                              fontSize: 10.5,
                              color: Colors.white.withValues(alpha: 0.9),
                              fontFeatures: const [
                                FontFeature.tabularFigures(),
                              ],
                            ),
                          ),
                        ),
                      if (widget.progress > 0)
                        Positioned(
                          left: 0,
                          right: 0,
                          bottom: 0,
                          child: LumenProgress(
                            value: widget.progress,
                            inline: true,
                          ),
                        ),
                    ],
                  ),
                ),
              ),
              const SizedBox(height: LumenSpace.sm),
              Text(
                widget.title,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: LumenType.label.copyWith(
                  fontSize: 13.5,
                  color: _hover ? p.accent : p.textPrimary,
                ),
              ),
              if (widget.subtitle != null && widget.subtitle!.isNotEmpty)
                Text(
                  widget.subtitle!,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.caption.copyWith(color: p.textTertiary),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// 规范 §3.6 迷你播放键：40（或 44）圆，黑 42% + 12 模糊，hover 时
/// opacity 0→1、scale .9→1。不可见时不接收点击。
class LumenHoverPlay extends StatelessWidget {
  const LumenHoverPlay({
    super.key,
    required this.visible,
    required this.onTap,
    this.size = LumenSizes.miniPlay,
  });

  final bool visible;
  final VoidCallback onTap;
  final double size;

  @override
  Widget build(BuildContext context) {
    return IgnorePointer(
      ignoring: !visible,
      child: AnimatedOpacity(
        opacity: visible ? 1 : 0,
        duration: LumenMotion.fast,
        curve: LumenMotion.standard,
        child: AnimatedScale(
          scale: visible ? 1 : 0.9,
          duration: LumenMotion.base,
          curve: LumenMotion.standard,
          child: MouseRegion(
            cursor: SystemMouseCursors.click,
            child: GestureDetector(
              onTap: onTap,
              child: ClipOval(
                child: BackdropFilter(
                  filter: ImageFilter.blur(
                    sigmaX: LumenMaterial.blurCard,
                    sigmaY: LumenMaterial.blurCard,
                  ),
                  child: Container(
                    width: size,
                    height: size,
                    color: const Color(0x6B000000),
                    child: Icon(
                      Icons.play_arrow_rounded,
                      size: size * 0.55,
                      color: Colors.white,
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
