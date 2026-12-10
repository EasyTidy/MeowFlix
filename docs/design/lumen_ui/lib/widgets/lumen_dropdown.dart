// Lumen 下拉选择：LumenSelect<T>
//
// 不用 PopupMenuButton，因为它撑不开自定义行高与分组。
// 这里用 OverlayPortal + CompositedTransformFollower：菜单贴着输入框弹出，
// 展开动画 200ms 淡入 + 上移 4px，背景一层 32 blur 的磨砂，12px 圆角。

import 'package:material_ui/material_ui.dart';

import '../theme/lumen_tokens.dart';
import '../theme/lumen_theme.dart';

class LumenSelectItem<T> {
  const LumenSelectItem({
    required this.value,
    required this.label,
    this.icon,
    this.hint,
    this.group,
    this.enabled = true,
  });

  final T value;
  final String label;
  final IconData? icon;
  final String? hint;
  final String? group;
  final bool enabled;
}

class LumenSelect<T> extends StatefulWidget {
  const LumenSelect({
    super.key,
    required this.items,
    required this.value,
    required this.onChanged,
    this.label,
    this.placeholder = '请选择',
    this.leadingIcon,
    this.menuWidth,
    this.showCheck = true,
  });

  final List<LumenSelectItem<T>> items;
  final T? value;
  final ValueChanged<T?> onChanged;
  final String? label;
  final String placeholder;
  final IconData? leadingIcon;
  final double? menuWidth;
  final bool showCheck;

  @override
  State<LumenSelect<T>> createState() => _LumenSelectState<T>();
}

class _LumenSelectState<T> extends State<LumenSelect<T>> {
  final _link = LayerLink();
  final _portal = OverlayPortalController();
  bool _open = false;

  LumenSelectItem<T>? get _current {
    for (final i in widget.items) {
      if (i.value == widget.value) return i;
    }
    return null;
  }

  void _toggle() {
    if (_open) {
      _close();
    } else {
      _open = true;
      _portal.show();
      setState(() {});
    }
  }

  void _close() {
    if (!_open) return;
    _open = false;
    _portal.hide();
    if (mounted) setState(() {});
  }

  void _pick(LumenSelectItem<T> item) {
    if (!item.enabled) return;
    widget.onChanged(item.value);
    _close();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final current = _current;
    final hasValue = current != null;

    final field = GestureDetector(
      onTap: _toggle,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (widget.label != null)
            Padding(
              padding: const EdgeInsets.only(left: 2, bottom: 6),
              child: Text(widget.label!,
                  style: LumenType.label.copyWith(
                      fontSize: 12,
                      color: _open ? p.accent : p.textTertiary)),
            ),
          AnimatedContainer(
            duration: LumenMotion.fast,
            height: LumenSizes.fieldHeight,
            padding: const EdgeInsets.symmetric(horizontal: LumenSpace.lg),
            decoration: BoxDecoration(
              color: p.raised,
              borderRadius: LumenRadius.rMd,
              border: Border.all(
                  color: _open ? p.accent : p.hairline,
                  width: _open ? 1.5 : 1),
              boxShadow: _open ? LumenShadow.focusRing : null,
            ),
            child: Row(
              children: [
                if (widget.leadingIcon != null) ...[
                  Icon(widget.leadingIcon,
                      size: 18,
                      color: _open ? p.accent : p.textTertiary),
                  const SizedBox(width: 10),
                ],
                Expanded(
                  child: Text(
                    hasValue ? current.label : widget.placeholder,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: LumenType.body.copyWith(
                      color: hasValue ? p.textPrimary : p.textTertiary,
                      fontSize: 14.5,
                    ),
                  ),
                ),
                if (hasValue && current.hint != null) ...[
                  Text(current.hint!,
                      style: LumenType.caption.copyWith(color: p.textTertiary)),
                  const SizedBox(width: 8),
                ],
                // 箭头 180° 翻转，不用 AnimatedIcon 以免引入默认曲线
                AnimatedRotation(
                  turns: _open ? 0.5 : 0,
                  duration: LumenMotion.base,
                  curve: LumenMotion.emphasized,
                  child: Icon(Icons.keyboard_arrow_down_rounded,
                      size: 20,
                      color: _open ? p.accent : p.textSecondary),
                ),
              ],
            ),
          ),
        ],
      ),
    );

    return OverlayPortal(
      controller: _portal,
      overlayChildBuilder: (ctx) {
        // 点击外部关闭
        return Stack(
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
              targetAnchor: Alignment.bottomLeft,
              followerAnchor: Alignment.topLeft,
              offset: const Offset(0, 8),
              child: _Menu<T>(
                items: widget.items,
                current: widget.value,
                width: widget.menuWidth ??
                    MediaQuery.sizeOf(context).width -
                        LumenSpace.page * 2,
                showCheck: widget.showCheck,
                onPick: _pick,
              ),
            ),
          ],
        );
      },
      child: CompositedTransformTarget(link: _link, child: field),
    );
  }
}

class _Menu<T> extends StatefulWidget {
  const _Menu({
    required this.items,
    required this.current,
    required this.width,
    required this.showCheck,
    required this.onPick,
  });

  final List<LumenSelectItem<T>> items;
  final T? current;
  final double width;
  final bool showCheck;
  final ValueChanged<LumenSelectItem<T>> onPick;

  @override
  State<_Menu<T>> createState() => _MenuState<T>();
}

class _MenuState<T> extends State<_Menu<T>>
    with SingleTickerProviderStateMixin {
  late final _c = AnimationController(
      vsync: this, duration: LumenMotion.base)
    ..forward();
  late final Animation<double> _fade =
      CurvedAnimation(parent: _c, curve: LumenMotion.standard);
  late final Animation<Offset> _slide = Tween<Offset>(
    begin: const Offset(0, -0.03),
    end: Offset.zero,
  ).animate(CurvedAnimation(parent: _c, curve: LumenMotion.emphasized));

  int? _hover;

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final maxH = MediaQuery.sizeOf(context).height * 0.42;

    String? lastGroup;
    final children = <Widget>[];
    for (var i = 0; i < widget.items.length; i++) {
      final it = widget.items[i];
      if (it.group != null && it.group != lastGroup) {
        lastGroup = it.group;
        children.add(Padding(
          padding: const EdgeInsets.fromLTRB(
              LumenSpace.md, LumenSpace.sm, LumenSpace.md, 4),
          child: Text(it.group!.toUpperCase(),
              style: LumenType.caption.copyWith(
                  fontSize: 10, color: p.textTertiary, letterSpacing: 1.2)),
        ));
      }
      final selected = it.value == widget.current;
      final hovered = _hover == i;
      children.add(MouseRegion(
        onEnter: (_) => setState(() => _hover = i),
        onExit: (_) => setState(() => _hover = null),
        child: GestureDetector(
          onTap: () => widget.onPick(it),
          child: AnimatedContainer(
            duration: LumenMotion.fast,
            height: 42,
            margin: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
            padding: const EdgeInsets.symmetric(horizontal: LumenSpace.sm),
            decoration: BoxDecoration(
              color: hovered && it.enabled
                  ? Colors.white.withValues(alpha: 0.05)
                  : Colors.transparent,
              borderRadius: LumenRadius.rSm,
            ),
            child: Row(
              children: [
                if (it.icon != null) ...[
                  Icon(it.icon,
                      size: 16,
                      color: selected
                          ? p.accent
                          : it.enabled
                              ? p.textSecondary
                              : p.textTertiary.withValues(alpha: 0.4)),
                  const SizedBox(width: 9),
                ],
                Expanded(
                  child: Text(
                    it.label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: LumenType.body.copyWith(
                      fontSize: 14,
                      color: !it.enabled
                          ? p.textTertiary.withValues(alpha: 0.4)
                          : selected
                              ? p.accent
                              : p.textPrimary,
                      fontWeight:
                          selected ? FontWeight.w600 : FontWeight.w400,
                    ),
                  ),
                ),
                if (it.hint != null)
                  Text(it.hint!,
                      style: LumenType.caption.copyWith(color: p.textTertiary)),
                if (selected && widget.showCheck)
                  Padding(
                    padding: const EdgeInsets.only(left: 8),
                    child: Icon(Icons.check_rounded, size: 16, color: p.accent),
                  ),
              ],
            ),
          ),
        ),
      ));
    }

    return FadeTransition(
      opacity: _fade,
      child: SlideTransition(
        position: _slide,
        child: Material(
          color: Colors.transparent,
          child: Container(
            width: widget.width,
            constraints: BoxConstraints(maxHeight: maxH),
            decoration: BoxDecoration(
              color: p.overlay,
              borderRadius: LumenRadius.rMd,
              border: Border.all(color: p.hairline),
              boxShadow: LumenShadow.e3,
            ),
            clipBehavior: Clip.antiAlias,
            child: SingleChildScrollView(
              padding: const EdgeInsets.symmetric(vertical: 6),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: children,
              ),
            ),
          ),
        ),
      ),
    );
  }
}