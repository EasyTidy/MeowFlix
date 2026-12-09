import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

class ServerSettingsPage extends SettingsTab {
  const ServerSettingsPage({super.key});

  @override
  ConsumerState<ServerSettingsPage> createState() => _ServerState();
}

class _ServerState extends SettingsTabState<ServerSettingsPage> {
  @override
  List<String> get sectionNames => const ['server'];

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final type = draft.get('server', 'type', 'emby');
    final types = ['emby', 'jellyfin', 'plex'];
    if (!types.contains(type)) types.add(type);

    return [
      SettingsSection(
        title: i18n.t('settings.server'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.serverEnabled'),
            value: draft.get('server', 'enabled', true),
            onChanged: (v) =>
                setState(() => draft.set('server', 'enabled', v)),
          ),
          SettingsField(
            label: i18n.t('settings.serverType'),
            child: SettingsSelect<String>(
              value: type,
              options: [for (final v in types) (v, i18n.t('option.$v'))],
              onChanged: (v) => setState(() => draft.set('server', 'type', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.address'),
            helper: 'http://emby:8096',
            child: SettingsTextField(
              value: draft.get('server', 'address', ''),
              onChanged: (v) =>
                  setState(() => draft.set('server', 'address', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.username'),
            child: SettingsTextField(
              value: draft.get('server', 'username', ''),
              onChanged: (v) =>
                  setState(() => draft.set('server', 'username', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.password'),
            child: SettingsTextField(
              value: draft.get('server', 'password', ''),
              obscure: true,
              onChanged: (v) =>
                  setState(() => draft.set('server', 'password', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.apiKey'),
            child: SettingsTextField(
              value: draft.get('server', 'api_key', ''),
              obscure: true,
              onChanged: (v) =>
                  setState(() => draft.set('server', 'api_key', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.deviceName'),
            child: SettingsTextField(
              value: draft.get('server', 'device_name', ''),
              onChanged: (v) =>
                  setState(() => draft.set('server', 'device_name', v)),
            ),
          ),
          SettingsToggle(
            label: i18n.t('settings.skipTLS'),
            value: draft.get('server', 'skip_tls_verify', false),
            onChanged: (v) =>
                setState(() => draft.set('server', 'skip_tls_verify', v)),
          ),
        ],
      ),
    ];
  }
}
