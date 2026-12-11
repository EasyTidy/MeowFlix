import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/models/scrape.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/message_view.dart';
import '../../core/window/window_dialogs.dart';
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

  String _tmdbKey = '';
  String _tmdbApi = '';
  String _tmdbImage = '';
  String _tmdbLanguage = '';
  bool _writeNfo = false;
  bool _downloadImages = false;

  final _libName = TextEditingController();
  final _libPath = TextEditingController();
  String _libKind = 'auto';

  void _init(ScrapeSettings settings) {
    if (_initialized) return;
    _initialized = true;
    _tmdbApi = settings.tmdbApi;
    _tmdbImage = settings.tmdbImage;
    _tmdbLanguage = settings.tmdbLanguage;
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
    setState(() => _saving = true);
    try {
      final settings = ScrapeSettings(
        keySet: base.keySet,
        tmdbApi: _tmdbApi.trim(),
        tmdbImage: _tmdbImage.trim(),
        tmdbLanguage: _tmdbLanguage.trim(),
        writeNfo: _writeNfo,
        downloadImages: _downloadImages,
      );
      await ref.read(apiClientProvider).put<void>(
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
      await ref.read(apiClientProvider).post<void>(
            path,
            body: body ?? const <String, dynamic>{},
          );
    } on Object catch (error) {
      _toast('$error');
    }
  }

  Future<void> _addLibrary() async {
    final path = _libPath.text.trim();
    if (path.isEmpty) return;
    try {
      await ref.read(apiClientProvider).post<void>(
            'api/libraries',
            body: {
              'name': _libName.text.trim(),
              'path': path,
              'kind': _libKind,
            },
          );
      setState(() {
        _libName.clear();
        _libPath.clear();
        _libKind = 'auto';
      });
      ref.invalidate(librariesProvider);
    } on Object catch (error) {
      _toast('$error');
    }
  }

  /// Native folder picker; also suggests the folder name when the name field
  /// is still empty.
  Future<void> _pickLibraryFolder() async {
    final path = await pickFolder();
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
      await ref.read(apiClientProvider).put<void>(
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
            variant: LumenButtonVariant.ghost,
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
      await ref.read(apiClientProvider).delete<void>('api/libraries/${library.id}');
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
    final unmatchedAsync = ref.watch(unmatchedProvider);
    final status = ref.watch(scrapeStatusProvider);
    ref.listen<int>(libraryRevisionProvider, (_, __) {
      ref.invalidate(unmatchedProvider);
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
        unmatchedAsync.when(
          loading: () => const SizedBox.shrink(),
          error: (error, _) => SettingsNotice(text: '$error', error: true),
          data: (items) => _unmatchedSection(i18n, items),
        ),
      ],
    );
  }

  Future<void> _openMatch(UnmatchedItem item) async {
    final hit = await showDialog<ScrapeHit>(
      context: context,
      builder: (_) => _MatchDialog(item: item),
    );
    if (hit == null) return;
    try {
      await ref.read(apiClientProvider).post<void>(
            'api/scrape/match',
            body: {'id': item.id, 'tmdb_id': hit.id},
          );
      ref.invalidate(unmatchedProvider);
      _toast(ref.read(i18nProvider).t('settings.matchQueued'));
    } on Object catch (error) {
      _toast('$error');
    }
  }

  String _stateLabel(I18n i18n, String state) =>
      state == 'failed' ? i18n.t('settings.stateFailed') : i18n.t('settings.stateUnmatched');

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

  Widget _unmatchedSection(I18n i18n, List<UnmatchedItem> items) {
    final p = LumenPalette.of(context);
    return SettingsSection(
      title: i18n.t('settings.unmatched'),
      children: [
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
              onPressed: () => ref.invalidate(unmatchedProvider),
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

  Widget _librariesSection(
    I18n i18n,
    List<LibraryFolder> libraries,
  ) {
    final p = LumenPalette.of(context);
    final status = ref.watch(scrapeStatusProvider);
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
                      : () => _post('api/scrape/scan', {'library_id': library.id}),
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
          label: i18n.t('settings.libraryPath'),
          child: Row(
            children: [
              Expanded(
                child: LumenTextField(
                  controller: _libPath,
                  hint: i18n.t('settings.libraryPath'),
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

/// TMDB search dialog for one unmatched item. Picking a result returns it to
/// the caller, which posts the manual match.
class _MatchDialog extends ConsumerStatefulWidget {
  const _MatchDialog({required this.item});

  final UnmatchedItem item;

  @override
  ConsumerState<_MatchDialog> createState() => _MatchDialogState();
}

class _MatchDialogState extends ConsumerState<_MatchDialog> {
  late final TextEditingController _controller =
      TextEditingController(text: widget.item.title);
  late String _query = widget.item.title.trim();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _search() {
    final query = _controller.text.trim();
    if (query != _query) setState(() => _query = query);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final results = ref.watch(scrapeSearchProvider(_query));

    return AlertDialog(
      title: Text(i18n.t('settings.match')),
      content: SizedBox(
        width: 560,
        height: 480,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: LumenTextField(
                    controller: _controller,
                    hint: i18n.t('settings.searchTMDB'),
                    onSubmitted: (_) => _search(),
                  ),
                ),
                const SizedBox(width: LumenSpace.sm),
                LumenButton(
                  label: i18n.t('settings.search'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  icon: Icons.search,
                  onPressed: _search,
                ),
              ],
            ),
            const SizedBox(height: LumenSpace.md),
            Expanded(
              child: results.when(
                loading: () => const Center(
                  child: SizedBox(
                    width: 22,
                    height: 22,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                ),
                error: (error, _) => Center(
                  child: Text(
                    '$error',
                    style: SettingsText.secondary(context)
                        .copyWith(color: p.danger),
                  ),
                ),
                data: (hits) {
                  if (hits.isEmpty) {
                    return Center(
                      child: Text(
                        i18n.t('settings.noResults'),
                        style: SettingsText.secondary(context),
                      ),
                    );
                  }
                  return ListView.separated(
                    itemCount: hits.length,
                    separatorBuilder: (_, __) =>
                        Divider(height: 1, color: p.hairline),
                    itemBuilder: (context, index) {
                      final hit = hits[index];
                      final subtitle = [
                        if (hit.year > 0) '${hit.year}',
                        if (hit.overview.isNotEmpty) hit.overview,
                      ].join(' · ');
                      return ListTile(
                        leading: ClipRRect(
                          borderRadius: BorderRadius.circular(4),
                          child: SizedBox(
                            width: 40,
                            height: 60,
                            child: MeowImage(
                              ref: hit.poster == null || hit.poster!.isEmpty
                                  ? null
                                  : ImageRef(path: hit.poster!),
                              width: 80,
                              icon: Icons.movie_outlined,
                            ),
                          ),
                        ),
                        title: Text(
                          hit.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: SettingsText.body(context),
                        ),
                        subtitle: subtitle.isEmpty
                            ? null
                            : Text(
                                subtitle,
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: SettingsText.secondary(context),
                              ),
                        onTap: () => Navigator.of(context).pop(hit),
                      );
                    },
                  );
                },
              ),
            ),
          ],
        ),
      ),
      actions: [
        LumenButton(
          label: i18n.t('common.cancel'),
          variant: LumenButtonVariant.ghost,
          size: LumenButtonSize.medium,
          onPressed: () => Navigator.of(context).pop(),
        ),
      ],
    );
  }
}
