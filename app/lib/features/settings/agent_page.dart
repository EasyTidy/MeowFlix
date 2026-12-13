import 'dart:math';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

/// AI access: the playback switch, the LAN listener and the MCP endpoint an AI
/// client pastes into its configuration. Mirrors the `agent` section of the
/// built-in web settings page; every value is saved with the usual draft.
class AgentSettingsPage extends SettingsTab {
  const AgentSettingsPage({super.key});

  @override
  ConsumerState<AgentSettingsPage> createState() => _AgentState();
}

class _AgentState extends SettingsTabState<AgentSettingsPage> {
  static const _usage = '''
meowflix lib overview
meowflix lib search "片名" --limit 10
meowflix lib play --id <id> --source local
meowflix lib control pause|resume|stop|seek --position 300

MCP (stdio)
  command: meowflix
  args: ["mcp"]

LAN client: POST the endpoint above with
  Authorization: Bearer <token>''';

  @override
  List<String> get sectionNames => const ['agent'];

  Map<String, dynamic> _group(SettingsDraft draft, String name) {
    final raw = draft.section('agent')[name];
    return raw is Map ? Map<String, dynamic>.from(raw) : <String, dynamic>{};
  }

  T _read<T>(SettingsDraft draft, String group, String key, T fallback) {
    final value = _group(draft, group)[key];
    return value is T ? value : fallback;
  }

  void _put(SettingsDraft draft, String group, String key, Object? value) {
    draft.set('agent', group, {..._group(draft, group), key: value});
  }

  bool _tlsConfigured(SettingsDraft draft) {
    final cert = _read(draft, 'lan', 'tls_cert', '');
    final key = _read(draft, 'lan', 'tls_key', '');
    return cert.trim().isNotEmpty && key.trim().isNotEmpty;
  }

  /// The endpoint a client pastes in: host from the listener (a wildcard has no
  /// name, so the user fills in their LAN IP), TLS decides the scheme.
  String _mcpUrl(SettingsDraft draft, String lanIp) {
    final listen = _read(draft, 'lan', 'listen', '').trim();
    var host = listen;
    var port = '18097';
    if (listen.startsWith('[')) {
      final end = listen.indexOf(']');
      if (end > 0) {
        host = listen.substring(0, end + 1);
        final rest = listen.substring(end + 1);
        if (rest.startsWith(':') && rest.length > 1) port = rest.substring(1);
      }
    } else if (':'.allMatches(listen).length == 1) {
      final i = listen.lastIndexOf(':');
      host = listen.substring(0, i);
      if (listen.substring(i + 1).isNotEmpty) port = listen.substring(i + 1);
    }
    if (host.isEmpty ||
        host == '0.0.0.0' ||
        host == '::' ||
        host == '[::]') {
      host = '<$lanIp>';
    }
    return '${_tlsConfigured(draft) ? 'https' : 'http'}://$host:$port/mcp';
  }

  Future<void> _copy(String text, String done) async {
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(done)));
  }

  void _regenerateToken(SettingsDraft draft) {
    final random = Random.secure();
    final token = List.generate(
      32,
      (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0'),
    ).join();
    setState(() => _put(draft, 'lan', 'token', token));
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final lanOn = _read(draft, 'lan', 'enabled', false);
    final tls = _tlsConfigured(draft);
    final token = _read(draft, 'lan', 'token', '');
    final url = _mcpUrl(draft, i18n.t('settings.agentLanIp'));

    return [
      if (lanOn && !tls)
        SettingsColumn(
          child: SettingsNotice(text: i18n.t('settings.agentPlaintext')),
        ),
      SettingsSection(
        title: i18n.t('settings.agentTitle'),
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(vertical: LumenSpace.md),
            child: Text(
              i18n.t('settings.agentIntro'),
              style: SettingsText.secondary(context),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.agentMcpUrl'),
            helper: i18n.t('settings.agentUrlHint'),
            child: SelectableText(url, style: SettingsText.body(context)),
          ),
          SettingsActions(
            children: [
              LumenButton(
                label: i18n.t('settings.agentCopyUrl'),
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.compact,
                onPressed: () => _copy(url, i18n.t('settings.agentCopied')),
              ),
              LumenButton(
                label: i18n.t('settings.agentCopyToken'),
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.compact,
                onPressed: () => _copy(token, i18n.t('settings.agentCopied')),
              ),
              LumenButton(
                label: i18n.t('settings.agentRegen'),
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.compact,
                onPressed: () => _regenerateToken(draft),
              ),
            ],
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.agentPlaybackSection'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.agentPlayback'),
            helper: i18n.t('settings.agentPlaybackHint'),
            value: _read(draft, 'playback', 'enabled', false),
            onChanged: (v) =>
                setState(() => _put(draft, 'playback', 'enabled', v)),
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.agentLanSection'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.agentLanEnabled'),
            helper: i18n.t('settings.agentLanEnabledHint'),
            value: lanOn,
            onChanged: (v) => setState(() => _put(draft, 'lan', 'enabled', v)),
          ),
          SettingsField(
            label: i18n.t('settings.agentListen'),
            helper: i18n.t('settings.agentListenHint'),
            child: SettingsTextField(
              value: _read(draft, 'lan', 'listen', ''),
              hint: '0.0.0.0:18097',
              onChanged: (v) => setState(() => _put(draft, 'lan', 'listen', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.agentToken'),
            helper: i18n.t('settings.agentTokenHint'),
            child: SettingsTextField(
              value: token,
              obscure: true,
              onChanged: (v) => setState(() => _put(draft, 'lan', 'token', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.agentTlsCert'),
            child: SettingsTextField(
              value: _read(draft, 'lan', 'tls_cert', ''),
              onChanged: (v) =>
                  setState(() => _put(draft, 'lan', 'tls_cert', v)),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.agentTlsKey'),
            helper: i18n.t('settings.agentTlsHint'),
            child: SettingsTextField(
              value: _read(draft, 'lan', 'tls_key', ''),
              onChanged: (v) => setState(() => _put(draft, 'lan', 'tls_key', v)),
            ),
          ),
          SettingsToggle(
            label: i18n.t('settings.agentAllowPlayback'),
            helper: i18n.t('settings.agentAllowPlaybackHint'),
            value: _read(draft, 'lan', 'allow_playback', false),
            onChanged: (v) =>
                setState(() => _put(draft, 'lan', 'allow_playback', v)),
          ),
          SettingsField(
            label: i18n.t('settings.agentOrigins'),
            helper: i18n.t('settings.agentOriginsHint'),
            child: SettingsTextField(
              value: _readList(draft).join(', '),
              hint: 'https://example.com',
              onChanged: (v) => setState(() => _put(
                    draft,
                    'lan',
                    'allowed_origins',
                    v
                        .split(',')
                        .map((s) => s.trim())
                        .where((s) => s.isNotEmpty)
                        .toList(),
                  )),
            ),
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.agentUsage'),
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(vertical: LumenSpace.md),
            child: SelectableText(
              _usage,
              style: SettingsText.secondary(context)
                  .copyWith(fontFamily: 'monospace', height: 1.6),
            ),
          ),
        ],
      ),
    ];
  }

  List<String> _readList(SettingsDraft draft) {
    final value = _group(draft, 'lan')['allowed_origins'];
    return value is List ? value.whereType<String>().toList() : const [];
  }
}
