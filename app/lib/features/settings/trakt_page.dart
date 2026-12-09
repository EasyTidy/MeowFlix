import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/models/trakt.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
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
    final tokens = context.tokens;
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

    return ListView(
      padding: const EdgeInsets.only(bottom: 16),
      children: [
        SettingsSection(
          title: i18n.t('settings.trakt'),
          children: [
            Text(
              i18n.t('settings.traktHint'),
              style: TextStyle(color: tokens.muted, fontSize: 11),
            ),
            const SizedBox(height: 8),
            Row(
              children: [
                Icon(
                  connected ? Icons.check_circle : Icons.link_off,
                  size: 15,
                  color: connected ? tokens.ok : tokens.muted,
                ),
                const SizedBox(width: 6),
                Text(
                  connected
                      ? i18n.t('settings.traktConnected')
                      : i18n.t('settings.traktNotConnected'),
                  style: TextStyle(
                    color: connected ? tokens.ok : tokens.muted,
                    fontSize: 12,
                  ),
                ),
                if (status.configured) ...[
                  const SizedBox(width: 12),
                  Text(
                    i18n.t('settings.traktConfigured'),
                    style: TextStyle(color: tokens.muted, fontSize: 11),
                  ),
                ],
              ],
            ),
            if (connected) ...[
              const SizedBox(height: 10),
              Align(
                alignment: Alignment.centerLeft,
                child: OutlinedButton(
                  onPressed: _disconnect,
                  child: Text(i18n.t('settings.traktDisconnect')),
                ),
              ),
            ] else ...[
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
                child: SettingsTextField(
                  value: _clientSecret,
                  obscure: true,
                  onChanged: (v) => setState(() => _clientSecret = v),
                ),
              ),
              Align(
                alignment: Alignment.centerRight,
                child: FilledButton(
                  onPressed: _saving ? null : _save,
                  child: _saving
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : Text(i18n.t('common.save')),
                ),
              ),
              if (status.configured) ...[
                const Divider(height: 20),
                if (!pending)
                  Align(
                    alignment: Alignment.centerLeft,
                    child: FilledButton.icon(
                      onPressed: _starting ? null : _authorize,
                      icon: const Icon(Icons.link, size: 18),
                      label: Text(i18n.t('settings.traktConnect')),
                    ),
                  )
                else ...[
                  Text(
                    i18n.t('settings.traktWaiting'),
                    style: TextStyle(color: tokens.text, fontSize: 12),
                  ),
                  const SizedBox(height: 8),
                  if (userCode.isNotEmpty)
                    Text(
                      '${i18n.t('settings.traktUserCode')}: $userCode',
                      style: TextStyle(
                        color: tokens.text,
                        fontSize: 18,
                        fontWeight: FontWeight.w600,
                        letterSpacing: 1.5,
                      ),
                    ),
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      ),
                      const SizedBox(width: 8),
                      if (url.isNotEmpty)
                        TextButton(
                          onPressed: () => _open(url),
                          child: Text(i18n.t('settings.traktOpen')),
                        ),
                    ],
                  ),
                ],
              ] else
                Padding(
                  padding: const EdgeInsets.only(top: 6),
                  child: Text(
                    i18n.t('settings.traktSaveFirst'),
                    style: TextStyle(color: tokens.warn, fontSize: 11),
                  ),
                ),
              if (status.error.isNotEmpty)
                SettingsNotice(text: status.error, error: true),
            ],
          ],
        ),
      ],
    );
  }
}
