import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

class LibrarySettingsPage extends SettingsTab {
  const LibrarySettingsPage({super.key});

  @override
  ConsumerState<LibrarySettingsPage> createState() => _LibraryState();
}

class _LibraryState extends SettingsTabState<LibrarySettingsPage> {
  @override
  List<String> get sectionNames => const ['library'];

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    return [
      SettingsSection(
        title: i18n.t('settings.libraryLayout'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.genreShelves'),
            value: draft.get('library', 'genre_shelves', true),
            onChanged: (v) =>
                setState(() => draft.set('library', 'genre_shelves', v)),
          ),
          SettingsField(
            label: i18n.t('settings.ambient'),
            child: SettingsSelect<String>(
              // Older configs may hold dark/light; both read as "theme".
              value: draft.get('library', 'ambient', 'follow') == 'follow'
                  ? 'follow'
                  : 'theme',
              options: [
                for (final v in ['follow', 'theme'])
                  (v, i18n.t('option.$v')),
              ],
              onChanged: (v) =>
                  setState(() => draft.set('library', 'ambient', v)),
            ),
          ),
          SettingsToggle(
            label: i18n.t('settings.topFade'),
            value: draft.get('library', 'top_fade', true),
            onChanged: (v) =>
                setState(() => draft.set('library', 'top_fade', v)),
          ),
          SettingsField(
            label: i18n.t('settings.genreRows'),
            helper: i18n.t('settings.commaHint'),
            child: SettingsTextField(
              value: draft.getComma('library', 'genre_rows'),
              hint: '动作, 剧情',
              onChanged: (v) =>
                  setState(() => draft.setComma('library', 'genre_rows', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.navGenres'),
            helper: i18n.t('settings.commaHint'),
            child: SettingsTextField(
              value: draft.getComma('library', 'nav_genres'),
              hint: '动作, 剧情',
              onChanged: (v) =>
                  setState(() => draft.setComma('library', 'nav_genres', v)),
            ),
          ),
        ],
      ),
    ];
  }
}
