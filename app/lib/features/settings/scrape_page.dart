import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/models/scrape.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/message_view.dart';
import 'settings_widgets.dart';

/// TMDB settings, library folders and scan progress. Scraper settings live in
/// SQLite (not the YAML config), so this tab has its own load/save path; the
/// progress comes from the `scrape` event instead of polling.
class ScrapeSettingsPage extends ConsumerStatefulWidget {
  const ScrapeSettingsPage({super.key});

  @override
  ConsumerState<ScrapeSettingsPage> createState() => _ScrapeState();
}

class _ScrapeState extends ConsumerState<ScrapeSettingsPage> {
  bool _initialized = false;
  bool _saving = false;

  String _tmdbKey = '';
  String _tmdbApi = '';
  String _tmdbImage = '';
  String _tmdbLanguage = '';
  bool _writeNfo = false;
  bool _downloadImages = false;

  String _libName = '';
  String _libPath = '';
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
    final path = _libPath.trim();
    if (path.isEmpty) return;
    try {
      await ref.read(apiClientProvider).post<void>(
            'api/libraries',
            body: {
              'name': _libName.trim(),
              'path': path,
              'kind': _libKind,
            },
          );
      setState(() {
        _libName = '';
        _libPath = '';
        _libKind = 'auto';
      });
      ref.invalidate(librariesProvider);
    } on Object catch (error) {
      _toast('$error');
    }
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
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('common.delete')),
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

    return ListView(
      padding: const EdgeInsets.only(bottom: 16),
      children: [
        settingsAsync.when(
          loading: () => const Padding(
            padding: EdgeInsets.all(24),
            child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
          ),
          error: (error, _) => MessageView(
            icon: Icons.cloud_off_outlined,
            text: i18n.t('common.loadFailed'),
            detail: '$error',
            action: TextButton(
              onPressed: () => ref.invalidate(scrapeSettingsProvider),
              child: Text(i18n.t('common.retry')),
            ),
          ),
          data: (settings) {
            _init(settings);
            return _tmdbCard(i18n, settings);
          },
        ),
        librariesAsync.when(
          loading: () => const SizedBox.shrink(),
          error: (error, _) => SettingsNotice(text: '$error', error: true),
          data: (libraries) => _librariesCard(i18n, libraries, status),
        ),
        _scanCard(i18n, status),
        unmatchedAsync.when(
          loading: () => const SizedBox.shrink(),
          error: (error, _) => SettingsNotice(text: '$error', error: true),
          data: (items) => _unmatchedCard(i18n, items),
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

  Widget _unmatchedCard(I18n i18n, List<UnmatchedItem> items) {
    final tokens = context.tokens;
    return SettingsSection(
      title: i18n.t('settings.unmatched'),
      children: [
        if (items.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: Text(
              i18n.t('settings.unmatchedEmpty'),
              style: TextStyle(color: tokens.muted, fontSize: 12),
            ),
          ),
        for (final item in items)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 3),
            child: Row(
              children: [
                ClipRRect(
                  borderRadius: BorderRadius.circular(4),
                  child: SizedBox(
                    width: 36,
                    height: 54,
                    child: MeowImage(
                      ref: item.poster == null || item.poster!.isEmpty
                          ? null
                          : ImageRef(path: item.poster!),
                      width: 72,
                      icon: Icons.movie_outlined,
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        item.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: tokens.text, fontSize: 13),
                      ),
                      Text(
                        [
                          if (item.year != null) '${item.year}',
                          _stateLabel(i18n, item.state),
                        ].join(' · '),
                        style: TextStyle(color: tokens.muted, fontSize: 11),
                      ),
                    ],
                  ),
                ),
                TextButton(
                  onPressed: () => _openMatch(item),
                  child: Text(i18n.t('settings.match')),
                ),
              ],
            ),
          ),
        Align(
          alignment: Alignment.centerRight,
          child: TextButton(
            onPressed: () => ref.invalidate(unmatchedProvider),
            child: Text(i18n.t('common.reload')),
          ),
        ),
      ],
    );
  }

  Widget _tmdbCard(I18n i18n, ScrapeSettings settings) {
    final tokens = context.tokens;
    return SettingsSection(
      title: i18n.t('settings.tmdb'),
      children: [
        Padding(
          padding: const EdgeInsets.only(bottom: 6),
          child: Text(
            settings.keySet
                ? '${i18n.t('settings.tmdbKey')}: ${i18n.t('settings.keySet')}'
                : '${i18n.t('settings.tmdbKey')}: ${i18n.t('settings.keyUnset')}',
            style: TextStyle(
              color: settings.keySet ? tokens.ok : tokens.warn,
              fontSize: 12,
            ),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.tmdbKey'),
          helper: i18n.t('settings.tmdbKeyHint'),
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
          child: SettingsTextField(
            value: _tmdbLanguage,
            hint: 'zh-CN',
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
        Align(
          alignment: Alignment.centerRight,
          child: FilledButton(
            onPressed: _saving ? null : () => _saveSettings(settings),
            child: _saving
                ? const SizedBox(
                    width: 16,
                    height: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : Text(i18n.t('common.save')),
          ),
        ),
      ],
    );
  }

  String _kindLabel(I18n i18n, String kind) => switch (kind) {
        'movies' => i18n.t('settings.kindMovies'),
        'tv' => i18n.t('settings.kindTv'),
        _ => i18n.t('settings.kindAuto'),
      };

  Widget _librariesCard(
    I18n i18n,
    List<LibraryFolder> libraries,
    ScrapeStatus? status,
  ) {
    final tokens = context.tokens;
    return SettingsSection(
      title: i18n.t('settings.libraryFolders'),
      children: [
        if (libraries.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: Text(
              i18n.t('settings.noLibraries'),
              style: TextStyle(color: tokens.muted, fontSize: 12),
            ),
          ),
        for (final library in libraries)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 2),
            child: Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        library.name.isEmpty ? library.root : library.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: tokens.text, fontSize: 13),
                      ),
                      Text(
                        '${library.root} · ${_kindLabel(i18n, library.kind)}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: tokens.muted, fontSize: 11),
                      ),
                    ],
                  ),
                ),
                Switch(
                  value: library.enabled,
                  onChanged: (v) => _setLibraryEnabled(library, v),
                ),
                IconButton(
                  tooltip: i18n.t('settings.scanLibrary'),
                  icon: const Icon(Icons.playlist_play, size: 20),
                  onPressed: status?.running == true
                      ? null
                      : () => _post('api/scrape/scan', {'library_id': library.id}),
                ),
                IconButton(
                  tooltip: i18n.t('common.delete'),
                  icon: const Icon(Icons.delete_outline, size: 18),
                  onPressed: () => _deleteLibrary(library),
                ),
              ],
            ),
          ),
        const Divider(height: 20),
        Padding(
          padding: const EdgeInsets.only(top: 2),
          child: Wrap(
            spacing: 8,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              SizedBox(
                width: 150,
                child: SettingsTextField(
                  value: _libName,
                  hint: i18n.t('settings.libraryName'),
                  onChanged: (v) => setState(() => _libName = v),
                ),
              ),
              SizedBox(
                width: 260,
                child: SettingsTextField(
                  value: _libPath,
                  hint: i18n.t('settings.libraryPath'),
                  onChanged: (v) => setState(() => _libPath = v),
                ),
              ),
              SizedBox(
                width: 130,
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
              FilledButton(
                onPressed: _addLibrary,
                child: Text(i18n.t('common.add')),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _scanCard(I18n i18n, ScrapeStatus? status) {
    final tokens = context.tokens;
    final running = status?.running == true;
    final busy = status?.active == true;
    return SettingsSection(
      title: i18n.t('settings.scan'),
      children: [
        Text(
          i18n.t('settings.scanHint'),
          style: TextStyle(color: tokens.muted, fontSize: 11),
        ),
        if (status != null) ...[
          const SizedBox(height: 8),
          Text(
            '${i18n.t('settings.counts')}: '
            '${i18n.t('settings.movies')} ${status.count('movie')} · '
            '${i18n.t('settings.series')} ${status.count('series')} · '
            '${i18n.t('settings.episodes')} ${status.count('episode')}',
            style: TextStyle(color: tokens.text, fontSize: 12),
          ),
          if (running) ...[
            const SizedBox(height: 10),
            Text(
              _phaseLabel(i18n, status.phase),
              style: TextStyle(color: tokens.text, fontSize: 12),
            ),
            const SizedBox(height: 6),
            ClipRRect(
              borderRadius: BorderRadius.circular(2),
              child: LinearProgressIndicator(
                value: status.progress,
                minHeight: 4,
                backgroundColor: tokens.chip,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              '${i18n.t('settings.progress')}: ${status.done}/${status.total} · '
              '${i18n.t('settings.matched')} ${status.matched} · '
              '${i18n.t('settings.failed')} ${status.failed}',
              style: TextStyle(color: tokens.muted, fontSize: 11),
            ),
            if (status.current.isNotEmpty)
              Text(
                '${i18n.t('settings.current')}: ${status.current}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: tokens.muted, fontSize: 11),
              ),
          ],
          if (status.identifyRunning)
            Text(
              '${i18n.t('settings.identifyRunning')}: ${status.identifyCurrent} '
              '(${status.identifyDone}/${status.identifyTotal})',
              style: TextStyle(color: tokens.muted, fontSize: 11),
            ),
          if (status.repairRunning)
            Text(
              '${i18n.t('settings.repairRunning')}: ${status.repairCurrent} '
              '(${status.repairDone}/${status.repairTotal})',
              style: TextStyle(color: tokens.muted, fontSize: 11),
            ),
          if (!status.tmdb)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(
                i18n.t('settings.tmdbNeeded'),
                style: TextStyle(color: tokens.warn, fontSize: 11),
              ),
            ),
          if (status.error.isNotEmpty)
            SettingsNotice(text: status.error, error: true),
        ],
        const SizedBox(height: 10),
        Wrap(
          spacing: 10,
          runSpacing: 8,
          children: [
            FilledButton.icon(
              onPressed: running ? null : () => _post('api/scrape/scan'),
              icon: const Icon(Icons.search, size: 18),
              label: Text(i18n.t('settings.scanAll')),
            ),
            if (running)
              OutlinedButton(
                onPressed: () => _post('api/scrape/cancel'),
                child: Text(i18n.t('settings.cancelScan')),
              ),
            OutlinedButton(
              onPressed: busy ? null : () => _post('api/scrape/repair'),
              child: Text(i18n.t('settings.repair')),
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
    final tokens = context.tokens;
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
                  child: TextField(
                    controller: _controller,
                    onSubmitted: (_) => _search(),
                    style: TextStyle(color: tokens.text, fontSize: 13),
                    decoration: InputDecoration(
                      hintText: i18n.t('settings.searchTMDB'),
                      hintStyle: TextStyle(color: tokens.muted, fontSize: 13),
                      isDense: true,
                      filled: true,
                      fillColor: tokens.chip,
                      contentPadding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 10,
                      ),
                      border: OutlineInputBorder(
                        borderRadius: BorderRadius.circular(8),
                        borderSide: BorderSide.none,
                      ),
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                IconButton(
                  tooltip: i18n.t('settings.search'),
                  icon: const Icon(Icons.search),
                  onPressed: _search,
                ),
              ],
            ),
            const SizedBox(height: 10),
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
                    style: TextStyle(color: tokens.err, fontSize: 12),
                  ),
                ),
                data: (hits) {
                  if (hits.isEmpty) {
                    return Center(
                      child: Text(
                        i18n.t('settings.noResults'),
                        style: TextStyle(color: tokens.muted, fontSize: 12),
                      ),
                    );
                  }
                  return ListView.separated(
                    itemCount: hits.length,
                    separatorBuilder: (_, __) =>
                        Divider(height: 1, color: tokens.border),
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
                          style: TextStyle(color: tokens.text, fontSize: 13),
                        ),
                        subtitle: subtitle.isEmpty
                            ? null
                            : Text(
                                subtitle,
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: tokens.muted,
                                  fontSize: 11,
                                ),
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
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text(i18n.t('common.cancel')),
        ),
      ],
    );
  }
}
