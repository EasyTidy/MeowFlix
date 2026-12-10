import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/ambient.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/message_view.dart';

/// One detail page for both sources. Seasons, episodes and cast come from the
/// same `/api/local/item/{id}` call the old page used; nothing here branches on
/// which backend answered.
class DetailPage extends ConsumerWidget {
  const DetailPage({super.key, required this.id});

  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    // A scan or a manual match changes the item under our feet.
    ref.listen<int>(libraryRevisionProvider, (_, __) {
      ref.invalidate(detailProvider(id));
    });
    final async = ref.watch(detailProvider(id));

    return async.when(
      loading: () => const Center(
        child: SizedBox(
          width: 24,
          height: 24,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      ),
      error: (error, _) => MessageView(
        icon: Icons.cloud_off_outlined,
        text: i18n.t('common.loadFailed'),
        detail: '$error',
        action: TextButton(
          onPressed: () => ref.invalidate(detailProvider(id)),
          child: Text(i18n.t('common.retry')),
        ),
      ),
      data: (detail) {
        if (detail == null) {
          return MessageView(
            icon: Icons.search_off_outlined,
            text: i18n.t('detail.notFound'),
          );
        }
        return _DetailView(detail: detail);
      },
    );
  }
}

class _DetailView extends ConsumerStatefulWidget {
  const _DetailView({required this.detail});

  final MediaDetail detail;

  @override
  ConsumerState<_DetailView> createState() => _DetailViewState();
}

class _DetailViewState extends ConsumerState<_DetailView> {
  int? _season;
  bool _busy = false;
  final ScrollController _scroll = ScrollController();
  StateController<bool>? _overlay;
  bool _flagBusy = false;
  late bool _watched;
  late bool _favorite;

  /// File version and audio track chosen on this page. The version is null
  /// until the user picks one; the server then probes the first file.
  String? _versionPath;
  int _audio = 0;

  @override
  void initState() {
    super.initState();
    _season = _pickSeason(widget.detail);
    _watched = widget.detail.item.played;
    _favorite = widget.detail.item.favorite;
    _overlay = ref.read(stageOverlayProvider.notifier);
    _scroll.addListener(_onScroll);
    WidgetsBinding.instance
        .addPostFrameCallback((_) => _setOverlay(_atTop));
  }

  bool get _atTop => !_scroll.hasClients || _scroll.offset < 4;

  void _onScroll() => _setOverlay(_atTop);

  void _setOverlay(bool over) {
    if (_overlay?.state != over) _overlay?.state = over;
  }

  @override
  void dispose() {
    _setOverlay(false);
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(_DetailView old) {
    super.didUpdateWidget(old);
    if (old.detail.item.id != widget.detail.item.id) {
      // A different item must not inherit the previous file/audio choice.
      _versionPath = null;
      _audio = 0;
    }
    // Keep the chosen season while it still exists; otherwise pick a fresh one.
    final seasons = widget.detail.seasons;
    if (_season == null || !seasons.contains(_season)) {
      setState(() => _season = _pickSeason(widget.detail));
    }
    // A library event refetches the item; adopt the server's flags. While a
    // toggle is in flight the optimistic value is kept.
    if (!_flagBusy) {
      final item = widget.detail.item;
      if (item.played != _watched || item.favorite != _favorite) {
        setState(() {
          _watched = item.played;
          _favorite = item.favorite;
        });
      }
    }
  }

  Future<void> _toggleWatched(MediaItem item) async {
    if (_flagBusy) return;
    final next = !_watched;
    setState(() {
      _watched = next;
      _flagBusy = true;
    });
    try {
      await ref.read(mediaSourceProvider).setWatched(item.id, next);
    } catch (error) {
      if (mounted) {
        setState(() => _watched = !next);
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$error')));
      }
    } finally {
      if (mounted) setState(() => _flagBusy = false);
    }
  }

  Future<void> _toggleFavorite(MediaItem item) async {
    if (_flagBusy) return;
    final next = !_favorite;
    setState(() {
      _favorite = next;
      _flagBusy = true;
    });
    try {
      await ref.read(mediaSourceProvider).setFavorite(item.id, next);
    } catch (error) {
      if (mounted) {
        setState(() => _favorite = !next);
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$error')));
      }
    } finally {
      if (mounted) setState(() => _flagBusy = false);
    }
  }

  /// The season holding the first unwatched episode, else the first season.
  static int? _pickSeason(MediaDetail detail) {
    final seasons = detail.seasons;
    if (seasons.isEmpty) return null;
    for (final season in seasons) {
      if (detail.episodesOf(season).any((e) => !e.played)) return season;
    }
    return seasons.first;
  }

  void _onMediaChoice(String? path, int audio) {
    setState(() {
      _versionPath = path;
      _audio = audio;
    });
  }

  Future<void> _play(
    MediaItem item, {
    required bool fromStart,
    bool useChoice = false,
  }) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await ref.read(mediaSourceProvider).play(
            item.id,
            fromStart: fromStart,
            path: useChoice ? _versionPath : null,
            audio: useChoice ? _audio : 0,
          );
    } catch (error) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$error')));
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final mica = ref.watch(micaEnabledProvider);
    final detail = widget.detail;
    final item = detail.item;
    final backdrop = item.backdrop;
    final ambient = backdrop == null
        ? null
        : ref.watch(ambientColorProvider(backdrop)).valueOrNull;
    final episodes =
        _season == null ? const <MediaItem>[] : detail.episodesOf(_season!);

    return Stack(
      children: [
        Positioned.fill(
          child: ColoredBox(
            color: mica ? tokens.bg.withValues(alpha: 0.62) : tokens.bg,
          ),
        ),
        if (backdrop != null)
          Positioned(
            top: 0,
            left: 0,
            right: 0,
            height: 420,
            child: _Hero(backdrop: backdrop, ambient: ambient),
          ),
        SingleChildScrollView(
          controller: _scroll,
          padding: const EdgeInsets.only(bottom: 40),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const SizedBox(height: 190),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 32),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _Poster(item: item),
                    const SizedBox(width: 24),
                    Expanded(
                      child: _Info(
                        item: item,
                        i18n: i18n,
                        busy: _busy,
                        watched: _watched,
                        favorite: _favorite,
                        flagBusy: _flagBusy,
                        onPlay: () => _play(
                          item,
                          fromStart: !item.resumable,
                          useChoice: true,
                        ),
                        onMediaChoice: _onMediaChoice,
                        onToggleWatched: () => _toggleWatched(item),
                        onToggleFavorite: () => _toggleFavorite(item),
                      ),
                    ),
                  ],
                ),
              ),
              if (episodes.isNotEmpty) ...[
                const SizedBox(height: 28),
                _SectionTitle(text: i18n.t('detail.seasons')),
                _SeasonBar(
                  seasons: detail.seasons,
                  selected: _season,
                  i18n: i18n,
                  onSelect: (season) => setState(() => _season = season),
                ),
                const SizedBox(height: 8),
                for (var i = 0; i < episodes.length; i++)
                  _EpisodeTile(
                    episode: episodes[i],
                    fallback: backdrop,
                    isLast: i == episodes.length - 1,
                    onTap: () =>
                        _play(episodes[i], fromStart: !episodes[i].resumable),
                  ),
              ],
              if (item.people.isNotEmpty) ...[
                const SizedBox(height: 28),
                _SectionTitle(text: i18n.t('detail.cast')),
                _CastRow(people: item.people),
              ],
              if (item.paths.isNotEmpty) ...[
                const SizedBox(height: 28),
                _SectionTitle(text: i18n.t('detail.files')),
                for (final path in item.paths)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(32, 4, 32, 0),
                    child: Row(
                      children: [
                        Icon(Icons.insert_drive_file_outlined,
                            size: 15, color: tokens.muted),
                        const SizedBox(width: 8),
                        Expanded(
                          child: SelectableText(
                            path,
                            maxLines: 2,
                            style: TextStyle(
                              color: tokens.muted,
                              fontSize: 12,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ],
          ),
        ),
      ],
    );
  }
}

/// Backdrop with the page colour fading in from the bottom and, when the
/// artwork allows it, a sampled tint behind the title area.
class _Hero extends StatelessWidget {
  const _Hero({required this.backdrop, this.ambient});

  final ImageRef backdrop;
  final Color? ambient;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final tint = ambient;
    return Stack(
      fit: StackFit.expand,
      children: [
        MeowImage(ref: backdrop, icon: Icons.image_outlined),
        if (tint != null)
          DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: [
                  tint.withValues(alpha: 0.30),
                  tint.withValues(alpha: 0.10),
                ],
              ),
            ),
          ),
        DecoratedBox(
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [
                tokens.bg.withValues(alpha: 0.15),
                tokens.bg.withValues(alpha: 0.65),
                tokens.bg,
              ],
              stops: const [0, 0.55, 1],
            ),
          ),
        ),
      ],
    );
  }
}

class _Poster extends StatelessWidget {
  const _Poster({required this.item});

  final MediaItem item;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Container(
      width: 150,
      height: 225,
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(MeowTokens.radiusMd),
        boxShadow: [
          BoxShadow(
            color: tokens.stageScrim.withValues(alpha: 0.35),
            blurRadius: 24,
            offset: const Offset(0, 10),
          ),
        ],
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(MeowTokens.radiusMd),
        child: MeowImage(
          ref: item.poster ?? item.backdrop,
          width: 150,
          icon: Icons.movie_outlined,
        ),
      ),
    );
  }
}

class _Info extends StatelessWidget {
  const _Info({
    required this.item,
    required this.i18n,
    required this.busy,
    required this.watched,
    required this.favorite,
    required this.flagBusy,
    required this.onPlay,
    required this.onMediaChoice,
    required this.onToggleWatched,
    required this.onToggleFavorite,
  });

  final MediaItem item;
  final I18n i18n;
  final bool busy;
  final bool watched;
  final bool favorite;
  final bool flagBusy;
  final VoidCallback onPlay;
  final void Function(String? path, int audio) onMediaChoice;
  final VoidCallback onToggleWatched;
  final VoidCallback onToggleFavorite;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final figures = <String>[
      if (item.year != null) '${item.year}',
      if (item.runtimeMinutes != null)
        i18n.t('detail.minutes', {'n': item.runtimeMinutes}),
    ];
    final status = item.status?.isNotEmpty == true ? item.status! : null;
    final figureStyle = TextStyle(
      color: tokens.overview,
      fontSize: MeowTokens.textSm,
      fontFeatures: const [FontFeature.tabularFigures()],
    );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          item.title,
          maxLines: 3,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(
            color: tokens.text,
            fontSize: MeowTokens.textXl,
            fontWeight: FontWeight.w600,
            height: 1.1,
            letterSpacing: -0.3,
          ),
        ),
        const SizedBox(height: MeowTokens.spaceSm),
        Wrap(
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: MeowTokens.spaceSm,
          runSpacing: MeowTokens.space2xs,
          children: [
            if (item.rating != null)
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.star_rounded, size: 16, color: tokens.star),
                  const SizedBox(width: 3),
                  Text(
                    item.rating!.toStringAsFixed(1),
                    style: TextStyle(
                      color: tokens.star,
                      fontSize: MeowTokens.textSm,
                      fontWeight: FontWeight.w600,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ],
              ),
            for (final figure in figures) Text(figure, style: figureStyle),
            if (status != null)
              Text(
                status,
                style: TextStyle(color: tokens.muted, fontSize: MeowTokens.textSm),
              ),
          ],
        ),
        if (item.genres.isNotEmpty) ...[
          const SizedBox(height: MeowTokens.spaceSm),
          Wrap(
            spacing: MeowTokens.spaceXs,
            runSpacing: MeowTokens.spaceXs,
            children: [for (final genre in item.genres) _GenreChip(text: genre)],
          ),
        ],
        const SizedBox(height: MeowTokens.spaceLg),
        Wrap(
          spacing: MeowTokens.spaceSm,
          runSpacing: MeowTokens.spaceXs,
          children: [
            FilledButton.icon(
              onPressed: busy ? null : onPlay,
              icon: const Icon(Icons.play_arrow_rounded, size: 20),
              label: Text(
                item.resumable
                    ? i18n.t('common.resume')
                    : i18n.t('common.play'),
              ),
            ),
            OutlinedButton.icon(
              onPressed: flagBusy ? null : onToggleWatched,
              icon: Icon(
                watched ? Icons.check_circle : Icons.check_circle_outline,
                size: 18,
              ),
              label: Text(
                i18n.t(
                  watched ? 'detail.markUnwatched' : 'detail.markWatched',
                ),
              ),
            ),
            OutlinedButton.icon(
              onPressed: flagBusy ? null : onToggleFavorite,
              icon: Icon(
                favorite ? Icons.favorite : Icons.favorite_border,
                size: 18,
                color: favorite ? tokens.accentText : null,
              ),
              label: Text(
                i18n.t(favorite ? 'detail.unfavorite' : 'detail.favorite'),
              ),
            ),
          ],
        ),
        _MediaOptions(itemId: item.id, onChanged: onMediaChoice),
        if (item.overview != null && item.overview!.isNotEmpty) ...[
          const SizedBox(height: 20),
          Text(
            item.overview!,
            style: TextStyle(
              color: tokens.overview,
              fontSize: 13,
              height: 1.6,
            ),
          ),
        ],
      ],
    );
  }
}

/// Version, audio-track and chapter controls for the hero play button. The
/// daemon probes the selected file with ffprobe; when it is unavailable the
/// whole block stays hidden and playback uses the player defaults.
class _MediaOptions extends ConsumerStatefulWidget {
  const _MediaOptions({required this.itemId, required this.onChanged});

  final String itemId;

  /// Reports the chosen file version (null = first) and 1-based audio id
  /// (0 = player default) to the page that starts playback.
  final void Function(String? path, int audio) onChanged;

  @override
  ConsumerState<_MediaOptions> createState() => _MediaOptionsState();
}

class _MediaOptionsState extends ConsumerState<_MediaOptions> {
  String? _path;
  int _audio = 0;

  /// The last successfully probed document. While a new version is being
  /// probed the provider has no value yet; keeping the old one avoids the
  /// option block flashing away and back.
  MediaInfo? _lastInfo;

  @override
  void didUpdateWidget(covariant _MediaOptions oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.itemId != widget.itemId) {
      _path = null;
      _audio = 0;
      _lastInfo = null;
    }
  }

  void _pickVersion(String path) {
    setState(() {
      _path = path;
      _audio = 0;
    });
    widget.onChanged(path, 0);
  }

  void _pickAudio(int id) {
    setState(() => _audio = id);
    widget.onChanged(_path, id);
  }

  @override
  Widget build(BuildContext context) {
    final async = ref.watch(mediaInfoProvider((widget.itemId, _path)));
    if (async.hasValue) _lastInfo = async.value;
    final info = async.valueOrNull ?? _lastInfo;
    if (info == null) return const SizedBox.shrink();

    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    final selectedFile = _path ?? info.file;
    final selectedAudio = _audio > 0
        ? _audio
        : info.audio.isEmpty
            ? 0
            : (info.audio.firstWhere((a) => a.defaultTrack,
                    orElse: () => info.audio.first))
                .id;
    final showVersions = info.versions.length > 1;
    final showAudio = info.audio.length > 1;
    if (!showVersions && !showAudio && info.chapters.isEmpty) {
      return const SizedBox.shrink();
    }

    return Padding(
      padding: const EdgeInsets.only(top: 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (showVersions)
            _optionRow(
              context,
              i18n.t('detail.versions'),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  for (final v in info.versions)
                    ChoiceChip(
                      label: Text(v.name),
                      labelStyle: TextStyle(
                        color: v.path == selectedFile
                            ? tokens.text
                            : tokens.muted,
                        fontSize: MeowTokens.textXs,
                      ),
                      selected: v.path == selectedFile,
                      side: BorderSide.none,
                      onSelected: (_) => _pickVersion(v.path),
                    ),
                ],
              ),
            ),
          if (showAudio)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: _optionRow(
                context,
                i18n.t('detail.audio'),
                DropdownButton<int>(
                  value: selectedAudio,
                  isDense: true,
                  dropdownColor: context.tokens.card,
                  style: TextStyle(
                    color: context.tokens.text,
                    fontSize: 13,
                  ),
                  items: [
                    for (final a in info.audio)
                      DropdownMenuItem(
                        value: a.id,
                        child: Text(_audioLabel(a, i18n)),
                      ),
                  ],
                  onChanged: (v) {
                    if (v != null) _pickAudio(v);
                  },
                ),
              ),
            ),
          if (info.chapters.isNotEmpty) ...[
            const SizedBox(height: 16),
            Text(
              i18n.t('detail.chapters'),
              style: TextStyle(
                color: context.tokens.text,
                fontSize: 15,
                fontWeight: FontWeight.w600,
              ),
            ),
            const SizedBox(height: 8),
            SizedBox(
              height: 84,
              child: ListView.separated(
                scrollDirection: Axis.horizontal,
                itemCount: info.chapters.length,
                separatorBuilder: (_, __) => const SizedBox(width: 10),
                itemBuilder: (context, i) {
                  final chapter = info.chapters[i];
                  final title = chapter.title?.isNotEmpty == true
                      ? chapter.title!
                      : i18n.t('detail.chapter', {'n': i + 1});
                  return Container(
                    width: 150,
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: context.tokens.card,
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: context.tokens.text,
                            fontSize: 12,
                          ),
                        ),
                        const SizedBox(height: 4),
                        Text(
                          _chapterClock(chapter.start),
                          style: TextStyle(
                            color: context.tokens.muted,
                            fontSize: 11,
                          ),
                        ),
                      ],
                    ),
                  );
                },
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _optionRow(BuildContext context, String label, Widget child) {
    return Row(
      children: [
        SizedBox(
          width: 56,
          child: Text(
            label,
            style: TextStyle(color: context.tokens.muted, fontSize: 12),
          ),
        ),
        Expanded(child: child),
      ],
    );
  }

  static const _audioLanguages = <String, String>{
    'eng': 'English',
    'chi': '中文',
    'zho': '中文',
    'cmn': '中文',
    'jpn': '日本語',
    'kor': '한국어',
    'fre': 'Français',
    'fra': 'Français',
    'ger': 'Deutsch',
    'deu': 'Deutsch',
    'spa': 'Español',
    'rus': 'Русский',
    'ita': 'Italiano',
    'por': 'Português',
    'hin': 'हिन्दी',
    'tha': 'ไทย',
    'ara': 'العربية',
  };

  static String _audioLabel(AudioTrack a, I18n i18n) {
    final bits = <String>[];
    final title = a.title?.isNotEmpty == true ? a.title : null;
    final language = a.language?.isNotEmpty == true ? a.language : null;
    final name = title ??
        (language == null
            ? ''
            : (_audioLanguages[language] ?? language.toUpperCase()));
    if (name.isNotEmpty) bits.add(name);
    final codec = a.codec?.isNotEmpty == true ? a.codec!.toUpperCase() : '';
    if (codec.isNotEmpty) bits.add(codec);
    final layout = switch (a.channels) {
      1 => '1.0',
      2 => '2.0',
      6 => '5.1',
      8 => '7.1',
      _ => a.layout == 'stereo'
          ? '2.0'
          : (a.layout == 'mono' ? '1.0' : ''),
    };
    if (layout.isNotEmpty) bits.add(layout);
    var label = bits.join(' ');
    if (a.defaultTrack) {
      label = label.isEmpty
          ? i18n.t('detail.default')
          : '$label ${i18n.t('detail.default')}';
    }
    return label.isEmpty ? i18n.t('detail.audioTrack', {'n': a.id}) : label;
  }

  static String _chapterClock(double seconds) {
    final total = seconds.isFinite && seconds > 0 ? seconds.floor() : 0;
    final h = total ~/ 3600;
    final m = (total % 3600) ~/ 60;
    final s = total % 60;
    String p(int n) => n.toString().padLeft(2, '0');
    return '${p(h)}:${p(m)}:${p(s)}';
  }
}

class _GenreChip extends StatelessWidget {
  const _GenreChip({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Container(
      height: 28,
      padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceSm),
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: tokens.chip,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        text,
        style: TextStyle(color: tokens.muted, fontSize: MeowTokens.textXs),
      ),
    );
  }
}

class _SectionTitle extends StatelessWidget {
  const _SectionTitle({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(32, 0, 32, 10),
      child: Text(
        text,
        style: TextStyle(
          color: context.tokens.text,
          fontSize: 16,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

class _SeasonBar extends StatelessWidget {
  const _SeasonBar({
    required this.seasons,
    required this.selected,
    required this.onSelect,
    required this.i18n,
  });

  final List<int> seasons;
  final int? selected;
  final ValueChanged<int> onSelect;
  final I18n i18n;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return SizedBox(
      height: 28,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceXl),
        itemCount: seasons.length,
        separatorBuilder: (_, __) => const SizedBox(width: 8),
        itemBuilder: (context, index) {
          final season = seasons[index];
          final active = season == selected;
          return InkWell(
            borderRadius: BorderRadius.circular(999),
            onTap: () => onSelect(season),
            child: Container(
              alignment: Alignment.center,
              padding: const EdgeInsets.symmetric(
                horizontal: MeowTokens.spaceSm,
              ),
              decoration: BoxDecoration(
                color: active ? tokens.card : tokens.chip,
                borderRadius: BorderRadius.circular(999),
              ),
              child: Text(
                season == 0
                    ? i18n.t('detail.specials')
                    : i18n.t('detail.season', {'n': season}),
                style: TextStyle(
                  color: active ? tokens.text : tokens.muted,
                  fontSize: MeowTokens.textXs,
                  fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _EpisodeTile extends StatelessWidget {
  const _EpisodeTile({
    required this.episode,
    required this.fallback,
    required this.isLast,
    required this.onTap,
  });

  final MediaItem episode;
  final ImageRef? fallback;
  final bool isLast;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final label = episode.season != null && episode.episode != null
        ? 'S${episode.season}E${episode.episode}'
        : '';

    return InkWell(
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.fromLTRB(
          MeowTokens.spaceXl,
          MeowTokens.spaceSm,
          MeowTokens.spaceXl,
          MeowTokens.spaceSm,
        ),
        decoration: BoxDecoration(
          border: Border(
            top: BorderSide(color: tokens.border),
            bottom:
                isLast ? BorderSide(color: tokens.border) : BorderSide.none,
          ),
        ),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            ClipRRect(
              borderRadius: BorderRadius.circular(MeowTokens.radiusMd),
              child: SizedBox(
                width: 160,
                height: 90,
                child: MeowImage(
                  ref: episode.still ?? episode.backdrop ?? fallback,
                  width: 160,
                ),
              ),
            ),
            const SizedBox(width: MeowTokens.spaceMd),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      if (label.isNotEmpty)
                        SizedBox(
                          width: 44,
                          child: Text(
                            label,
                            style: TextStyle(
                              color: tokens.text,
                              fontSize: MeowTokens.textBase,
                              fontFeatures: const [
                                FontFeature.tabularFigures(),
                              ],
                            ),
                          ),
                        ),
                      Expanded(
                        child: Text(
                          episode.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.text,
                            fontSize: MeowTokens.textBase,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      if (episode.played)
                        Icon(Icons.check_circle, size: 15, color: tokens.ok),
                    ],
                  ),
                  if (episode.overview != null &&
                      episode.overview!.isNotEmpty) ...[
                    const SizedBox(height: MeowTokens.space2xs),
                    Text(
                      episode.overview!,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.muted,
                        fontSize: MeowTokens.textSm,
                        height: 1.6,
                      ),
                    ),
                  ],
                  if (episode.progress > 0) ...[
                    const SizedBox(height: MeowTokens.spaceXs),
                    ClipRRect(
                      borderRadius:
                          BorderRadius.circular(MeowTokens.radiusSm),
                      child: LinearProgressIndicator(
                        value: episode.progress,
                        minHeight: 3,
                        backgroundColor: tokens.chip,
                        valueColor: const AlwaysStoppedAnimation(
                          MeowTokens.accent,
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
            const SizedBox(width: MeowTokens.spaceSm),
            Icon(
              Icons.play_circle_outline,
              size: 22,
              color: tokens.muted,
            ),
          ],
        ),
      ),
    );
  }
}


class _CastRow extends StatelessWidget {
  const _CastRow({required this.people});

  final List<MediaPerson> people;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return SizedBox(
      height: 132,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: 32),
        itemCount: people.length,
        separatorBuilder: (_, __) => const SizedBox(width: 16),
        itemBuilder: (context, index) {
          final person = people[index];
          return SizedBox(
            width: 84,
            child: Column(
              children: [
                ClipOval(
                  child: SizedBox(
                    width: 64,
                    height: 64,
                    child: MeowImage(
                      ref: person.profile,
                      width: 64,
                      icon: Icons.person_outline,
                    ),
                  ),
                ),
                const SizedBox(height: 6),
                Text(
                  person.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  textAlign: TextAlign.center,
                  style: TextStyle(color: tokens.text, fontSize: 12),
                ),
                if (person.role != null && person.role!.isNotEmpty)
                  Text(
                    person.role!,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    textAlign: TextAlign.center,
                    style: TextStyle(color: tokens.muted, fontSize: 11),
                  ),
              ],
            ),
          );
        },
      ),
    );
  }
}

