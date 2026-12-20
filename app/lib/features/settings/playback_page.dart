import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

class PlaybackSettingsPage extends SettingsTab {
  const PlaybackSettingsPage({super.key});

  @override
  ConsumerState<PlaybackSettingsPage> createState() => _PlaybackState();
}

class _PlaybackState extends SettingsTabState<PlaybackSettingsPage> {
  static const _players = [
    ('builtin', 'option.builtin'),
    ('mpv', 'option.mpv'),
    ('vlc', 'option.vlc'),
    ('mpc-hc', 'option.mpcHc'),
    ('potplayer', 'option.potplayer'),
    ('generic', 'option.generic'),
  ];

  @override
  List<String> get sectionNames => const ['players', 'playback'];

  Map<String, String> _exe(SettingsDraft draft) {
    final raw = draft.section('players')['exe'];
    if (raw is! Map) return {};
    return raw.map((key, value) => MapEntry('$key', '$value'));
  }

  void _setExe(SettingsDraft draft, String name, String value) {
    draft.set('players', 'exe', {..._exe(draft), name: value});
  }

  bool _skipOpt(SettingsDraft draft, String key) {
    final raw = draft.section('playback')['skip'];
    if (raw is Map && raw[key] is bool) return raw[key] as bool;
    return true; // missing pointer bound means on
  }

  void _setSkipOpt(SettingsDraft draft, String key, bool value) {
    final raw = draft.section('playback')['skip'];
    final map = raw is Map
        ? Map<String, dynamic>.from(raw)
        : <String, dynamic>{};
    map[key] = value;
    draft.set('playback', 'skip', map);
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final current = draft.get('players', 'default', 'mpv');
    final playerValues = _players.map((p) => p.$1).toList();
    if (!playerValues.contains(current)) playerValues.add(current);
    String playerLabel(String value) {
      for (final (name, labelKey) in _players) {
        if (name == value) return i18n.t(labelKey);
      }
      return value;
    }

    return [
      SettingsSection(
        title: i18n.t('settings.playbackSection'),
        children: [
          SettingsField(
            label: i18n.t('settings.player'),
            child: SettingsSelect<String>(
              value: current,
              options: [
                for (final v in playerValues) (v, playerLabel(v)),
              ],
              onChanged: (v) =>
                  setState(() => draft.set('players', 'default', v)),
            ),
          ),
          SettingsToggle(
            label: i18n.t('settings.fullscreen'),
            value: draft.get('players', 'fullscreen', false),
            onChanged: (v) =>
                setState(() => draft.set('players', 'fullscreen', v)),
          ),
          // The built-in player uses the bundled libmpv; it has no external
          // executable path to configure.
          for (final (name, labelKey) in _players)
            if (name != 'builtin')
              SettingsField(
                label: '${i18n.t(labelKey)} · ${i18n.t('settings.playerExe')}',
                child: SettingsTextField(
                  value: _exe(draft)[name] ?? '',
                  hint: name == 'generic' ? i18n.t('settings.commaHint') : null,
                  onChanged: (v) => setState(() => _setExe(draft, name, v)),
                ),
              ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.playbackBehavior'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.pathCheck'),
            value: draft.get('playback', 'path_check', false),
            onChanged: (v) =>
                setState(() => draft.set('playback', 'path_check', v)),
          ),
          SettingsToggle(
            label: i18n.t('settings.oneInstance'),
            value: draft.get('playback', 'one_instance', false),
            onChanged: (v) =>
                setState(() => draft.set('playback', 'one_instance', v)),
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('skip.section'),
        children: [
          SettingsToggle(
            label: i18n.t('skip.autoIntro'),
            value: _skipOpt(draft, 'auto_intro'),
            onChanged: (v) =>
                setState(() => _setSkipOpt(draft, 'auto_intro', v)),
          ),
          SettingsToggle(
            label: i18n.t('skip.autoOutro'),
            value: _skipOpt(draft, 'auto_outro'),
            onChanged: (v) =>
                setState(() => _setSkipOpt(draft, 'auto_outro', v)),
          ),
          SettingsToggle(
            label: i18n.t('skip.externalLookup'),
            value: _skipOpt(draft, 'external_lookup'),
            onChanged: (v) =>
                setState(() => _setSkipOpt(draft, 'external_lookup', v)),
          ),
        ],
      ),
    ];
  }
}
