import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/message_view.dart';
import 'about_page.dart';
import 'general_page.dart';
import 'library_page.dart';
import 'playback_page.dart';
import 'scrape_page.dart';
import 'server_page.dart';
import 'trakt_page.dart';
import 'update_page.dart';

/// Settings shell: the category list plus the selected category. The tab is a
/// path segment (`/settings/playback`), which fixes L32 (the tab used to live
/// outside the address).
class SettingsPage extends ConsumerWidget {
  const SettingsPage({super.key, this.tab});

  final String? tab;

  static const categories = <(String, String)>[
    ('general', 'settings.general'),
    ('playback', 'settings.playback'),
    ('emby', 'settings.server'),
    ('scrape', 'settings.scrape'),
    ('trakt', 'settings.trakt'),
    ('library', 'settings.library'),
    ('update', 'settings.update'),
    ('about', 'settings.about'),
  ];

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final mica = ref.watch(micaEnabledProvider);
    final current = tab ?? categories.first.$1;
    var title = current;
    for (final (id, label) in categories) {
      if (id == current) {
        title = i18n.t(label);
        break;
      }
    }

    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          width: 180,
          color: mica ? tokens.card.withValues(alpha: 0.72) : tokens.card,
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
          child: Padding(
            padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: TextStyle(
                    color: tokens.text,
                    fontSize: 20,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 12),
                Expanded(child: _body(i18n, current)),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _body(I18n i18n, String current) => switch (current) {
        'general' => const GeneralSettingsPage(),
        'playback' => const PlaybackSettingsPage(),
        'emby' => const ServerSettingsPage(),
        'scrape' => const ScrapeSettingsPage(),
        'trakt' => const TraktSettingsPage(),
        'library' => const LibrarySettingsPage(),
        'update' => const UpdateSettingsPage(),
        'about' => const AboutSettingsPage(),
        _ => MessageView(
            icon: Icons.construction_outlined,
            text: i18n.t('settings.scrapePending'),
          ),
      };
}
