import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/source/media_source.dart';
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

  /// Switches the runtime server without touching the config, then drops the
  /// cached source so every page reloads from the new backend.
  Future<void> _switchServer(int id) async {
    final i18n = ref.read(i18nProvider);
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/emby/servers/current', body: {'id': id});
      ref.invalidate(embyServersProvider);
      ref.invalidate(mediaSourceProvider);
    } on Object catch (error) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            i18n.t('settings.sourceSwitchFailed', {'msg': '$error'}),
          ),
        ),
      );
    }
  }

  /// Which backend the pages read, plus the server picker when the media
  /// server is in play. Runtime only: nothing here is part of the config
  /// draft or its save bar.
  Widget _sourceSection(I18n i18n) {
    final mode = ref.watch(sourceModeProvider);
    final useLib = ref.watch(useLibSourceProvider);
    final connected = ref.watch(statusProvider)?.connected ?? false;
    final servers = ref.watch(embyServersProvider);
    final saved = servers.asData?.value;
    final selected = saved?.selected;
    // A server set in the config file is not in the saved list, yet it is the
    // one the daemon actually authenticates against.
    final configAddress = saved?.configAddress ?? '';

    final activeName = useLib
        ? (selected?.name ??
            (configAddress.isEmpty
                ? i18n.t('settings.sourceNotConnected')
                : configAddress))
        : i18n.t('settings.sourceLocal');

    return SettingsSection(
      title: i18n.t('settings.source'),
      children: [
        SettingsField(
          label: i18n.t('settings.source'),
          helper: i18n.t('settings.sourceHint'),
          child: SettingsSelect<SourceMode>(
            value: mode,
            options: [
              (SourceMode.auto, i18n.t('settings.sourceAuto')),
              (SourceMode.local, i18n.t('settings.sourceLocal')),
              (SourceMode.lib, i18n.t('settings.sourceLib')),
            ],
            onChanged: (value) =>
                setState(() => ref.read(sourceModeProvider.notifier).state = value),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.sourceActive', {'name': activeName}),
          child: servers.when(
            data: (data) {
              if (!useLib) {
                return SettingsNotice(text: i18n.t('settings.sourceLocal'));
              }
              // Nothing saved: the server may still come from the config file,
              // which is what the daemon authenticates against.
              if (data.servers.isEmpty) {
                if (data.configAddress.isEmpty) {
                  return SettingsNotice(
                    text: i18n.t('settings.sourceNotConnected'),
                    error: true,
                  );
                }
                return SettingsNotice(
                  text: i18n.t('settings.sourceFromConfig', {
                    'address': data.configAddress,
                    'state': connected
                        ? i18n.t('settings.sourceConnected')
                        : i18n.t('settings.sourceNotConnected'),
                  }),
                  error: !connected,
                );
              }
              return SettingsSelect<int>(
                value: data.selected?.id ?? 0,
                options: [
                  for (final server in data.servers)
                    (server.id, '${server.name} · ${server.address}'),
                ],
                onChanged: _switchServer,
              );
            },
            loading: () => const SizedBox(
              height: 38,
              child: Center(
                child: SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                ),
              ),
            ),
            error: (error, _) =>
                SettingsNotice(text: '$error', error: true),
          ),
        ),
      ],
    );
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final type = draft.get('server', 'type', 'emby');
    final types = ['emby', 'jellyfin', 'plex'];
    if (!types.contains(type)) types.add(type);

    return [
      _sourceSection(i18n),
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
