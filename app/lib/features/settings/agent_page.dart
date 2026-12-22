import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/agent_export.dart';
import '../../core/models/agent_skill.dart';
import '../../core/models/api_error.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

/// AI access: the agent-skills switch and its installer, the playback switch,
/// the LAN listener and the MCP endpoint an AI client pastes into its
/// configuration. Mirrors the `agent` section of the built-in web settings
/// page; every value is saved with the usual draft.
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

MCP: 「复制 JSON」→ mcpServers
  LAN on  → http 端点 + token，给其他设备用
  LAN off → 本机 stdio 命令
LAN client: POST the endpoint above with
  Authorization: Bearer <token>''';

  /// Agents whose install request is in flight, so their button spins instead
  /// of firing twice.
  final Set<String> _installing = {};

  /// This machine's LAN address, so the endpoint is readable and copyable
  /// instead of staying a placeholder. Empty until the probe answers, or when
  /// the machine is on no network another device can name.
  String _lanIp = '';

  /// Where the LAN listener binds when it is turned on without an address.
  static const _defaultListen = '0.0.0.0:18097';

  @override
  void initState() {
    super.initState();
    _resolveLan();
  }

  @override
  List<String> get sectionNames => const ['agent'];

  Future<void> _resolveLan() async {
    final address = await _lanAddress();
    if (!mounted || address.isEmpty || address == _lanIp) return;
    setState(() => _lanIp = address);
  }

  @override
  void onSaved() => ref.invalidate(agentSkillsProvider);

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

  /// The listener's host and port, as typed into the listen field.
  ({String host, String port}) _lanTarget(SettingsDraft draft) {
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
    return (host: host, port: port);
  }

  bool _isWildcardHost(String host) =>
      host.isEmpty || host == '0.0.0.0' || host == '::' || host == '[::]';

  /// The endpoint shown on the page: a wildcard listener has no name of its
  /// own, so the text keeps a `<LAN IP>` placeholder unless [lanIp] supplies
  /// the real address — the JSON for other devices does. TLS decides the
  /// scheme.
  String _mcpUrl(SettingsDraft draft, {String? lanIp}) {
    final target = _lanTarget(draft);
    final String host;
    if (!_isWildcardHost(target.host)) {
      host = target.host;
    } else if (lanIp != null && lanIp.trim().isNotEmpty) {
      host = lanIp.trim();
    } else {
      host = '<${ref.read(i18nProvider).t('settings.agentLanIp')}>';
    }
    return '${_tlsConfigured(draft) ? 'https' : 'http'}://$host:${target.port}/mcp';
  }

  /// The machine's LAN address, for configs meant for another device.
  Future<String> _lanAddress() async {
    try {
      return await ref.read(lanAddressProbeProvider)();
    } on Object {
      return '';
    }
  }

  Future<void> _copy(String text, String done) async {
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(done)));
  }

  void _regenerateToken(SettingsDraft draft) {
    setState(() => _put(draft, 'lan', 'token', generateAgentToken()));
  }

  /// Enabling the LAN listener must leave a usable configuration behind: a
  /// listen address and a token, so the switch alone is enough and the save
  /// does not fail validation on two fields the user never saw.
  void _ensureLanDefaults(SettingsDraft draft) {
    if (!_read(draft, 'lan', 'enabled', false)) return;
    if (_read(draft, 'lan', 'listen', '').trim().isEmpty) {
      _put(draft, 'lan', 'listen', _defaultListen);
    }
    if (_read(draft, 'lan', 'token', '').trim().isEmpty) {
      _put(draft, 'lan', 'token', generateAgentToken());
    }
  }

  void _toggleLan(SettingsDraft draft, bool next) {
    setState(() {
      _put(draft, 'lan', 'enabled', next);
      _ensureLanDefaults(draft);
    });
  }

  @override
  void beforeSave(SettingsDraft draft) => _ensureLanDefaults(draft);

  /// The stdio MCP config for this install, ready to paste into a client's
  /// `mcpServers`. Both paths come from the daemon, so a client started
  /// anywhere finds this copy of MeowFlix and its config file.
  String _mcpJson() {
    final raw = ref.read(statusProvider)?.raw ?? const <String, dynamic>{};
    return mcpClientJson(
      exe: raw['exe'] as String? ?? '',
      configPath: raw['config_path'] as String? ?? '',
    );
  }

  /// The 复制 JSON button. With the LAN listener on the config targets this
  /// machine's address on the network and carries the token, so the paste is
  /// meant for the other device; with the listener off it is this install's
  /// stdio command. The draft is the source, so the copied config follows the
  /// switches even before the save that starts the listener.
  Future<void> _copyJson(SettingsDraft draft) async {
    final i18n = ref.read(i18nProvider);
    if (!_read(draft, 'lan', 'enabled', false)) {
      await _copy(_mcpJson(), i18n.t('settings.agentJsonLocal'));
      return;
    }
    final address = _lanIp.isNotEmpty ? _lanIp : await _lanAddress();
    final url = _mcpUrl(draft, lanIp: address);
    final json = mcpRemoteJson(
      url: url,
      token: _read(draft, 'lan', 'token', ''),
    );
    await _copy(
      json,
      address.isEmpty
          ? i18n.t('settings.agentJsonNoIp')
          : i18n.t('settings.agentJsonLan', {'url': url}),
    );
  }

  /// Turning the switch on first asks for confirmation, matching the web
  /// dialog: the installer reads the assistants' home directories, which the
  /// user should opt into knowingly.
  Future<void> _toggleSkills(SettingsDraft draft, bool next) async {
    if (!next) {
      setState(() => _put(draft, 'skills', 'enabled', false));
      return;
    }
    final i18n = ref.read(i18nProvider);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        backgroundColor: LumenPalette.of(context).overlay,
        title: Text(
          i18n.t('settings.agentSkillsConfirmTitle'),
          style: SettingsText.label(context),
        ),
        content: SizedBox(
          width: 360,
          child: Text(
            i18n.t('settings.agentSkillsConfirmBody'),
            style: SettingsText.secondary(context),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('settings.agentSkillsCancel')),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('settings.agentSkillsConfirmOk')),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    setState(() => _put(draft, 'skills', 'enabled', true));
    // The install buttons only work once the switch is in the config file, so
    // confirm means save: the list below expands on what the daemon reports.
    await saveNow();
  }

  /// Writes the bundled skill into one assistant's skills directory. The
  /// daemon refuses agents it did not detect, so a stale list cannot create a
  /// stray folder.
  Future<void> _install(AgentSkill agent) async {
    final i18n = ref.read(i18nProvider);
    setState(() => _installing.add(agent.id));
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/agent/skills/install', body: {'id': agent.id});
      if (!mounted) return;
      ref.invalidate(agentSkillsProvider);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            i18n.t('settings.agentSkillDone', {'name': agent.name}),
          ),
        ),
      );
    } on ApiException catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            i18n.t('settings.agentSkillFailed', {'msg': e.message}),
          ),
        ),
      );
    } on Object catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(i18n.t('settings.agentSkillFailed', {'msg': '$e'})),
        ),
      );
    } finally {
      if (mounted) setState(() => _installing.remove(agent.id));
    }
  }

  /// The switch, then — once it is on — the assistants this machine has. The
  /// list is only fetched while the switch is on and is collapsed otherwise,
  /// so opening the page does not go looking for the agents' directories.
  Widget _skillsSection(SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final draftOn = _read(draft, 'skills', 'enabled', false);
    final saved = draftOn ? ref.watch(agentSkillsProvider).asData?.value : null;
    final serverOn = saved?.enabled ?? false;
    final agents = saved?.usable ?? const <AgentSkill>[];

    return SettingsSection(
      title: i18n.t('settings.agentSkillsSection'),
      children: [
        SettingsToggle(
          label: i18n.t('settings.agentSkills'),
          helper: i18n.t('settings.agentSkillsHint'),
          value: draftOn,
          onChanged: (v) => _toggleSkills(draft, v),
        ),
        if (draftOn && saved != null && !serverOn)
          SettingsColumn(
            child: SettingsNotice(text: i18n.t('settings.agentSkillsSaveHint')),
          ),
        if (draftOn && agents.isEmpty)
          SettingsColumn(
            child: SettingsNotice(text: i18n.t('settings.agentSkillsEmpty')),
          ),
        for (final agent in agents)
          SettingsRow(
            label: agent.name,
            badge: agent.installed ? null : i18n.t('settings.agentSkillReady'),
            helper: agent.installed
                ? i18n.t('settings.agentSkillInstalled')
                : i18n.t('settings.agentSkillDetected'),
            controlWidth: SettingsMetrics.controlWidth,
            child: LumenButton(
              label: agent.installed
                  ? i18n.t('settings.agentSkillReinstall')
                  : i18n.t('settings.agentSkillInstall'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.compact,
              loading: _installing.contains(agent.id),
              onPressed: () => _install(agent),
            ),
          ),
      ],
    );
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final lanOn = _read(draft, 'lan', 'enabled', false);
    final tls = _tlsConfigured(draft);
    final token = _read(draft, 'lan', 'token', '');
    final url = _mcpUrl(draft, lanIp: lanOn ? _lanIp : null);

    return [
      _skillsSection(draft),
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
                label: i18n.t('settings.agentCopyJson'),
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.compact,
                onPressed: () => _copyJson(draft),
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
          Padding(
            padding: const EdgeInsets.only(top: LumenSpace.sm),
            child: Text(
              i18n.t(
                lanOn ? 'settings.agentJsonHintLan' : 'settings.agentJsonHint',
              ),
              style: SettingsText.secondary(context),
            ),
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
        title: i18n.t('settings.agentVisibilitySection'),
        children: [
          SettingsToggle(
            key: const Key('agent-include-adult'),
            label: i18n.t('settings.agentIncludeAdult'),
            helper: i18n.t('settings.agentIncludeAdultHint'),
            value: draft.get('agent', 'include_adult', false),
            onChanged: (v) =>
                setState(() => draft.set('agent', 'include_adult', v)),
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
            onChanged: (v) => _toggleLan(draft, v),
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
              onChanged: (v) =>
                  setState(() => _put(draft, 'lan', 'tls_key', v)),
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
              onChanged: (v) => setState(
                () => _put(
                  draft,
                  'lan',
                  'allowed_origins',
                  v
                      .split(',')
                      .map((s) => s.trim())
                      .where((s) => s.isNotEmpty)
                      .toList(),
                ),
              ),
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
