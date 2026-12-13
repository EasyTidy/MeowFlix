import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';

/// The numbers every settings page shares. Pages take them from here instead
/// of picking their own, which is what keeps the rows and controls lined up.
abstract final class SettingsMetrics {
  /// Settings read as one centred column, however wide the window is.
  static const contentWidth = 920.0;
  static const gutter = LumenSpace.xxl;

  /// Every text field and dropdown in a row is this wide, so both edges of
  /// the control column line up down the page.
  static const controlWidth = 320.0;

  /// Below this row width the control moves under its label.
  static const stackBelow = 560.0;

  static const rowMinHeight = 64.0;
  static const rowPadding = LumenSpace.md;
  static const cardPadding = LumenSpace.lg;

  /// Horizontal inset that centres the content column in [width].
  static double inset(double width) =>
      math.max(gutter, (width - contentWidth) / 2);
}

/// The three text styles settings content uses: a 14px label, 14px body and
/// a 12px secondary line.
abstract final class SettingsText {
  static TextStyle label(BuildContext context) => TextStyle(
        color: LumenPalette.of(context).textPrimary,
        fontSize: 14,
        height: 1.4,
        fontWeight: FontWeight.w500,
      );

  static TextStyle body(BuildContext context) => TextStyle(
        color: LumenPalette.of(context).textPrimary,
        fontSize: 14,
        height: 1.4,
      );

  static TextStyle secondary(BuildContext context) => TextStyle(
        color: LumenPalette.of(context).textSecondary,
        fontSize: 12,
        height: 1.45,
      );
}

/// Insets [child] to the settings content column.
class SettingsColumn extends StatelessWidget {
  const SettingsColumn({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) => Padding(
        padding: EdgeInsets.symmetric(
          horizontal: SettingsMetrics.inset(constraints.maxWidth),
        ),
        child: child,
      ),
    );
  }
}

/// The scrolling body of a settings page. The list spans the window, so the
/// scrollbar sits at the window edge and the wheel works over the gutters;
/// only its content is inset to the column.
class SettingsScroll extends StatelessWidget {
  const SettingsScroll({super.key, required this.children});

  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final inset = SettingsMetrics.inset(constraints.maxWidth);
        return ListView(
          padding: EdgeInsets.fromLTRB(inset, 0, inset, LumenSpace.xxl),
          children: children,
        );
      },
    );
  }
}

/// A titled card of related settings. Each child is one row; the card draws
/// the hairlines between them.
class SettingsSection extends ConsumerWidget {
  const SettingsSection({
    super.key,
    required this.title,
    this.children = const [],
    this.body,
  });

  final String title;
  final List<Widget> children;

  /// Replaces the default row column, for sections that lay their rows out
  /// themselves (a reorderable list, for instance). The body draws its own
  /// dividers and horizontal insets.
  final Widget? body;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final p = LumenPalette.of(context);
    final mica = ref.watch(micaEnabledProvider);
    final brightness = Theme.of(context).brightness;
    // Over Mica the card is a faint wash, not a solid surface, so the window
    // material still reads through it (the WinUI card treatment).
    final fill = mica ? LumenMaterial.micaCardFill(brightness) : p.surface;
    final border = mica
        ? LumenMaterial.micaCardBorder(brightness)
        : p.hairline;
    final divider = mica
        ? LumenMaterial.micaCardDivider(brightness)
        : p.hairline;
    return Padding(
      padding: const EdgeInsets.only(bottom: LumenSpace.xl),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.only(
              left: LumenSpace.xs,
              bottom: LumenSpace.sm,
            ),
            child: Text(
              title,
              style: TextStyle(
                color: p.textSecondary,
                fontSize: 13,
                height: 1.38,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
          Container(
            decoration: BoxDecoration(
              color: fill,
              borderRadius: LumenRadius.rMd,
              border: Border.all(color: border),
            ),
            child: body ??
                Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    for (final (index, child) in children.indexed) ...[
                      if (index > 0) Container(height: 1, color: divider),
                      Padding(
                        padding: const EdgeInsets.symmetric(
                          horizontal: SettingsMetrics.cardPadding,
                        ),
                        child: child,
                      ),
                    ],
                  ],
                ),
          ),
        ],
      ),
    );
  }
}

/// A small outlined tag next to a row's label ("固定", "类型"). 11px, tracked
/// out, on the hairline-strong border — the quietest way to classify a row.
class SettingsBadge extends StatelessWidget {
  const SettingsBadge(this.text, {super.key});

  final String text;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(4),
        border: Border.all(color: p.hairlineStrong),
      ),
      child: Text(
        text,
        style: TextStyle(
          color: p.textSecondary,
          fontSize: 11,
          letterSpacing: 0.6,
          height: 1.35,
        ),
      ),
    );
  }
}

/// One settings row: an optional [leading] widget, the label (and helper) on
/// the left, and [child] on the right. Every line in a section is one of
/// these, whether it edits a value, shows a status or lists an item.
///
/// With [controlWidth] the child gets that fixed width, and drops under the
/// label when the row is too narrow to hold both.
class SettingsRow extends StatelessWidget {
  const SettingsRow({
    super.key,
    required this.label,
    this.helper,
    this.badge,
    this.leading,
    this.child,
    this.controlWidth,
    this.labelColor,
    this.helperColor,
  });

  final String label;
  final String? helper;

  /// Optional tag shown right after the label ("固定" / "类型" in the shelf
  /// list). Outlined and quiet so it never competes with the name.
  final String? badge;
  final Widget? leading;
  final Widget? child;
  final double? controlWidth;
  final Color? labelColor;
  final Color? helperColor;

  @override
  Widget build(BuildContext context) {
    final title = Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Flexible(
          child: Text(
            label,
            style: SettingsText.label(context).copyWith(color: labelColor),
          ),
        ),
        if (badge != null && badge!.isNotEmpty) ...[
          const SizedBox(width: LumenSpace.sm),
          SettingsBadge(badge!),
        ],
      ],
    );
    Widget text = Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        title,
        if (helper != null && helper!.isNotEmpty) ...[
          const SizedBox(height: LumenSpace.xxs),
          Text(
            helper!,
            style: SettingsText.secondary(context).copyWith(
              color: helperColor,
            ),
          ),
        ],
      ],
    );
    if (leading != null) {
      text = Row(
        children: [
          leading!,
          const SizedBox(width: LumenSpace.md),
          Expanded(child: text),
        ],
      );
    }
    const padding = EdgeInsets.symmetric(vertical: SettingsMetrics.rowPadding);

    return LayoutBuilder(
      builder: (context, constraints) {
        final control = child;
        final width = controlWidth;
        if (control != null &&
            width != null &&
            constraints.maxWidth < SettingsMetrics.stackBelow) {
          return Padding(
            padding: padding,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                text,
                const SizedBox(height: LumenSpace.sm),
                control,
              ],
            ),
          );
        }
        return ConstrainedBox(
          constraints: const BoxConstraints(
            minHeight: SettingsMetrics.rowMinHeight,
          ),
          child: Padding(
            padding: padding,
            child: Row(
              children: [
                Expanded(child: text),
                if (control != null) ...[
                  const SizedBox(width: LumenSpace.lg),
                  if (width == null)
                    control
                  else
                    SizedBox(width: width, child: control),
                ],
              ],
            ),
          ),
        );
      },
    );
  }
}

/// A reorderable run of settings rows. [leading] and [trailing] rows stay
/// pinned; only the rows built by [itemBuilder] move, and only when dragged
/// by the [SettingsDragHandle] they put in their leading slot.
class SettingsReorder extends ConsumerWidget {
  const SettingsReorder({
    super.key,
    required this.itemCount,
    required this.itemKey,
    required this.itemBuilder,
    required this.onReorderItem,
    this.leading = const [],
    this.trailing = const [],
  });

  final int itemCount;

  /// A stable key per item. Index-based keys would rebuild every row on each
  /// move and break the drag animation.
  final Key Function(int index) itemKey;

  final Widget Function(BuildContext context, int index) itemBuilder;

  /// [newIndex] is already adjusted for the lifted row (Flutter's
  /// `onReorderItem` contract), so callers insert it as-is.
  final void Function(int oldIndex, int newIndex) onReorderItem;
  final List<Widget> leading;
  final List<Widget> trailing;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final p = LumenPalette.of(context);
    final mica = ref.watch(micaEnabledProvider);
    final brightness = Theme.of(context).brightness;
    final divider = mica
        ? LumenMaterial.micaCardDivider(brightness)
        : p.hairline;

    Widget row(Widget child, {required bool divided}) => Container(
          decoration: divided
              ? BoxDecoration(
                  border: Border(bottom: BorderSide(color: divider)),
                )
              : null,
          child: Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: SettingsMetrics.cardPadding,
            ),
            child: child,
          ),
        );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final (i, child) in leading.indexed)
          row(
            child,
            divided: i < leading.length - 1 ||
                itemCount > 0 ||
                trailing.isNotEmpty,
          ),
        if (itemCount > 0)
          ReorderableListView.builder(
            shrinkWrap: true,
            primary: false,
            physics: const NeverScrollableScrollPhysics(),
            buildDefaultDragHandles: false,
            itemCount: itemCount,
            proxyDecorator: (child, index, animation) =>
                _DragProxy(animation: animation, child: child),
            onReorderItem: onReorderItem,
            itemBuilder: (context, index) => Container(
              key: itemKey(index),
              decoration: BoxDecoration(
                border: Border(
                  bottom: BorderSide(
                    color: index < itemCount - 1 || trailing.isNotEmpty
                        ? divider
                        : Colors.transparent,
                  ),
                ),
              ),
              child: Padding(
                padding: const EdgeInsets.symmetric(
                  horizontal: SettingsMetrics.cardPadding,
                ),
                child: itemBuilder(context, index),
              ),
            ),
          ),
        for (final (i, child) in trailing.indexed)
          row(child, divided: i < trailing.length - 1),
      ],
    );
  }
}

/// The grip a reorderable row puts in its leading slot. It is the whole drag
/// surface, so switches and dropdowns elsewhere in the row keep working.
class SettingsDragHandle extends StatelessWidget {
  const SettingsDragHandle({super.key, required this.index, this.tooltip});

  final int index;
  final String? tooltip;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final handle = MouseRegion(
      cursor: SystemMouseCursors.grab,
      child: SizedBox(
        width: 24,
        height: 24,
        child: Icon(Icons.drag_indicator, size: 18, color: p.textTertiary),
      ),
    );
    return ReorderableDragStartListener(
      index: index,
      child: tooltip == null
          ? handle
          : Tooltip(message: tooltip!, child: handle),
    );
  }
}

/// The lifted card that follows the pointer while a row is dragged: the
/// overlay fill, hairline accent border and shadow the design uses.
class _DragProxy extends StatelessWidget {
  const _DragProxy({required this.animation, required this.child});

  final Animation<double> animation;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return AnimatedBuilder(
      animation: animation,
      builder: (context, child) {
        final lift = Curves.easeOut.transform(animation.value);
        return Transform.scale(
          scale: 1 + 0.008 * lift,
          alignment: Alignment.centerLeft,
          child: Container(
            decoration: BoxDecoration(
              color: p.overlay,
              borderRadius: LumenRadius.rSm,
              border: Border.all(color: p.accent.withValues(alpha: 0.5)),
              boxShadow: LumenShadow.e2,
            ),
            child: child,
          ),
        );
      },
      child: ClipRRect(borderRadius: LumenRadius.rSm, child: child),
    );
  }
}

/// A labelled control: text field, dropdown or anything else that should sit
/// in the control column.
class SettingsField extends StatelessWidget {
  const SettingsField({
    super.key,
    required this.label,
    required this.child,
    this.helper,
    this.helperColor,
  });

  final String label;
  final Widget child;
  final String? helper;
  final Color? helperColor;

  @override
  Widget build(BuildContext context) {
    return SettingsRow(
      label: label,
      helper: helper,
      helperColor: helperColor,
      controlWidth: SettingsMetrics.controlWidth,
      child: child,
    );
  }
}

class SettingsToggle extends StatelessWidget {
  const SettingsToggle({
    super.key,
    required this.label,
    required this.value,
    required this.onChanged,
    this.helper,
  });

  final String label;
  final bool value;
  final ValueChanged<bool> onChanged;
  final String? helper;

  @override
  Widget build(BuildContext context) {
    return SettingsRow(
      label: label,
      helper: helper,
      child: LumenSwitch(value: value, onChanged: onChanged),
    );
  }
}

/// Free-form content inside a section: status text, progress, a list. Padded
/// like a row so it sits on the same grid.
class SettingsBlock extends StatelessWidget {
  const SettingsBlock({super.key, required this.children});

  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: LumenSpace.lg),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: children,
      ),
    );
  }
}

/// A row of buttons closing a section, right-aligned like the save bar.
class SettingsActions extends StatelessWidget {
  const SettingsActions({super.key, required this.children});

  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: SettingsMetrics.rowPadding),
      child: Wrap(
        alignment: WrapAlignment.end,
        spacing: LumenSpace.sm,
        runSpacing: LumenSpace.sm,
        children: children,
      ),
    );
  }
}

/// A read-only `label  value` line for status and version tables.
class SettingsInfoRow extends StatelessWidget {
  const SettingsInfoRow({super.key, required this.label, required this.value});

  final String label;
  final String value;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: LumenSpace.xs),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 140,
            child: Text(
              label,
              style: SettingsText.body(context).copyWith(
                color: p.textSecondary,
              ),
            ),
          ),
          Expanded(
            child: SelectableText(value, style: SettingsText.body(context)),
          ),
        ],
      ),
    );
  }
}

/// A text field that keeps its value in the draft. [value] is refreshed when
/// the draft is reloaded, without fighting the user's cursor.
class SettingsTextField extends StatefulWidget {
  const SettingsTextField({
    super.key,
    required this.value,
    required this.onChanged,
    this.obscure = false,
    this.hint,
  });

  final String value;
  final ValueChanged<String> onChanged;
  final bool obscure;
  final String? hint;

  @override
  State<SettingsTextField> createState() => _SettingsTextFieldState();
}

class _SettingsTextFieldState extends State<SettingsTextField> {
  late final TextEditingController _controller =
      TextEditingController(text: widget.value);

  @override
  void didUpdateWidget(SettingsTextField oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.value != _controller.text) {
      _controller.value = TextEditingValue(
        text: widget.value,
        selection: TextSelection.collapsed(offset: widget.value.length),
      );
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return LumenTextField(
      controller: _controller,
      obscure: widget.obscure,
      hint: widget.hint,
      onChanged: widget.onChanged,
    );
  }
}

/// A fixed-choice dropdown. [options] maps the stored value to its label; a
/// stored value that is not among them shows as the first option.
class SettingsSelect<T> extends StatelessWidget {
  const SettingsSelect({
    super.key,
    required this.value,
    required this.options,
    required this.onChanged,
  });

  final T value;
  final List<(T, String)> options;
  final ValueChanged<T> onChanged;

  @override
  Widget build(BuildContext context) {
    final known = options.any((option) => option.$1 == value);
    return LumenSelect<T>(
      value: known ? value : options.first.$1,
      options: options,
      onChanged: onChanged,
    );
  }
}

/// Sticky footer: dirty marker, reload and save.
class SettingsSaveBar extends ConsumerWidget {
  const SettingsSaveBar({
    super.key,
    required this.dirty,
    required this.saving,
    required this.onSave,
    required this.onReload,
    this.error,
  });

  final bool dirty;
  final bool saving;
  final VoidCallback onSave;
  final VoidCallback onReload;
  final String? error;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final message = error ?? (dirty ? i18n.t('common.unsaved') : null);
    return Container(
      decoration: BoxDecoration(
        // A chrome strip rather than a solid black band: over Mica it reads
        // like the title bar and blends with the material.
        color: ref.watch(micaEnabledProvider)
            ? p.surface.withValues(alpha: LumenMaterial.micaChromeAlpha)
            : p.canvas,
        border: Border(top: BorderSide(color: p.hairline)),
      ),
      child: SettingsColumn(
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: LumenSpace.md),
          child: Row(
            children: [
              Expanded(
                child: message == null
                    ? const SizedBox.shrink()
                    : Text(
                        message,
                        style: SettingsText.secondary(context).copyWith(
                          color: error != null ? p.danger : p.warning,
                        ),
                      ),
              ),
              const SizedBox(width: LumenSpace.lg),
              LumenButton(
                label: i18n.t('common.reload'),
                variant: LumenButtonVariant.ghost,
                size: LumenButtonSize.medium,
                onPressed: saving ? null : onReload,
              ),
              const SizedBox(width: LumenSpace.sm),
              LumenButton(
                label: i18n.t('common.save'),
                size: LumenButtonSize.medium,
                loading: saving,
                onPressed: dirty && !saving ? onSave : null,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class SettingsNotice extends StatelessWidget {
  const SettingsNotice({super.key, required this.text, this.error = false});

  final String text;
  final bool error;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final color = error ? p.danger : p.warning;
    return Container(
      margin: const EdgeInsets.only(bottom: LumenSpace.md),
      padding: const EdgeInsets.symmetric(
        horizontal: LumenSpace.md,
        vertical: LumenSpace.sm,
      ),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: LumenRadius.rSm,
      ),
      child: Row(
        children: [
          Icon(Icons.info_outline, size: 16, color: color),
          const SizedBox(width: LumenSpace.sm),
          Expanded(
            child: Text(
              text,
              style: SettingsText.secondary(context).copyWith(color: color),
            ),
          ),
        ],
      ),
    );
  }
}
