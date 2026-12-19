import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/models/trakt.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_widgets.dart';

/// Trakt authorization. The default is the built-in MeowFlix Trakt
/// application (PKCE, no Client Secret); advanced users can switch to a
/// custom Client ID. The daemon keeps the PKCE verifier and state, so this
/// page only opens the browser authorization URL and waits for the `trakt`
/// event.
class TraktSettingsPage extends ConsumerStatefulWidget {
  const TraktSettingsPage({super.key});

  @override
  ConsumerState<TraktSettingsPage> createState() => _TraktState();
}

class _TraktState extends ConsumerState<TraktSettingsPage> {
  bool _loaded = false;
  bool _saving = false;
  bool _starting = false;
  bool _useCustom = false;
  bool _waiting = false;
  String _clientId = '';
  String _clientSecret = '';
  String _error = '';

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  Future<void> _fetch() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/trakt/status');
      if (!mounted) return;
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
    } on Object {
      // The event snapshot usually arrives first; a failed fallback fetch is
      // not worth an error banner.
    }
  }

  void _init(TraktStatus status) {
    if (_loaded) return;
    _loaded = true;
    _clientId = status.clientId;
    _useCustom = !status.builtinAvailable || status.clientId.isNotEmpty;
  }

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  bool _customSelected(TraktStatus? status) =>
      status == null ? _useCustom : (!status.builtinAvailable || _useCustom);

  /// Custom mode must never submit an empty Client ID: the daemon interprets
  /// an empty ID as "use the built-in app", which would silently override the
  /// user's explicit choice.
  bool _validateCustom(TraktStatus? status) {
    if (!_customSelected(status) || _clientId.trim().isNotEmpty) return true;
    setState(() => _error = ref.read(i18nProvider).t('settings.traktClientIdRequired'));
    return false;
  }

  Future<TraktStatus> _saveSettings({bool notify = true}) async {
    final status = ref.read(traktStatusProvider);
    final custom = _customSelected(status);
    final json = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
          'api/trakt/settings',
          body: {
            'client_id': custom ? _clientId.trim() : '',
            'client_secret': custom ? _clientSecret.trim() : '',
          },
        );
    final saved = TraktStatus.fromJson(json);
    ref.read(traktStatusProvider.notifier).apply(saved);
    _clientSecret = '';
    if (mounted) {
      setState(() {
        _error = '';
        if (saved.builtinAvailable) _useCustom = saved.clientId.isNotEmpty;
      });
    }
    if (notify) {
      _toast(ref.read(i18nProvider).t('common.saved'));
    }
    return saved;
  }

  Future<void> _save() async {
    if (!_validateCustom(ref.read(traktStatusProvider))) return;
    setState(() {
      _saving = true;
      _error = '';
    });
    try {
      await _saveSettings();
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _authorize() async {
    if (!_validateCustom(ref.read(traktStatusProvider))) return;
    setState(() {
      _starting = true;
      _waiting = false;
      _error = '';
    });
    try {
      await _saveSettings(notify: false);
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/trakt/auth/start');
      if (!mounted) return;
      final start = TraktAuthStart.fromJson(json);
      setState(() => _waiting = true);
      if (start.url.isNotEmpty) {
        final opened = await _open(start.url);
        if (mounted && !opened) setState(() => _waiting = false);
      }
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _starting = false);
    }
  }

  Future<void> _disconnect() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/trakt/disconnect');
      if (!mounted) return;
      setState(() {
        _waiting = false;
        _error = '';
      });
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
    } on Object catch (error) {
      _toast('$error');
    }
  }

  Future<bool> _open(String url) async {
    if (url.isEmpty) return false;
    final uri = Uri.tryParse(url);
    if (uri == null) return false;
    try {
      return await launchUrl(uri, mode: LaunchMode.externalApplication);
    } on Object {
      return false;
    }
  }

  Future<void> _copy(String text, String done) async {
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    _toast(done);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final status = ref.watch(traktStatusProvider);
    if (status == null) {
      return const Center(
        child: SizedBox(
          width: 22,
          height: 22,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      );
    }
    _init(status);

    final connected = status.connected;
    final useCustom = !status.builtinAvailable || _useCustom;
    final waiting = !connected && _waiting;
    final redirectUri = status.redirectUri.isNotEmpty
        ? status.redirectUri
        : defaultTraktRedirectUri;

    Widget stateIcon(IconData icon, Color color) =>
        Icon(icon, size: 16, color: color);

    return SettingsScroll(
      children: [
        SettingsSection(
          title: i18n.t('settings.trakt'),
          children: [
            SettingsRow(
              label: i18n.t('settings.traktHint'),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  stateIcon(
                    connected ? Icons.check_circle : Icons.link_off_rounded,
                    connected ? p.success : p.textTertiary,
                  ),
                  const SizedBox(width: LumenSpace.sm),
                  Text(
                    connected
                        ? i18n.t('settings.traktConnected')
                        : i18n.t('settings.traktNotConnected'),
                    style: SettingsText.body(context).copyWith(
                      color: connected ? p.success : p.textSecondary,
                    ),
                  ),
                ],
              ),
            ),
            if (connected)
              SettingsActions(
                children: [
                  LumenButton(
                    label: i18n.t('settings.traktDisconnect'),
                    variant: LumenButtonVariant.danger,
                    size: LumenButtonSize.medium,
                    icon: Icons.link_off_rounded,
                    onPressed: _disconnect,
                  ),
                ],
              )
            else ...[
              if (status.builtinAvailable)
                SettingsToggle(
                  label: i18n.t('settings.traktUseCustom'),
                  helper: useCustom
                      ? i18n.t('settings.traktUseCustomHint')
                      : i18n.t('settings.traktHint'),
                  value: _useCustom,
                  onChanged: (v) => setState(() {
                    _useCustom = v;
                    _waiting = false;
                    _error = '';
                  }),
                )
              else
                SettingsRow(
                  label: i18n.t('settings.traktCustomRequired'),
                  labelColor: p.warning,
                ),
              if (!useCustom)
                SettingsRow(
                  label: i18n.t('settings.traktBuiltinActive'),
                  child: stateIcon(
                    Icons.verified_user_outlined,
                    p.success,
                  ),
                ),
              if (useCustom) ...[
                SettingsField(
                  label: i18n.t('settings.traktClientId'),
                  child: SettingsTextField(
                    value: _clientId,
                    onChanged: (v) => setState(() {
                      _clientId = v;
                      _error = '';
                    }),
                  ),
                ),
                SettingsField(
                  label: i18n.t('settings.traktClientSecretOptional'),
                  helper: status.clientSecretSet
                      ? i18n.t('settings.traktSecretSet')
                      : i18n.t('settings.traktSecretOptionalHint'),
                  helperColor: status.clientSecretSet ? p.success : null,
                  child: SettingsTextField(
                    value: _clientSecret,
                    obscure: true,
                    onChanged: (v) => setState(() => _clientSecret = v),
                  ),
                ),
              ],
              SettingsRow(
                label: i18n.t('settings.traktRedirectUri'),
                helper: redirectUri,
                child: LumenButton(
                  label: i18n.t('settings.traktCopy'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  icon: Icons.copy,
                  onPressed: () =>
                      _copy(redirectUri, i18n.t('settings.traktCopied')),
                ),
              ),
              if (waiting)
                SettingsBlock(
                  children: [
                    Text(
                      i18n.t('settings.traktWaitingBrowser'),
                      style: SettingsText.body(context),
                    ),
                    const SizedBox(height: LumenSpace.xxs),
                    Text(
                      i18n.t('settings.traktWaitingHint'),
                      style: SettingsText.secondary(context),
                    ),
                  ],
                ),
              if (_error.isNotEmpty || status.error.isNotEmpty)
                SettingsRow(
                  label: _error.isNotEmpty ? _error : status.error,
                  labelColor: p.danger,
                ),
              SettingsActions(
                children: [
                  if (useCustom)
                    LumenButton(
                      label: i18n.t('common.save'),
                      size: LumenButtonSize.medium,
                      loading: _saving,
                      onPressed: _saving ? null : _save,
                    ),
                  LumenButton(
                    label: i18n.t('settings.traktConnect'),
                    icon: Icons.link,
                    size: LumenButtonSize.medium,
                    loading: _starting,
                    onPressed: _starting ? null : _authorize,
                  ),
                ],
              ),
            ],
          ],
        ),
      ],
    );
  }
}
