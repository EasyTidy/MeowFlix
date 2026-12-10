import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import 'settings_widgets.dart';

/// Version, build and connection information, plus a manual config reload.
class AboutSettingsPage extends ConsumerWidget {
  const AboutSettingsPage({super.key});

  Future<void> _reload(BuildContext context, WidgetRef ref) async {
    try {
      await ref.read(apiClientProvider).post<void>('api/reload');
    } on Object catch (error) {
      if (!context.mounted) return;
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text('$error')));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    final status = ref.watch(statusProvider);
    if (status == null) {
      return const SizedBox.shrink();
    }

    Widget row(String label, String value) => Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              SizedBox(
                width: 120,
                child: Text(
                  label,
                  style: TextStyle(color: tokens.muted, fontSize: 12),
                ),
              ),
              Expanded(
                child: SelectableText(
                  value,
                  style: TextStyle(color: tokens.text, fontSize: 12),
                ),
              ),
            ],
          ),
        );

    final commit = status.raw['commit'] as String? ?? '';
    final buildDate = status.raw['build_date'] as String? ?? '';
    final configPath = status.raw['config_path'] as String? ?? '';
    final localItems = (status.raw['local_items'] as num?)?.toInt() ?? 0;
    final log = ref.watch(logProvider);

    return SingleChildScrollView(
      padding: const EdgeInsets.only(bottom: 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SettingsSection(
            title: i18n.t('settings.about'),
            children: [
              row(i18n.t('status.state'), status.state),
              row(i18n.t('status.version'), status.version),
              row(i18n.t('settings.apiLevel'), '${status.apiLevel}'),
              if (commit.isNotEmpty) row(i18n.t('settings.commit'), commit),
              if (buildDate.isNotEmpty)
                row(i18n.t('settings.buildDate'), buildDate),
              row(i18n.t('status.config'), configPath),
              row(i18n.t('settings.localItems'), '$localItems'),
              row(
                i18n.t('settings.connected'),
                status.connected ? i18n.t('option.yes') : i18n.t('option.no'),
              ),
              if (status.error != null && status.error!.isNotEmpty)
                row(i18n.t('status.error'), status.error!),
              for (final note in status.notes) row(i18n.t('status.note'), note),
              const SizedBox(height: 10),
              Align(
                alignment: Alignment.centerLeft,
                child: OutlinedButton(
                  onPressed: () => _reload(context, ref),
                  child: Text(i18n.t('settings.reloadConfig')),
                ),
              ),
            ],
          ),
          SettingsSection(
            title: i18n.t('settings.recentLog'),
            children: [
              log.when(
                loading: () => const SizedBox(
                  height: 80,
                  child: Center(
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                ),
                error: (error, _) => Text(
                  '$error',
                  style: TextStyle(color: tokens.err, fontSize: 12),
                ),
                data: (text) => Container(
                  height: 240,
                  width: double.infinity,
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: tokens.chip,
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: SingleChildScrollView(
                    child: SelectableText(
                      text.isEmpty ? '—' : text,
                      style: TextStyle(
                        color: tokens.text,
                        fontFamily: 'Consolas',
                        fontSize: 11,
                        height: 1.45,
                      ),
                    ),
                  ),
                ),
              ),
              Align(
                alignment: Alignment.centerRight,
                child: TextButton(
                  onPressed: () => ref.invalidate(logProvider),
                  child: Text(i18n.t('common.reload')),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
