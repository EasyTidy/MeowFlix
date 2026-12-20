import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/models/media_source.dart';
import '../../core/models/scrape.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/message_view.dart';
import '../../core/window/window_dialogs.dart';
import 'scrape_match_dialog.dart';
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
    final tmdbId = await showScrapeMatchDialog(context, title: item.title);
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
    // 已有 Key 时把状态并进那行说明，不再单独占一行。
    final keyHint = settings.keySet
        ? '${i18n.t('settings.keySet')} · ${i18n.t('settings.tmdbKeyHint')}'
        : i18n.t('settings.keyUnset');
    return SettingsSection(
      title: i18n.t('settings.tmdb'),
      children: [
        SettingsField(
          label: i18n.t('settings.tmdbKey'),
          helper: keyHint,
          helperColor: settings.keySet ? p.success : p.warning,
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
