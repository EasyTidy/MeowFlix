import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';

/// Edit the manual intro/outro timestamps of one local item or episode.
/// Empty fields clear the manual value and fall back to chapters/external.
Future<bool?> showSkipMarkersDialog(
  BuildContext context,
  WidgetRef ref,
  String itemId, {
  String? title,
}) {
  final id = int.tryParse(itemId);
  if (id == null || id <= 0) return Future.value(false);
  return showDialog<bool>(
    context: context,
    builder: (_) => _SkipMarkersDialog(itemId: id, title: title),
  );
}

/// Formats seconds as m:ss or h:mm:ss; null becomes an empty string.
String formatSkipTime(double? seconds) {
  if (seconds == null) return '';
  final total = seconds.round();
  final h = total ~/ 3600;
  final m = (total % 3600) ~/ 60;
  final s = total % 60;
  final two = s.toString().padLeft(2, '0');
  if (h > 0) return '$h:${m.toString().padLeft(2, '0')}:$two';
  return '$m:$two';
}

/// Parses "90", "1:30" or "1:02:03"; empty returns null; invalid throws.
double? parseSkipTime(String raw) {
  final text = raw.trim();
  if (text.isEmpty) return null;
  final parts = text.split(':');
  if (parts.length > 3) throw const FormatException('invalid time');
  var total = 0.0;
  for (final p in parts) {
    final v = double.tryParse(p.trim());
    if (v == null || v < 0) throw const FormatException('invalid time');
    total = total * 60 + v;
  }
  return total;
}

class _SkipMarkersDialog extends ConsumerStatefulWidget {
  const _SkipMarkersDialog({required this.itemId, this.title});

  final int itemId;
  final String? title;

  @override
  ConsumerState<_SkipMarkersDialog> createState() => _SkipMarkersDialogState();
}

class _SkipMarkersDialogState extends ConsumerState<_SkipMarkersDialog> {
  final _introStart = TextEditingController();
  final _introEnd = TextEditingController();
  final _outroStart = TextEditingController();
  final _outroEnd = TextEditingController();
  final Map<String, String> _sources = {};
  bool _loading = true;
  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _introStart.dispose();
    _introEnd.dispose();
    _outroStart.dispose();
    _outroEnd.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>(
            'api/skip/markers',
            query: {'item_id': widget.itemId},
          );
      String field(String key) =>
          formatSkipTime((json[key] as num?)?.toDouble());
      _introStart.text = field('intro_start');
      _introEnd.text = field('intro_end');
      _outroStart.text = field('outro_start');
      _outroEnd.text = field('outro_end');
      final sources = json['sources'];
      if (sources is Map) {
        for (final e in sources.entries) {
          _sources['${e.key}'] = '${e.value}';
        }
      }
    } on Object catch (error) {
      _error = '$error';
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  String? _sourceLabel(String field) {
    final src = _sources[field];
    if (src == null || src.isEmpty) return null;
    final i18n = ref.read(i18nProvider);
    final key = switch (src) {
      'manual' => 'skip.sourceManual',
      'chapters' => 'skip.sourceChapters',
      'external' => 'skip.sourceExternal',
      _ => null,
    };
    return key == null ? src : i18n.t(key);
  }

  Future<void> _save() async {
    if (_saving) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    final i18n = ref.read(i18nProvider);
    try {
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/skip/markers',
            body: {
              'item_id': widget.itemId,
              'intro_start': parseSkipTime(_introStart.text),
              'intro_end': parseSkipTime(_introEnd.text),
              'outro_start': parseSkipTime(_outroStart.text),
              'outro_end': parseSkipTime(_outroEnd.text),
            },
          );
      if (!mounted) return;
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(i18n.t('common.saved'))));
      Navigator.of(context).pop(true);
    } on Object catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = '$error';
        });
      }
    }
  }

  Widget _field(
    String labelKey,
    String sourceField,
    TextEditingController c,
    I18n i18n,
    LumenPalette p,
  ) {
    final src = _sourceLabel(sourceField);
    return Padding(
      padding: const EdgeInsets.only(bottom: LumenSpace.md),
      child: Row(
        children: [
          SizedBox(
            width: 96,
            child: Text(
              i18n.t(labelKey),
              style: LumenType.label.copyWith(color: p.textPrimary),
            ),
          ),
          Expanded(
            child: LumenTextField(
              controller: c,
              hint: 'm:ss',
            ),
          ),
          const SizedBox(width: LumenSpace.xs),
          SizedBox(
            width: 48,
            child: src == null
                ? const SizedBox.shrink()
                : Text(
                    src,
                    style: LumenType.caption.copyWith(color: p.textTertiary),
                  ),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    return AlertDialog(
      title: Text(
        widget.title == null
            ? i18n.t('skip.editTitle')
            : '${i18n.t('skip.editTitle')} · ${widget.title}',
      ),
      content: SizedBox(
        width: 520,
        child: _loading
            ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
            : SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _field(
                      'skip.introStart',
                      'intro_start',
                      _introStart,
                      i18n,
                      p,
                    ),
                    _field('skip.introEnd', 'intro_end', _introEnd, i18n, p),
                    _field(
                      'skip.outroStart',
                      'outro_start',
                      _outroStart,
                      i18n,
                      p,
                    ),
                    _field('skip.outroEnd', 'outro_end', _outroEnd, i18n, p),
                    Text(
                      i18n.t('skip.hint'),
                      style: LumenType.caption.copyWith(
                        color: p.textTertiary,
                      ),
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
          label: i18n.t('common.saved'),
          size: LumenButtonSize.medium,
          loading: _saving,
          onPressed: _loading ? null : _save,
        ),
      ],
    );
  }
}
