import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/emby_server.dart';
import '../../core/providers.dart';
import '../../core/source/media_source.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'server_dialog.dart';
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

  /// Drops both the saved-server list and the pages' cached source, so a new
  /// or edited server shows up everywhere without a restart.
  void _refreshServers() {
    ref.invalidate(embyServersProvider);
    ref.invalidate(mediaSourceProvider);
  }

  void _say(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(message)));
  }

  Future<void> _addServer(I18n i18n) async {
    final saved = await showServerDialog(context);
    if (saved != true) return;
    _refreshServers();
    _say(i18n.t('common.saved'));
  }

  Future<void> _editServer(I18n i18n, EmbyServer server) async {
    final saved = await showServerDialog(context, server: server);
    if (saved != true) return;
    _refreshServers();
    _say(i18n.t('common.saved'));
  }

  /// Makes a saved server the persistent default (`active_id`), which also
  /// rewrites the config's `server` section on the daemon side.
  Future<void> _activateServer(I18n i18n, int id) async {
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/emby/servers/activate', body: {'id': id});
      _refreshServers();
    } on Object catch (error) {
      _say(i18n.t('settings.sourceSwitchFailed', {'msg': '$error'}));
    }
  }

  Future<void> _deleteServer(I18n i18n, EmbyServer server) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        backgroundColor: LumenPalette.of(context).overlay,
        title: Text(i18n.t('settings.serverDelete')),
        content: Text(
          i18n.t('settings.serverDeleteConfirm', {
            'name': server.name.isEmpty ? server.address : server.name,
          }),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('common.delete')),
          ),
        ],
      ),
    );
    if (ok != true) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<void>('api/emby/servers/${server.id}');
      _refreshServers();
    } on Object catch (error) {
      _say('$error');
    }
  }

  /// The saved servers, with the same actions the web page offers: make one
  /// the default, edit it, delete it — and this is where a server is added.
  Widget _savedServers(I18n i18n) {
    final servers = ref.watch(embyServersProvider);
    final data = servers.asData?.value;
    final rows = <Widget>[];

    for (final server in data?.servers ?? const <EmbyServer>[]) {
      final isDefault = data?.activeId == server.id;
      final title = server.name.isEmpty ? server.address : server.name;
      final detail = [
        server.address,
        if (server.username.isNotEmpty) server.username,
      ].join(' · ');
      rows.add(
        SettingsRow(
          label: title,
          helper: detail,
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (isDefault)
                SettingsBadge(i18n.t('settings.serverDefault'))
              else
                LumenButton(
                  label: i18n.t('settings.serverSetDefault'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.compact,
                  onPressed: () => _activateServer(i18n, server.id),
                ),
              const SizedBox(width: LumenSpace.sm),
              LumenButton(
                label: i18n.t('common.edit'),
                variant: LumenButtonVariant.ghost,
                size: LumenButtonSize.compact,
                onPressed: () => _editServer(i18n, server),
              ),
              LumenButton(
                label: i18n.t('common.delete'),
                variant: LumenButtonVariant.ghost,
                size: LumenButtonSize.compact,
                onPressed: () => _deleteServer(i18n, server),
              ),
            ],
          ),
        ),
      );
    }

    return SettingsSection(
      title: i18n.t('settings.servers'),
      children: [
        if (rows.isEmpty)
          SettingsRow(
            label: i18n.t('settings.serversEmpty'),
            helper: i18n.t('settings.serversEmptyHint'),
            child: LumenButton(
              icon: Icons.add,
              label: i18n.t('settings.serverAdd'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              onPressed: () => _addServer(i18n),
            ),
          )
        else ...[
          ...rows,
          SettingsRow(
            label: i18n.t('settings.serverAdd'),
            helper: i18n.t('settings.serversHint'),
            child: LumenButton(
              icon: Icons.add,
              label: i18n.t('settings.serverAdd'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              onPressed: () => _addServer(i18n),
            ),
          ),
        ],
      ],
    );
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
                setState(() => ref.read(sourceModeProvider.notifier).set(value)),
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
      _savedServers(i18n),
      SettingsSection(
        title: i18n.t('settings.serverConfig'),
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
