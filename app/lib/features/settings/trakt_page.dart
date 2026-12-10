import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/models/trakt.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_widgets.dart';

/// Trakt application credentials and the OAuth device flow. The daemon polls
/// the token endpoint; this page only shows the pending code and waits for the
/// `trakt` event, so closing the page does not cancel the authorization.
class TraktSettingsPage extends ConsumerStatefulWidget {
  const TraktSettingsPage({super.key});

  @override
  ConsumerState<TraktSettingsPage> createState() => _TraktState();
}

class _TraktState extends ConsumerState<TraktSettingsPage> {
  bool _loaded = false;
  bool _saving = false;
  bool _starting = false;
  String _clientId = '';
  String _clientSecret = '';

  // The response of the start call, used until the daemon's event lands.
  String _challengeCode = '';
  String _challengeURL = '';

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
  }

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _save() async {
    setState(() => _saving = true);
    try {
      final json = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
            'api/trakt/settings',
            body: {
              'client_id': _clientId.trim(),
              'client_secret': _clientSecret.trim(),
            },
          );
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
      _clientSecret = '';
      _loaded = false;
      _toast(ref.read(i18nProvider).t('common.saved'));
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _authorize() async {
    setState(() => _starting = true);
    try {
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/trakt/device');
      if (!mounted) return;
      setState(() {
        _challengeCode = json['user_code'] as String? ?? '';
        _challengeURL = json['verification_url'] as String? ?? '';
      });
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
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
    } on Object catch (error) {
      _toast('$error');
    }
  }

  Future<void> _open(String url) async {
    if (url.isEmpty) return;
    final uri = Uri.tryParse(url);
    if (uri == null) return;
    await launchUrl(uri, mode: LaunchMode.externalApplication);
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
    final pending = !connected && (status.pending || _challengeCode.isNotEmpty);
    final userCode =
        status.userCode.isNotEmpty ? status.userCode : _challengeCode;
    final url = status.verificationUrl.isNotEmpty
        ? status.verificationUrl
        : _challengeURL;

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
              if (status.configured)
                SettingsRow(
                  label: i18n.t('settings.traktConfigured'),
                  child: stateIcon(Icons.check_circle, p.success),
                ),
              SettingsField(
                label: i18n.t('settings.traktClientId'),
                child: SettingsTextField(
                  value: _clientId,
                  onChanged: (v) => setState(() => _clientId = v),
                ),
              ),
              SettingsField(
                label: i18n.t('settings.traktClientSecret'),
                helper: status.clientSecretSet
                    ? i18n.t('settings.traktSecretSet')
                    : null,
                helperColor: status.clientSecretSet ? p.success : null,
                child: SettingsTextField(
                  value: _clientSecret,
                  obscure: true,
                  onChanged: (v) => setState(() => _clientSecret = v),
                ),
              ),
              if (!status.configured)
                SettingsRow(
                  label: i18n.t('settings.traktSaveFirst'),
                  labelColor: p.warning,
                ),
              if (status.configured && pending)
                SettingsBlock(
                  children: [
                    Text(
                      i18n.t('settings.traktWaiting'),
                      style: SettingsText.body(context),
                    ),
                    if (userCode.isNotEmpty) ...[
                      const SizedBox(height: LumenSpace.sm),
                      Text(
                        userCode,
                        style: LumenType.title.copyWith(
                          color: p.accent,
                          fontWeight: FontWeight.w600,
                          letterSpacing: 2,
                        ),
                      ),
                      const SizedBox(height: LumenSpace.xxs),
                      Text(
                        i18n.t('settings.traktUserCode'),
                        style: SettingsText.secondary(context),
                      ),
                    ],
                    if (url.isNotEmpty) ...[
                      const SizedBox(height: LumenSpace.md),
                      Align(
                        alignment: Alignment.centerLeft,
                        child: LumenButton(
                          label: i18n.t('settings.traktOpen'),
                          variant: LumenButtonVariant.secondary,
                          size: LumenButtonSize.medium,
                          icon: Icons.open_in_new,
                          onPressed: () => _open(url),
                        ),
                      ),
                    ],
                  ],
                ),
              if (status.error.isNotEmpty)
                SettingsRow(
                  label: status.error,
                  labelColor: p.danger,
                ),
              SettingsActions(
                children: [
                  if (status.configured && !pending)
                    LumenButton(
                      label: i18n.t('settings.traktConnect'),
                      icon: Icons.link,
                      size: LumenButtonSize.medium,
                      loading: _starting,
                      onPressed: _starting ? null : _authorize,
                    ),
                  LumenButton(
                    label: i18n.t('common.save'),
                    size: LumenButtonSize.medium,
                    loading: _saving,
                    onPressed: _saving ? null : _save,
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
