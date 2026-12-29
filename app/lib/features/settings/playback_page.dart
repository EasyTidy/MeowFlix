import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/window/window_dialogs.dart';
import 'cast_player_field.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

class PlaybackSettingsPage extends SettingsTab {
  const PlaybackSettingsPage({super.key});

  @override
  ConsumerState<PlaybackSettingsPage> createState() => _PlaybackState();
}

class _PlaybackState extends SettingsTabState<PlaybackSettingsPage> {
  List<Map<String, dynamic>> _clips = const [];
  bool _clipsLoading = true;
  String? _clipsError;
  bool _detectingPlayers = false;
  bool _hdrPref = false;
  bool _hdrPrefLoaded = false;
  bool _hdrSaving = false;

  static const _players = [
    ('builtin', 'option.builtin'),
    ('mpv', 'option.mpv'),
    ('vlc', 'option.vlc'),
    ('mpc-hc', 'option.mpcHc'),
    ('potplayer', 'option.potplayer'),
    ('generic', 'option.generic'),
  ];

  @override
  List<String> get sectionNames => const ['players', 'playback'];

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _loadClips();
      _loadHdrPref();
    });
  }

  Future<void> _loadHdrPref() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/local/prefs');
      if (!mounted) return;
      setState(() {
        _hdrPref = json['hdr_passthrough'] as bool? ?? false;
        _hdrPrefLoaded = true;
      });
    } on Object {
      if (mounted) setState(() => _hdrPrefLoaded = true);
    }
  }

  Future<void> _setHdrPref(bool value) async {
    if (_hdrSaving) return;
    setState(() {
      _hdrPref = value;
      _hdrSaving = true;
    });
    try {
      await ref
          .read(apiClientProvider)
          .put<void>('api/local/prefs', body: {'hdr_passthrough': value});
    } on Object catch (error) {
      if (mounted) {
        setState(() => _hdrPref = !value);
        _toast('$error');
      }
    } finally {
      if (mounted) setState(() => _hdrSaving = false);
    }
  }

  Future<void> _loadClips() async {
    if (!mounted) return;
    setState(() {
      _clipsLoading = true;
      _clipsError = null;
    });
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/cinema/clips');
      final raw = json['items'];
      final clips = raw is List
          ? raw
                .whereType<Map>()
                .map((e) => Map<String, dynamic>.from(e))
                .toList()
          : <Map<String, dynamic>>[];
      if (!mounted) return;
      setState(() {
        _clips = clips;
        _clipsLoading = false;
      });
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _clipsLoading = false;
        _clipsError = '$error';
      });
    }
  }

  Future<void> _patchClip(int id, Map<String, dynamic> patch) async {
    try {
      await ref
          .read(apiClientProvider)
          .request<void>('PATCH', 'api/cinema/clips/$id', body: patch);
    } on Object catch (error) {
      _toast('$error');
    }
    await _loadClips();
  }

  Future<void> _deleteClip(int id) async {
    try {
      await ref.read(apiClientProvider).delete<void>('api/cinema/clips/$id');
    } on Object catch (error) {
      _toast('$error');
    }
    await _loadClips();
  }

  Future<void> _rescanClips() async {
    try {
      await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>(
            'api/cinema/clips/rescan',
            body: const <String, dynamic>{},
          );
    } on Object catch (error) {
      _toast('$error');
    }
    await _loadClips();
  }

  void _toast(String message) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(message)));
  }

  String _playerLabel(I18n i18n, String value) {
    for (final (name, labelKey) in _players) {
      if (name == value) return i18n.t(labelKey);
    }
    return value;
  }

  Future<void> _detectPlayers(SettingsDraft draft) async {
    if (_detectingPlayers) return;
    setState(() => _detectingPlayers = true);
    final i18n = ref.read(i18nProvider);
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/players/detect');
      final raw = json['paths'];
      final detected = raw is Map
          ? raw.map((k, v) => MapEntry('$k', '$v'))
          : <String, String>{};
      final existing = _exe(draft);
      final updated = <String, String>{...existing};
      final filled = <String>[];
      for (final entry in detected.entries) {
        final current = (updated[entry.key] ?? '').trim();
        if (current.isEmpty && entry.value.trim().isNotEmpty) {
          updated[entry.key] = entry.value;
          filled.add(entry.key);
        }
      }
      if (!mounted) return;
      if (filled.isNotEmpty) {
        setState(() => draft.set('players', 'exe', updated));
        final list = filled.map((k) => _playerLabel(i18n, k)).join('、');
        _toast(i18n.t('settings.playerAutoDetectFilled', {'list': list}));
      } else if (detected.isEmpty) {
        _toast(i18n.t('settings.playerAutoDetectNone'));
      } else {
        _toast(i18n.t('settings.playerAutoDetectAllSet'));
      }
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _detectingPlayers = false);
    }
  }

  void _pickCinemaFolder(SettingsDraft draft) async {
    final path = await pickFolder();
    if (path == null || !mounted) return;
    setState(() => _setCinema(draft, 'folder', path));
  }

  Map<String, dynamic> _cinema(SettingsDraft draft) {
    final raw = draft.section('playback')['cinema'];
    final map = raw is Map
        ? Map<String, dynamic>.from(raw)
        : <String, dynamic>{};
    map['enabled'] = map['enabled'] == true;
    map['pre_roll_min'] = map['pre_roll_min'] is num
        ? (map['pre_roll_min'] as num).toInt()
        : int.tryParse('${map['pre_roll_min']}') ?? 1;
    map['pre_roll_max'] = map['pre_roll_max'] is num
        ? (map['pre_roll_max'] as num).toInt()
        : int.tryParse('${map['pre_roll_max']}') ?? 2;
    final rawSources = map['sources'];
    map['sources'] = rawSources is List
        ? rawSources.whereType<String>().toList()
        : <String>['trailers', 'featurettes'];
    map['folder'] = switch (map['folder']) {
      final String s => s,
      _ => '',
    };
    map['exclude_current'] = map['exclude_current'] is bool
        ? map['exclude_current']
        : true;
    map['max_clip_minutes'] = map['max_clip_minutes'] is num
        ? (map['max_clip_minutes'] as num).toInt()
        : int.tryParse('${map['max_clip_minutes']}') ?? 5;
    map['no_repeat_recent'] = map['no_repeat_recent'] is num
        ? (map['no_repeat_recent'] as num).toInt()
        : int.tryParse('${map['no_repeat_recent']}') ?? 20;
    map['include_adult'] = map['include_adult'] == true;
    return map;
  }

  void _setCinema(SettingsDraft draft, String key, Object? value) {
    final map = _cinema(draft);
    map[key] = value;
    draft.set('playback', 'cinema', map);
  }

  bool _adultScrapingEnabled(SettingsDraft draft) {
    final raw = draft.document.section('scrape')['adult'];
    return raw is Map && raw['enabled'] == true;
  }

  void _setCinemaSources(SettingsDraft draft, List<String> sources) {
    setState(() => _setCinema(draft, 'sources', sources));
  }

  void _toggleCinemaSource(SettingsDraft draft, String source, bool on) {
    final map = _cinema(draft);
    final list = (map['sources'] as List<String>).toList();
    if (on && !list.contains(source)) list.add(source);
    if (!on) list.remove(source);
    _setCinemaSources(draft, list);
  }

  void _setCinemaNumber(SettingsDraft draft, String key, String text) {
    final n = int.tryParse(text.trim());
    if (n == null || n < 0) return;
    setState(() => _setCinema(draft, key, n));
  }

  @override
  void beforeSave(SettingsDraft draft) {
    final map = _cinema(draft);
    if (!_adultScrapingEnabled(draft)) map['include_adult'] = false;
    draft.set('playback', 'cinema', map);
  }

  Map<String, String> _exe(SettingsDraft draft) {
    final raw = draft.section('players')['exe'];
    if (raw is! Map) return {};
    return raw.map((key, value) => MapEntry('$key', '$value'));
  }

  void _setExe(SettingsDraft draft, String name, String value) {
    draft.set('players', 'exe', {..._exe(draft), name: value});
  }

  bool _skipOpt(SettingsDraft draft, String key) {
    final raw = draft.section('playback')['skip'];
    if (raw is Map && raw[key] is bool) return raw[key] as bool;
    return true; // missing pointer bound means on
  }

  void _setSkipOpt(SettingsDraft draft, String key, bool value) {
    final raw = draft.section('playback')['skip'];
    final map = raw is Map
        ? Map<String, dynamic>.from(raw)
        : <String, dynamic>{};
    map[key] = value;
    draft.set('playback', 'skip', map);
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final current = draft.get('players', 'default', 'builtin');
    final playerValues = _players.map((p) => p.$1).toList();
    if (!playerValues.contains(current)) playerValues.add(current);
    String playerLabel(String value) => _playerLabel(i18n, value);

    return [
      SettingsSection(
        title: i18n.t('settings.playbackSection'),
        children: [
          SettingsField(
            label: i18n.t('settings.player'),
            child: SettingsSelect<String>(
              value: current,
              options: [for (final v in playerValues) (v, playerLabel(v))],
              onChanged: (v) =>
                  setState(() => draft.set('players', 'default', v)),
            ),
          ),
          CastPlayerField(
            value: draft.get('players', 'cast', ''),
            onChanged: (v, path) => setState(() {
              draft.set('players', 'cast', v);
              if (path != null) _setExe(draft, v, path);
            }),
          ),
          SettingsToggle(
            label: i18n.t('settings.fullscreen'),
            value: draft.get('players', 'fullscreen', false),
            onChanged: (v) =>
                setState(() => draft.set('players', 'fullscreen', v)),
          ),
          // The built-in player uses the bundled libmpv; it has no external
          // executable path to configure.
          for (final (name, labelKey) in _players)
            if (name != 'builtin')
              SettingsField(
                label: '${i18n.t(labelKey)} · ${i18n.t('settings.playerExe')}',
                child: SettingsTextField(
                  value: _exe(draft)[name] ?? '',
                  hint: name == 'generic' ? i18n.t('settings.commaHint') : null,
                  onChanged: (v) => setState(() => _setExe(draft, name, v)),
                ),
              ),
          SettingsRow(
            label: i18n.t('settings.playerAutoDetect'),
            helper: i18n.t('settings.playerAutoDetectHint'),
            child: LumenButton(
              key: const Key('detect-players'),
              label: i18n.t('settings.playerAutoDetect'),
              icon: Icons.auto_fix_high_outlined,
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.compact,
              loading: _detectingPlayers,
              onPressed: _detectingPlayers ? null : () => _detectPlayers(draft),
            ),
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.playbackBehavior'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.pathCheck'),
            value: draft.get('playback', 'path_check', false),
            onChanged: (v) =>
                setState(() => draft.set('playback', 'path_check', v)),
          ),
          SettingsToggle(
            label: i18n.t('settings.oneInstance'),
            value: draft.get('playback', 'one_instance', false),
            onChanged: (v) =>
                setState(() => draft.set('playback', 'one_instance', v)),
          ),
          SettingsToggle(
            key: const Key('autoNext'),
            label: i18n.t('settings.autoNext'),
            helper: i18n.t('settings.autoNextHint'),
            value: draft.get('playback', 'auto_next', false),
            onChanged: (v) =>
                setState(() => draft.set('playback', 'auto_next', v)),
          ),
          if (_hdrPrefLoaded && (_exe(draft)['mpv'] ?? '').trim().isNotEmpty)
            SettingsToggle(
              key: const Key('hdrPassthrough'),
              label: i18n.t('settings.hdrPassthrough'),
              helper: i18n.t('settings.hdrPassthroughHint'),
              value: _hdrPref,
              onChanged: _setHdrPref,
            ),
        ],
      ),
      SettingsSection(
        title: i18n.t('skip.section'),
        children: [
          SettingsToggle(
            label: i18n.t('skip.autoIntro'),
            value: _skipOpt(draft, 'auto_intro'),
            onChanged: (v) =>
                setState(() => _setSkipOpt(draft, 'auto_intro', v)),
          ),
          SettingsToggle(
            label: i18n.t('skip.autoOutro'),
            value: _skipOpt(draft, 'auto_outro'),
            onChanged: (v) =>
                setState(() => _setSkipOpt(draft, 'auto_outro', v)),
          ),
          SettingsToggle(
            label: i18n.t('skip.externalLookup'),
            value: _skipOpt(draft, 'external_lookup'),
            onChanged: (v) =>
                setState(() => _setSkipOpt(draft, 'external_lookup', v)),
          ),
        ],
      ),
      ..._cinemaSections(i18n, draft),
    ];
  }

  List<Widget> _cinemaSections(I18n i18n, SettingsDraft draft) {
    final cinema = _cinema(draft);
    final sources = (cinema['sources'] as List<String>);
    final adultOn = _adultScrapingEnabled(draft);
    final clipCount = _clips.length;
    return [
      SettingsSection(
        title: i18n.t('settings.cinemaSection'),
        children: [
          SettingsToggle(
            key: const Key('cinema-enabled'),
            label: i18n.t('settings.cinemaEnabled'),
            helper: i18n.t('settings.cinemaEnabledHint'),
            value: cinema['enabled'] == true,
            onChanged: (v) => setState(() => _setCinema(draft, 'enabled', v)),
          ),
          SettingsField(
            label: i18n.t('settings.cinemaPreRollMin'),
            child: SettingsTextField(
              key: const Key('cinema-pre-roll-min'),
              value: '${cinema['pre_roll_min']}',
              onChanged: (v) => _setCinemaNumber(draft, 'pre_roll_min', v),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.cinemaPreRollMax'),
            child: SettingsTextField(
              key: const Key('cinema-pre-roll-max'),
              value: '${cinema['pre_roll_max']}',
              onChanged: (v) => _setCinemaNumber(draft, 'pre_roll_max', v),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.cinemaSources'),
            child: Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final (value, labelKey) in const [
                  ('trailers', 'settings.cinemaSourceTrailers'),
                  ('featurettes', 'settings.cinemaSourceFeaturettes'),
                  ('extras', 'settings.cinemaSourceExtras'),
                ])
                  FilterChip(
                    key: Key('cinema-source-$value'),
                    label: Text(i18n.t(labelKey)),
                    selected: sources.contains(value),
                    onSelected: (on) => _toggleCinemaSource(draft, value, on),
                  ),
              ],
            ),
          ),
          SettingsField(
            label: i18n.t('settings.cinemaFolder'),
            helper: i18n.t('settings.cinemaFolderHint'),
            child: Row(
              children: [
                Expanded(
                  child: SettingsTextField(
                    key: const Key('cinema-folder'),
                    value: cinema['folder'] as String,
                    onChanged: (v) =>
                        setState(() => _setCinema(draft, 'folder', v)),
                  ),
                ),
                const SizedBox(width: 8),
                LumenButton(
                  label: i18n.t('settings.browse'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.compact,
                  onPressed: () => _pickCinemaFolder(draft),
                ),
              ],
            ),
          ),
          SettingsToggle(
            key: const Key('cinema-exclude-current'),
            label: i18n.t('settings.cinemaExcludeCurrent'),
            helper: i18n.t('settings.cinemaExcludeCurrentHint'),
            value: cinema['exclude_current'] == true,
            onChanged: (v) =>
                setState(() => _setCinema(draft, 'exclude_current', v)),
          ),
          SettingsField(
            label: i18n.t('settings.cinemaMaxClipMinutes'),
            child: SettingsTextField(
              key: const Key('cinema-max-clip-minutes'),
              value: '${cinema['max_clip_minutes']}',
              onChanged: (v) => _setCinemaNumber(draft, 'max_clip_minutes', v),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.cinemaNoRepeatRecent'),
            child: SettingsTextField(
              key: const Key('cinema-no-repeat-recent'),
              value: '${cinema['no_repeat_recent']}',
              onChanged: (v) => _setCinemaNumber(draft, 'no_repeat_recent', v),
            ),
          ),
          SettingsToggle(
            key: const Key('cinema-include-adult'),
            label: i18n.t('settings.cinemaIncludeAdult'),
            helper: i18n.t('settings.cinemaIncludeAdultHint'),
            value: adultOn && cinema['include_adult'] == true,
            onChanged: adultOn
                ? (v) => setState(() => _setCinema(draft, 'include_adult', v))
                : (_) {},
          ),
        ],
      ),
      SettingsSection(
        title: i18n.t('settings.cinemaClipsSection'),
        body: Padding(
          padding: const EdgeInsets.all(LumenSpace.md),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      i18n.t('settings.cinemaClipsCount', {'n': clipCount}),
                      style: SettingsText.secondary(context),
                    ),
                  ),
                  LumenButton(
                    key: const Key('cinema-clips-rescan'),
                    label: i18n.t('settings.cinemaClipsRescan'),
                    variant: LumenButtonVariant.secondary,
                    size: LumenButtonSize.compact,
                    onPressed: _rescanClips,
                  ),
                ],
              ),
              const SizedBox(height: LumenSpace.sm),
              if (_clipsLoading)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: LumenSpace.md),
                  child: Center(
                    child: SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  ),
                )
              else if (_clipsError != null)
                Text(
                  i18n.t('common.loadFailed'),
                  style: SettingsText.secondary(context)
                      .copyWith(color: LumenPalette.of(context).danger),
                )
              else if (_clips.isEmpty)
                Text(
                  i18n.t('settings.cinemaClipsEmpty'),
                  style: SettingsText.secondary(context),
                )
              else
                for (final clip in _clips) _clipRow(i18n, clip),
            ],
          ),
        ),
      ),
    ];
  }

  Widget _clipRow(I18n i18n, Map<String, dynamic> clip) {
    final id = (clip['id'] as num?)?.toInt() ?? 0;
    final title = clip['title'] as String? ?? '';
    final kind = clip['clip_kind'] as String? ?? 'trailer';
    final itemId = (clip['item_id'] as num?)?.toInt() ?? 0;
    final duration = (clip['duration_seconds'] as num?)?.toInt() ?? 0;
    final private = clip['private'] == true;
    final adult = clip['adult'] == true;
    final kindLabel = switch (kind) {
      'trailer' => i18n.t('settings.cinemaSourceTrailers'),
      'featurette' => i18n.t('settings.cinemaSourceFeaturettes'),
      _ => i18n.t('settings.cinemaSourceExtras'),
    };
    final owner = itemId > 0
        ? i18n.t('settings.cinemaClipItem', {'id': itemId})
        : i18n.t('settings.cinemaClipIndependent');
    final meta = [
      kindLabel,
      owner,
      if (duration > 0) '${duration}s',
    ].join(' · ');
    final p = LumenPalette.of(context);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title.isEmpty ? '${clip['path'] ?? ''}' : title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: SettingsText.label(context),
                ),
                const SizedBox(height: 2),
                Text(meta, style: SettingsText.secondary(context)),
              ],
            ),
          ),
          IconButton(
            key: Key('cinema-clip-private-$id'),
            tooltip: i18n.t('settings.cinemaClipPrivate'),
            onPressed: () => _patchClip(id, {'private': !private}),
            icon: Icon(
              private ? Icons.lock : Icons.lock_open_outlined,
              size: 18,
              color: private ? p.accent : p.textSecondary,
            ),
          ),
          IconButton(
            key: Key('cinema-clip-adult-$id'),
            tooltip: i18n.t('settings.cinemaClipAdult'),
            onPressed: () => _patchClip(id, {'adult': !adult}),
            icon: Icon(
              Icons.explicit_outlined,
              size: 18,
              color: adult ? p.danger : p.textSecondary,
            ),
          ),
          IconButton(
            key: Key('cinema-clip-delete-$id'),
            tooltip: i18n.t('settings.cinemaClipDelete'),
            onPressed: () => _deleteClip(id),
            icon: Icon(Icons.delete_outline, size: 18, color: p.textSecondary),
          ),
        ],
      ),
    );
  }
}
