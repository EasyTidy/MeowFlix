import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/models/emby_server.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_widgets.dart';

/// Add or edit one saved media server. Returns true when the daemon accepted
/// the form, so the caller can refresh the list.
///
/// Mirrors the web page's server modal: the address is the only required
/// field, and an empty password / API key keeps the stored one when editing
/// (the daemon never sends secrets back).
Future<bool?> showServerDialog(
  BuildContext context, {
  EmbyServer? server,
}) {
  return showDialog<bool>(
    context: context,
    builder: (_) => _ServerDialog(server: server),
  );
}

class _ServerDialog extends ConsumerStatefulWidget {
  const _ServerDialog({this.server});

  final EmbyServer? server;

  @override
  ConsumerState<_ServerDialog> createState() => _ServerDialogState();
}

class _ServerDialogState extends ConsumerState<_ServerDialog> {
  late final TextEditingController _name =
      TextEditingController(text: widget.server?.name ?? '');
  late final TextEditingController _address =
      TextEditingController(text: widget.server?.address ?? '');
  late final TextEditingController _username =
      TextEditingController(text: widget.server?.username ?? '');
  late final TextEditingController _device =
      TextEditingController(text: widget.server?.deviceName ?? '');
  final _password = TextEditingController();
  final _apiKey = TextEditingController();

  late String _type = widget.server?.type ?? 'emby';
  late bool _skipTls = widget.server?.skipTlsVerify ?? false;

  bool _saving = false;
  String? _error;

  bool get _editing => widget.server != null;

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

  Future<void> _save() async {
    if (_saving) return;
    final i18n = ref.read(i18nProvider);
    final address = _address.text.trim();
    if (address.isEmpty) {
      setState(() => _error = i18n.t('settings.serverAddressRequired'));
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    final body = {
      'name': _name.text.trim(),
      'type': _type,
      'address': address,
      'username': _username.text.trim(),
      'password': _password.text,
      'api_key': _apiKey.text,
      'device_name': _device.text.trim(),
      'skip_tls_verify': _skipTls,
    };
    final api = ref.read(apiClientProvider);
    try {
      final id = widget.server?.id ?? 0;
      if (id > 0) {
        await api.put<void>('api/emby/servers/$id', body: body);
      } else {
        await api.post<void>('api/emby/servers', body: body);
      }
      ref.invalidate(embyServersProvider);
      ref.invalidate(mediaSourceProvider);
      if (mounted) Navigator.of(context).pop(true);
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = '$error';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final editing = widget.server;
    return AlertDialog(
      backgroundColor: p.overlay,
      title: Text(
        i18n.t(_editing ? 'settings.serverEdit' : 'settings.serverAdd'),
      ),
      content: SizedBox(
        width: 520,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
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
              _Field(
                label: i18n.t('settings.username'),
                child: LumenTextField(controller: _username),
              ),
              _Field(
                label: i18n.t('settings.password'),
                child: LumenTextField(
                  controller: _password,
                  obscure: true,
                  hint: editing != null && editing.passwordSet
                      ? i18n.t('settings.serverSecretKeep')
                      : null,
                ),
              ),
              _Field(
                label: i18n.t('settings.apiKey'),
                child: LumenTextField(
                  controller: _apiKey,
                  obscure: true,
                  hint: editing != null && editing.apiKeySet
                      ? i18n.t('settings.serverSecretKeep')
                      : i18n.t('settings.serverApiKeyOptional'),
                ),
              ),
              _Field(
                label: i18n.t('settings.deviceName'),
                child: LumenTextField(controller: _device, hint: 'MeowFlix'),
              ),
              Padding(
                padding: const EdgeInsets.only(top: LumenSpace.xs),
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
              if (_error case final error?)
                Padding(
                  padding: const EdgeInsets.only(top: LumenSpace.md),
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
          label: i18n.t('common.save'),
          size: LumenButtonSize.medium,
          loading: _saving,
          onPressed: _saving ? null : _save,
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
              style: SettingsText.secondary(context).copyWith(
                color: p.textSecondary,
              ),
            ),
          ),
          child,
        ],
      ),
    );
  }
}
