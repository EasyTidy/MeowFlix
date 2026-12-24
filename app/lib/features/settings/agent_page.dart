import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/agent_export.dart';
import '../../core/i18n/i18n.dart';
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

/// The stream-link lifetime the daemon accepts (agent.stream.ttl_minutes).
const _minStreamTtl = 1;
const _maxStreamTtl = 120;
const _defaultStreamTtl = 15;

/// Whether [raw] is empty or an http(s) URL with a host — the only shape the
/// daemon accepts for agent.stream.public_base_url.
bool _validPublicBaseUrl(String raw) {
  final value = raw.trim();
  if (value.isEmpty) return true;
  final uri = Uri.tryParse(value);
  return uri != null &&
      (uri.scheme == 'http' || uri.scheme == 'https') &&
      uri.host.isNotEmpty;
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

  /// Whether the stream fields currently hold valid values. An invalid edit
  /// keeps the previous draft value, so saving is blocked until it is fixed.
  bool _ttlValid = true;
  bool _urlValid = true;

  /// True while the revoke request is in flight, so the button spins.
  bool _revoking = false;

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

  /// The daemon unmarshals the whole `agent` section, so an omitted
  /// `stream` field would deserialize to zero — and `ttl_minutes: 0` fails
  /// validation. Fill every field with its default before sending, keeping
  /// whatever the user did set.
  void _ensureStreamDefaults(SettingsDraft draft) {
    final stream = Map<String, dynamic>.from(_group(draft, 'stream'));
    final rawTtl = stream['ttl_minutes'];
    final ttl = rawTtl is num ? rawTtl.toInt() : int.tryParse('$rawTtl');
    stream['enabled'] = stream['enabled'] == true;
    stream['public_base_url'] = switch (stream['public_base_url']) {
      final String s => s.trim(),
      _ => '',
    };
    stream['ttl_minutes'] =
        ttl != null && ttl >= _minStreamTtl && ttl <= _maxStreamTtl
        ? ttl
        : _defaultStreamTtl;
    stream['bind_client_ip'] = stream['bind_client_ip'] == true;
    draft.set('agent', 'stream', stream);
  }

  @override
  void beforeSave(SettingsDraft draft) {
    _ensureLanDefaults(draft);
    _ensureStreamDefaults(draft);
  }

  @override
  Future<bool> saveNow() async {
    final i18n = ref.read(i18nProvider);
    if (!_ttlValid) {
      _snack(i18n.t('settings.agentStreamTtlInvalid'));
      return false;
    }
    if (!_urlValid) {
      _snack(i18n.t('settings.agentStreamPublicUrlInvalid'));
      return false;
    }
    return super.saveNow();
  }

  void _snack(String message) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(message)));
  }

  /// Revokes every issued stream link. Asks first: devices that are playing
  /// from a link stop being able to open it again.
  Future<void> _revokeStreams() async {
    final i18n = ref.read(i18nProvider);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        backgroundColor: LumenPalette.of(context).overlay,
        title: Text(
          i18n.t('settings.agentStreamRevokeConfirmTitle'),
          style: SettingsText.label(context),
        ),
        content: SizedBox(
          width: 360,
          child: Text(
            i18n.t('settings.agentStreamRevokeConfirmBody'),
            style: SettingsText.secondary(context),
          ),
        ),
        actions: [
          TextButton(
            key: const Key('agent-stream-revoke-cancel'),
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          TextButton(
            key: const Key('agent-stream-revoke-ok'),
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('settings.agentStreamRevokeConfirmOk')),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    setState(() => _revoking = true);
    try {
      await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/agent/stream-revoke');
      if (!mounted) return;
      _snack(i18n.t('settings.agentStreamRevokeDone'));
    } on Object {
      if (!mounted) return;
      // Every failure (daemon code or transport) stays in the user's
      // language; the raw error text can be an English transport message.
      _snack(i18n.t('settings.agentStreamRevokeFailed'));
    } finally {
      if (mounted) setState(() => _revoking = false);
    }
  }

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
        title: i18n.t('settings.agentWatchlogSection'),
        children: [
          SettingsToggle(
            key: const Key('agent-watchlog'),
            label: i18n.t('settings.agentWatchlog'),
            helper: i18n.t('settings.agentWatchlogHint'),
            value: _read(draft, 'watchlog', 'enabled', false),
            onChanged: (v) =>
                setState(() => _put(draft, 'watchlog', 'enabled', v)),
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
          SettingsToggle(
            key: const Key('agent-allow-stream'),
            label: i18n.t('settings.agentAllowStream'),
            helper: i18n.t('settings.agentAllowStreamHint'),
            value: _read(draft, 'lan', 'allow_stream', false),
            onChanged: (v) =>
                setState(() => _put(draft, 'lan', 'allow_stream', v)),
          ),
          SettingsToggle(
            key: const Key('agent-allow-watchlog'),
            label: i18n.t('settings.agentAllowWatchlog'),
            helper: i18n.t('settings.agentAllowWatchlogHint'),
            value: _read(draft, 'lan', 'allow_watchlog', false),
            onChanged: (v) =>
                setState(() => _put(draft, 'lan', 'allow_watchlog', v)),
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
      _streamSection(draft, i18n),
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

  /// Temporary direct-play links handed to AI clients (agent.stream), plus
  /// the button that revokes every link already issued.
  Widget _streamSection(SettingsDraft draft, I18n i18n) {
    final enabled = _read(draft, 'stream', 'enabled', false);
    final baseUrl = _read(draft, 'stream', 'public_base_url', '');
    return SettingsSection(
      key: const ValueKey('agent-stream-section'),
      title: i18n.t('settings.agentStreamSection'),
      children: [
        SettingsToggle(
          key: const Key('agent-stream-enabled'),
          label: i18n.t('settings.agentStreamEnabled'),
          helper: i18n.t('settings.agentStreamEnabledHint'),
          value: enabled,
          onChanged: (v) => setState(() => _put(draft, 'stream', 'enabled', v)),
        ),
        SettingsField(
          label: i18n.t('settings.agentStreamTtl'),
          helper: i18n.t('settings.agentStreamTtlHint'),
          child: _StreamTtlField(
            key: const Key('agent-stream-ttl'),
            value: _read(draft, 'stream', 'ttl_minutes', _defaultStreamTtl),
            invalidText: i18n.t('settings.agentStreamTtlInvalid'),
            onChanged: (v) =>
                setState(() => _put(draft, 'stream', 'ttl_minutes', v)),
            onValidityChanged: (v) => _ttlValid = v,
          ),
        ),
        SettingsField(
          label: i18n.t('settings.agentStreamPublicUrl'),
          helper: i18n.t('settings.agentStreamPublicUrlHint'),
          child: _StreamUrlField(
            key: const Key('agent-stream-public-url'),
            value: baseUrl,
            invalidText: i18n.t('settings.agentStreamPublicUrlInvalid'),
            onChanged: (v) =>
                setState(() => _put(draft, 'stream', 'public_base_url', v)),
            onValidityChanged: (v) => _urlValid = v,
          ),
        ),
        SettingsToggle(
          key: const Key('agent-stream-bind-ip'),
          label: i18n.t('settings.agentStreamBindIp'),
          helper: i18n.t('settings.agentStreamBindIpHint'),
          value: _read(draft, 'stream', 'bind_client_ip', false),
          onChanged: (v) =>
              setState(() => _put(draft, 'stream', 'bind_client_ip', v)),
        ),
        SettingsRow(
          label: i18n.t('settings.agentStreamRevoke'),
          helper: i18n.t('settings.agentStreamRevokeHint'),
          child: LumenButton(
            key: const Key('agent-stream-revoke'),
            label: i18n.t('settings.agentStreamRevokeAction'),
            variant: LumenButtonVariant.danger,
            size: LumenButtonSize.compact,
            loading: _revoking,
            onPressed: _revoking ? null : _revokeStreams,
          ),
        ),
        // Kept as the last child so showing or hiding it never shifts the
        // fields above and remounts their state (typed text, inline errors).
        if (enabled && baseUrl.trim().isEmpty)
          SettingsNotice(
            key: const Key('agent-stream-local-only'),
            text: i18n.t('settings.agentStreamLocalOnly'),
          ),
      ],
    );
  }

  List<String> _readList(SettingsDraft draft) {
    final value = _group(draft, 'lan')['allowed_origins'];
    return value is List ? value.whereType<String>().toList() : const [];
  }
}

/// Whole-minute stream-link lifetime. Only in-range integers reach the draft
/// so an invalid edit never turns into a rejected config save; the range
/// error shows under the field while typing.
class _StreamTtlField extends StatefulWidget {
  const _StreamTtlField({
    super.key,
    required this.value,
    required this.invalidText,
    required this.onChanged,
    required this.onValidityChanged,
  });

  final int value;
  final String invalidText;
  final ValueChanged<int> onChanged;

  /// Reports whether the field holds a valid value so the page can block a
  /// save that would otherwise silently write the previous number back.
  final ValueChanged<bool> onValidityChanged;

  @override
  State<_StreamTtlField> createState() => _StreamTtlFieldState();
}

class _StreamTtlFieldState extends State<_StreamTtlField> {
  late final TextEditingController _controller = TextEditingController(
    text: '${widget.value}',
  );
  bool _invalid = false;

  @override
  void initState() {
    super.initState();
    // A (re)mounted field starts from the draft value; report that validity
    // so the page's save guard matches what the field shows.
    final valid =
        widget.value >= _minStreamTtl && widget.value <= _maxStreamTtl;
    _invalid = !valid;
    widget.onValidityChanged(valid);
  }

  @override
  void didUpdateWidget(_StreamTtlField oldWidget) {
    super.didUpdateWidget(oldWidget);
    // Only an external change of the draft value (a reload) may overwrite the
    // controller. A rebuild from a sibling control must leave the user's
    // edit — including an invalid one and its inline error — alone.
    if (widget.value == oldWidget.value) return;
    final text = '${widget.value}';
    if (_controller.text != text) {
      _controller.value = TextEditingValue(
        text: text,
        selection: TextSelection.collapsed(offset: text.length),
      );
    }
    if (_invalid) {
      _invalid = false;
      widget.onValidityChanged(true);
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _onChanged(String raw) {
    final value = int.tryParse(raw.trim());
    final valid =
        value != null && value >= _minStreamTtl && value <= _maxStreamTtl;
    setState(() => _invalid = !valid);
    widget.onValidityChanged(valid);
    if (valid) widget.onChanged(value);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        LumenTextField(
          controller: _controller,
          hint: '$_minStreamTtl–$_maxStreamTtl',
          onChanged: _onChanged,
        ),
        if (_invalid)
          Padding(
            padding: const EdgeInsets.only(top: LumenSpace.xs),
            child: Text(
              widget.invalidText,
              style: SettingsText.secondary(context).copyWith(color: p.danger),
            ),
          ),
      ],
    );
  }
}

/// Public base URL input. Empty is allowed (the daemon derives the address per
/// request); otherwise the value must be an http(s) URL. Invalid edits stay
/// out of the draft and block the save.
class _StreamUrlField extends StatefulWidget {
  const _StreamUrlField({
    super.key,
    required this.value,
    required this.invalidText,
    required this.onChanged,
    required this.onValidityChanged,
  });

  final String value;
  final String invalidText;
  final ValueChanged<String> onChanged;
  final ValueChanged<bool> onValidityChanged;

  @override
  State<_StreamUrlField> createState() => _StreamUrlFieldState();
}

class _StreamUrlFieldState extends State<_StreamUrlField> {
  late final TextEditingController _controller = TextEditingController(
    text: widget.value,
  );
  bool _invalid = false;

  @override
  void initState() {
    super.initState();
    // A (re)mounted field starts from the draft value; report that validity
    // so the page's save guard matches what the field shows.
    final valid = _validPublicBaseUrl(widget.value);
    _invalid = !valid;
    widget.onValidityChanged(valid);
  }

  @override
  void didUpdateWidget(_StreamUrlField oldWidget) {
    super.didUpdateWidget(oldWidget);
    // Only an external change of the draft value (a reload) may overwrite the
    // controller. A rebuild from a sibling control must leave the user's
    // edit — including an invalid one and its inline error — alone.
    if (widget.value == oldWidget.value) return;
    if (_controller.text != widget.value) {
      _controller.value = TextEditingValue(
        text: widget.value,
        selection: TextSelection.collapsed(offset: widget.value.length),
      );
    }
    if (_invalid) {
      _invalid = false;
      widget.onValidityChanged(true);
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _onChanged(String raw) {
    final value = raw.trim();
    final valid = _validPublicBaseUrl(value);
    setState(() => _invalid = !valid);
    widget.onValidityChanged(valid);
    if (valid) widget.onChanged(value);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        LumenTextField(
          controller: _controller,
          hint: 'https://example.com',
          onChanged: _onChanged,
        ),
        if (_invalid)
          Padding(
            padding: const EdgeInsets.only(top: LumenSpace.xs),
            child: Text(
              widget.invalidText,
              style: SettingsText.secondary(context).copyWith(color: p.danger),
            ),
          ),
      ],
    );
  }
}
