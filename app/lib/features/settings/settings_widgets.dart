import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// One titled card of related settings.
class SettingsSection extends StatelessWidget {
  const SettingsSection({
    super.key,
    required this.title,
    required this.children,
  });

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Container(
      margin: const EdgeInsets.only(bottom: 16),
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 8),
      decoration: BoxDecoration(
        color: tokens.card,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: tokens.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            title,
            style: TextStyle(
              color: tokens.text,
              fontSize: MeowTokens.textBase,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 6),
          ...children,
        ],
      ),
    );
  }
}

/// Label + control + optional helper text.
class SettingsField extends StatelessWidget {
  const SettingsField({
    super.key,
    required this.label,
    required this.child,
    this.helper,
  });

  final String label;
  final Widget child;
  final String? helper;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Padding(
      padding: const EdgeInsets.only(top: 8, bottom: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: TextStyle(
              color: tokens.text,
              fontSize: MeowTokens.textSm,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: MeowTokens.space2xs),
          child,
          if (helper != null && helper!.isNotEmpty) ...[
            const SizedBox(height: MeowTokens.space2xs),
            Text(
              helper!,
              style: TextStyle(
                color: tokens.muted,
                fontSize: MeowTokens.textXs,
                height: 1.6,
              ),
            ),
          ],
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
    final tokens = context.tokens;
    return TextField(
      controller: _controller,
      obscureText: widget.obscure,
      enableSuggestions: !widget.obscure,
      autocorrect: false,
      onChanged: widget.onChanged,
      style: TextStyle(color: tokens.text, fontSize: MeowTokens.textSm),
      decoration: InputDecoration(
        hintText: widget.hint,
        isDense: true,
      ),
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
    final tokens = context.tokens;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  label,
                  style: TextStyle(
                    color: tokens.text,
                    fontSize: MeowTokens.textSm,
                  ),
                ),
                if (helper != null && helper!.isNotEmpty)
                  Text(
                    helper!,
                    style: TextStyle(
                      color: tokens.muted,
                      fontSize: MeowTokens.textXs,
                    ),
                  ),
              ],
            ),
          ),
          Switch(value: value, onChanged: onChanged),
        ],
      ),
    );
  }
}

/// A fixed-choice dropdown. [options] maps the stored value to its label.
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
    final tokens = context.tokens;
    final values = options.map((o) => o.$1).toList();
    final current = values.contains(value) ? value : values.first;
    return Container(
      height: MeowTokens.controlH,
      padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceSm),
      decoration: BoxDecoration(
        color: tokens.bg,
        borderRadius: BorderRadius.circular(MeowTokens.radiusSm),
        border: Border.all(color: tokens.muted),
      ),
      child: DropdownButton<T>(
        value: current,
        isExpanded: true,
        isDense: true,
        underline: const SizedBox.shrink(),
        dropdownColor: tokens.card,
        style: TextStyle(color: tokens.text, fontSize: MeowTokens.textSm),
        items: [
          for (final (option, label) in options)
            DropdownMenuItem(value: option, child: Text(label)),
        ],
        onChanged: (v) {
          if (v != null) onChanged(v);
        },
      ),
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
    final tokens = context.tokens;
    return Container(
      padding: const EdgeInsets.symmetric(vertical: MeowTokens.spaceSm),
      decoration: BoxDecoration(
        color: tokens.bg,
        border: Border(top: BorderSide(color: tokens.border)),
      ),
      child: Row(
        children: [
          if (error != null)
            Expanded(
              child: Text(
                error!,
                style: TextStyle(color: tokens.err, fontSize: 12),
              ),
            )
          else if (dirty)
            Expanded(
              child: Text(
                i18n.t('common.unsaved'),
                style: TextStyle(color: tokens.warn, fontSize: 12),
              ),
            )
          else
            const Spacer(),
          TextButton(
            onPressed: saving ? null : onReload,
            child: Text(i18n.t('common.reload')),
          ),
          const SizedBox(width: 8),
          FilledButton(
            onPressed: dirty && !saving ? onSave : null,
            child: saving
                ? const SizedBox(
                    width: 16,
                    height: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : Text(i18n.t('common.save')),
          ),
        ],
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
    final tokens = context.tokens;
    final color = error ? tokens.err : tokens.warn;
    return Container(
      margin: const EdgeInsets.only(bottom: 12),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(8),
      ),
      child: Row(
        children: [
          Icon(Icons.info_outline, size: 15, color: color),
          const SizedBox(width: 8),
          Expanded(
            child: Text(text, style: TextStyle(color: color, fontSize: 12)),
          ),
        ],
      ),
    );
  }
}
