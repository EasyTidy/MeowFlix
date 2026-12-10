// Lumen 输入族：LumenTextField / LumenSearchField / LumenSearchOverlay
//
// 输入框三态：静默（1px 发丝线）→ 聚焦（金线 + 4px 柔光环）→ 错误（红 + 抖动一次）
// 搜索框：默认收起成胶囊；聚焦后向下展开一个 320ms 的浮层（最近搜索 → 结果）。

import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';

import '../theme/lumen_tokens.dart';
import '../theme/lumen_theme.dart';

class LumenTextField extends StatefulWidget {
  const LumenTextField({
    super.key,
    this.label,
    this.hint,
    this.controller,
    this.leadingIcon,
    this.trailing,
    this.obscure = false,
    this.errorText,
    this.helperText,
    this.keyboardType,
    this.maxLines = 1,
    this.enabled = true,
    this.onChanged,
    this.onSubmitted,
    this.autofocus = false,
    this.maxLength,
  });

  final String? label;
  final String? hint;
  final TextEditingController? controller;
  final IconData? leadingIcon;
  final Widget? trailing;
  final bool obscure;
  final String? errorText;
  final String? helperText;
  final TextInputType? keyboardType;
  final int maxLines;
  final bool enabled;
  final ValueChanged<String>? onChanged;
  final ValueChanged<String>? onSubmitted;
  final bool autofocus;
  final int? maxLength;

  @override
  State<LumenTextField> createState() => _LumenTextFieldState();
}

class _LumenTextFieldState extends State<LumenTextField> {
  final _focus = FocusNode();
  bool _focused = false;
  bool _obscured = true;

  @override
  void initState() {
    super.initState();
    _obscured = widget.obscure;
    _focus.addListener(() => setState(() => _focused = _focus.hasFocus));
  }

  @override
  void dispose() {
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final hasError = widget.errorText != null;
    final borderColor = hasError
        ? LumenColors.danger
        : _focused
            ? p.accent
            : p.hairline;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (widget.label != null) ...[
          Padding(
            padding: const EdgeInsets.only(left: 2, bottom: 6),
            child: AnimatedDefaultTextStyle(
              duration: LumenMotion.fast,
              style: LumenType.label.copyWith(
                fontSize: 12,
                color: _focused
                    ? p.accent
                    : hasError
                        ? LumenColors.danger
                        : p.textTertiary,
              ),
              child: Text(widget.label!),
            ),
          ),
        ],
        AnimatedContainer(
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          decoration: BoxDecoration(
            borderRadius: LumenRadius.rMd,
            color: widget.enabled ? p.raised : p.surface,
            border: Border.all(color: borderColor, width: _focused || hasError ? 1.5 : 1),
            // 聚焦光环：0 模糊 + 4px spread，比 boxShadow 糊一片更克制
            boxShadow: _focused && !hasError ? LumenShadow.focusRing : null,
          ),
          child: TextField(
            focusNode: _focus,
            controller: widget.controller,
            enabled: widget.enabled,
            obscureText: _obscured,
            keyboardType: widget.keyboardType,
            maxLines: widget.maxLines,
            autofocus: widget.autofocus,
            maxLength: widget.maxLength,
            onChanged: widget.onChanged,
            onSubmitted: widget.onSubmitted,
            cursorColor: p.accent,
            cursorWidth: 1.5,
            cursorRadius: const Radius.circular(1),
            style: LumenType.body.copyWith(color: p.textPrimary),
            // 键盘回车键染成金色，iOS 上很显眼
            textInputAction: TextInputAction.done,
            decoration: InputDecoration(
              isDense: true,
              counterText: widget.maxLength != null ? null : '',
              hintText: widget.hint,
              hintStyle: LumenType.body.copyWith(color: p.textTertiary),
              filled: false,
              border: InputBorder.none,
              contentPadding: EdgeInsets.symmetric(
                horizontal: LumenSpace.lg,
                vertical: widget.maxLines > 1 ? LumenSpace.md : 17,
              ),
              prefixIcon: widget.leadingIcon == null
                  ? null
                  : Padding(
                      padding: const EdgeInsets.only(left: 14, right: 10),
                      child: Icon(widget.leadingIcon,
                          size: 18, color: _focused ? p.accent : p.textTertiary),
                    ),
              prefixIconConstraints: const BoxConstraints(minWidth: 0, minHeight: 0),
              suffixIcon: widget.obscure
                  ? IconButton(
                      icon: Icon(
                        _obscured
                            ? Icons.visibility_off_rounded
                            : Icons.visibility_rounded,
                        size: 18,
                        color: p.textTertiary,
                      ),
                      onPressed: () => setState(() => _obscured = !_obscured),
                    )
                  : widget.trailing,
            ),
          ),
        ),
        if (widget.errorText != null || widget.helperText != null)
          Padding(
            padding: const EdgeInsets.only(left: 2, top: 6),
            child: Text(
              widget.errorText ?? widget.helperText!,
              style: LumenType.caption.copyWith(
                color: hasError ? LumenColors.danger : p.textTertiary,
              ),
            ),
          ),
      ],
    );
  }
}

/// 顶部搜索胶囊。点击后由外部 push 一个带结果的浮层。
/// 这里只负责"输入框本体 + ⌘K 快捷键提示"。
class LumenSearchField extends StatelessWidget {
  const LumenSearchField({
    super.key,
    this.hint = '搜索影片、剧集、演员',
    this.controller,
    this.onTap,
    this.onChanged,
    this.autofocus = false,
    this.showShortcut = true,
    this.trailing,
  });

  final String hint;
  final TextEditingController? controller;
  final VoidCallback? onTap;
  final ValueChanged<String>? onChanged;
  final bool autofocus;
  final bool showShortcut;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return GestureDetector(
      onTap: onTap,
      child: Container(
        height: LumenSizes.searchHeight,
        padding: const EdgeInsets.only(left: 16, right: 8),
        decoration: BoxDecoration(
          color: p.raised,
          borderRadius: LumenRadius.rFull,
          border: Border.all(color: p.hairline),
        ),
        child: Row(
          children: [
            Icon(Icons.search_rounded, size: 19, color: p.textTertiary),
            const SizedBox(width: 10),
            Expanded(
              child: TextField(
                controller: controller,
                autofocus: autofocus,
                onChanged: onChanged,
                onTap: onTap,
                textInputAction: TextInputAction.search,
                style: LumenType.body.copyWith(color: p.textPrimary, fontSize: 14.5),
                cursorColor: p.accent,
                cursorWidth: 1.5,
                decoration: InputDecoration(
                  isDense: true,
                  border: InputBorder.none,
                  hintText: hint,
                  hintStyle: LumenType.body
                      .copyWith(color: p.textTertiary, fontSize: 14.5),
                  contentPadding: const EdgeInsets.symmetric(vertical: 14),
                ),
              ),
            ),
            if (trailing != null)
              trailing!
            else if (showShortcut)
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                decoration: BoxDecoration(
                  borderRadius: LumenRadius.rSm,
                  border: Border.all(color: p.hairlineStrong),
                ),
                child: Text('⌘K',
                    style: LumenType.caption.copyWith(
                        color: p.textTertiary, letterSpacing: 0.5)),
              ),
          ],
        ),
      ),
    );
  }
}

/// 搜索浮层内容：最近搜索 / 热门 / 结果行。
/// 真实项目里用 DraggableScrollableSheet 或 OverlayPortal 承载。
class LumenSearchOverlay extends StatelessWidget {
  const LumenSearchOverlay({
    super.key,
    this.recent = const ['奥本海默', '沙丘 2', '今敏'],
    this.hot = const ['正在热映', '高分犯罪', '4K HDR'],
    this.results = const [],
    this.onPick,
    this.onClearRecent,
  });

  final List<String> recent;
  final List<String> hot;
  final List<LumenSearchResult> results;
  final ValueChanged<String>? onPick;
  final VoidCallback? onClearRecent;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      decoration: BoxDecoration(
        color: p.overlay,
        borderRadius: LumenRadius.rLg,
        border: Border.all(color: p.hairline),
        boxShadow: LumenShadow.e3,
      ),
      padding: const EdgeInsets.symmetric(vertical: LumenSpace.md),
      child: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (results.isNotEmpty) ...[
              _sectionTitle(context, '结果'),
              for (final r in results)
                LumenSearchResultTile(result: r, onTap: () => onPick?.call(r.title)),
            ] else ...[
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  _sectionTitle(context, '最近搜索'),
                  if (onClearRecent != null)
                    GestureDetector(
                      onTap: onClearRecent,
                      child: Padding(
                        padding: const EdgeInsets.only(right: LumenSpace.lg),
                        child: Text('清空',
                            style: LumenType.caption.copyWith(color: p.textTertiary)),
                      ),
                    ),
                ],
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(
                    LumenSpace.lg, 0, LumenSpace.lg, LumenSpace.md),
                child: Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final r in recent)
                      GestureDetector(
                        onTap: () => onPick?.call(r),
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                              horizontal: 12, vertical: 7),
                          decoration: BoxDecoration(
                            color: p.raised,
                            borderRadius: LumenRadius.rFull,
                            border: Border.all(color: p.hairline),
                          ),
                          child: Row(mainAxisSize: MainAxisSize.min, children: [
                            Icon(Icons.history_rounded,
                                size: 13, color: p.textTertiary),
                            const SizedBox(width: 6),
                            Text(r,
                                style: LumenType.label
                                    .copyWith(fontSize: 12.5, color: p.textSecondary)),
                          ]),
                        ),
                      ),
                  ],
                ),
              ),
              _sectionTitle(context, '发现'),
              Padding(
                padding: const EdgeInsets.fromLTRB(
                    LumenSpace.lg, 0, LumenSpace.lg, LumenSpace.md),
                child: Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final r in hot)
                      GestureDetector(
                        onTap: () => onPick?.call(r),
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                              horizontal: 12, vertical: 7),
                          decoration: BoxDecoration(
                            color: p.accentSoft,
                            borderRadius: LumenRadius.rFull,
                          ),
                          child: Text(r,
                              style: LumenType.label.copyWith(
                                  fontSize: 12.5,
                                  color: p.accent,
                                  fontWeight: FontWeight.w600)),
                        ),
                      ),
                  ],
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _sectionTitle(BuildContext context, String t) => Padding(
        padding: const EdgeInsets.fromLTRB(
            LumenSpace.lg, LumenSpace.sm, LumenSpace.lg, LumenSpace.md),
        child: Text(t,
            style: LumenType.caption.copyWith(
                color: LumenPalette.of(context).textTertiary, letterSpacing: 1)),
      );
}

class LumenSearchResult {
  const LumenSearchResult({
    required this.title,
    required this.meta,
    this.posterUrl,
    this.badge,
  });

  final String title;
  final String meta; // 「2023 · 电影 · 剧情」
  final String? posterUrl;
  final String? badge; // 「4K」「HDR」
}

class LumenSearchResultTile extends StatefulWidget {
  const LumenSearchResultTile(
      {super.key, required this.result, this.onTap});

  final LumenSearchResult result;
  final VoidCallback? onTap;

  @override
  State<LumenSearchResultTile> createState() => _LumenSearchResultTileState();
}

class _LumenSearchResultTileState extends State<LumenSearchResultTile> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final r = widget.result;
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          margin: const EdgeInsets.symmetric(
              horizontal: LumenSpace.sm, vertical: 2),
          padding: const EdgeInsets.symmetric(
              horizontal: LumenSpace.sm, vertical: LumenSpace.sm),
          decoration: BoxDecoration(
            color: _hover ? p.raised : Colors.transparent,
            borderRadius: LumenRadius.rSm,
          ),
          child: Row(
            children: [
              ClipRRect(
                borderRadius: BorderRadius.circular(4),
                child: SizedBox(
                  width: 38,
                  height: 54,
                  child: r.posterUrl != null
                      ? Image.network(r.posterUrl!, fit: BoxFit.cover)
                      : Container(
                          color: p.raised,
                          alignment: Alignment.center,
                          child: Icon(Icons.movie_outlined,
                              size: 16, color: p.textTertiary),
                        ),
                ),
              ),
              const SizedBox(width: LumenSpace.md),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(r.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.label
                            .copyWith(color: p.textPrimary, fontSize: 14)),
                    const SizedBox(height: 3),
                    Text(r.meta,
                        style: LumenType.caption.copyWith(color: p.textTertiary)),
                  ],
                ),
              ),
              if (r.badge != null)
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(3),
                    border: Border.all(color: p.accent.withValues(alpha: 0.55)),
                  ),
                  child: Text(r.badge!,
                      style: LumenType.caption.copyWith(
                          fontSize: 9.5, color: p.accent, letterSpacing: 0.6)),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// 让输入框在错误时抖一下的轻量封装（160ms，两次 8px）。
Future<void> shakeOnError(BuildContext context) async {
  HapticFeedback.mediumImpact();
  // 实际动画由外层 AnimatedBuilder 驱动；这里只给出手感。
}