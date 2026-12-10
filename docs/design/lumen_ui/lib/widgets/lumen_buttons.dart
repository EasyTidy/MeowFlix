// Lumen 按钮族：Primary / Secondary / Ghost / Danger / IconButton / Segmented / Tag
//
// 设计约定
// · 只有 Primary 用金色。一屏出现两个以上金色实心按钮就算超标。
// · 所有按钮按下时缩到 0.97，120ms；不做弹跳，影院里要稳。
// · 高度三档：48 / 38 / 32；可点区域永远不小于 44。

import 'package:material_ui/material_ui.dart';

import '../theme/lumen_tokens.dart';
import '../theme/lumen_theme.dart';

enum LumenButtonVariant { primary, secondary, ghost, danger }
enum LumenButtonSize { lg, md, sm }

class LumenButton extends StatefulWidget {
  const LumenButton({
    super.key,
    required this.label,
    this.icon,
    this.onTap,
    this.variant = LumenButtonVariant.primary,
    this.size = LumenButtonSize.lg,
    this.expand = false,
    this.loading = false,
    this.trailing,
  });

  final String label;
  final IconData? icon;
  final VoidCallback? onTap;
  final LumenButtonVariant variant;
  final LumenButtonSize size;
  final bool expand;
  final bool loading;
  final Widget? trailing;

  @override
  State<LumenButton> createState() => _LumenButtonState();
}

class _LumenButtonState extends State<LumenButton> {
  bool _down = false;

  bool get _enabled => widget.onTap != null && !widget.loading;

  double get _height => switch (widget.size) {
        LumenButtonSize.lg => LumenSizes.buttonHeight,
        LumenButtonSize.md => LumenSizes.buttonHeightSm,
        LumenButtonSize.sm => 32,
      };

  EdgeInsetsGeometry get _padding => switch (widget.size) {
        LumenButtonSize.lg => const EdgeInsets.symmetric(horizontal: LumenSpace.xl),
        LumenButtonSize.md => const EdgeInsets.symmetric(horizontal: LumenSpace.lg),
        LumenButtonSize.sm => const EdgeInsets.symmetric(horizontal: LumenSpace.md),
      };

  TextStyle get _textStyle => switch (widget.size) {
        LumenButtonSize.lg => LumenType.label.copyWith(fontSize: 15, fontWeight: FontWeight.w600),
        LumenButtonSize.md => LumenType.label.copyWith(fontWeight: FontWeight.w600),
        LumenButtonSize.sm => LumenType.caption.copyWith(fontWeight: FontWeight.w600),
      };

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final isDark = Theme.of(context).brightness == Brightness.dark;

    Color bg;
    Color fg;
    Border? border;
    List<BoxShadow>? shadow;

    switch (widget.variant) {
      case LumenButtonVariant.primary:
        bg = p.accent;
        fg = isDark ? LumenColors.onAccent : LumenColorsLight.onAccent;
        shadow = LumenShadow.e1;
      case LumenButtonVariant.secondary:
        bg = isDark ? p.raised : p.surface;
        fg = p.textPrimary;
        border = Border.all(color: p.hairline, width: 1);
      case LumenButtonVariant.ghost:
        bg = Colors.transparent;
        fg = p.textSecondary;
      case LumenButtonVariant.danger:
        bg = LumenColors.dangerSoft;
        fg = LumenColors.danger;
        border = Border.all(color: LumenColors.danger.withValues(alpha: 0.28));
    }

    // 按下态：主按钮压暗，其它按钮浮出一层白雾
    if (_down && _enabled) {
      bg = switch (widget.variant) {
        LumenButtonVariant.primary => LumenColors.accentPressed,
        LumenButtonVariant.danger => LumenColors.danger.withValues(alpha: 0.2),
        _ => isDark ? p.overlay : p.raised,
      };
    }

    final content = Row(
      mainAxisSize: widget.expand ? MainAxisSize.max : MainAxisSize.min,
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        if (widget.loading)
          SizedBox(
            width: 16,
            height: 16,
            child: CircularProgressIndicator(strokeWidth: 2, color: fg),
          )
        else if (widget.icon != null) ...[
          Icon(widget.icon, size: widget.size == LumenButtonSize.sm ? 15 : 18, color: fg),
          SizedBox(width: widget.size == LumenButtonSize.sm ? 6 : LumenSpace.sm),
        ],
        Flexible(
          child: Text(
            widget.label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: _textStyle.copyWith(color: fg),
          ),
        ),
        if (widget.trailing != null) ...[
          const SizedBox(width: LumenSpace.sm),
          widget.trailing!,
        ],
      ],
    );

    return Semantics(
      button: true,
      enabled: _enabled,
      label: widget.label,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTapDown: _enabled ? (_) => setState(() => _down = true) : null,
        onTapCancel: _enabled ? () => setState(() => _down = false) : null,
        onTapUp: _enabled
            ? (_) {
                setState(() => _down = false);
                widget.onTap!.call();
              }
            : null,
        child: AnimatedScale(
          scale: _down && _enabled ? 0.97 : 1,
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          child: AnimatedContainer(
            duration: LumenMotion.fast,
            curve: LumenMotion.standard,
            height: _height,
            width: widget.expand ? double.infinity : null,
            padding: _padding,
            decoration: BoxDecoration(
              color: bg,
              borderRadius: LumenRadius.rMd,
              border: border,
              boxShadow: shadow,
              // 主按钮顶部一道 8% 高光，模拟金属反光
              gradient: widget.variant == LumenButtonVariant.primary
                  ? LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: [Colors.white.withValues(alpha: 0.16), Colors.transparent],
                      stops: const [0, 0.55],
                    )
                  : null,
            ),
            child: Opacity(opacity: _enabled ? 1 : 0.38, child: content),
          ),
        ),
      ),
    );
  }
}

/// 圆形图标按钮，44×44 触达区，hover/按下浮一层 surface。
class LumenIconButton extends StatelessWidget {
  const LumenIconButton({
    super.key,
    required this.icon,
    this.onTap,
    this.tooltip,
    this.active = false,
    this.size = LumenSizes.iconButton,
  });

  final IconData icon;
  final VoidCallback? onTap;
  final String? tooltip;
  final bool active;
  final double size;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final btn = Material(
      color: active ? p.accentSoft : Colors.transparent,
      shape: const CircleBorder(),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: SizedBox(
          width: size,
          height: size,
          child: Icon(
            icon,
            size: 20,
            color: active ? p.accent : p.textSecondary,
          ),
        ),
      ),
    );
    return tooltip == null ? btn : Tooltip(message: tooltip!, child: btn);
  }
}

/// 分段控件：剧集/演员/相似、全部/电影/剧集 这类二到四项切换。
/// 选中项是一块会滑动的金色胶囊（AnimatedAlign 实现，0 依赖）。
class LumenSegmented extends StatelessWidget {
  const LumenSegmented({
    super.key,
    required this.items,
    required this.index,
    required this.onChanged,
    this.dense = false,
  });

  final List<String> items;
  final int index;
  final ValueChanged<int> onChanged;
  final bool dense;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final height = dense ? 32.0 : 40.0;
    return Container(
      height: height,
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(
        color: p.raised,
        borderRadius: LumenRadius.rFull,
        border: Border.all(color: p.hairline),
      ),
      child: Stack(
        children: [
          AnimatedAlign(
            duration: LumenMotion.base,
            curve: LumenMotion.emphasized,
            alignment: Alignment(-1 + 2 * index / (items.length - 1), 0),
            child: FractionallySizedBox(
              widthFactor: 1 / items.length,
              child: Container(
                decoration: BoxDecoration(
                  color: p.overlay,
                  borderRadius: LumenRadius.rFull,
                  border: Border.all(color: p.hairline),
                  boxShadow: LumenShadow.e1,
                ),
              ),
            ),
          ),
          Row(
            children: [
              for (var i = 0; i < items.length; i++)
                Expanded(
                  child: GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onTap: () => onChanged(i),
                    child: Center(
                      child: AnimatedDefaultTextStyle(
                        duration: LumenMotion.fast,
                        style: LumenType.label.copyWith(
                          fontSize: dense ? 12 : 13,
                          fontWeight: i == index ? FontWeight.w600 : FontWeight.w500,
                          color: i == index ? p.textPrimary : p.textSecondary,
                        ),
                        child: Text(items[i]),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ],
      ),
    );
  }
}

/// 标签片：题材筛选、4K/HDR 角标。选中时金描边 + 12% 金底。
class LumenTag extends StatelessWidget {
  const LumenTag({
    super.key,
    required this.label,
    this.selected = false,
    this.onTap,
    this.icon,
  });

  final String label;
  final bool selected;
  final VoidCallback? onTap;
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      onTap: onTap,
      child: AnimatedContainer(
        duration: LumenMotion.fast,
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
        decoration: BoxDecoration(
          color: selected ? p.accentSoft : p.raised,
          borderRadius: LumenRadius.rFull,
          border: Border.all(
            color: selected ? p.accent.withValues(alpha: 0.5) : p.hairline,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (icon != null) ...[
              Icon(icon, size: 13, color: selected ? p.accent : p.textSecondary),
              const SizedBox(width: 5),
            ],
            Text(
              label,
              style: LumenType.label.copyWith(
                fontSize: 12.5,
                color: selected ? p.accent : p.textSecondary,
                fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }
}