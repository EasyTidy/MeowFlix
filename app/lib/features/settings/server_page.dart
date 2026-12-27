import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/discovered_server.dart';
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

  List<DiscoveredServer> _discovered = const [];
  bool _discovering = false;
  bool _discoverDone = false;
  String? _discoverError;
  final Set<String> _connecting = {};

  String _normalizeAddress(String raw) =>
      raw.trim().replaceAll(RegExp(r'/+$'), '').toLowerCase();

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
    // Saving/switching a server rewrites the config's server section
    // (including turning the casting plugin on), so reload the form.
    ref.invalidate(configProvider);
  }

  void _say(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(message)));
  }

  Future<void> _discover() async {
    if (_discovering) return;
    setState(() {
      _discovering = true;
      _discoverError = null;
    });
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/emby/servers/discover');
      final raw = json['servers'];
      final items = <DiscoveredServer>[
        if (raw is List)
          for (final item in raw)
            if (item is Map)
              DiscoveredServer.fromJson(Map<String, dynamic>.from(item)),
      ];
      if (!mounted) return;
      setState(() {
        _discovered = items;
        _discovering = false;
        _discoverDone = true;
      });
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _discovering = false;
        _discoverDone = true;
        _discoverError = '$error';
      });
    }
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

  Future<void> _editConfigServer(I18n i18n, EmbyServer server) async {
    final saved = await showServerDialog(
      context,
      server: server,
      editConfig: true,
    );
    if (saved != true) return;
    _refreshServers();
    _say(i18n.t('common.saved'));
  }

  /// Connects a discovered server: password-free servers are saved and
  /// switched to without any dialog; the rest ask for username and password.
  Future<void> _connectDiscovered(I18n i18n, DiscoveredServer server) async {
    final address = server.address;
    if (!server.canConnectWithoutPassword) {
      final ok = await showServerDialog(
        context,
        discovered: server,
        connect: true,
      );
      if (ok != true) return;
      _refreshServers();
      _say(
        i18n.t('settings.serverConnected', {
          'name': server.name.isEmpty ? address : server.name,
        }),
      );
      return;
    }
    if (_connecting.contains(address)) return;
    setState(() => _connecting.add(address));
    final api = ref.read(apiClientProvider);
    final hadServers =
        ref.read(embyServersProvider).value?.servers.isNotEmpty ?? false;
    var name = server.name.isEmpty ? address : server.name;
    final body = <String, dynamic>{
      'name': server.name,
      'type': server.type,
      'address': address,
      'username': server.noAuthUser,
      'password': '',
      'api_key': '',
      'device_name': '',
      'skip_tls_verify': server.skipTlsVerify,
    };
    try {
      final result = await api.post<Map<String, dynamic>>(
        'api/emby/servers/test',
        body: body,
      );
      final resolvedName = result['name'] as String? ?? '';
      final resolvedUser = result['username'] as String? ?? '';
      if (resolvedName.isNotEmpty) {
        name = resolvedName;
        body['name'] = resolvedName;
      }
      if (resolvedUser.isNotEmpty) body['username'] = resolvedUser;
      final saved = await api.post<Map<String, dynamic>>(
        'api/emby/servers',
        body: body,
      );
      final id = (saved['id'] as num?)?.toInt() ?? 0;
      if (hadServers && id > 0) {
        await api.post<void>('api/emby/servers/activate', body: {'id': id});
      }
      _refreshServers();
      _say(i18n.t('settings.serverConnected', {'name': name}));
    } on Object {
      if (!mounted) return;
      setState(() => _connecting.remove(address));
      // Password-free detection can be wrong (server changed settings); fall
      // back to the dialog so the user can type a password.
      final ok = await showServerDialog(
        context,
        discovered: server,
        connect: true,
      );
      if (ok != true) return;
      _refreshServers();
      _say(i18n.t('settings.serverConnected', {'name': name}));
      return;
    } finally {
      if (mounted) setState(() => _connecting.remove(address));
    }
  }

  /// Makes a saved server the persistent default (`active_id`), which also
  /// rewrites the config's `server` section to that server.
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

  Widget _savedServerRow(I18n i18n, EmbyServer server, bool isDefault) {
    final title = server.name.isEmpty ? server.address : server.name;
    final detail = [
      server.address,
      if (server.username.isNotEmpty) server.username,
    ].join(' · ');
    return SettingsRow(
      label: title,
      helper: detail,
      leading: Icon(
        Icons.dns_outlined,
        size: 20,
        color: LumenPalette.of(context).textSecondary,
      ),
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
    );
  }

  /// The server that so far only lives in the config file (the legacy
  /// default). It is shown as a normal row so it can be edited with the same
  /// dialog; editing saves it to the server list and keeps YAML in sync.
  Widget _configServerRow(
    I18n i18n,
    EmbyServer server,
    bool connected, {
    required bool isDefault,
  }) {
    final title = server.name.isEmpty ? server.address : server.name;
    final detail = [
      server.address,
      if (server.username.isNotEmpty) server.username,
      i18n.t('settings.serverFromConfig'),
      connected
          ? i18n.t('settings.sourceConnected')
          : i18n.t('settings.sourceNotConnected'),
    ].join(' · ');
    return SettingsRow(
      label: title,
      helper: detail,
      leading: Icon(
        Icons.dns_outlined,
        size: 20,
        color: LumenPalette.of(context).textSecondary,
      ),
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
              onPressed: () => _activateServer(i18n, 0),
            ),
          const SizedBox(width: LumenSpace.sm),
          LumenButton(
            label: i18n.t('common.edit'),
            variant: LumenButtonVariant.ghost,
            size: LumenButtonSize.compact,
            onPressed: () => _editConfigServer(i18n, server),
          ),
          LumenButton(
            label: i18n.t('common.delete'),
            variant: LumenButtonVariant.ghost,
            size: LumenButtonSize.compact,
            onPressed: () => _deleteServer(i18n, server),
          ),
        ],
      ),
    );
  }

  Widget _discoveredRow(
    I18n i18n,
    DiscoveredServer server, {
    required bool added,
  }) {
    final title = server.name.isEmpty ? server.address : server.name;
    final status = added
        ? i18n.t('settings.serverAdded')
        : i18n.t(
            server.canConnectWithoutPassword
                ? 'settings.serverNoAuth'
                : 'settings.serverNeedsAuth',
          );
    final detail = [
      server.address,
      if (server.version.isNotEmpty) 'v${server.version}',
      status,
    ].join(' · ');
    final connecting = _connecting.contains(server.address);
    return SettingsRow(
      label: title,
      helper: detail,
      badge: server.type.toUpperCase(),
      leading: Icon(
        Icons.desktop_windows_outlined,
        size: 20,
        color: LumenPalette.of(context).textSecondary,
      ),
      child: added
          ? SettingsBadge(i18n.t('settings.serverAdded'))
          : LumenButton(
              label: i18n.t('settings.serverConnect'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.compact,
              loading: connecting,
              onPressed: connecting
                  ? null
                  : () => _connectDiscovered(i18n, server),
            ),
    );
  }

  /// The one place servers are added, discovered and managed. The raw YAML
  /// server form is gone: saving a server keeps the config default in sync.
  Widget _serverSection(I18n i18n) {
    final servers = ref.watch(embyServersProvider);
    final data = servers.asData?.value;
    final saved = data?.servers ?? const <EmbyServer>[];
    final configServer = data?.configServer;
    final connected = ref.watch(statusProvider)?.connected ?? false;
    final children = <Widget>[
      SettingsRow(
        label: i18n.t('settings.serverFind'),
        helper: i18n.t('settings.serverFindHint'),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            LumenButton(
              icon: Icons.radar,
              label: i18n.t('settings.serverDiscover'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              loading: _discovering,
              onPressed: _discovering ? null : _discover,
            ),
            const SizedBox(width: LumenSpace.sm),
            LumenButton(
              icon: Icons.add,
              label: i18n.t('settings.serverAdd'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              onPressed: () => _addServer(i18n),
            ),
          ],
        ),
      ),
    ];

    if (_discovering) {
      children.add(
        Padding(
          padding: const EdgeInsets.symmetric(vertical: LumenSpace.md),
          child: Row(
            children: [
              const SizedBox(
                width: 14,
                height: 14,
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
              const SizedBox(width: LumenSpace.sm),
              Text(
                i18n.t('settings.serverDiscovering'),
                style: SettingsText.secondary(context),
              ),
            ],
          ),
        ),
      );
    }
    if (_discoverError case final error?) {
      children.add(
        SettingsNotice(
          text: i18n.t('settings.serverDiscoverFailed', {'msg': error}),
          error: true,
        ),
      );
    }
    if (_discoverDone &&
        !_discovering &&
        _discoverError == null &&
        _discovered.isEmpty) {
      children.add(
        Padding(
          padding: const EdgeInsets.symmetric(vertical: LumenSpace.md),
          child: Text(
            i18n.t('settings.serverDiscoverEmpty'),
            style: SettingsText.secondary(context),
          ),
        ),
      );
    }
    final knownAddresses = <String>{
      for (final s in saved) _normalizeAddress(s.address),
      if (configServer != null) _normalizeAddress(configServer.address),
    };
    for (final server in _discovered) {
      children.add(
        _discoveredRow(
          i18n,
          server,
          added: knownAddresses.contains(_normalizeAddress(server.address)),
        ),
      );
    }

    if (servers.isLoading) {
      children.add(
        const Padding(
          padding: EdgeInsets.symmetric(vertical: LumenSpace.lg),
          child: Center(
            child: SizedBox(
              width: 16,
              height: 16,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
          ),
        ),
      );
    } else if (servers.hasError) {
      children.add(
        Padding(
          padding: const EdgeInsets.only(top: LumenSpace.md),
          child: SettingsNotice(text: '${servers.error}', error: true),
        ),
      );
    } else if (saved.isEmpty && configServer == null) {
      children.add(
        SettingsRow(
          label: i18n.t('settings.serversEmpty'),
          helper: i18n.t('settings.serversEmptyHint'),
        ),
      );
    } else {
      // The config-file server is the default while no saved server was made
      // active (activeId 0). Show it as its own row so it can be edited,
      // promoted or deleted like any other server.
      final active = data?.activeId ?? 0;
      final showConfig =
          configServer != null &&
          (saved.isEmpty ||
              (active == 0 &&
                  !saved.any(
                    (s) =>
                        _normalizeAddress(s.address) ==
                        _normalizeAddress(configServer.address),
                  )));
      children.add(
        SettingsRow(
          label: i18n.t('settings.servers'),
          helper: i18n.t('settings.serversHint'),
        ),
      );
      if (showConfig) {
        children.add(
          _configServerRow(
            i18n,
            configServer,
            connected,
            isDefault: saved.isEmpty || active == 0,
          ),
        );
      }
      for (final server in saved) {
        children.add(_savedServerRow(i18n, server, active == server.id));
      }
    }

    return SettingsSection(
      title: i18n.t('settings.serverSection'),
      children: children,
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
            onChanged: (value) => setState(
              () => ref.read(sourceModeProvider.notifier).set(value),
            ),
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
                  if (data.configAddress.isNotEmpty && data.activeId == 0)
                    (
                      0,
                      '${data.configName.isEmpty ? data.configAddress : data.configName} · ${data.configAddress}',
                    ),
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
            error: (error, _) => SettingsNotice(text: '$error', error: true),
          ),
        ),
      ],
    );
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    return [
      _sourceSection(i18n),
      _serverSection(i18n),
      SettingsSection(
        title: i18n.t('settings.serverConfig'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.serverEnabled'),
            helper: i18n.t('settings.serverEnabledHint'),
            value: draft.get('server', 'enabled', true),
            onChanged: (v) => setState(() => draft.set('server', 'enabled', v)),
          ),
        ],
      ),
    ];
  }
}
