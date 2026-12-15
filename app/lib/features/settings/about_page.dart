import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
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
    final p = LumenPalette.of(context);
    final status = ref.watch(statusProvider);
    if (status == null) {
      return const Center(
        child: SizedBox(
          width: 22,
          height: 22,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      );
    }

    final commit = status.raw['commit'] as String? ?? '';
    final buildDate = status.raw['build_date'] as String? ?? '';
    final configPath = status.raw['config_path'] as String? ?? '';
    final localItems = (status.raw['local_items'] as num?)?.toInt() ?? 0;
    final log = ref.watch(logProvider);

    return SettingsScroll(
      children: [
        SettingsSection(
          title: i18n.t('settings.about'),
          children: [
            SettingsRow(
              label: i18n.t('status.state'),
              child: Text(status.state, style: SettingsText.body(context)),
            ),
            SettingsRow(
              label: i18n.t('status.version'),
              child: Text(status.displayVersion, style: SettingsText.body(context)),
            ),
            SettingsRow(
              label: i18n.t('settings.apiLevel'),
              child: Text('${status.apiLevel}', style: SettingsText.body(context)),
            ),
            if (commit.isNotEmpty)
              SettingsRow(
                label: i18n.t('settings.commit'),
                child: Text(commit, style: SettingsText.body(context)),
              ),
            if (buildDate.isNotEmpty)
              SettingsRow(
                label: i18n.t('settings.buildDate'),
                child: Text(buildDate, style: SettingsText.body(context)),
              ),
            SettingsRow(
              label: i18n.t('status.config'),
              child: SelectableText(
                configPath,
                textAlign: TextAlign.end,
                style: SettingsText.body(context),
              ),
            ),
            SettingsRow(
              label: i18n.t('settings.localItems'),
              child: Text('$localItems', style: SettingsText.body(context)),
            ),
            SettingsRow(
              label: i18n.t('settings.connected'),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(
                    status.connected
                        ? Icons.check_circle
                        : Icons.link_off_rounded,
                    size: 16,
                    color: status.connected ? p.success : p.textTertiary,
                  ),
                  const SizedBox(width: LumenSpace.sm),
                  Text(
                    status.connected
                        ? i18n.t('option.yes')
                        : i18n.t('option.no'),
                    style: SettingsText.body(context),
                  ),
                ],
              ),
            ),
            if (status.error != null && status.error!.isNotEmpty)
              SettingsRow(
                label: i18n.t('status.error'),
                labelColor: p.danger,
                child: Text(
                  status.error!,
                  style: SettingsText.body(context).copyWith(color: p.danger),
                ),
              ),
            for (final note in status.notes)
              SettingsRow(
                label: i18n.t('status.note'),
                child: Text(note, style: SettingsText.body(context)),
              ),
            SettingsActions(
              children: [
                LumenButton(
                  label: i18n.t('settings.reloadConfig'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  icon: Icons.refresh,
                  onPressed: () => _reload(context, ref),
                ),
              ],
            ),
          ],
        ),
        SettingsSection(
          title: i18n.t('settings.recentLog'),
          children: [
            SettingsBlock(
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
                    style: SettingsText.secondary(context)
                        .copyWith(color: p.danger),
                  ),
                  data: (text) => Container(
                    height: 240,
                    width: double.infinity,
                    padding: const EdgeInsets.all(LumenSpace.md),
                    decoration: BoxDecoration(
                      color: p.canvas,
                      borderRadius: LumenRadius.rSm,
                      border: Border.all(color: p.hairline),
                    ),
                    child: SingleChildScrollView(
                      child: SelectableText(
                        text.isEmpty ? '—' : text,
                        style: TextStyle(
                          color: p.textSecondary,
                          fontFamily: 'Consolas',
                          fontSize: 12,
                          height: 1.5,
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
            SettingsActions(
              children: [
                LumenButton(
                  label: i18n.t('common.reload'),
                  variant: LumenButtonVariant.ghost,
                  size: LumenButtonSize.medium,
                  icon: Icons.refresh,
                  onPressed: () => ref.invalidate(logProvider),
                ),
              ],
            ),
          ],
        ),
      ],
    );
  }
}
