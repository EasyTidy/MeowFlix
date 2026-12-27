import 'dart:async';

import 'package:flutter/gestures.dart'
    show GestureBinding, PointerScrollEvent, PointerSignalEvent;
import 'package:flutter/services.dart' show HardwareKeyboard;
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/media_actions.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/ambient.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/message_view.dart';
import '../../core/widgets/stage_backdrop.dart';
import 'skip_markers_dialog.dart';

/// Leaves a private detail page for the safe home page once the private
/// library locks. Deferred to a post-frame callback so the navigation is not
/// started from inside build, and skipped while another route (for example the
/// fallback in-window player) covers this page: locking hides browsing only
/// and must not pop the route above it.
void _leaveLockedPrivate(BuildContext context) {
  WidgetsBinding.instance.addPostFrameCallback((_) {
    if (!context.mounted) return;
    if (ModalRoute.of(context)?.isCurrent != true) return;
    context.go('/home');
  });
}

/// One detail page for both sources. Seasons, episodes and cast come from the
/// same `/api/local/item/{id}` call the old page used; nothing here branches on
/// which backend answered.
class DetailPage extends ConsumerWidget {
  const DetailPage({super.key, required this.id});

  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    final privateLocked = ref.watch(privateStatusProvider)?.locked ?? false;
    // A scan or a manual match changes the item under our feet.
    ref.listen<int>(libraryRevisionProvider, (_, _) {
      ref.invalidate(detailProvider(id));
    });
    // The private library auto-locks (idle, desktop lock, settings): leave a
    // detail page whose item may be private even if it is still loading or its
    // fetch just failed with 404, so no private title stays on screen. A public
    // detail page stays where it is.
    ref.listen(privateStatusProvider, (previous, next) {
      if (!((next?.locked ?? false) && previous != null && !previous.locked)) {
        return;
      }
      final async = ref.read(detailProvider(id));
      final detail = async.hasValue ? async.value : null;
      final loading = !async.hasValue && async.isLoading;
      final error = async.hasError ? async.error : null;
      final lockedNotFound =
          !async.hasValue && error is ApiException && error.statusCode == 404;
      if ((detail != null && detail.item.isPrivate) ||
          loading ||
          lockedNotFound) {
        _leaveLockedPrivate(context);
      }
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
      error: (error, _) {
        // Deep link into a private item while locked: the daemon answers 404.
        if (privateLocked && error is ApiException && error.statusCode == 404) {
          _leaveLockedPrivate(context);
          return const SizedBox.shrink();
        }
        return MessageView(
          icon: Icons.cloud_off_outlined,
          text: i18n.t('common.loadFailed'),
          detail: '$error',
          action: TextButton(
            onPressed: () => ref.invalidate(detailProvider(id)),
            child: Text(i18n.t('common.retry')),
          ),
        );
      },
      data: (detail) {
        if (detail == null) {
          if (privateLocked) {
            _leaveLockedPrivate(context);
            return const SizedBox.shrink();
          }
          return MessageView(
            icon: Icons.search_off_outlined,
            text: i18n.t('detail.notFound'),
          );
        }
        if (detail.item.isPrivate && privateLocked) {
          _leaveLockedPrivate(context);
          return const SizedBox.shrink();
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
  final Object _overlayOwner = Object();
  StageOverlayNotifier? _overlay;
  bool _flagBusy = false;
  late bool _watched;
  late bool _favorite;
  late bool _adult;
  late bool _private;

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
    _adult = widget.detail.item.isAdult;
    _private = widget.detail.item.isPrivate;
    _overlay = ref.read(stageOverlayProvider.notifier);
    _scroll.addListener(_onScroll);
    WidgetsBinding.instance.addPostFrameCallback((_) => _claimOverlay(_atTop));
  }

  bool get _atTop => !_scroll.hasClients || _scroll.offset < 4;

  void _onScroll() => _updateOverlay(_atTop);

  void _claimOverlay(bool over) => _overlay?.claim(_overlayOwner, over);

  void _updateOverlay(bool over) => _overlay?.update(_overlayOwner, over);

  @override
  void dispose() {
    // Unmount runs inside the build phase, where Riverpod forbids writing a
    // provider. Defer the reset to a microtask, after the tree settles.
    final overlay = _overlay;
    final owner = _overlayOwner;
    scheduleMicrotask(() {
      // The container may already be gone (tests, hot restart); release() is a
      // no-op for a missing owner or unmounted notifier.
      overlay?.release(owner);
    });
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    super.dispose();
  }

  /// Hands the artwork's dominant colour to the shell for the top bar and the
  /// stage fades. Deferred: build must not write providers.
  void _publishTint(Color? tint) {
    if (ref.read(stageTintProvider) == tint) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) ref.read(stageTintProvider.notifier).set(tint);
    });
  }

  @override
  void didUpdateWidget(_DetailView old) {
    super.didUpdateWidget(old);
    if (old.detail.item.id != widget.detail.item.id) {
      // A different item must not inherit the previous file/audio choice.
      _versionPath = null;
      _audio = 0;
      _adult = widget.detail.item.isAdult;
      _private = widget.detail.item.isPrivate;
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
      // Adopt the server's adult flag only when the refreshed item actually
      // changed; a stale refetch must not undo the optimistic toggle.
      final serverAdult = item.isAdult;
      if (serverAdult != old.detail.item.isAdult && serverAdult != _adult) {
        setState(() => _adult = serverAdult);
      }
      // Same for the private flag: a server refresh wins over a stale local
      // value, but never over an in-flight optimistic toggle.
      final serverPrivate = item.isPrivate;
      if (serverPrivate != old.detail.item.isPrivate &&
          serverPrivate != _private) {
        setState(() => _private = serverPrivate);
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

  Future<void> _toggleAdult(MediaItem item) async {
    if (_flagBusy) return;
    final id = int.tryParse(item.id);
    if (id == null) return;
    final i18n = ref.read(i18nProvider);
    final next = !_adult;
    setState(() {
      _adult = next;
      _flagBusy = true;
    });
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/local/item/flags',
            body: {
              'ids': [id],
              'adult': next,
            },
          );
      if (!mounted) return;
      ref.invalidate(detailProvider(item.id));
      ref.invalidate(homeFeedProvider);
      final revision = ref.read(libraryRevisionProvider);
      ref.read(libraryRevisionProvider.notifier).set(revision + 1);
    } catch (error) {
      if (mounted) {
        setState(() => _adult = !next);
        final message = error is ApiException && error.code == 'private_locked'
            ? i18n.t('detail.adultPrivateLocked')
            : i18n.t('detail.adultToggleFailed', {'msg': friendlyError(error)});
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(message)));
      }
    } finally {
      if (mounted) setState(() => _flagBusy = false);
    }
  }

  Future<void> _togglePrivate(MediaItem item) async {
    if (_flagBusy) return;
    final id = int.tryParse(item.id);
    if (id == null) return;
    final i18n = ref.read(i18nProvider);
    final next = !_private;
    setState(() {
      _private = next;
      _flagBusy = true;
    });
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/local/item/flags',
            body: {
              'ids': [id],
              'private': next,
            },
          );
      if (!mounted) return;
      ref.invalidate(detailProvider(item.id));
      ref.invalidate(homeFeedProvider);
      final revision = ref.read(libraryRevisionProvider);
      ref.read(libraryRevisionProvider.notifier).set(revision + 1);
    } catch (error) {
      if (mounted) {
        setState(() => _private = !next);
        final message = error is ApiException && error.code == 'private_locked'
            ? i18n.t('detail.privateLocked')
            : i18n.t('detail.privateToggleFailed', {
                'msg': friendlyError(error),
              });
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(message)));
      }
    } finally {
      if (mounted) setState(() => _flagBusy = false);
    }
  }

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
      await ref
          .read(mediaSourceProvider)
          .play(
            item.id,
            fromStart: fromStart,
            path: useChoice ? _versionPath : null,
            audio: useChoice ? _audio : 0,
          );
    } catch (error) {
      if (mounted) {
        if (ref.read(privateStatusProvider.notifier).handleLockedError(error)) {
          _leaveLockedPrivate(context);
        } else {
          ScaffoldMessenger.of(context)
              .showSnackBar(SnackBar(content: Text(friendlyError(error))));
        }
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
    final backdrop = item.backdrop ?? item.poster;
    // `library.ambient: follow` runs the page fades through the artwork's
    // dominant colour; `theme` keeps the plain page colours.
    final follow = (ref.watch(statusProvider)?.ambient ?? 'follow') == 'follow';
    final tint = follow && backdrop != null
        ? ref.watch(ambientColorProvider(backdrop)).value
        : null;
    // The page's own colour follows the artwork, so the copy below the hero
    // sits on the tint instead of plain black.
    final pageColor = tint ?? tokens.bg;
    _publishTint(tint);
    final episodes = _season == null
        ? const <MediaItem>[]
        : detail.episodesOf(_season!);
    final seriesFinished =
        item.isSeries &&
        detail.episodes.isNotEmpty &&
        detail.episodes.every((e) => e.played);
    final seriesStarted =
        item.isSeries &&
        (item.played ||
            item.resumable ||
            detail.episodes.any(
              (e) => e.played || e.resumable || e.progress > 0,
            ));
    final showResumeAndRestart = seriesStarted && !seriesFinished;

    return Stack(
      children: [
        Positioned.fill(
          child: ColoredBox(
            color: mica ? pageColor.withValues(alpha: 0.62) : pageColor,
          ),
        ),
        // Same stage treatment as the home billboard: the still fills the page,
        // dissolves into a blurred copy behind the content and is covered by
        // the page colour as the page scrolls.
        if (backdrop != null)
          Positioned.fill(
            child: StageBackdrop(
              backdrop: backdrop,
              scroll: _scroll,
              tint: tint,
            ),
          ),
        SingleChildScrollView(
          controller: _scroll,
          padding: const EdgeInsets.only(bottom: 40),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              SizedBox(
                height:
                    (MediaQuery.sizeOf(context).height * 0.52).clamp(
                      400.0,
                      530.0,
                    ) -
                    230,
              ),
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
                          fromStart: showResumeAndRestart
                              ? false
                              : item.isSeries
                              ? true
                              : !item.resumable,
                          useChoice: true,
                        ),
                        showResumeAndRestart: showResumeAndRestart,
                        onPlayFromStart: () =>
                            _play(item, fromStart: true, useChoice: true),
                        onMediaChoice: _onMediaChoice,
                        onToggleWatched: () => _toggleWatched(item),
                        onToggleFavorite: () => _toggleFavorite(item),
                        adult: _adult,
                        onToggleAdult: () => _toggleAdult(item),
                        private: _private,
                        onTogglePrivate: () => _togglePrivate(item),
                        genresClickable: ref.watch(sourceCapsProvider).genres,
                        onEditSkip: item.type == mediaKindEpisode
                            ? null
                            : () => showSkipMarkersDialog(
                                context,
                                ref,
                                item.id,
                                title: item.title,
                              ),
                      ),
                    ),
                  ],
                ),
              ),
              _Chapters(itemId: item.id, path: _versionPath),
              if (item.isEpisode) _MoreFromSeason(item: item),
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
                    // The circular play button plays this episode; the rest
                    // of the row opens the episode's own detail page.
                    onPlay: () =>
                        _play(episodes[i], fromStart: !episodes[i].resumable),
                    onOpenDetail: () => context.go('/item/${episodes[i].id}'),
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
                        Icon(
                          Icons.insert_drive_file_outlined,
                          size: 15,
                          color: tokens.muted,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: SelectableText(
                            path,
                            maxLines: 2,
                            style: TextStyle(color: tokens.muted, fontSize: 12),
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
    required this.showResumeAndRestart,
    required this.onPlayFromStart,
    required this.onMediaChoice,
    required this.onToggleWatched,
    required this.onToggleFavorite,
    required this.adult,
    required this.onToggleAdult,
    required this.private,
    required this.onTogglePrivate,
    required this.genresClickable,
    this.onEditSkip,
  });

  final MediaItem item;
  final I18n i18n;
  final bool busy;
  final bool watched;
  final bool favorite;
  final bool flagBusy;
  final VoidCallback onPlay;
  final bool showResumeAndRestart;
  final VoidCallback onPlayFromStart;
  final void Function(String? path, int audio) onMediaChoice;
  final VoidCallback onToggleWatched;
  final VoidCallback onToggleFavorite;
  final bool adult;
  final VoidCallback onToggleAdult;
  final bool private;
  final VoidCallback onTogglePrivate;
  final bool genresClickable;
  final VoidCallback? onEditSkip;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final figures = <String>[
      if (item.year != null) '${item.year}',
      if (item.runtimeMinutes != null)
        i18n.t('detail.minutes', {'n': item.runtimeMinutes}),
    ];
    final status = item.status?.isNotEmpty == true ? item.status! : null;
    final figureStyle = LumenType.numeric.copyWith(color: p.textSecondary);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          item.title,
          maxLines: 3,
          overflow: TextOverflow.ellipsis,
          style: LumenType.display.copyWith(
            color: p.textPrimary,
            fontSize: MediaQuery.sizeOf(context).width >= 1000 ? 38 : 32,
          ),
        ),
        const SizedBox(height: LumenSpace.sm),
        Wrap(
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: LumenSpace.sm,
          runSpacing: LumenSpace.xxs,
          children: [
            if (item.rating != null) LumenRating(rating: item.rating!),
            if (item.userRating > 0)
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.star_rounded, size: 15, color: p.accent),
                  const SizedBox(width: 3),
                  Text(
                    i18n.t('detail.myRating'),
                    style: LumenType.label.copyWith(color: p.textSecondary),
                  ),
                  const SizedBox(width: 4),
                  Text(
                    '${item.userRating}',
                    style: LumenType.numeric.copyWith(
                      color: p.accent,
                      fontWeight: FontWeight.w600,
                      fontSize: 13,
                    ),
                  ),
                  const SizedBox(width: 2),
                  Text(
                    '/ 10',
                    style: LumenType.caption.copyWith(color: p.textTertiary),
                  ),
                ],
              ),
            for (final figure in figures) Text(figure, style: figureStyle),
            if (status != null)
              Text(
                status,
                style: LumenType.label.copyWith(color: p.textSecondary),
              ),
          ],
        ),
        if (item.watchedExternally) ...[
          const SizedBox(height: MeowTokens.spaceSm),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(Icons.local_movies_outlined, size: 16, color: p.accent),
              const SizedBox(width: 6),
              Flexible(
                child: Text(
                  [
                    i18n.t('detail.watchedExternally'),
                    if (item.externalWatchedAt?.isNotEmpty == true)
                      item.externalWatchedAt!,
                    if (item.externalVenue?.isNotEmpty == true)
                      item.externalVenue!,
                  ].join(' · '),
                  style: LumenType.label.copyWith(color: p.textSecondary),
                ),
              ),
            ],
          ),
        ],
        if (item.genres.isNotEmpty) ...[
          const SizedBox(height: MeowTokens.spaceSm),
          Wrap(
            spacing: MeowTokens.spaceXs,
            runSpacing: MeowTokens.spaceXs,
            children: [
              for (final genre in item.genres)
                _GenreChip(
                  text: genre,
                  onTap: genresClickable
                      ? () => context.go('/genre/${Uri.encodeComponent(genre)}')
                      : null,
                ),
            ],
          ),
        ],
        const SizedBox(height: MeowTokens.spaceLg),
        Wrap(
          spacing: LumenSpace.sm,
          runSpacing: LumenSpace.xs,
          children: [
            LumenButton(
              key: const Key('detail-play'),
              label: showResumeAndRestart
                  ? i18n.t('detail.resumePlay')
                  : item.resumable
                  ? i18n.t('common.resume')
                  : i18n.t('common.play'),
              icon: Icons.play_arrow_rounded,
              loading: busy,
              onPressed: onPlay,
            ),
            if (showResumeAndRestart)
              LumenButton(
                key: const Key('detail-play-from-start'),
                label: i18n.t('detail.playFromStart'),
                icon: Icons.replay_rounded,
                variant: LumenButtonVariant.secondary,
                loading: busy,
                onPressed: onPlayFromStart,
              ),
            LumenButton(
              label: i18n.t(
                watched ? 'detail.markUnwatched' : 'detail.markWatched',
              ),
              icon: watched ? Icons.check_circle : Icons.check_circle_outline,
              variant: LumenButtonVariant.secondary,
              loading: flagBusy,
              onPressed: onToggleWatched,
            ),
            LumenButton(
              label: i18n.t(favorite ? 'detail.unfavorite' : 'detail.favorite'),
              icon: favorite ? Icons.favorite : Icons.favorite_border,
              iconColor: favorite ? p.accent : null,
              variant: LumenButtonVariant.secondary,
              loading: flagBusy,
              onPressed: onToggleFavorite,
            ),
            LumenButton(
              key: const Key('detail-toggle-adult'),
              label: i18n.t(adult ? 'detail.unmarkAdult' : 'detail.markAdult'),
              icon: adult ? Icons.explicit : Icons.explicit_outlined,
              variant: LumenButtonVariant.secondary,
              loading: flagBusy,
              onPressed: onToggleAdult,
            ),
            LumenButton(
              key: const Key('detail-toggle-private'),
              label: i18n.t(
                private ? 'detail.unmarkPrivate' : 'detail.markPrivate',
              ),
              icon: private ? Icons.lock_open_outlined : Icons.lock_outline,
              variant: LumenButtonVariant.secondary,
              loading: flagBusy,
              onPressed: onTogglePrivate,
            ),
            if (onEditSkip != null)
              LumenButton(
                label: i18n.t('skip.edit'),
                icon: Icons.content_cut,
                variant: LumenButtonVariant.secondary,
                onPressed: onEditSkip,
              ),
          ],
        ),
        _MediaOptions(
          itemId: item.id,
          canSplit: item.type == mediaKindMovie || item.type == mediaKindSeries,
          onChanged: onMediaChoice,
        ),
        if (item.overview != null && item.overview!.isNotEmpty) ...[
          const SizedBox(height: 20),
          ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 620),
            child: Text(
              item.overview!,
              style: LumenType.body.copyWith(
                color: p.textPrimary.withValues(alpha: 0.92),
                height: 1.85,
              ),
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
  const _MediaOptions({
    required this.itemId,
    required this.onChanged,
    this.canSplit = false,
  });

  final String itemId;

  /// Movies can detach one file into its own item when the scanner merged
  /// versions that are actually different films.
  final bool canSplit;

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

  Future<void> _confirmSplit() async {
    final info = _lastInfo;
    final path = _path ?? info?.file;
    if (info == null || path == null || info.versions.length < 2) return;
    final version = info.versions.firstWhere(
      (v) => v.path == path,
      orElse: () => info.versions.first,
    );
    final i18n = ref.read(i18nProvider);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(i18n.t('detail.splitVersion')),
        content: Text(
          i18n.t('detail.splitVersionConfirm', {'name': version.name}),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('detail.splitVersionAction')),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    // A series' versions belong to the resume episode; the probe document
    // reports that row so the split targets the episode, not the series.
    final id = info.itemId != 0 ? info.itemId : int.tryParse(widget.itemId);
    if (id == null) return;
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/local/split', body: {'id': id, 'path': path});
      if (!mounted) return;
      setState(() {
        _path = null;
        _audio = 0;
        _lastInfo = null;
      });
      widget.onChanged(null, 0);
      ref.invalidate(mediaInfoProvider((widget.itemId, null)));
      ref.invalidate(detailProvider(widget.itemId));
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(i18n.t('detail.splitVersionDone'))),
      );
    } on Object catch (error) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(i18n.t('detail.splitVersionFailed', {'msg': '$error'})),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final async = ref.watch(mediaInfoProvider((widget.itemId, _path)));
    if (async.hasValue) _lastInfo = async.value;
    final info = async.value ?? _lastInfo;
    if (info == null) return const SizedBox.shrink();

    final i18n = ref.watch(i18nProvider);
    final selectedFile =
        _path ??
        info.file ??
        (info.versions.isEmpty ? '' : info.versions.first.path);
    final selectedAudio = _audio > 0
        ? _audio
        : info.audio.isEmpty
        ? 0
        : (info.audio.firstWhere(
            (a) => a.defaultTrack,
            orElse: () => info.audio.first,
          )).id;
    final showVersions = info.versions.length > 1;
    final showAudio = info.audio.length > 1;
    if (!showVersions && !showAudio) {
      return const SizedBox.shrink();
    }

    return Padding(
      padding: const EdgeInsets.only(top: 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (showVersions)
            Row(
              children: [
                SizedBox(
                  width: 56,
                  child: Text(
                    i18n.t('detail.versions'),
                    style: TextStyle(color: context.tokens.muted, fontSize: 12),
                  ),
                ),
                SizedBox(
                  width: 340,
                  child: LumenSelect<String>(
                    value: selectedFile,
                    options: [for (final v in info.versions) (v.path, v.name)],
                    onChanged: _pickVersion,
                  ),
                ),
                if (widget.canSplit) ...[
                  const SizedBox(width: 8),
                  LumenIconButton(
                    icon: Icons.call_split,
                    tooltip: i18n.t('detail.splitVersion'),
                    onTap: _confirmSplit,
                  ),
                ],
              ],
            ),
          if (showAudio)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              // Compact row: the select hugs its label instead of stretching
              // across the whole info column.
              child: Row(
                children: [
                  SizedBox(
                    width: 56,
                    child: Text(
                      i18n.t('detail.audio'),
                      style: TextStyle(
                        color: context.tokens.muted,
                        fontSize: 12,
                      ),
                    ),
                  ),
                  SizedBox(
                    width: 340,
                    child: LumenSelect<int>(
                      value: selectedAudio,
                      options: [
                        for (final a in info.audio)
                          (a.id, _audioLabel(a, i18n)),
                      ],
                      onChanged: _pickAudio,
                    ),
                  ),
                ],
              ),
            ),
        ],
      ),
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
    final name =
        title ??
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
      _ => a.layout == 'stereo' ? '2.0' : (a.layout == 'mono' ? '1.0' : ''),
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
}

String _chapterClock(double seconds) {
  final total = seconds.isFinite && seconds > 0 ? seconds.floor() : 0;
  final h = total ~/ 3600;
  final m = (total % 3600) ~/ 60;
  final s = total % 60;
  String p(int n) => n.toString().padLeft(2, '0');
  return '${p(h)}:${p(m)}:${p(s)}';
}

/// Chapter cards for the probed file. They sit below the synopsis and follow
/// the selected version, so a different file gets its own chapter list.
class _Chapters extends ConsumerStatefulWidget {
  const _Chapters({required this.itemId, this.path});

  final String itemId;
  final String? path;

  @override
  ConsumerState<_Chapters> createState() => _ChaptersState();
}

class _ChaptersState extends ConsumerState<_Chapters> {
  /// `title` is sometimes just the start clock; the card shows that below, so
  /// fall back to the chapter number for those.
  static final _timestamp = RegExp(r'^\d{1,2}:\d{2}:\d{2}(\.\d+)?$');

  final ScrollController _list = ScrollController();

  @override
  void dispose() {
    _list.dispose();
    super.dispose();
  }

  void _scrollBy(double delta) {
    if (!_list.hasClients) return;
    final target = (_list.offset + delta).clamp(
      0.0,
      _list.position.maxScrollExtent,
    );
    _list.animateTo(
      target,
      duration: const Duration(milliseconds: 300),
      curve: Curves.easeOutCubic,
    );
  }

  @override
  Widget build(BuildContext context) {
    final info = ref
        .watch(mediaInfoProvider((widget.itemId, widget.path)))
        .value;
    if (info == null || info.chapters.isEmpty) return const SizedBox.shrink();
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final edge = (MediaQuery.sizeOf(context).width * 0.032).clamp(28.0, 56.0);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: EdgeInsets.fromLTRB(edge, 28, edge, 12),
          child: Row(
            children: [
              Text(
                i18n.t('detail.chapters'),
                style: LumenType.headline.copyWith(color: p.textPrimary),
              ),
              const Spacer(),
              // Manual paging for the chapter strip.
              _ChapterArrow(
                icon: Icons.chevron_left_rounded,
                onTap: () => _scrollBy(-516),
              ),
              const SizedBox(width: 8),
              _ChapterArrow(
                icon: Icons.chevron_right_rounded,
                onTap: () => _scrollBy(516),
              ),
            ],
          ),
        ),
        SizedBox(
          height: 196,
          child: ListView.separated(
            controller: _list,
            scrollDirection: Axis.horizontal,
            padding: EdgeInsets.symmetric(horizontal: edge),
            itemCount: info.chapters.length,
            separatorBuilder: (_, _) => const SizedBox(width: 14),
            itemBuilder: (context, i) {
              final chapter = info.chapters[i];
              final raw = chapter.title?.isNotEmpty == true
                  ? chapter.title!
                  : '';
              final title = raw.isEmpty || _timestamp.hasMatch(raw)
                  ? i18n.t('detail.chapter', {'n': i + 1})
                  : raw;
              return SizedBox(
                width: 240,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Container(
                        width: double.infinity,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          color: p.raised,
                          borderRadius: LumenRadius.rMd,
                          border: Border.all(color: p.hairline),
                        ),
                        child: Icon(
                          Icons.menu_book_outlined,
                          size: 30,
                          color: p.textSecondary,
                        ),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.sm),
                    Text(
                      title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: LumenType.label.copyWith(
                        fontSize: 13.5,
                        color: p.textPrimary,
                      ),
                    ),
                    Text(
                      _chapterClock(chapter.start),
                      style: LumenType.caption.copyWith(color: p.textTertiary),
                    ),
                  ],
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}

/// Round chevron for the chapter strip header; sized to sit beside the section
/// title without competing with it.
class _ChapterArrow extends StatefulWidget {
  const _ChapterArrow({required this.icon, required this.onTap});

  final IconData icon;
  final VoidCallback onTap;

  @override
  State<_ChapterArrow> createState() => _ChapterArrowState();
}

class _ChapterArrowState extends State<_ChapterArrow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.fast,
          curve: LumenMotion.standard,
          width: 32,
          height: 32,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: p.raised,
            border: Border.all(color: _hover ? p.hairlineStrong : p.hairline),
          ),
          child: Icon(widget.icon, size: 20, color: p.textSecondary),
        ),
      ),
    );
  }
}

class _GenreChip extends StatelessWidget {
  const _GenreChip({required this.text, this.onTap});

  final String text;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    // No alignment here: a Container with alignment expands to the loose
    // constraints a Wrap hands it, which turned every chip into a full row.
    final chip = Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: tokens.chip,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        text,
        style: TextStyle(color: tokens.muted, fontSize: MeowTokens.textXs),
      ),
    );
    final onTap = this.onTap;
    if (onTap == null) return chip;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(onTap: onTap, child: chip),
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
    final edge = (MediaQuery.sizeOf(context).width * 0.032).clamp(28.0, 56.0);
    // Hug the labels instead of stretching across the whole row: one season
    // should not read as a full-width bar.
    final width = (seasons.length * 112.0 + 6).clamp(150.0, 640.0);
    return Padding(
      padding: EdgeInsets.symmetric(horizontal: edge),
      child: Align(
        alignment: Alignment.centerLeft,
        // LumenSegmented 的滑块是移动过去的，不是 chip 背景色切换。
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: width),
          child: LumenSegmented<int>(
            values: seasons,
            labelOf: (season) => season == 0
                ? i18n.t('detail.specials')
                : i18n.t('detail.season', {'n': season}),
            selected: selected ?? seasons.first,
            onChanged: onSelect,
          ),
        ),
      ),
    );
  }
}

class _EpisodeTile extends ConsumerStatefulWidget {
  const _EpisodeTile({
    required this.episode,
    required this.fallback,
    required this.isLast,
    required this.onPlay,
    required this.onOpenDetail,
  });

  final MediaItem episode;
  final ImageRef? fallback;
  final bool isLast;
  final VoidCallback onPlay;
  final VoidCallback onOpenDetail;

  @override
  ConsumerState<_EpisodeTile> createState() => _EpisodeTileState();
}

class _EpisodeTileState extends ConsumerState<_EpisodeTile> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final i18n = ref.watch(i18nProvider);
    final episode = widget.episode;
    final edge = (MediaQuery.sizeOf(context).width * 0.032).clamp(28.0, 56.0);
    final label = episode.episode != null
        ? i18n.t('detail.episodeShort', {'n': episode.episode})
        : '';

    // R2：层级不靠 1px 分割线，靠留白与 hover 底色。
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: InkWell(
        onTap: widget.onOpenDetail,
        hoverColor: p.hairline,
        child: Container(
          padding: EdgeInsets.fromLTRB(edge, 8, edge, widget.isLast ? 12 : 8),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              ClipRRect(
                borderRadius: LumenRadius.rMd,
                child: SizedBox(
                  width: 160,
                  height: 90,
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      MeowImage(
                        ref:
                            episode.still ??
                            episode.backdrop ??
                            widget.fallback,
                        width: 160,
                      ),
                      Positioned.fill(
                        child: Center(
                          child: LumenHoverPlay(
                            visible: _hover,
                            size: 44,
                            onTap: widget.onPlay,
                          ),
                        ),
                      ),
                      if (episode.played)
                        Positioned(
                          left: 6,
                          bottom: 6,
                          child: Container(
                            key: Key('episode-played-${episode.id}'),
                            padding: const EdgeInsets.symmetric(
                              horizontal: 6,
                              vertical: 2,
                            ),
                            decoration: BoxDecoration(
                              color: const Color(0xCC000000),
                              borderRadius: BorderRadius.circular(4),
                            ),
                            child: Text(
                              i18n.t('detail.playedBadge'),
                              style: const TextStyle(
                                color: Colors.white,
                                fontSize: 11,
                              ),
                            ),
                          ),
                        ),
                    ],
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
                            width: 52,
                            child: Text(
                              label,
                              style: LumenType.numeric.copyWith(
                                color: p.textPrimary,
                                fontSize: 15,
                              ),
                            ),
                          ),
                        Expanded(
                          child: Text(
                            episode.title,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: LumenType.label.copyWith(
                              color: p.textPrimary,
                              fontSize: 15,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        if (episode.played)
                          Icon(Icons.check_circle, size: 15, color: p.success),
                      ],
                    ),
                    if (episode.overview != null &&
                        episode.overview!.isNotEmpty) ...[
                      const SizedBox(height: MeowTokens.space2xs),
                      Text(
                        episode.overview!,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.label.copyWith(
                          color: p.textSecondary,
                          height: 1.6,
                        ),
                      ),
                    ],
                    if (episode.progress > 0) ...[
                      const SizedBox(height: MeowTokens.spaceXs),
                      LumenProgress(value: episode.progress, inline: true),
                    ],
                  ],
                ),
              ),
              const SizedBox(width: MeowTokens.spaceSm),
              LumenIconButton(
                icon: Icons.content_cut,
                tooltip: i18n.t('skip.edit'),
                onTap: () => showSkipMarkersDialog(
                  context,
                  ref,
                  episode.id,
                  title: episode.title,
                ),
              ),
              LumenIconButton(
                icon: Icons.play_circle_outline,
                tooltip: i18n.t(
                  episode.resumable ? 'common.resume' : 'common.play',
                ),
                onTap: widget.onPlay,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// "More from Season N" shelf on an episode detail page. Other episodes of the
/// same season open their own detail pages; their hover play buttons start
/// playback without leaving the page.
class _MoreFromSeason extends ConsumerStatefulWidget {
  const _MoreFromSeason({required this.item});

  final MediaItem item;

  @override
  ConsumerState<_MoreFromSeason> createState() => _MoreFromSeasonState();
}

class _MoreFromSeasonState extends ConsumerState<_MoreFromSeason> {
  final _scroll = ScrollController();
  bool _canLeft = false;
  bool _canRight = false;
  bool _hover = false;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_syncArrows);
  }

  @override
  void dispose() {
    _scroll.removeListener(_syncArrows);
    _scroll.dispose();
    super.dispose();
  }

  void _syncArrows() {
    if (!mounted || !_scroll.hasClients) return;
    final pos = _scroll.position;
    final left = pos.pixels > 0.5;
    final right = pos.pixels < pos.maxScrollExtent - 0.5;
    if (left != _canLeft || right != _canRight) {
      setState(() {
        _canLeft = left;
        _canRight = right;
      });
    }
  }

  void _scrollBy(double delta) {
    if (!_scroll.hasClients) return;
    final pos = _scroll.position;
    final target = (pos.pixels + delta).clamp(0.0, pos.maxScrollExtent);
    if (target != pos.pixels) {
      _scroll.animateTo(
        target,
        duration: LumenMotion.base,
        curve: LumenMotion.standard,
      );
    }
  }

  void _onWheel(PointerSignalEvent event) {
    // Plain vertical wheel scrolls the page; Shift + wheel is the explicit
    // way to scroll a horizontal carousel with a mouse wheel.
    if (event is! PointerScrollEvent ||
        !HardwareKeyboard.instance.isShiftPressed ||
        event.scrollDelta.dy == 0) {
      return;
    }
    GestureBinding.instance.pointerSignalResolver.register(event, (resolved) {
      if (!mounted) return;
      final delta = (resolved as PointerScrollEvent).scrollDelta.dy;
      _scrollBy(delta);
    });
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final item = widget.item;
    final seriesId = item.seriesId;
    final season = item.season;
    if (seriesId == null || seriesId.isEmpty || season == null) {
      return const SizedBox.shrink();
    }
    final episodes =
        ref
            .watch(seasonEpisodesProvider((seriesId: seriesId, season: season)))
            .asData
            ?.value ??
        const <MediaItem>[];
    final others = [
      for (final ep in episodes)
        if (ep.id != item.id) ep,
    ];
    if (others.isEmpty) return const SizedBox.shrink();
    WidgetsBinding.instance.addPostFrameCallback((_) => _syncArrows());
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const SizedBox(height: 28),
        _SectionTitle(text: i18n.t('detail.moreFromSeason', {'n': season})),
        MouseRegion(
          onEnter: (_) => setState(() => _hover = true),
          onExit: (_) => setState(() => _hover = false),
          child: SizedBox(
            height: 214,
            child: Stack(
              children: [
                Listener(
                  onPointerSignal: _onWheel,
                  child: ListView.separated(
                    controller: _scroll,
                    scrollDirection: Axis.horizontal,
                    padding: const EdgeInsets.symmetric(horizontal: 32),
                    itemCount: others.length,
                    separatorBuilder: (_, _) => const SizedBox(width: 16),
                    itemBuilder: (context, index) {
                      final ep = others[index];
                      final label = ep.episode != null
                          ? '${ep.episode}. ${ep.title}'
                          : ep.title;
                      return SizedBox(
                        width: 286,
                        child: MediaCard(
                          item: ep,
                          wide: true,
                          imageWidth: 286,
                          titleOverride: label,
                          subtitleOverride: '',
                          onPlay: () => playMedia(context, ref, ep),
                        ),
                      );
                    },
                  ),
                ),
                if (_canLeft)
                  Positioned(
                    left: 10,
                    top: 0,
                    bottom: 34,
                    child: Center(
                      child: IgnorePointer(
                        ignoring: !_hover,
                        child: AnimatedOpacity(
                          opacity: _hover ? 1 : 0,
                          duration: LumenMotion.fast,
                          child: LumenIconButton(
                            icon: Icons.chevron_left_rounded,
                            tooltip: i18n.t('common.scrollLeft'),
                            onTap: () => _scrollBy(-302),
                          ),
                        ),
                      ),
                    ),
                  ),
                if (_canRight)
                  Positioned(
                    right: 10,
                    top: 0,
                    bottom: 34,
                    child: Center(
                      child: IgnorePointer(
                        ignoring: !_hover,
                        child: AnimatedOpacity(
                          opacity: _hover ? 1 : 0,
                          duration: LumenMotion.fast,
                          child: LumenIconButton(
                            icon: Icons.chevron_right_rounded,
                            tooltip: i18n.t('common.scrollRight'),
                            onTap: () => _scrollBy(302),
                          ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

class _CastRow extends ConsumerWidget {
  const _CastRow({required this.people});

  final List<MediaPerson> people;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    // Only sources that can search by person make the faces clickable.
    final searchable = ref.watch(mediaSourceProvider).caps.peopleSearch;
    return SizedBox(
      height: 132,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: 32),
        itemCount: people.length,
        separatorBuilder: (_, _) => const SizedBox(width: 16),
        itemBuilder: (context, index) {
          final person = people[index];
          final cell = SizedBox(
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
          if (!searchable) return cell;
          // Tapping a face lists everything that person appears in.
          return Semantics(
            button: true,
            label: person.name,
            child: InkWell(
              borderRadius: BorderRadius.circular(10),
              onTap: () => context.go(
                '/search?q=${Uri.encodeQueryComponent(person.name)}&by=person',
              ),
              child: cell,
            ),
          );
        },
      ),
    );
  }
}
