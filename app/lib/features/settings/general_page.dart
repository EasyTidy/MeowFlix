import 'package:flutter/foundation.dart'
    show TargetPlatform, defaultTargetPlatform;
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/theme_scheme.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

class GeneralSettingsPage extends SettingsTab {
  const GeneralSettingsPage({super.key});

  @override
  ConsumerState<GeneralSettingsPage> createState() => _GeneralState();
}

class _GeneralState extends SettingsTabState<GeneralSettingsPage> {
  @override
  List<String> get sectionNames => const ['ui', 'log', 'tray'];

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);

    List<(String, String)> options(List<String> values) => [
      for (final v in values) (v, i18n.t('option.$v')),
    ];

    final language = draft.get('ui', 'language', 'auto');
    final languages = ['auto', 'zh', 'en'];
    if (!languages.contains(language)) {
      languages.add(language);
    }
    // A hand-edited config may hold a lifetime that is not one of the presets;
    // keep it selectable instead of silently showing a different value.
    final cacheDays = draft.getInt('ui', 'image_cache_days', 30);
    final cacheDayOptions = [7, 15, 30, 60, 90, 180, 365];
    if (!cacheDayOptions.contains(cacheDays)) {
      cacheDayOptions.add(cacheDays);
      cacheDayOptions.sort();
    }

    return [
      SettingsSection(
        title: i18n.t('settings.interface'),
        children: [
          // The built-in page/API server. This is what the shell itself talks
          // to; turning it off locks every client out.
          SettingsToggle(
            label: i18n.t('settings.enabled'),
            helper: i18n.t('settings.enabledHint'),
            value: draft.get('ui', 'enabled', true),
            onChanged: (v) => setState(() => draft.set('ui', 'enabled', v)),
          ),
          SettingsField(
            label: i18n.t('settings.listen'),
            helper: '127.0.0.1:18096',
            child: SettingsTextField(
              value: draft.get('ui', 'listen', ''),
              onChanged: (v) => setState(() => draft.set('ui', 'listen', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.theme'),
            child: SettingsSelect<String>(
              // Legacy auto/light/dark values display as their closest scheme.
              value: MeowTheme.fromId(draft.get('ui', 'theme', 'dark_gold')).id,
              options: [
                for (final scheme in MeowTheme.all)
                  (scheme.id, i18n.t('theme.${scheme.name}')),
              ],
              onChanged: (v) => setState(() => draft.set('ui', 'theme', v)),
            ),
          ),
          // The bundled Source Han Sans and the curated system faces are only
          // meaningful on Windows; other platforms keep their native stack.
          if (defaultTargetPlatform == TargetPlatform.windows)
            SettingsField(
              label: i18n.t('settings.font'),
              child: SettingsSelect<String>(
                value: draft.get('ui', 'font', ''),
                options: [
                  ('', i18n.t('option.sourceHanSans')),
                  ('microsoft_yahei', i18n.t('option.microsoftYahei')),
                  ('simsun', i18n.t('option.simsun')),
                  ('simhei', i18n.t('option.simhei')),
                  ('dengxian', i18n.t('option.dengxian')),
                  ('kaiti', i18n.t('option.kaiti')),
                  ('fangsong', i18n.t('option.fangsong')),
                ],
                onChanged: (v) => setState(() => draft.set('ui', 'font', v)),
              ),
            ),
          SettingsField(
            label: i18n.t('settings.language'),
            child: SettingsSelect<String>(
              value: language,
              options: [
                for (final v in languages)
                  (v, v == 'auto' ? i18n.t('option.auto') : v),
              ],
              onChanged: (v) => setState(() => draft.set('ui', 'language', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.nav'),
            child: SettingsSelect<String>(
              value: draft.get('ui', 'nav', 'top'),
              options: options(['top', 'side']),
              onChanged: (v) => setState(() => draft.set('ui', 'nav', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.shell'),
            helper: 'auto | flutter | web',
            child: SettingsSelect<String>(
              value: draft.get('ui', 'shell', 'auto'),
              options: options(['auto', 'flutter', 'web']),
              onChanged: (v) => setState(() => draft.set('ui', 'shell', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.backdrop'),
            helper: i18n.t('settings.backdropHint'),
            child: SettingsSelect<String>(
              value: draft.get('ui', 'backdrop', 'off'),
              options: [
                ('off', i18n.t('option.off')),
                ('mica', i18n.t('option.mica')),
              ],
              onChanged: (v) => setState(() => draft.set('ui', 'backdrop', v)),
            ),
          ),
          SettingsToggle(
            label: i18n.t('settings.imageCache'),
            helper: i18n.t('settings.imageCacheHint'),
            value: draft.get('ui', 'image_cache', true),
            onChanged: (v) => setState(() => draft.set('ui', 'image_cache', v)),
          ),
          if (draft.get('ui', 'image_cache', true))
            SettingsField(
              label: i18n.t('settings.imageCacheDays'),
              helper: i18n.t('settings.imageCacheDaysHint'),
              child: SettingsSelect<int>(
                value: cacheDays,
                options: [
                  for (final days in cacheDayOptions)
                    (days, i18n.t('settings.days', {'n': days})),
                ],
                onChanged: (v) =>
                    setState(() => draft.set('ui', 'image_cache_days', v)),
              ),
            ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.logging'),
        children: [
          SettingsField(
            label: i18n.t('settings.logLevel'),
            child: SettingsSelect<String>(
              value: draft.get('log', 'level', 'info'),
              options: options(['debug', 'info', 'warn', 'error']),
              onChanged: (v) => setState(() => draft.set('log', 'level', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.logFile'),
            child: SettingsTextField(
              value: draft.get('log', 'file', ''),
              hint: './meowflix.log',
              onChanged: (v) => setState(() => draft.set('log', 'file', v)),
            ),
          ),
          SettingsToggle(
            label: i18n.t('settings.maskSensitive'),
            value: draft.get('log', 'mask_sensitive', true),
            onChanged: (v) =>
                setState(() => draft.set('log', 'mask_sensitive', v)),
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.tray'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.trayEnabled'),
            value: draft.get('tray', 'enabled', false),
            onChanged: (v) => setState(() => draft.set('tray', 'enabled', v)),
          ),
          SettingsField(
            label: i18n.t('settings.trayIcon'),
            child: SettingsSelect<String>(
              value: draft.get('tray', 'icon', 'classic'),
              options: options(['classic', 'screen', 'line', 'night']),
              onChanged: (v) => setState(() => draft.set('tray', 'icon', v)),
            ),
          ),
        ],
      ),
    ];
  }
}
