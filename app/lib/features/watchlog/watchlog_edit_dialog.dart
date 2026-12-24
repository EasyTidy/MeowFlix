import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'watchlog_models.dart';

/// Opens the add/edit form. [onSubmit] receives the request body; the dialog
/// stays open and shows an error when the callback throws.
Future<void> showWatchlogEditDialog(
  BuildContext context, {
  ExternalWatch? initial,
  required Future<void> Function(Map<String, dynamic> body) onSubmit,
}) {
  return showDialog<void>(
    context: context,
    builder: (_) => _WatchlogEditDialog(initial: initial, onSubmit: onSubmit),
  );
}

String _today() {
  final now = DateTime.now();
  String two(int n) => n.toString().padLeft(2, '0');
  return '${now.year}-${two(now.month)}-${two(now.day)}';
}

class _WatchlogEditDialog extends ConsumerStatefulWidget {
  const _WatchlogEditDialog({this.initial, required this.onSubmit});

  final ExternalWatch? initial;
  final Future<void> Function(Map<String, dynamic> body) onSubmit;

  @override
  ConsumerState<_WatchlogEditDialog> createState() =>
      _WatchlogEditDialogState();
}

class _WatchlogEditDialogState extends ConsumerState<_WatchlogEditDialog> {
  late final TextEditingController _title;
  late final TextEditingController _year;
  late final TextEditingController _date;
  late final TextEditingController _venue;
  late final TextEditingController _rating;
  late final TextEditingController _note;
  late String _kind;
  late String _venueKind;
  late bool _favorite;
  late bool _isAdult;
  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    final w = widget.initial;
    _title = TextEditingController(text: w?.title ?? '');
    _year = TextEditingController(
      text: w != null && w.year > 0 ? '${w.year}' : '',
    );
    _date = TextEditingController(
      text: w != null && w.watchedAt.isNotEmpty
          ? w.watchedAt
          : (w == null ? _today() : ''),
    );
    _venue = TextEditingController(text: w?.venue ?? '');
    _rating = TextEditingController(
      text: w != null && w.rating > 0 ? '${w.rating}' : '',
    );
    _note = TextEditingController(text: w?.note ?? '');
    _kind = (w?.kind.isNotEmpty ?? false) ? w!.kind : 'movie';
    _venueKind = w?.venueKind ?? '';
    _favorite = w?.favorite ?? false;
    _isAdult = w?.isAdult ?? false;
  }

  @override
  void dispose() {
    _title.dispose();
    _year.dispose();
    _date.dispose();
    _venue.dispose();
    _rating.dispose();
    _note.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    if (_saving) return;
    final i18n = ref.read(i18nProvider);
    final title = _title.text.trim();
    if (title.isEmpty) {
      setState(() => _error = i18n.t('watchlog.titleRequired'));
      return;
    }
    final year = int.tryParse(_year.text.trim()) ?? 0;
    final rating = double.tryParse(_rating.text.trim()) ?? 0;
    final body = <String, dynamic>{
      'title': title,
      'year': year,
      'kind': _kind,
      'watched_at': _date.text.trim(),
      'venue': _venue.text.trim(),
      'venue_kind': _venueKind,
      'rating': rating,
      'favorite': _favorite,
      'note': _note.text.trim(),
      'is_adult': _isAdult,
    };
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await widget.onSubmit(body);
      if (mounted) Navigator.of(context).pop();
    } on Object catch (e) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = '$e';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final editing = widget.initial != null;
    return AlertDialog(
      backgroundColor: p.overlay,
      title: Text(i18n.t(editing ? 'watchlog.edit' : 'watchlog.add')),
      content: SizedBox(
        width: 460,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              _label(i18n.t('watchlog.title')),
              LumenTextField(
                key: const Key('watchlog-form-title'),
                controller: _title,
                autofocus: true,
              ),
              const SizedBox(height: LumenSpace.sm),
              Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        _label(i18n.t('watchlog.year')),
                        LumenTextField(
                          key: const Key('watchlog-form-year'),
                          controller: _year,
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: LumenSpace.sm),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        _label(i18n.t('watchlog.kind')),
                        LumenSelect<String>(
                          key: const Key('watchlog-form-kind'),
                          value: _kind,
                          options: [
                            ('movie', i18n.t('watchlog.kindMovie')),
                            ('series', i18n.t('watchlog.kindSeries')),
                            ('unknown', i18n.t('watchlog.kindUnknown')),
                          ],
                          onChanged: (v) => setState(() => _kind = v),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: LumenSpace.sm),
              _label(i18n.t('watchlog.date')),
              LumenTextField(
                key: const Key('watchlog-form-date'),
                controller: _date,
                hint: 'YYYY-MM-DD',
              ),
              const SizedBox(height: LumenSpace.sm),
              Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        _label(i18n.t('watchlog.venue')),
                        LumenTextField(
                          key: const Key('watchlog-form-venue'),
                          controller: _venue,
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: LumenSpace.sm),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        _label(i18n.t('watchlog.venueKind')),
                        LumenSelect<String>(
                          key: const Key('watchlog-form-venue-kind'),
                          value: _venueKind,
                          options: [
                            ('', i18n.t('watchlog.venueKindNone')),
                            ('cinema', i18n.t('watchlog.venueCinema')),
                            ('streaming', i18n.t('watchlog.venueStreaming')),
                            ('tv', i18n.t('watchlog.venueTv')),
                            ('other', i18n.t('watchlog.venueOther')),
                          ],
                          onChanged: (v) => setState(() => _venueKind = v),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: LumenSpace.sm),
              _label(i18n.t('watchlog.rating')),
              LumenTextField(
                key: const Key('watchlog-form-rating'),
                controller: _rating,
                hint: '0–10',
              ),
              const SizedBox(height: LumenSpace.sm),
              _label(i18n.t('watchlog.note')),
              LumenTextField(
                key: const Key('watchlog-form-note'),
                controller: _note,
                maxLines: 3,
                minLines: 2,
              ),
              const SizedBox(height: LumenSpace.sm),
              Row(
                children: [
                  Expanded(
                    child: Text(
                      i18n.t('watchlog.favorite'),
                      style: TextStyle(color: p.textPrimary),
                    ),
                  ),
                  LumenSwitch(
                    value: _favorite,
                    onChanged: (v) => setState(() => _favorite = v),
                  ),
                ],
              ),
              Row(
                children: [
                  Expanded(
                    child: Text(
                      i18n.t('watchlog.adult'),
                      style: TextStyle(color: p.textPrimary),
                    ),
                  ),
                  LumenSwitch(
                    value: _isAdult,
                    onChanged: (v) => setState(() => _isAdult = v),
                  ),
                ],
              ),
              if (_error != null) ...[
                const SizedBox(height: LumenSpace.sm),
                Text(_error!, style: TextStyle(color: p.danger, fontSize: 12)),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          key: const Key('watchlog-form-cancel'),
          onPressed: _saving ? null : () => Navigator.of(context).pop(),
          child: Text(i18n.t('common.cancel')),
        ),
        TextButton(
          key: const Key('watchlog-form-save'),
          onPressed: _saving ? null : _save,
          child: Text(i18n.t('common.save')),
        ),
      ],
    );
  }

  Widget _label(String text) => Padding(
    padding: const EdgeInsets.only(bottom: 4),
    child: Text(text, style: const TextStyle(fontSize: 12)),
  );
}
