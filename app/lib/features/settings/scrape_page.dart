import 'dart:convert';

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/models/media_source.dart';
import '../../core/models/scrape.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/message_view.dart';
import '../../core/window/window_dialogs.dart';
import 'scrape_match_dialog.dart';
import 'settings_draft.dart';
import 'settings_widgets.dart';

/// TMDB settings, library folders and scan progress. Scraper settings live in
/// SQLite (not the YAML config), so this page has its own load/save path; the
/// progress comes from the `scrape` event instead of polling.
class ScrapeSettingsPage extends ConsumerStatefulWidget {
  const ScrapeSettingsPage({super.key});

  @override
  ConsumerState<ScrapeSettingsPage> createState() => _ScrapeState();
}

class _ScrapeState extends ConsumerState<ScrapeSettingsPage> {
  /// TMDB language tags. The dialog edits them as a select instead of raw
  /// text; a config holding something else is kept as an extra option.
  static const _tmdbLanguages = <(String, String)>[
    ('zh-CN', '简体中文'),
    ('zh-TW', '繁體中文'),
    ('en-US', 'English'),
    ('ja-JP', '日本語'),
    ('ko-KR', '한국어'),
    ('fr-FR', 'Français'),
    ('de-DE', 'Deutsch'),
    ('es-ES', 'Español'),
    ('ru-RU', 'Русский'),
    ('pt-BR', 'Português'),
  ];

  bool _initialized = false;
  bool _saving = false;

  /// Match-state filter for the item list: '', unmatched, auto, manual, failed.
  String _filterState = 'unmatched';

  String _tmdbKey = '';
  String _tmdbApi = '';
  String _tmdbImage = '';
  String _tmdbLanguage = '';
  String _proxyMode = 'system';
  String _proxyUrl = '';
  bool _reuseNfo = true;
  bool _writeNfo = false;
  bool _downloadImages = false;
  bool _watchEnabled = false;

  final _libName = TextEditingController();
  final _libPath = TextEditingController();
  String _libKind = 'auto';
  int _libSourceId = 0;

  void _init(ScrapeSettings settings) {
    if (_initialized) return;
    _initialized = true;
    _tmdbApi = settings.tmdbApi;
    _tmdbImage = settings.tmdbImage;
    _tmdbLanguage = settings.tmdbLanguage;
    _proxyMode = settings.proxyMode.isEmpty ? 'system' : settings.proxyMode;
    _proxyUrl = settings.proxyUrl;
    _reuseNfo = settings.reuseNfo;
    _writeNfo = settings.writeNfo;
    _downloadImages = settings.downloadImages;
    _watchEnabled = settings.watchEnabled;
  }

  @override
  void dispose() {
    _libName.dispose();
    _libPath.dispose();
    super.dispose();
  }

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _saveSettings(ScrapeSettings base) async {
    final manualProxy = _proxyMode == 'http' || _proxyMode == 'socks5';
    if (manualProxy && _proxyUrl.trim().isEmpty) {
      _toast(ref.read(i18nProvider).t('settings.proxyUrlRequired'));
      return;
    }
    setState(() => _saving = true);
    try {
      final settings = ScrapeSettings(
        keySet: base.keySet,
        tmdbApi: _tmdbApi.trim(),
        tmdbImage: _tmdbImage.trim(),
        tmdbLanguage: _tmdbLanguage.trim(),
        proxyMode: _proxyMode,
        proxyUrl: _proxyUrl.trim(),
        reuseNfo: _reuseNfo,
        writeNfo: _writeNfo,
        downloadImages: _downloadImages,
        watchEnabled: _watchEnabled,
      );
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/library/settings',
            body: settings.toJson(tmdbKey: _tmdbKey.trim()),
          );
      _tmdbKey = '';
      _initialized = false;
      ref.invalidate(scrapeSettingsProvider);
      _toast(ref.read(i18nProvider).t('common.saved'));
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _post(String path, [Map<String, dynamic>? body]) async {
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(path, body: body ?? const <String, dynamic>{});
    } on Object catch (error) {
      _toast('$error');
    }
  }

  Future<void> _addLibrary() async {
    final path =
        _libPath.text.trim().isEmpty && _libSourceId > 0 ? '/' : _libPath.text.trim();
    if (path.isEmpty) return;
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/libraries',
            body: {
              'name': _libName.text.trim(),
              'path': path,
              'kind': _libKind,
              'source_id': _libSourceId,
            },
          );
      setState(() {
        _libName.clear();
        _libPath.clear();
        _libKind = 'auto';
        _libSourceId = 0;
      });
      ref.invalidate(librariesProvider);
    } on Object catch (error) {
      _toast('$error');
    }
  }

  /// Native folder picker; also suggests the folder name when the name field
  /// is still empty.
  Future<void> _pickLibraryFolder() async {
    String? path;
    if (_libSourceId > 0) {
      final sources = ref.read(mediaSourcesProvider).asData?.value ?? const [];
      String sourceName = 'source';
      for (final s in sources) {
        if (s.id == _libSourceId) sourceName = s.name;
      }
      path = await showDialog<String>(
        context: context,
        builder: (_) => _SourceLibraryPathDialog(
          sourceId: _libSourceId,
          sourceName: sourceName,
        ),
      );
    } else {
      path = await pickFolder();
    }
    if (path == null || !mounted) return;
    _libPath.text = path;
    if (_libName.text.trim().isEmpty) {
      final parts = path
          .replaceAll('\\', '/')
          .split('/')
          .where((part) => part.isNotEmpty)
          .toList();
      if (parts.isNotEmpty) _libName.text = parts.last;
    }
    setState(() {});
  }

  Future<void> _setLibraryEnabled(LibraryFolder library, bool enabled) async {
    try {
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/libraries/${library.id}',
            body: {
              'name': library.name,
              'path': library.root,
              'kind': library.kind,
              'enabled': enabled,
            },
          );
      ref.invalidate(librariesProvider);
    } on Object catch (error) {
      _toast('$error');
    }
  }

  Future<void> _deleteLibrary(LibraryFolder library) async {
    final i18n = ref.read(i18nProvider);
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(i18n.t('common.delete')),
        content: Text(
          i18n.t('settings.deleteLibraryConfirm', {
            'name': library.name.isEmpty ? library.root : library.name,
          }),
        ),
        actions: [
          LumenButton(
            label: i18n.t('common.cancel'),
            variant: LumenButtonVariant.secondary,
            size: LumenButtonSize.medium,
            onPressed: () => Navigator.of(context).pop(false),
          ),
          LumenButton(
            label: i18n.t('common.delete'),
            variant: LumenButtonVariant.danger,
            size: LumenButtonSize.medium,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    if (ok != true) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<void>('api/libraries/${library.id}');
      ref.invalidate(librariesProvider);
    } on Object catch (error) {
      _toast('$error');
    }
  }

  String _phaseLabel(I18n i18n, String phase) => switch (phase) {
    'scan' => i18n.t('settings.phase.scan'),
    'nfo' => i18n.t('settings.phase.nfo'),
    'match' => i18n.t('settings.phase.match'),
    'write' => i18n.t('settings.phase.write'),
    _ => phase,
  };

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final settingsAsync = ref.watch(scrapeSettingsProvider);
    final librariesAsync = ref.watch(librariesProvider);
    final itemsAsync = ref.watch(scrapeItemsProvider(_filterState));
    final status = ref.watch(scrapeStatusProvider);
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      ref.invalidate(scrapeItemsProvider);
      ref.invalidate(librariesProvider);
    });

    return SettingsScroll(
      children: [
        settingsAsync.when(
          loading: () => const Padding(
            padding: EdgeInsets.all(LumenSpace.xxl),
            child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
          ),
          error: (error, _) => MessageView(
            icon: Icons.cloud_off_outlined,
            text: i18n.t('common.loadFailed'),
            detail: '$error',
            action: LumenButton(
              label: i18n.t('common.retry'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              onPressed: () => ref.invalidate(scrapeSettingsProvider),
            ),
          ),
          data: (settings) {
            _init(settings);
            return _tmdbSection(i18n, settings);
          },
        ),
        const _AdultSection(),
        librariesAsync.when(
          loading: () => const SizedBox.shrink(),
          error: (error, _) => SettingsNotice(text: '$error', error: true),
          data: (libraries) => _librariesSection(i18n, libraries),
        ),
        _scanSection(i18n, status),
        itemsAsync.when(
          loading: () => const SizedBox.shrink(),
          error: (error, _) => SettingsNotice(text: '$error', error: true),
          data: (items) => _itemsSection(i18n, items),
        ),
      ],
    );
  }

  Future<void> _openMatch(UnmatchedItem item) async {
    final tmdbId = await showScrapeMatchDialog(
      context,
      title: item.title,
      itemId: item.id.toString(),
    );
    if (tmdbId == null) return;
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/scrape/match',
            body: {'id': item.id, 'tmdb_id': tmdbId},
          );
      ref.invalidate(scrapeItemsProvider);
      _toast(ref.read(i18nProvider).t('settings.matchQueued'));
    } on Object catch (error) {
      _toast('$error');
    }
  }

  String _stateLabel(I18n i18n, String state) => switch (state) {
    'failed' => i18n.t('settings.stateFailed'),
    'auto' => i18n.t('settings.stateAuto'),
    'manual' => i18n.t('settings.stateManual'),
    'nfo' => i18n.t('settings.stateNfo'),
    _ => i18n.t('settings.stateUnmatched'),
  };

  /// 36×48 的海报缩略：行高 64 里放得下，也不喧宾夺主。
  Widget _thumb(ImageRef? ref, {required IconData fallback}) {
    return ClipRRect(
      borderRadius: BorderRadius.circular(4),
      child: SizedBox(
        width: 36,
        height: 48,
        child: MeowImage(ref: ref, width: 72, icon: fallback),
      ),
    );
  }

  Widget _itemsSection(I18n i18n, List<UnmatchedItem> items) {
    final p = LumenPalette.of(context);
    return SettingsSection(
      title: i18n.t('settings.unmatched'),
      children: [
        SettingsField(
          label: i18n.t('settings.filterState'),
          child: SettingsSelect<String>(
            value: _filterState,
            options: [
              ('unmatched', i18n.t('settings.stateUnmatched')),
              ('auto', i18n.t('settings.stateAuto')),
              ('manual', i18n.t('settings.stateManual')),
              ('nfo', i18n.t('settings.stateNfo')),
              ('failed', i18n.t('settings.stateFailed')),
              ('', i18n.t('settings.stateAll')),
            ],
            onChanged: (value) => setState(() => _filterState = value),
          ),
        ),
        if (items.isEmpty)
          SettingsRow(
            label: i18n.t('settings.unmatchedEmpty'),
            labelColor: p.textSecondary,
          ),
        for (final item in items)
          SettingsRow(
            label: item.title,
            helper: [
              if (item.year != null) '${item.year}',
              _stateLabel(i18n, item.state),
            ].join(' · '),
            leading: _thumb(
              item.poster == null || item.poster!.isEmpty
                  ? null
                  : ImageRef(path: item.poster!),
              fallback: Icons.movie_outlined,
            ),
            child: LumenButton(
              label: i18n.t('settings.match'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              onPressed: () => _openMatch(item),
            ),
          ),
        SettingsActions(
          children: [
            LumenButton(
              label: i18n.t('common.reload'),
              variant: LumenButtonVariant.ghost,
              size: LumenButtonSize.medium,
              icon: Icons.refresh,
              onPressed: () => ref.invalidate(scrapeItemsProvider),
            ),
          ],
        ),
      ],
    );
  }

  Widget _tmdbSection(I18n i18n, ScrapeSettings settings) {
    final p = LumenPalette.of(context);
    // 已有 Key 时把状态并进那行说明；未填 Key 但内置代理可用时也视为可用。
    final usingBuiltin = !settings.keySet && settings.builtinProxy;
    final keyHint = settings.keySet
        ? '${i18n.t('settings.keySet')} · ${i18n.t('settings.tmdbKeyHint')}'
        : usingBuiltin
            ? i18n.t('settings.tmdbBuiltinProxy')
            : i18n.t('settings.keyUnset');
    return SettingsSection(
      title: i18n.t('settings.tmdb'),
      children: [
        SettingsField(
          label: i18n.t('settings.tmdbKey'),
          helper: keyHint,
          helperColor: settings.keySet || usingBuiltin ? p.success : p.warning,
          child: SettingsTextField(
            value: _tmdbKey,
            obscure: true,
            onChanged: (v) => setState(() => _tmdbKey = v),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.tmdbApi'),
          child: SettingsTextField(
            value: _tmdbApi,
            hint: 'https://api.themoviedb.org/3',
            onChanged: (v) => setState(() => _tmdbApi = v),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.tmdbImage'),
          child: SettingsTextField(
            value: _tmdbImage,
            hint: 'https://image.tmdb.org/t/p',
            onChanged: (v) => setState(() => _tmdbImage = v),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.tmdbLanguage'),
          child: SettingsSelect<String>(
            value: _tmdbLanguage.isEmpty
                ? 'zh-CN'
                : (_tmdbLanguages.any((o) => o.$1 == _tmdbLanguage)
                      ? _tmdbLanguage
                      : _tmdbLanguage),
            options: [
              ..._tmdbLanguages,
              if (_tmdbLanguage.isNotEmpty &&
                  !_tmdbLanguages.any((o) => o.$1 == _tmdbLanguage))
                (_tmdbLanguage, _tmdbLanguage),
            ],
            onChanged: (v) => setState(() => _tmdbLanguage = v),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.proxyMode'),
          child: SettingsSelect<String>(
            value: _proxyMode,
            options: [
              ('system', i18n.t('option.proxySystem')),
              ('none', i18n.t('option.proxyNone')),
              ('http', i18n.t('option.proxyHttp')),
              ('socks5', i18n.t('option.proxySocks5')),
            ],
            onChanged: (v) => setState(() => _proxyMode = v),
          ),
        ),
        if (_proxyMode == 'http' || _proxyMode == 'socks5')
          SettingsField(
            label: i18n.t('settings.proxyUrl'),
            helper: i18n.t('settings.proxyUrlHint'),
            child: SettingsTextField(
              value: _proxyUrl,
              hint: _proxyMode == 'socks5'
                  ? 'socks5://127.0.0.1:7891'
                  : 'http://127.0.0.1:7890',
              onChanged: (v) => setState(() => _proxyUrl = v),
            ),
          ),
        SettingsToggle(
          label: i18n.t('settings.reuseNfo'),
          value: _reuseNfo,
          onChanged: (v) => setState(() => _reuseNfo = v),
        ),
        SettingsToggle(
          label: i18n.t('settings.writeNfo'),
          value: _writeNfo,
          onChanged: (v) => setState(() => _writeNfo = v),
        ),
        SettingsToggle(
          label: i18n.t('settings.downloadImages'),
          value: _downloadImages,
          onChanged: (v) => setState(() => _downloadImages = v),
        ),
        SettingsToggle(
          key: const Key('watchEnabled'),
          label: i18n.t('settings.watchEnabled'),
          helper: i18n.t('settings.watchEnabledHint'),
          value: _watchEnabled,
          onChanged: (v) => setState(() => _watchEnabled = v),
        ),
        SettingsActions(
          children: [
            LumenButton(
              label: i18n.t('common.save'),
              size: LumenButtonSize.medium,
              loading: _saving,
              onPressed: _saving ? null : () => _saveSettings(settings),
            ),
          ],
        ),
      ],
    );
  }

  String _kindLabel(I18n i18n, String kind) => switch (kind) {
    'movies' => i18n.t('settings.kindMovies'),
    'tv' => i18n.t('settings.kindTv'),
    _ => i18n.t('settings.kindAuto'),
  };

  Widget _librariesSection(I18n i18n, List<LibraryFolder> libraries) {
    final p = LumenPalette.of(context);
    final status = ref.watch(scrapeStatusProvider);
    final sources =
        ref.watch(mediaSourcesProvider).asData?.value ?? const <StoredMediaSource>[];
    return SettingsSection(
      title: i18n.t('settings.libraryFolders'),
      children: [
        if (libraries.isEmpty)
          SettingsRow(
            label: i18n.t('settings.noLibraries'),
            labelColor: p.textSecondary,
          ),
        for (final library in libraries)
          SettingsRow(
            label: library.name.isEmpty ? library.root : library.name,
            helper: '${library.root} · ${_kindLabel(i18n, library.kind)}',
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                LumenIconButton(
                  icon: Icons.playlist_play_rounded,
                  tooltip: i18n.t('settings.scanLibrary'),
                  onTap: status?.running == true
                      ? null
                      : () => _post('api/scrape/scan', {
                          'library_id': library.id,
                        }),
                ),
                LumenSwitch(
                  value: library.enabled,
                  onChanged: (v) => _setLibraryEnabled(library, v),
                ),
                LumenIconButton(
                  icon: Icons.delete_outline_rounded,
                  tooltip: i18n.t('common.delete'),
                  onTap: () => _deleteLibrary(library),
                ),
              ],
            ),
          ),
        SettingsField(
          label: i18n.t('settings.libraryName'),
          child: LumenTextField(
            controller: _libName,
            hint: i18n.t('settings.libraryName'),
            onChanged: (_) => setState(() {}),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.librarySource'),
          child: SettingsSelect<int>(
            value: _libSourceId,
            options: [
              (0, i18n.t('settings.librarySourceLocal')),
              for (final source in sources)
                (source.id, '${source.name} (${source.kind})'),
            ],
            onChanged: (v) => setState(() => _libSourceId = v),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.libraryPath'),
          child: Row(
            children: [
              Expanded(
                child: LumenTextField(
                  controller: _libPath,
                  hint: _libSourceId > 0 ? '/' : i18n.t('settings.libraryPath'),
                  onChanged: (_) => setState(() {}),
                ),
              ),
              const SizedBox(width: LumenSpace.sm),
              LumenButton(
                label: i18n.t('settings.browse'),
                icon: Icons.folder_open_outlined,
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.medium,
                onPressed: _pickLibraryFolder,
              ),
            ],
          ),
        ),
        SettingsField(
          label: i18n.t('settings.libraryKind'),
          child: SettingsSelect<String>(
            value: _libKind,
            options: [
              ('auto', i18n.t('settings.kindAuto')),
              ('movies', i18n.t('settings.kindMovies')),
              ('tv', i18n.t('settings.kindTv')),
            ],
            onChanged: (v) => setState(() => _libKind = v),
          ),
        ),
        SettingsActions(
          children: [
            LumenButton(
              label: i18n.t('common.add'),
              size: LumenButtonSize.medium,
              icon: Icons.add,
              onPressed: _addLibrary,
            ),
          ],
        ),
      ],
    );
  }

  Widget _scanSection(I18n i18n, ScrapeStatus? status) {
    final p = LumenPalette.of(context);
    final running = status?.running == true;
    final busy = status?.active == true;
    Widget line(String text, {Color? color}) => Padding(
      padding: const EdgeInsets.only(bottom: LumenSpace.xs),
      child: Text(
        text,
        style: SettingsText.body(context).copyWith(color: color),
      ),
    );
    Widget note(String text, {Color? color}) => Text(
      text,
      style: SettingsText.secondary(context).copyWith(color: color),
    );

    return SettingsSection(
      title: i18n.t('settings.scan'),
      children: [
        SettingsBlock(
          children: [
            note(i18n.t('settings.scanHint'), color: p.textSecondary),
            if (status != null) ...[
              const SizedBox(height: LumenSpace.md),
              line(
                '${i18n.t('settings.counts')}: '
                '${i18n.t('settings.movies')} ${status.count('movie')} · '
                '${i18n.t('settings.series')} ${status.count('series')} · '
                '${i18n.t('settings.episodes')} ${status.count('episode')}',
              ),
            ],
            if (running) ...[
              const SizedBox(height: LumenSpace.md),
              line(_phaseLabel(i18n, status!.phase)),
              const SizedBox(height: LumenSpace.sm),
              LumenProgress(value: status.progress),
              const SizedBox(height: LumenSpace.sm),
              note(
                '${i18n.t('settings.progress')}: ${status.done}/${status.total} · '
                '${i18n.t('settings.matched')} ${status.matched} · '
                '${i18n.t('settings.failed')} ${status.failed}',
              ),
              if (status.current.isNotEmpty)
                note('${i18n.t('settings.current')}: ${status.current}'),
            ],
            if (status?.identifyRunning == true)
              note(
                '${i18n.t('settings.identifyRunning')}: ${status!.identifyCurrent} '
                '(${status.identifyDone}/${status.identifyTotal})',
              ),
            if (status?.repairRunning == true)
              note(
                '${i18n.t('settings.repairRunning')}: ${status!.repairCurrent} '
                '(${status.repairDone}/${status.repairTotal})',
              ),
            if (status != null &&
                (status.artwork.running || status.artwork.finished > 0)) ...[
              const SizedBox(height: LumenSpace.md),
              note(i18n.t(
                status.artwork.running
                    ? 'settings.artworkRunning'
                    : 'settings.artworkFinished',
              )),
              if (status.artwork.running)
                LumenProgress(value: status.artwork.progress),
              note(i18n.t('settings.artworkProgress', {
                'done': '${status.artwork.done}',
                'total': '${status.artwork.total}',
                'updated': '${status.artwork.updated}',
                'failed': '${status.artwork.failed}',
                'unavailable': '${status.artwork.unavailable}',
              })),
              if (status.artwork.error.isNotEmpty)
                note(status.artwork.error, color: p.danger),
            ],
            if (status != null && !status.tmdb)
              Padding(
                padding: const EdgeInsets.only(top: LumenSpace.sm),
                child: note(i18n.t('settings.tmdbNeeded'), color: p.warning),
              ),
            if (status != null && status.error.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: LumenSpace.sm),
                child: note(status.error, color: p.danger),
              ),
          ],
        ),
        SettingsActions(
          children: [
            LumenButton(
              label: i18n.t('settings.scanAll'),
              icon: Icons.search,
              size: LumenButtonSize.medium,
              onPressed: running ? null : () => _post('api/scrape/scan'),
            ),
            if (running)
              LumenButton(
                label: i18n.t('settings.cancelScan'),
                variant: LumenButtonVariant.danger,
                size: LumenButtonSize.medium,
                icon: Icons.stop_circle_outlined,
                onPressed: () => _post('api/scrape/cancel'),
              ),
            LumenButton(
              label: i18n.t('settings.repair'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              icon: Icons.build_outlined,
              onPressed: busy ? null : () => _post('api/scrape/repair'),
            ),
            LumenButton(
              label: i18n.t('settings.artworkOnly'),
              variant: LumenButtonVariant.secondary,
              size: LumenButtonSize.medium,
              icon: Icons.image_outlined,
              onPressed: busy ? null : () => _post('api/scrape/artwork'),
            ),
          ],
        ),
      ],
    );
  }
}


/// Adult scraping (`scrape.adult`). Off by default; turning it on goes through
/// an 18+ confirmation with the disclaimer. It belongs to the YAML config next
/// to the rest of the scrape section, so it carries its own draft and save
/// path instead of the SQLite library settings above.
class _AdultSection extends ConsumerStatefulWidget {
  const _AdultSection();

  @override
  ConsumerState<_AdultSection> createState() => _AdultSectionState();
}

class _AdultSectionState extends ConsumerState<_AdultSection> {
  static const _providers = ['tmdb', 'metatube', 'custom'];

  SettingsDraft? _draft;
  bool _saving = false;
  bool _conflict = false;
  String? _saveError;
  bool _adultScrapeBusy = false;
  String? _adultScrapeMessage;
  bool _adultScrapeFailed = false;

  final _providersController = TextEditingController();
  final _sitesController = TextEditingController();
  final _timeoutController = TextEditingController();
  final _concurrencyController = TextEditingController();
  bool _controllersReady = false;
  String? _providersError;
  String? _sitesError;
  bool _providersValid = true;
  bool _sitesValid = true;

  static bool _isHttpUrl(String value) =>
      value.startsWith('http://') || value.startsWith('https://');

  /// Returns an error key when an inline JSON template lacks the required
  /// search.path / detail.path / detail.fields structure. Non-JSON values are
  /// template file paths and pass here.
  static String? _templateProblem(String raw) {
    final trimmed = raw.trim();
    if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return null;
    Object? decoded;
    try {
      decoded = jsonDecode(trimmed);
    } on FormatException {
      return 'settings.adultTemplateInvalid';
    }
    if (decoded is! Map) return 'settings.adultTemplateInvalid';
    final search = decoded['search'];
    final detail = decoded['detail'];
    if (search is! Map ||
        search['path'] is! String ||
        (search['path'] as String).trim().isEmpty) {
      return 'settings.adultTemplateInvalid';
    }
    if (detail is! Map ||
        detail['path'] is! String ||
        (detail['path'] as String).trim().isEmpty) {
      return 'settings.adultTemplateInvalid';
    }
    final fields = detail['fields'];
    if (fields is! Map || fields.isEmpty || fields.values.any((v) => v is! String)) {
      return 'settings.adultTemplateInvalid';
    }
    return null;
  }

  static int? _parseRange(String raw, int min, int max) {
    final value = int.tryParse(raw.trim());
    if (value == null || value < min || value > max) return null;
    return value;
  }

  bool get _timeoutValid => _parseRange(_timeoutController.text, 1, 60) != null;

  bool get _concurrencyValid =>
      _parseRange(_concurrencyController.text, 1, 4) != null;

  @override
  void dispose() {
    _providersController.dispose();
    _sitesController.dispose();
    _timeoutController.dispose();
    _concurrencyController.dispose();
    super.dispose();
  }

  /// The nested `scrape.adult` map. Writing one key merges into the map,
  /// like the agent page's `_group`, so the other keys are kept.
  Map<String, dynamic> _adultGroup(SettingsDraft draft) {
    final raw = draft.section('scrape')['adult'];
    return raw is Map ? Map<String, dynamic>.from(raw) : <String, dynamic>{};
  }

  T _read<T>(SettingsDraft draft, String key, T fallback) {
    final value = _adultGroup(draft)[key];
    return value is T ? value : fallback;
  }

  int _readInt(SettingsDraft draft, String key, int fallback) {
    final value = _adultGroup(draft)[key];
    if (value is num) return value.toInt();
    return int.tryParse('$value') ?? fallback;
  }

  List<String> _readProviders(SettingsDraft draft) {
    final value = _adultGroup(draft)['providers'];
    return value is List ? value.whereType<String>().toList() : const [];
  }

  Map<String, String> _readSites(SettingsDraft draft) {
    final value = _adultGroup(draft)['sites'];
    if (value is! Map) return const {};
    return {
      for (final entry in value.entries) '${entry.key}': '${entry.value}',
    };
  }

  void _put(SettingsDraft draft, String key, Object? value) {
    draft.set('scrape', 'adult', {..._adultGroup(draft), key: value});
  }

  void _applyControllers(SettingsDraft draft) {
    _providersController.text = _readProviders(draft).join(', ');
    _sitesController.text = jsonEncode(_readSites(draft));
    _timeoutController.text = '${_readInt(draft, 'timeout_seconds', 15)}';
    _concurrencyController.text = '${_readInt(draft, 'concurrency', 1)}';
  }

  void _adoptDraft(SettingsDraft draft, {required bool first}) {
    _draft = draft;
    _saveError = null;
    _conflict = false;
    _providersError = null;
    _sitesError = null;
    _providersValid = true;
    _sitesValid = true;
    if (first && !_controllersReady) {
      _applyControllers(draft);
      _controllersReady = true;
      return;
    }
    // The controllers already feed live text fields; sync them after the
    // build that adopted the new draft instead of mutating mid-build.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _applyControllers(draft);
      setState(() {});
    });
  }

  /// When the fields under the switch are hidden any half-typed input is
  /// discarded: it lives only in the text controllers, not in the draft, and
  /// must not keep blocking a save after its field is gone.
  void _resetHiddenInputs(SettingsDraft draft) {
    _applyControllers(draft);
    _providersError = null;
    _sitesError = null;
    _providersValid = true;
    _sitesValid = true;
  }

  /// Seeds the same defaults `config.Default()` uses when a stored config
  /// predates the adult section, so enabling writes a complete section.
  void _ensureDefaults(SettingsDraft draft) {
    final group = _adultGroup(draft);
    if (!group.containsKey('provider')) _put(draft, 'provider', '');
    if (!group.containsKey('language')) _put(draft, 'language', 'zh-CN');
    if (!group.containsKey('providers')) {
      _put(draft, 'providers', <String>[]);
    }
    if (!group.containsKey('sites')) _put(draft, 'sites', <String, String>{});
    if (!group.containsKey('timeout_seconds')) {
      _put(draft, 'timeout_seconds', 15);
    }
    if (!group.containsKey('concurrency')) _put(draft, 'concurrency', 1);
  }

  void _reload() {
    if (_saving) return;
    setState(() {
      _draft = null;
      _saveError = null;
      _conflict = false;
      _adultScrapeMessage = null;
      _adultScrapeFailed = false;
      _providersError = null;
      _sitesError = null;
      _providersValid = true;
      _sitesValid = true;
    });
    ref.read(configDocProvider.notifier).apply(null);
    ref.invalidate(configProvider);
  }

  Future<void> _toggleEnabled(SettingsDraft draft, bool next) async {
    if (_saving) return;
    final previous = _read<bool>(draft, 'enabled', false);
    if (next == previous) return;
    if (!next) {
      // Turning it off takes effect at once: write enabled=false and save.
      setState(() {
        _saveError = null;
        _conflict = false;
        _resetHiddenInputs(draft);
        _put(draft, 'enabled', false);
      });
      final ok = await _save(draft);
      if (!ok && mounted) {
        setState(() => _put(draft, 'enabled', previous));
      }
      return;
    }
    final i18n = ref.read(i18nProvider);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        backgroundColor: LumenPalette.of(context).overlay,
        title: Text(
          i18n.t('settings.adultConfirmTitle'),
          style: SettingsText.label(context),
        ),
        content: SizedBox(
          width: 400,
          child: Text(
            i18n.t('settings.adultConfirmBody'),
            style: SettingsText.secondary(context),
          ),
        ),
        actions: [
          TextButton(
            key: const Key('adult-confirm-cancel'),
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          TextButton(
            key: const Key('adult-confirm-ok'),
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('settings.adultConfirmOk')),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    setState(() {
      _saveError = null;
      _conflict = false;
      _ensureDefaults(draft);
      // Enabling must land a valid config: seed the basic TMDB provider when
      // none is chosen yet so the immediate save below passes validation.
      if (_read<String>(draft, 'provider', '').isEmpty) {
        _put(draft, 'provider', 'tmdb');
      }
      _put(draft, 'enabled', true);
    });
    final ok = await _save(draft);
    if (!ok && mounted) {
      setState(() => _put(draft, 'enabled', previous));
    }
  }

  void _onProvidersChanged(String raw, SettingsDraft draft) {
    final i18n = ref.read(i18nProvider);
    final text = raw.trim();
    if (text.isEmpty) {
      setState(() {
        _saveError = null;
        _conflict = false;
        _providersError = null;
        _providersValid = true;
        _put(draft, 'providers', <String>[]);
      });
      return;
    }
    if (text.startsWith('[')) {
      Object? decoded;
      try {
        decoded = jsonDecode(text);
      } on FormatException {
        setState(() {
          _saveError = null;
          _conflict = false;
          _providersError = i18n.t('settings.adultJsonInvalid');
          _providersValid = false;
        });
        return;
      }
      if (decoded is! List) {
        setState(() {
          _saveError = null;
          _conflict = false;
          _providersError = i18n.t('settings.adultJsonInvalid');
          _providersValid = false;
        });
        return;
      }
      final out = <String>[];
      for (final item in decoded) {
        if (item is! String || item.trim().isEmpty) {
          setState(() {
            _saveError = null;
            _conflict = false;
            _providersError = i18n.t('settings.adultProvidersInvalid');
            _providersValid = false;
          });
          return;
        }
        out.add(item.trim());
      }
      setState(() {
        _saveError = null;
        _conflict = false;
        _providersError = null;
        _providersValid = true;
        _put(draft, 'providers', out);
      });
      return;
    }
    final out = text
        .split(RegExp(r'[,\n]'))
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();
    setState(() {
      _saveError = null;
      _conflict = false;
      _providersError = null;
      _providersValid = true;
      _put(draft, 'providers', out);
    });
  }

  void _onSitesChanged(String raw, SettingsDraft draft) {
    final i18n = ref.read(i18nProvider);
    final text = raw.trim();
    if (text.isEmpty) {
      setState(() {
        _saveError = null;
        _conflict = false;
        _sitesError = null;
        _sitesValid = true;
        _put(draft, 'sites', <String, String>{});
      });
      return;
    }
    Object? decoded;
    try {
      decoded = jsonDecode(text);
    } on FormatException {
      setState(() {
        _saveError = null;
        _conflict = false;
        _sitesError = i18n.t('settings.adultJsonInvalid');
        _sitesValid = false;
      });
      return;
    }
    if (decoded is! Map) {
      setState(() {
        _saveError = null;
        _conflict = false;
        _sitesError = i18n.t('settings.adultJsonInvalid');
        _sitesValid = false;
      });
      return;
    }
    final out = <String, String>{};
    for (final entry in decoded.entries) {
      final key = '${entry.key}'.trim();
      final value = entry.value;
      if (key.isEmpty || value is! String) {
        setState(() {
          _saveError = null;
          _conflict = false;
          _sitesError = i18n.t('settings.adultJsonInvalid');
          _sitesValid = false;
        });
        return;
      }
      final url = value.trim();
      if (url.isNotEmpty && !_isHttpUrl(url)) {
        setState(() {
          _saveError = null;
          _conflict = false;
          _sitesError = i18n.t('settings.adultSitesInvalid');
          _sitesValid = false;
        });
        return;
      }
      out[key] = url;
    }
    setState(() {
      _saveError = null;
      _conflict = false;
      _sitesError = null;
      _sitesValid = true;
      _put(draft, 'sites', out);
    });
  }

  void _onTimeoutChanged(String raw, SettingsDraft draft) {
    final value = _parseRange(raw, 1, 60);
    setState(() {
      _saveError = null;
      _conflict = false;
      if (value != null) _put(draft, 'timeout_seconds', value);
    });
  }

  void _onConcurrencyChanged(String raw, SettingsDraft draft) {
    final value = _parseRange(raw, 1, 4);
    setState(() {
      _saveError = null;
      _conflict = false;
      if (value != null) _put(draft, 'concurrency', value);
    });
  }

  /// Whether the fields below the switch need to be on screen: either the
  /// feature is on, or the stored/typed config is invalid and can only be
  /// fixed in those fields (the backend validates them even while off).
  bool _showsFields(SettingsDraft draft) {
    if (_read<bool>(draft, 'enabled', false)) return true;
    final provider = _read<String>(draft, 'provider', '');
    final apiBase = _read<String>(draft, 'api_base', '').trim();
    if (provider.isNotEmpty && !_providers.contains(provider)) return true;
    if ((provider == 'metatube' || provider == 'custom') && apiBase.isEmpty) {
      return true;
    }
    if (apiBase.isNotEmpty && !_isHttpUrl(apiBase)) return true;
    if (!_providersValid || !_sitesValid) return true;
    if (!_timeoutValid || !_concurrencyValid) return true;
    final timeout = _readInt(draft, 'timeout_seconds', 15);
    if (timeout < 1 || timeout > 60) return true;
    final concurrency = _readInt(draft, 'concurrency', 1);
    if (concurrency < 1 || concurrency > 4) return true;
    for (final base in _readSites(draft).values) {
      if (base.isNotEmpty && !_isHttpUrl(base)) return true;
    }
    return false;
  }

  /// Mirrors `config.ScrapeAdultConfig.Validate`: the backend checks these
  /// rules even while `enabled` is false, so the form never sends a config it
  /// already knows would be rejected with 422.
  String? _validate(SettingsDraft draft, I18n i18n) {
    final enabled = _read<bool>(draft, 'enabled', false);
    final provider = _read<String>(draft, 'provider', '');
    if (provider.isNotEmpty && !_providers.contains(provider)) {
      return i18n.t('settings.adultProviderRequired');
    }
    if (enabled && provider.isEmpty) {
      return i18n.t('settings.adultProviderRequired');
    }
    final apiBase = _read<String>(draft, 'api_base', '').trim();
    if ((provider == 'metatube' || provider == 'custom') && apiBase.isEmpty) {
      return i18n.t('settings.adultApiBaseRequired');
    }
    if (apiBase.isNotEmpty && !_isHttpUrl(apiBase)) {
      return i18n.t('settings.adultApiBaseInvalid');
    }
    if (enabled && provider == 'custom') {
      var template = _read<String>(draft, 'template', '').trim();
      if (template.isEmpty) {
        template = (_readSites(draft)['template'] ?? '').trim();
      }
      if (template.isEmpty) {
        return i18n.t('settings.adultTemplateRequired');
      }
      final problem = _templateProblem(template);
      if (problem != null) return i18n.t(problem);
    }
    if (!_providersValid) {
      return _providersError ?? i18n.t('settings.adultProvidersInvalid');
    }
    if (!_sitesValid) {
      return _sitesError ?? i18n.t('settings.adultJsonInvalid');
    }
    final timeout = _readInt(draft, 'timeout_seconds', 15);
    if (timeout < 1 || timeout > 60) {
      return i18n.t('settings.adultTimeoutInvalid');
    }
    final concurrency = _readInt(draft, 'concurrency', 1);
    if (concurrency < 1 || concurrency > 4) {
      return i18n.t('settings.adultConcurrencyInvalid');
    }
    if (_showsFields(draft)) {
      if (!_timeoutValid) return i18n.t('settings.adultTimeoutInvalid');
      if (!_concurrencyValid) {
        return i18n.t('settings.adultConcurrencyInvalid');
      }
    }
    for (final base in _readSites(draft).values) {
      if (base.isNotEmpty && !_isHttpUrl(base)) {
        return i18n.t('settings.adultSitesInvalid');
      }
    }
    return null;
  }

  Future<void> _runAdultScrape() async {
    if (_adultScrapeBusy) return;
    final i18n = ref.read(i18nProvider);
    setState(() {
      _adultScrapeBusy = true;
      _adultScrapeMessage = null;
      _adultScrapeFailed = false;
    });
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>(
            'api/local/adult-scrape',
            body: const <String, dynamic>{},
          );
      final processed = (res['processed'] as num?)?.toInt() ?? 0;
      final failed = (res['failed'] as num?)?.toInt() ?? 0;
      if (!mounted) return;
      setState(() {
        _adultScrapeBusy = false;
        _adultScrapeMessage = i18n.t('settings.adultScrapeResult', {
          'processed': processed,
          'failed': failed,
        });
      });
    } on Object catch (error) {
      if (!mounted) return;
      final message = error is ApiException && error.code == 'adult_scraper_disabled'
          ? i18n.t('settings.adultScraperDisabled')
          : friendlyError(error);
      setState(() {
        _adultScrapeBusy = false;
        _adultScrapeFailed = true;
        _adultScrapeMessage = message;
      });
    }
  }

  Future<bool> _save(SettingsDraft draft) async {
    if (_saving) return false;
    final i18n = ref.read(i18nProvider);
    final invalid = _validate(draft, i18n);
    if (invalid != null) {
      setState(() {
        _saveError = invalid;
        _conflict = false;
      });
      return false;
    }
    setState(() {
      _saving = true;
      _saveError = null;
      _conflict = false;
    });
    var ok = false;
    try {
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/config',
            body: {...draft.changedSections(), 'revision': draft.revision},
          );
      draft.markSaved();
      ok = true;
      if (mounted) setState(() {});
      ref.read(configDocProvider.notifier).apply(null);
      ref.invalidate(configProvider);
      if (mounted) {
        ScaffoldMessenger.maybeOf(
          context,
        )?.showSnackBar(SnackBar(content: Text(i18n.t('common.saved'))));
      }
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          _conflict = e.statusCode == 409;
          _saveError = _conflict
              ? i18n.t('settings.configChanged')
              : e.message;
        });
      }
    } on Object catch (e) {
      if (mounted) setState(() => _saveError = '$e');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
    return ok;
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final configAsync = ref.watch(configProvider);
    final current = _draft;
    // While a refresh is in flight (or after a failed one) the last loaded
    // section stays on screen instead of flashing away.
    Widget fallback() =>
        current == null ? const SizedBox.shrink() : _section(i18n, current);
    return configAsync.when(
      loading: fallback,
      error: (error, _) => fallback(),
      data: (doc) {
        if (current == null ||
            (!current.dirty && current.revision != doc.revision)) {
          _adoptDraft(
            SettingsDraft(doc, const ['scrape']),
            first: current == null,
          );
        }
        return _section(i18n, _draft!);
      },
    );
  }

  Widget _section(I18n i18n, SettingsDraft draft) {
    final p = LumenPalette.of(context);
    final enabled = _read<bool>(draft, 'enabled', false);
    final provider = _read<String>(draft, 'provider', '');
    final apiBase = _read<String>(draft, 'api_base', '');
    final showFields = _showsFields(draft);
    final status = ref.watch(scrapeStatusProvider);
    final unscraped = status?.adultUnscraped ?? 0;
    final adultConfigValid = _validate(draft, i18n) == null;
    final providerHint =
        (enabled && provider.isEmpty) ||
                (provider.isNotEmpty && !_providers.contains(provider))
            ? i18n.t('settings.adultProviderRequired')
            : null;
    String? apiBaseHint;
    if (apiBase.trim().isEmpty) {
      if (provider == 'metatube' || provider == 'custom') {
        apiBaseHint = i18n.t('settings.adultApiBaseRequired');
      }
    } else if (!_isHttpUrl(apiBase.trim())) {
      apiBaseHint = i18n.t('settings.adultApiBaseInvalid');
    }
    return SettingsSection(
      title: i18n.t('settings.adultScrapeSection'),
      children: [
        if (unscraped > 0)
          Padding(
            padding: const EdgeInsets.only(bottom: LumenSpace.md),
            child: Text(
              i18n.t('settings.adultUnscrapedCount', {'n': unscraped}),
              key: const Key('adult-unscraped-count'),
              style: SettingsText.secondary(context).copyWith(color: p.warning),
            ),
          ),
        SettingsToggle(
          key: const Key('adult-scrape-enabled'),
          label: i18n.t('settings.adultScrape'),
          helper: i18n.t('settings.adultScrapeHint'),
          value: enabled,
          onChanged: (v) => _toggleEnabled(draft, v),
        ),
        if (showFields) ...[
          SettingsField(
            label: i18n.t('settings.adultProvider'),
            helper: providerHint,
            helperColor: providerHint != null ? p.warning : null,
            child: SettingsSelect<String>(
              key: const Key('adult-provider'),
              value: provider,
              options: [
                // Empty is the "not chosen" state: the backend allows it
                // while the feature is off and requires a provider once it
                // is enabled.
                ('', i18n.t('settings.adultProviderNone')),
                ('tmdb', 'TMDB'),
                ('metatube', 'Metatube'),
                ('custom', i18n.t('settings.adultProviderCustom')),
              ],
              onChanged: (v) => setState(() {
                _saveError = null;
                _conflict = false;
                _put(draft, 'provider', v);
              }),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.adultApiBase'),
            helper: apiBaseHint,
            helperColor: apiBaseHint != null ? p.warning : null,
            child: SettingsTextField(
              key: const Key('adult-api-base'),
              value: apiBase,
              hint: 'https://metadata.example',
              onChanged: (v) => setState(() {
                _saveError = null;
                _conflict = false;
                _put(draft, 'api_base', v.trim());
              }),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.adultApiKey'),
            helper: i18n.t('settings.adultApiKeyHint'),
            child: SettingsTextField(
              key: const Key('adult-api-key'),
              value: _read<String>(draft, 'api_key', ''),
              obscure: true,
              onChanged: (v) => setState(() {
                _saveError = null;
                _conflict = false;
                _put(draft, 'api_key', v);
              }),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.adultProviders'),
            helper: _providersError ?? i18n.t('settings.adultProvidersHint'),
            helperColor: _providersError != null ? p.danger : null,
            child: LumenTextField(
              key: const Key('adult-providers'),
              controller: _providersController,
              hint: 'FANZA, MGS',
              onChanged: (v) => _onProvidersChanged(v, draft),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.adultLanguage'),
            helper: i18n.t('settings.adultLanguageHint'),
            child: SettingsTextField(
              key: const Key('adult-language'),
              value: _read<String>(draft, 'language', 'zh-CN'),
              hint: 'zh-CN',
              onChanged: (v) => setState(() {
                _saveError = null;
                _conflict = false;
                _put(draft, 'language', v);
              }),
            ),
          ),
          SettingsField(
            label: i18n.t('settings.adultSites'),
            helper: _sitesError ?? i18n.t('settings.adultSitesHint'),
            helperColor: _sitesError != null ? p.danger : null,
            child: LumenTextField(
              key: const Key('adult-sites'),
              controller: _sitesController,
              hint: '{"site": "https://metadata.example"}',
              onChanged: (v) => _onSitesChanged(v, draft),
            ),
          ),
          if (provider == 'custom')
            SettingsField(
              label: i18n.t('settings.adultTemplate'),
              helper: i18n.t('settings.adultTemplateHint'),
              child: SettingsTextField(
                key: const Key('adult-template'),
                value: _read<String>(draft, 'template', ''),
                hint: '{...}',
                onChanged: (v) => setState(() {
                  _saveError = null;
                  _conflict = false;
                  _put(draft, 'template', v);
                }),
              ),
            ),
          SettingsField(
            label: i18n.t('settings.adultTimeout'),
            helper: i18n.t('settings.adultTimeoutHint'),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              mainAxisSize: MainAxisSize.min,
              children: [
                LumenTextField(
                  key: const Key('adult-timeout'),
                  controller: _timeoutController,
                  onChanged: (v) => _onTimeoutChanged(v, draft),
                ),
                if (!_timeoutValid)
                  Padding(
                    padding: const EdgeInsets.only(top: LumenSpace.xs),
                    child: Text(
                      i18n.t('settings.adultTimeoutInvalid'),
                      style: SettingsText.secondary(
                        context,
                      ).copyWith(color: p.danger),
                    ),
                  ),
              ],
            ),
          ),
          SettingsField(
            label: i18n.t('settings.adultConcurrency'),
            helper: i18n.t('settings.adultConcurrencyHint'),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              mainAxisSize: MainAxisSize.min,
              children: [
                LumenTextField(
                  key: const Key('adult-concurrency'),
                  controller: _concurrencyController,
                  onChanged: (v) => _onConcurrencyChanged(v, draft),
                ),
                if (!_concurrencyValid)
                  Padding(
                    padding: const EdgeInsets.only(top: LumenSpace.xs),
                    child: Text(
                      i18n.t('settings.adultConcurrencyInvalid'),
                      style: SettingsText.secondary(
                        context,
                      ).copyWith(color: p.danger),
                    ),
                  ),
              ],
            ),
          ),
        ],
        if (_saveError != null)
          SettingsBlock(
            children: [
              SettingsNotice(text: _saveError!, error: true),
              if (_conflict)
                Align(
                  alignment: Alignment.centerLeft,
                  child: LumenButton(
                    key: const Key('adult-scrape-reload'),
                    label: i18n.t('common.reload'),
                    variant: LumenButtonVariant.secondary,
                    size: LumenButtonSize.medium,
                    icon: Icons.refresh,
                    onPressed: _saving ? null : _reload,
                  ),
                ),
            ],
          ),
        if (_adultScrapeMessage != null)
          SettingsNotice(
            key: const Key('adult-scrape-result'),
            text: _adultScrapeMessage!,
            error: _adultScrapeFailed,
          ),
        // Always offered: turning adult scraping back off goes through an
        // immediate save, and editing a disabled-but-invalid config needs a
        // way to persist the fix.
        SettingsActions(
          children: [
            if (enabled && adultConfigValid)
              LumenButton(
                key: const Key('adult-scrape-run'),
                label: i18n.t('settings.adultRunScrape'),
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.medium,
                icon: Icons.playlist_play_rounded,
                loading: _adultScrapeBusy,
                onPressed: _adultScrapeBusy ? null : _runAdultScrape,
              ),
            LumenButton(
              key: const Key('adult-scrape-save'),
              label: i18n.t('common.save'),
              size: LumenButtonSize.medium,
              loading: _saving,
              onPressed: draft.dirty && !_saving ? () => _save(draft) : null,
            ),
          ],
        ),
      ],
    );
  }
}


/// Picks a directory inside a configured media source using its browse API.
class _SourceLibraryPathDialog extends ConsumerStatefulWidget {
  const _SourceLibraryPathDialog({
    required this.sourceId,
    required this.sourceName,
  });

  final int sourceId;
  final String sourceName;

  @override
  ConsumerState<_SourceLibraryPathDialog> createState() =>
      _SourceLibraryPathDialogState();
}

class _SourceLibraryPathDialogState
    extends ConsumerState<_SourceLibraryPathDialog> {
  String _path = '/';
  List<SourceEntry> _entries = const [];
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load('/');
  }

  Future<void> _load(String path) async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final json = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
            'api/local/sources/${widget.sourceId}/browse',
            query: {'path': path},
          );
      final raw = json['entries'];
      final entries = <SourceEntry>[
        if (raw is List)
          for (final item in raw)
            if (item is Map)
              SourceEntry.fromJson(Map<String, dynamic>.from(item)),
      ]..removeWhere((e) => !e.isDir)
       ..sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));
      if (!mounted) return;
      setState(() {
        _path = path;
        _entries = entries;
        _loading = false;
      });
    } on Object catch (error) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = '$error';
      });
    }
  }

  String get _parent {
    if (_path == '/' || _path.isEmpty) return '/';
    final trimmed = _path.replaceAll(RegExp(r'/+$'), '');
    final idx = trimmed.lastIndexOf('/');
    if (idx <= 0) return '/';
    return trimmed.substring(0, idx);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    return AlertDialog(
      title: Text('${i18n.t('settings.libraryPath')} · ${widget.sourceName}'),
      content: SizedBox(
        width: 520,
        height: 380,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                IconButton(
                  icon: const Icon(Icons.arrow_upward),
                  onPressed: _path == '/' ? null : () => _load(_parent),
                ),
                Expanded(
                  child: Text(
                    _path,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                if (_loading)
                  const SizedBox(
                    width: 16,
                    height: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
              ],
            ),
            const SizedBox(height: 8),
            Expanded(
              child: _error != null
                  ? Center(child: Text(_error!))
                  : _entries.isEmpty
                      ? Center(child: Text(i18n.t('settings.sourceBrowseEmpty')))
                      : ListView.builder(
                          itemCount: _entries.length,
                          itemBuilder: (context, index) {
                            final e = _entries[index];
                            return ListTile(
                              dense: true,
                              leading: const Icon(Icons.folder_outlined),
                              title: Text(e.name),
                              onTap: () => _load(
                                e.path.startsWith('/')
                                    ? e.path
                                    : '${_path.replaceAll(RegExp(r'/+$'), '')}/${e.path}',
                              ),
                            );
                          },
                        ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text(i18n.t('common.cancel')),
        ),
        LumenButton(
          label: i18n.t('settings.sourceBrowsePick'),
          size: LumenButtonSize.medium,
          onPressed: _loading ? null : () => Navigator.of(context).pop(_path),
        ),
      ],
    );
  }
}
