import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/models/discovered_server.dart';
import '../../core/models/emby_server.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_widgets.dart';

/// Add or edit one media server. Returns true when the daemon accepted the
/// form, so the caller can refresh the list.
///
/// - Editing a saved server ([server] with id > 0): blank password / API key
///   keeps the stored one.
/// - Editing the config-file server ([server] with id 0 and [editConfig]): the
///   first saved server writes both the database and the config file; blank
///   secrets keep the config values.
/// - Connecting a server found on the network ([discovered], [connect]): only
///   username and password are asked for, the connection is tested before
///   saving, and the new server becomes the active one.
Future<bool?> showServerDialog(
  BuildContext context, {
  EmbyServer? server,
  bool editConfig = false,
  DiscoveredServer? discovered,
  bool connect = false,
}) {
  return showDialog<bool>(
    context: context,
    builder: (_) => _ServerDialog(
      server: server,
      editConfig: editConfig,
      discovered: discovered,
      connect: connect,
    ),
  );
}

class _ServerDialog extends ConsumerStatefulWidget {
  const _ServerDialog({
    this.server,
    this.editConfig = false,
    this.discovered,
    this.connect = false,
  });

  final EmbyServer? server;
  final bool editConfig;
  final DiscoveredServer? discovered;
  final bool connect;

  @override
  ConsumerState<_ServerDialog> createState() => _ServerDialogState();
}

class _ServerDialogState extends ConsumerState<_ServerDialog> {
  late final TextEditingController _name;
  late final TextEditingController _address;
  late final TextEditingController _username;
  late final TextEditingController _device;
  final _password = TextEditingController();
  final _apiKey = TextEditingController();

  late String _type;
  late bool _skipTls;
  bool _advanced = false;
  bool _saving = false;
  String? _error;

  bool get _editing => widget.server != null && widget.server!.id > 0;
  bool get _fromDiscovery => widget.discovered != null && !_editing;
  bool get _fromConfig => widget.editConfig && widget.server != null;

  List<ServerPublicUser> get _publicUsers =>
      widget.discovered?.users ?? const <ServerPublicUser>[];

  @override
  void initState() {
    super.initState();
    final d = widget.discovered;
    final s = widget.server;
    _name = TextEditingController(text: s?.name ?? d?.name ?? '');
    _address = TextEditingController(text: s?.address ?? d?.address ?? '');
    _username = TextEditingController(text: s?.username ?? d?.noAuthUser ?? '');
    _device = TextEditingController(text: s?.deviceName ?? '');
    _type = s?.type ?? d?.type ?? 'emby';
    _skipTls = s?.skipTlsVerify ?? d?.skipTlsVerify ?? false;
  }

  @override
  void dispose() {
    _name.dispose();
    _address.dispose();
    _username.dispose();
    _device.dispose();
    _password.dispose();
    _apiKey.dispose();
    super.dispose();
  }

  String _normalizeAddress(String raw) {
    final text = raw.trim();
    if (text.isEmpty) return '';
    if (text.startsWith('http://') || text.startsWith('https://')) {
      return text;
    }
    return 'http://$text';
  }

  Map<String, dynamic> _body() {
    final passwordSet = _fromConfig || (_editing && widget.server!.passwordSet);
    final apiKeySet = _fromConfig || (_editing && widget.server!.apiKeySet);
    return {
      'name': _name.text.trim(),
      'type': _type,
      'address': _normalizeAddress(_address.text),
      'username': _username.text.trim(),
      'password': _password.text,
      if (_fromConfig) 'keep_secrets': true,
      'api_key': _apiKey.text,
      'device_name': _device.text.trim(),
      'skip_tls_verify': _skipTls,
      // Only used to render hints; ignored by the daemon.
      if (passwordSet) '_password_set': true,
      if (apiKeySet) '_api_key_set': true,
    };
  }

  Future<void> _submit() async {
    if (_saving) return;
    final i18n = ref.read(i18nProvider);
    final address = _normalizeAddress(_address.text);
    if (address.isEmpty) {
      setState(() => _error = i18n.t('settings.serverAddressRequired'));
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    final api = ref.read(apiClientProvider);
    final hadServers =
        ref.read(embyServersProvider).value?.servers.isNotEmpty ?? false;

    final body = _body()..removeWhere((key, _) => key.startsWith('_'));
    body['address'] = address;

    try {
      // New servers are tested first, so a wrong password or unreachable
      // address never gets saved as a broken entry.
      if (!_editing) {
        final result = await api.post<Map<String, dynamic>>(
          'api/emby/servers/test',
          body: body,
        );
        final resolvedName = result['name'] as String? ?? '';
        final resolvedUser = result['username'] as String? ?? '';
        final resolvedType = result['type'] as String? ?? '';
        if (_name.text.trim().isEmpty && resolvedName.isNotEmpty) {
          _name.text = resolvedName;
          body['name'] = resolvedName;
        }
        if (_username.text.trim().isEmpty && resolvedUser.isNotEmpty) {
          _username.text = resolvedUser;
          body['username'] = resolvedUser;
        }
        if (!_fromDiscovery &&
            resolvedType.isNotEmpty &&
            (_type == 'emby' || _type == 'jellyfin')) {
          _type = resolvedType;
          body['type'] = resolvedType;
        }
      }

      int id;
      if (_editing) {
        id = widget.server!.id;
        await api.put<void>('api/emby/servers/$id', body: body);
      } else {
        final saved = await api.post<Map<String, dynamic>>(
          'api/emby/servers',
          body: body,
        );
        id = (saved['id'] as num?)?.toInt() ?? 0;
        // A server picked from discovery is switched to right away. The very
        // first saved server is already the default (and written to YAML).
        if (widget.connect && hadServers && id > 0) {
          await api.post<void>('api/emby/servers/activate', body: {'id': id});
        }
      }
      ref.invalidate(embyServersProvider);
      ref.invalidate(mediaSourceProvider);
      ref.invalidate(configProvider);
      if (mounted) Navigator.of(context).pop(true);
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = '$error';
      });
    }
  }

  Widget _typeBadge(BuildContext context, String type) {
    return SettingsBadge(type.toUpperCase());
  }

  Widget _discoveredSummary(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final d = widget.discovered!;
    final name = d.name.isEmpty ? d.address : d.name;
    final meta = [
      d.address,
      if (d.version.isNotEmpty) 'v${d.version}',
      i18n.t(
        d.canConnectWithoutPassword
            ? 'settings.serverNoAuth'
            : 'settings.serverNeedsAuth',
      ),
    ].join(' · ');
    return Container(
      margin: const EdgeInsets.only(bottom: LumenSpace.md),
      padding: const EdgeInsets.all(LumenSpace.md),
      decoration: BoxDecoration(
        color: p.raised,
        borderRadius: LumenRadius.rSm,
        border: Border.all(color: p.hairline),
      ),
      child: Row(
        children: [
          Icon(Icons.dns_outlined, size: 20, color: p.textSecondary),
          const SizedBox(width: LumenSpace.sm),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Flexible(
                      child: Text(
                        name,
                        style: SettingsText.label(context),
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    const SizedBox(width: LumenSpace.sm),
                    _typeBadge(context, d.type),
                  ],
                ),
                const SizedBox(height: 2),
                Text(
                  meta,
                  style: SettingsText.secondary(context)
                      .copyWith(color: p.textSecondary),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _usernameChips(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final users = _publicUsers;
    if (users.isEmpty) return const SizedBox.shrink();
    final selected = _username.text.trim();
    return Padding(
      padding: const EdgeInsets.only(bottom: LumenSpace.md),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            i18n.t('settings.serverUsersHint'),
            style: SettingsText.secondary(context),
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: LumenSpace.sm,
            runSpacing: LumenSpace.sm,
            children: [
              for (final user in users)
                LumenButton(
                  label: user.hasPassword
                      ? user.name
                      : '${user.name} · ${i18n.t('settings.serverPasswordless')}',
                  variant: selected == user.name
                      ? LumenButtonVariant.secondary
                      : LumenButtonVariant.ghost,
                  size: LumenButtonSize.compact,
                  onPressed: _saving
                      ? null
                      : () => setState(() => _username.text = user.name),
                ),
            ],
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final editing = widget.server;
    final passwordSet =
        _fromConfig || (_editing && editing != null && editing.passwordSet);
    final apiKeySet =
        _fromConfig || (_editing && editing != null && editing.apiKeySet);
    final title = widget.connect && !_editing
        ? i18n.t('settings.serverConnectTitle')
        : i18n.t(_editing ? 'settings.serverEdit' : 'settings.serverAdd');
    return AlertDialog(
      backgroundColor: p.overlay,
      title: Text(title),
      content: SizedBox(
        width: 520,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (_fromDiscovery)
                _discoveredSummary(context)
              else ...[
                _Field(
                  label: i18n.t('settings.serverName'),
                  child: LumenTextField(controller: _name, hint: 'Emby'),
                ),
                _Field(
                  label: i18n.t('settings.serverType'),
                  child: SettingsSelect<String>(
                    value: _type,
                    options: [
                      for (final v in const ['emby', 'jellyfin'])
                        (v, i18n.t('option.$v')),
                    ],
                    onChanged: (v) => setState(() => _type = v),
                  ),
                ),
                _Field(
                  label: i18n.t('settings.address'),
                  child: LumenTextField(
                    controller: _address,
                    hint: 'http://192.168.1.10:8096',
                  ),
                ),
              ],
              if (_fromDiscovery) _usernameChips(context),
              _Field(
                label: i18n.t('settings.username'),
                child: LumenTextField(
                  controller: _username,
                  onChanged: (_) {
                    if (_fromDiscovery) setState(() {});
                  },
                ),
              ),
              _Field(
                label: i18n.t('settings.password'),
                child: LumenTextField(
                  controller: _password,
                  obscure: true,
                  hint: passwordSet
                      ? i18n.t('settings.serverSecretKeep')
                      : null,
                ),
              ),
              Padding(
                padding: const EdgeInsets.only(bottom: LumenSpace.sm),
                child: Align(
                  alignment: Alignment.centerLeft,
                  child: LumenButton(
                    label: i18n.t(
                      _advanced
                          ? 'settings.serverHideAdvanced'
                          : 'settings.serverAdvanced',
                    ),
                    variant: LumenButtonVariant.ghost,
                    size: LumenButtonSize.compact,
                    onPressed: () => setState(() => _advanced = !_advanced),
                  ),
                ),
              ),
              if (_advanced) ...[
                _Field(
                  label: i18n.t('settings.apiKey'),
                  child: LumenTextField(
                    controller: _apiKey,
                    obscure: true,
                    hint: apiKeySet
                        ? i18n.t('settings.serverSecretKeep')
                        : i18n.t('settings.serverApiKeyOptional'),
                  ),
                ),
                _Field(
                  label: i18n.t('settings.deviceName'),
                  child: LumenTextField(controller: _device, hint: 'MeowFlix'),
                ),
                Padding(
                  padding: const EdgeInsets.only(bottom: LumenSpace.md),
                  child: Row(
                    children: [
                      Text(
                        i18n.t('settings.skipTLS'),
                        style: SettingsText.label(context),
                      ),
                      const Spacer(),
                      LumenSwitch(
                        value: _skipTls,
                        onChanged: (v) => setState(() => _skipTls = v),
                      ),
                    ],
                  ),
                ),
              ],
              if (_error case final error?)
                Padding(
                  padding: const EdgeInsets.only(top: LumenSpace.sm),
                  child: Text(
                    error,
                    style: LumenType.caption.copyWith(color: p.danger),
                  ),
                ),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: _saving ? null : () => Navigator.of(context).pop(false),
          child: Text(i18n.t('common.cancel')),
        ),
        LumenButton(
          label: i18n.t(
            widget.connect && !_editing
                ? 'settings.serverConnect'
                : 'common.save',
          ),
          size: LumenButtonSize.medium,
          loading: _saving,
          onPressed: _saving ? null : _submit,
        ),
      ],
    );
  }
}

/// Label above a control, the way the server form reads in the web page.
class _Field extends StatelessWidget {
  const _Field({required this.label, required this.child});

  final String label;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Padding(
      padding: const EdgeInsets.only(bottom: LumenSpace.md),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.only(bottom: 6),
            child: Text(
              label,
              style: SettingsText.secondary(context)
                  .copyWith(color: p.textSecondary),
            ),
          ),
          child,
        ],
      ),
    );
  }
}
