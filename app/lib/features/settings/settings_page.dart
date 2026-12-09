import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// Settings shell: the category list plus the selected category. The tab is a
/// path segment (`/settings/playback`), which fixes L32 (the tab used to live
/// outside the address).
///
/// The form renderer and the individual categories land in migration stage 4;
/// the daemon status card is live already because it comes from the event
/// stream.
class SettingsPage extends ConsumerWidget {
  const SettingsPage({super.key, this.tab});

  final String? tab;

  static const categories = <(String, String)>[
    ('general', 'settings.general'),
    ('playback', 'settings.playback'),
    ('emby', 'settings.server'),
    ('scrape', 'settings.scrape'),
    ('library', 'settings.library'),
    ('update', 'settings.update'),
    ('about', 'settings.about'),
  ];

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final current = tab ?? categories.first.$1;

    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          width: 180,
          color: tokens.card,
          child: ListView(
            padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 8),
            children: [
              for (final (id, label) in categories)
                Padding(
                  padding: const EdgeInsets.only(bottom: 2),
                  // Give the ListTile its own Material so the selected tile
                  // colour and ink are not hidden by the coloured sidebar.
                  child: Material(
                    color: Colors.transparent,
                    child: ListTile(
                      dense: true,
                      selected: id == current,
                      selectedTileColor: tokens.chip,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                      ),
                      title: Text(
                        i18n.t(label),
                        style: TextStyle(
                          fontSize: 13,
                          color: id == current ? tokens.text : tokens.muted,
                        ),
                      ),
                      onTap: () => context.go('/settings/$id'),
                    ),
                  ),
                ),
            ],
          ),
        ),
        Expanded(
          child: ListView(
            padding: const EdgeInsets.all(24),
            children: [
              Text(
                i18n.t(
                  categories.firstWhere((c) => c.$1 == current, orElse: () => ('', current)).$2,
                ),
                style: TextStyle(
                  color: tokens.text,
                  fontSize: 20,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 16),
              const _StatusCard(),
              const SizedBox(height: 16),
              Text(
                i18n.t('placeholder.stageSettings'),
                style: TextStyle(color: tokens.muted, fontSize: 12),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

/// Daemon state, straight from the `status` event.
class _StatusCard extends ConsumerWidget {
  const _StatusCard();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(statusProvider);
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    if (status == null) {
      return const SizedBox.shrink();
    }
    Widget row(String label, String value) => Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Row(
            children: [
              SizedBox(
                width: 120,
                child: Text(label, style: TextStyle(color: tokens.muted, fontSize: 12)),
              ),
              Expanded(
                child: Text(value, style: TextStyle(color: tokens.text, fontSize: 12)),
              ),
            ],
          ),
        );
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: tokens.card,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: tokens.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          row(i18n.t('status.state'), status.state),
          row(i18n.t('status.version'), status.version),
          row(
            i18n.t('status.config'),
            status.raw['config_path'] as String? ?? '',
          ),
          if (status.error != null) row(i18n.t('status.error'), status.error!),
          for (final note in status.notes) row(i18n.t('status.note'), note),
        ],
      ),
    );
  }
}
