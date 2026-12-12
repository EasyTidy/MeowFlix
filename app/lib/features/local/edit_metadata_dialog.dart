import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/mica.dart';

/// Edit the text fields the scraper stores locally. Only meaningful for
/// local-library items; the caller checks the id before opening it.
Future<bool?> showEditMetadataDialog(BuildContext context, MediaItem item) {
  return showDialog<bool>(
    context: context,
    builder: (_) => MicaDialogSurface(child: _EditMetadataDialog(item: item)),
  );
}

class _EditMetadataDialog extends ConsumerStatefulWidget {
  const _EditMetadataDialog({required this.item});

  final MediaItem item;

  @override
  ConsumerState<_EditMetadataDialog> createState() =>
      _EditMetadataDialogState();
}

class _EditMetadataDialogState extends ConsumerState<_EditMetadataDialog> {
  late final TextEditingController _title = TextEditingController(
    text: widget.item.title,
  );
  late final TextEditingController _year = TextEditingController(
    text: widget.item.year?.toString() ?? '',
  );
  late final TextEditingController _overview = TextEditingController(
    text: widget.item.overview ?? '',
  );
  bool _saving = false;
  String? _error;

  @override
  void dispose() {
    _title.dispose();
    _year.dispose();
    _overview.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final title = _title.text.trim();
    if (title.isEmpty || _saving) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    final i18n = ref.read(i18nProvider);
    try {
      await ref.read(apiClientProvider).post<void>(
        'api/local/item/metadata',
        body: {
          'id': int.parse(widget.item.id),
          'title': title,
          'year': int.tryParse(_year.text.trim()) ?? 0,
          'overview': _overview.text.trim(),
        },
      );
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(i18n.t('editMetadata.saved'))),
      );
      Navigator.of(context).pop(true);
    } on Object catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = i18n.t('editMetadata.failed', {'msg': '$error'});
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    return AlertDialog(
      title: Text(i18n.t('editMetadata.title')),
      content: SizedBox(
        width: 520,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _Field(
                label: i18n.t('editMetadata.name'),
                child: LumenTextField(
                  controller: _title,
                  autofocus: true,
                  onSubmitted: (_) => _save(),
                ),
              ),
              const SizedBox(height: LumenSpace.lg),
              _Field(
                label: i18n.t('editMetadata.year'),
                child: SizedBox(
                  width: 140,
                  child: LumenTextField(controller: _year),
                ),
              ),
              const SizedBox(height: LumenSpace.lg),
              _Field(
                label: i18n.t('editMetadata.overview'),
                child: LumenTextField(controller: _overview, maxLines: 5),
              ),
              if (_error case final error?) ...[
                const SizedBox(height: LumenSpace.md),
                Text(
                  error,
                  style: LumenType.caption.copyWith(color: p.danger),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        LumenButton(
          label: i18n.t('common.cancel'),
          variant: LumenButtonVariant.secondary,
          size: LumenButtonSize.medium,
          onPressed: _saving ? null : () => Navigator.of(context).pop(false),
        ),
        LumenButton(
          label: i18n.t('editMetadata.save'),
          size: LumenButtonSize.medium,
          loading: _saving,
          onPressed: _save,
        ),
      ],
    );
  }
}

/// A labelled field in the dialog body.
class _Field extends StatelessWidget {
  const _Field({required this.label, required this.child});

  final String label;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          label,
          style: TextStyle(
            color: p.textSecondary,
            fontSize: 13,
            height: 1.38,
            fontWeight: FontWeight.w600,
          ),
        ),
        const SizedBox(height: LumenSpace.sm),
        child,
      ],
    );
  }
}
