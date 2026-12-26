import 'dart:async';
import 'dart:io' show exit;
import 'dart:ui' show Color;

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../bootstrap/bootstrap.dart';
import '../bootstrap/instance_record.dart';
import 'agent_export.dart';
import 'api/api_client.dart';
import 'events/event_stream.dart';
import 'i18n/i18n.dart';
import 'models/agent_skill.dart';
import 'models/config_doc.dart';
import 'models/emby_server.dart';
import 'models/api_error.dart';
import 'models/media.dart';
import 'models/media_source.dart';
import 'models/private.dart';
import 'models/scrape.dart';
import 'models/trakt.dart';
import 'models/status.dart';
import 'player/player_session_provider.dart';
import 'source/lib_source.dart';
import 'source/local_source.dart';
import 'source/media_source.dart';
import 'theme/page_chrome.dart';
import 'theme/tokens.dart';
import 'window/backdrop.dart';
import 'window/window_shell.dart';
import 'window/window_shell_impl.dart';

/// The handshake result; overridden in main() once the daemon answers.
final sessionProvider = Provider<Session>((ref) => throw UnimplementedError());

/// The route the daemon asked for (`--route`), used as the initial location.
final initialRouteProvider = Provider<String>((ref) => '/home');

// sessionProvider is overridden once the handshake completes. Riverpod needs
// the dependency declared explicitly so the override reaches these providers.
final apiClientProvider = Provider<ApiClient>(
  (ref) => ref.watch(sessionProvider).client,
  dependencies: [sessionProvider],
);

final i18nProvider = Provider<I18n>((ref) {
  final client = ref.watch(apiClientProvider);
  // The `status` event carries the live ui.language; until the first event
  // arrives, the value adopted during the handshake is authoritative.
  final language = ref.watch(statusProvider)?.language ?? client.language;
  return I18n(language);
}, dependencies: [apiClientProvider, sessionProvider]);

final windowShellProvider = Provider<WindowShell>(
  (ref) => WindowManagerShell.instance,
);

/// Live daemon state, fed by the event stream.
final statusProvider = NotifierProvider<StatusNotifier, DaemonStatus?>(
  StatusNotifier.new,
);

/// Dominant colour of the artwork currently on stage, when `library.ambient`
/// is `follow`. Pages publish it so the shell's top bar and the stage fades
/// share the artwork's palette.
final stageTintProvider = NotifierProvider<StageTintNotifier, Color?>(
  StageTintNotifier.new,
);

class StageTintNotifier extends Notifier<Color?> {
  @override
  Color? build() => null;

  void set(Color? value) => state = value;
}

/// Locations the shell has visited, most recent last. Navigation replaces the
/// route stack (`context.go`), so `canPop()` cannot answer "where did I come
/// from"; the back button reads this instead.
final navHistoryProvider = NotifierProvider<NavHistory, List<String>>(
  NavHistory.new,
);

class NavHistory extends Notifier<List<String>> {
  static const _limit = 32;

  @override
  List<String> build() => const [];

  /// Records a visit; repeated builds of the same route are ignored.
  void visit(String location) {
    if (state.isNotEmpty && state.last == location) return;
    final next = [...state, location];
    state = next.length > _limit ? next.sublist(next.length - _limit) : next;
  }

  /// Removes the current page and returns the one before it, if any.
  String? takeBack() {
    if (state.length < 2) return null;
    final next = [...state]..removeLast();
    final target = next.removeLast();
    state = next;
    return target;
  }
}

/// Cards selected in the grid's multi-select mode; null = inactive. Every
/// MediaCard watches it so a tap toggles the card instead of opening it, and
/// the shell floats the action bar while it is non-null.
final multiSelectProvider = NotifierProvider<MultiSelectNotifier, Set<String>?>(
  MultiSelectNotifier.new,
);

class MultiSelectNotifier extends Notifier<Set<String>?> {
  @override
  Set<String>? build() => null;

  void start(String id) => state = {id};

  void toggle(String id) {
    final current = state;
    if (current == null) return;
    final next = {...current};
    if (!next.remove(id)) next.add(id);
    state = next;
  }

  void clear() => state = null;
}

/// Whether the side navigation rail is collapsed to icons only. The title bar
/// toggles it; the rail and its search icon read it.
final sideNavCollapsedProvider = NotifierProvider<SideNavCollapsed, bool>(
  SideNavCollapsed.new,
);

class SideNavCollapsed extends Notifier<bool> {
  @override
  bool build() => false;

  void toggle() => state = !state;

  void collapse() {
    if (!state) state = true;
  }

  void expand() {
    if (state) state = false;
  }
}

class StatusNotifier extends Notifier<DaemonStatus?> {
  @override
  DaemonStatus? build() => null;

  void apply(DaemonStatus status) => state = status;
}

/// Connection state of the event stream, for the shell's status banner.
enum StreamState { connecting, live, lost, versionMismatch }

final connectionProvider = NotifierProvider<ConnectionNotifier, StreamState>(
  ConnectionNotifier.new,
);

class ConnectionNotifier extends Notifier<StreamState> {
  @override
  StreamState build() => StreamState.connecting;

  void set(StreamState value) => state = value;
}

/// Owns the event stream: connects, dispatches events, reconnects on drop.
final eventStreamProvider = Provider.family<EventStreamController, Session>((
  ref,
  session,
) {
  final controller = EventStreamController(ref, session);
  ref.onDispose(controller.dispose);
  // Starting synchronously would modify connectionProvider while this
  // provider is still being built, which Riverpod forbids.
  Future.microtask(controller.start);
  return controller;
}, dependencies: [
  privateStatusProvider,
  configProvider,
  homeFeedProvider,
  localShelvesProvider,
  detailProvider,
]);

class EventStreamController {
  EventStreamController(this._ref, this._session);

  final Ref _ref;
  final Session _session;
  EventStreamClient? _client;
  StreamSubscription<DaemonEvent>? _sub;
  Timer? _retry;
  bool _disposed = false;
  int _generation = 0;

  /// When the instance record disappeared. On Unix there is no kill-on-close
  /// job, so after the daemon has been gone for 45 seconds the window exits
  /// instead of retrying forever.
  DateTime? _missingSince;

  void start() => _connect();

  /// (Re)connects using a fresh read of the instance record.
  ///
  /// Every reconnect re-authenticates: after a daemon restart the old token no
  /// longer exists, and after `ui.listen` changes the base URL has moved. Both
  /// are visible in `.meowflix-instance.json`, so the shell follows them
  /// instead of dialing the old port forever.
  Future<void> _connect() async {
    if (_disposed) return;
    final generation = ++_generation;
    _ref.read(connectionProvider.notifier).set(StreamState.connecting);
    try {
      final record = InstanceRecord.read(_session.configPath);
      if (record == null || !record.hasEndpoint) {
        // The daemon removes the record when it shuts down. Give it 45
        // seconds to come back (restart/update), then close the window.
        _missingSince ??= DateTime.now();
        if (DateTime.now().difference(_missingSince!) >=
            const Duration(seconds: 45)) {
          exit(0);
        }
        _scheduleReconnect();
        return;
      }
      _missingSince = null;
      if (record.url != _session.baseUrl) {
        _session.baseUrl = record.url;
        _session.client.setBaseUrl(record.url);
      }
      final level = await _session.client
          .createSession(record.key)
          .timeout(const Duration(seconds: 5));
      if (_disposed || generation != _generation) return;
      if (level != _session.apiLevel) {
        // The daemon was upgraded under a running shell. Do not send old
        // requests to the new API; the banner explains the mismatch.
        _client?.close();
        await _sub?.cancel();
        _ref.read(connectionProvider.notifier).set(StreamState.versionMismatch);
        return;
      }

      final client = EventStreamClient(
        baseUrl: _session.baseUrl,
        token: _session.client.token ?? '',
        language: _session.client.language,
      );
      _client?.close();
      await _sub?.cancel();
      if (_disposed || generation != _generation) return;
      _client = client;
      // Learn the lock state as soon as the session is live; later changes
      // arrive as `private` events.
      try {
        _ref.read(privateStatusProvider.notifier).refresh();
      } on Object {
        // A shell without the override (tests) still renders fine.
      }
      _sub = client.connect().listen(
        dispatch,
        onError: (_) => _scheduleReconnect(),
        onDone: _scheduleReconnect,
        cancelOnError: true,
      );
    } on Object {
      if (!_disposed) _scheduleReconnect();
    }
  }

  /// Applies one event to the shell state. Public so the SSE stream and tests
  /// exercise the exact same dispatch path.
  void dispatch(DaemonEvent ev) {
    _ref.read(connectionProvider.notifier).set(StreamState.live);
    switch (ev.name) {
      case 'status':
        _ref
            .read(statusProvider.notifier)
            .apply(DaemonStatus.fromJson(ev.data));
      case 'now_playing':
        // A finished playback is published as JSON null. The SSE parser wraps
        // non-object data as {'value': ...}; turn that back into "idle".
        final data = ev.data;
        final idle =
            data.length == 1 &&
            data.containsKey('value') &&
            data['value'] == null;
        _ref
            .read(nowPlayingProvider.notifier)
            .apply(idle ? null : NowPlaying.fromJson(data));
      case 'scrape':
        _ref
            .read(scrapeStatusProvider.notifier)
            .apply(ScrapeStatus.fromJson(ev.data));
      case 'trakt':
        _ref
            .read(traktStatusProvider.notifier)
            .apply(TraktStatus.fromJson(ev.data));
      case 'config':
        // A snapshot carries the full document; a reload notice is an empty
        // object. Adopt the pushed document instead of fetching it again.
        final data = ev.data;
        if (data['config'] is Map) {
          _ref
              .read(configDocProvider.notifier)
              .apply(ConfigDocument.fromJson(data));
        } else {
          _ref.read(configDocProvider.notifier).apply(null);
        }
        _ref.invalidate(configProvider);
        // library.* (shelves, order, limits, ambient/top_fade) shapes the
        // home feed even when no media item changed; refresh it with config.
        _ref.invalidate(homeFeedProvider);
        _ref.invalidate(localShelvesProvider);
      case 'library':
        // The server owns the revision. Adopt it when it changes (including a
        // reset to 0 after a daemon restart, which still triggers listeners).
        final data = ev.data;
        final revision = (data['revision'] as num?)?.toInt();
        final current = _ref.read(libraryRevisionProvider);
        if (revision == null) {
          _ref.read(libraryRevisionProvider.notifier).set(current + 1);
        } else if (revision != current) {
          _ref.read(libraryRevisionProvider.notifier).set(revision);
        }
        // Specific changed ids only need their detail page refetched; the
        // lists still follow the revision above.
        final ids = data['ids'];
        if (ids is List && ids.isNotEmpty) {
          for (final id in ids) {
            if (id is num) {
              _ref.invalidate(detailProvider(id.toInt().toString()));
            }
          }
        }
        // The home feed keeps its cached value while the home page is
        // unmounted. Invalidate it here too, so returning to Home after
        // playback/library changes shows the new continue-watching state
        // without restarting the app.
        _ref.invalidate(homeFeedProvider);
      case 'resync':
        // The daemon is about to resend the snapshot; its library event
        // carries the authoritative revision, so only cached config is stale.
        _ref.invalidate(configProvider);
      case 'private':
        // Lock-state change: update the flag immediately so open pages leave
        // private content, drop the cached lists so locked entries disappear
        // (and unlocked ones reappear), then refresh the full status (hello
        // availability and auto-lock value can change alongside).
        final locked = ev.data['locked'] as bool? ?? true;
        final notifier = _ref.read(privateStatusProvider.notifier);
        notifier.applyLockEvent(locked);
        notifier.refresh();
    }
  }

  void _scheduleReconnect() {
    if (_disposed) return;
    _ref.read(connectionProvider.notifier).set(StreamState.lost);
    _retry?.cancel();
    _retry = Timer(const Duration(seconds: 2), () {
      _client?.close();
      _connect();
    });
  }

  void dispose() {
    _disposed = true;
    _generation++;
    _retry?.cancel();
    _sub?.cancel();
    _client?.close();
  }
}

/// The current playback, or null.
final nowPlayingProvider = NotifierProvider<NowPlayingNotifier, NowPlaying?>(
  NowPlayingNotifier.new,
);

class NowPlayingNotifier extends Notifier<NowPlaying?> {
  @override
  NowPlaying? build() => null;

  void apply(NowPlaying? value) => state = value;
}

/// The private-library lock state. Null until the first status read (or the
/// first `private` event) arrives; pages treat null as "unknown", while the
/// daemon itself never serves private content before it is unlocked.
final privateStatusProvider =
    NotifierProvider<PrivateStatusNotifier, PrivateStatus?>(
      PrivateStatusNotifier.new,
      dependencies: [
        apiClientProvider,
        sessionProvider,
        homeFeedProvider,
        libraryRevisionProvider,
      ],
    );

class PrivateStatusNotifier extends Notifier<PrivateStatus?> {
  @override
  PrivateStatus? build() => null;

  /// Reads the lock state from the daemon. Failures leave the last known state
  /// (the settings page shows a retry notice when nothing was loaded yet).
  Future<PrivateStatus?> refresh() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/private/status');
      final status = PrivateStatus.fromJson(json);
      // Route through apply so a lock change observed here (disabling the
      // private library, SSE reconnect after an idle lock) also invalidates
      // cached lists instead of waiting for a `private` event.
      if (ref.mounted) apply(status);
      return status;
    } on Object {
      return null;
    }
  }

  void apply(PrivateStatus? value) {
    if (value == null) return;
    final previous = state;
    state = value;
    // The daemon only publishes a `private` event for lock changes; a status
    // returned by unlock/lock/password/reset has to refresh the lists itself.
    if (previous == null || previous.locked != value.locked) {
      _invalidateLists();
    }
  }

  /// Applies a `private` event's lock flag while keeping the fields we already
  /// know; the follow-up [refresh] fills the rest.
  void applyLockEvent(bool locked) {
    final current = state;
    state = current == null
        ? PrivateStatus(locked: locked, enabled: true)
        : current.copyWith(locked: locked);
    // Locking hides private entries and unlocking makes them visible again,
    // while the daemon sends no `library` event for either transition.
    _invalidateLists();
  }

  /// Drops cached list/home data so the next read follows the new lock state.
  void _invalidateLists() {
    ref.invalidate(homeFeedProvider);
    final next = ref.read(libraryRevisionProvider) + 1;
    ref.read(libraryRevisionProvider.notifier).set(next);
  }

  /// Handles an API error: a 403 `private_locked` marks the library locked so
  /// listening pages return to a safe page and lists refresh. Reports whether
  /// it was one.
  bool handleLockedError(Object error) {
    if (error is ApiException && error.code == 'private_locked') {
      applyLockEvent(true);
      return true;
    }
    return false;
  }
}

final scrapeStatusProvider =
    NotifierProvider<ScrapeStatusNotifier, ScrapeStatus?>(
      ScrapeStatusNotifier.new,
    );

class ScrapeStatusNotifier extends Notifier<ScrapeStatus?> {
  @override
  ScrapeStatus? build() => null;

  void apply(ScrapeStatus? value) => state = value;
}

/// Library/scraper settings (TMDB key presence, paths, NFO options).
final scrapeSettingsProvider = FutureProvider.autoDispose<ScrapeSettings>((
  ref,
) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/library/settings');
  return ScrapeSettings.fromJson(json);
}, dependencies: [apiClientProvider, sessionProvider]);

/// The tail of the daemon log for the About page.
final logProvider = FutureProvider.autoDispose<String>((ref) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/log?lines=200');
  return json['text'] as String? ?? '';
}, dependencies: [apiClientProvider, sessionProvider]);

/// Movies/series filtered by match state. An empty [state] means all states;
/// otherwise it is one of `unmatched`, `auto`, `manual`, `failed`.
final scrapeItemsProvider = FutureProvider.autoDispose
    .family<List<UnmatchedItem>, String>((ref, state) async {
      final json = await ref
          .watch(apiClientProvider)
          .get<Map<String, dynamic>>(
            'api/scrape/items',
            query: {'state': state, 'limit': 100},
          );
      final raw = json['items'];
      return raw is List
          ? raw
                .whereType<Map<String, dynamic>>()
                .map(UnmatchedItem.fromJson)
                .where((item) => item.id > 0)
                .toList()
          : const [];
    }, dependencies: [apiClientProvider, sessionProvider]);

/// Assistants found on this machine and the skill state of each. The daemon
/// lists nothing while `agent.skills.enabled` is off.
final agentSkillsProvider = FutureProvider.autoDispose<AgentSkills>((
  ref,
) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/agent/skills');
  return AgentSkills.fromJson(json);
}, dependencies: [apiClientProvider, sessionProvider]);

/// The address another device should dial for the LAN endpoint. A provider so
/// a test can pin it instead of reading the machine's real interfaces.
final lanAddressProbeProvider = Provider<Future<String> Function()>(
  (ref) => detectLanAddress,
);

/// TMDB search results for the manual match dialog.
final scrapeSearchProvider = FutureProvider.autoDispose
    .family<List<ScrapeHit>, String>((ref, query) async {
      final q = query.trim();
      if (q.isEmpty) return const [];
      final json = await ref
          .watch(apiClientProvider)
          .get<Map<String, dynamic>>('api/scrape/search', query: {'q': q});
      final raw = json['items'];
      return raw is List
          ? raw
                .whereType<Map<String, dynamic>>()
                .map(ScrapeHit.fromJson)
                .toList()
          : const [];
    }, dependencies: [apiClientProvider, sessionProvider]);

/// Folders indexed by the scraper.
final librariesProvider = FutureProvider.autoDispose<List<LibraryFolder>>((
  ref,
) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/libraries');
  final raw = json['items'];
  return raw is List
      ? raw
            .whereType<Map<String, dynamic>>()
            .map(LibraryFolder.fromJson)
            .toList()
      : const [];
}, dependencies: [apiClientProvider, sessionProvider]);

/// Trakt authorization state, fed by `trakt` events. The daemon owns the
/// device-code poll, so the shell only shows the pending code/URL and waits.
final traktStatusProvider = NotifierProvider<TraktStatusNotifier, TraktStatus?>(
  TraktStatusNotifier.new,
);

class TraktStatusNotifier extends Notifier<TraktStatus?> {
  @override
  TraktStatus? build() => null;

  void apply(TraktStatus? value) => state = value;
}

/// Bumped by `library` events so list pages refresh in place.
final libraryRevisionProvider = NotifierProvider<LibraryRevisionNotifier, int>(
  LibraryRevisionNotifier.new,
);

class LibraryRevisionNotifier extends Notifier<int> {
  @override
  int build() => 0;

  void set(int value) => state = value;
}

/// A config document pushed on the snapshot `config` event. When present the
/// settings page uses it directly; a reload notice clears it so the next read
/// fetches the file once.
final configDocProvider = NotifierProvider<ConfigDocNotifier, ConfigDocument?>(
  ConfigDocNotifier.new,
);

class ConfigDocNotifier extends Notifier<ConfigDocument?> {
  @override
  ConfigDocument? build() => null;

  void apply(ConfigDocument? value) => state = value;
}

/// The config document from `GET /api/config`, or the event snapshot.
final configProvider = FutureProvider.autoDispose<ConfigDocument>((ref) async {
  final pushed = ref.watch(configDocProvider);
  if (pushed != null) return pushed;
  final client = ref.watch(apiClientProvider);
  final json = await client.get<Map<String, dynamic>>('api/config');
  return ConfigDocument.fromJson(json);
}, dependencies: [apiClientProvider, sessionProvider]);

/// The library backend the shell reads. `auto` prefers the scraped local
/// library when it is available and falls back to the connected media server;
/// a pinned choice wins regardless of what the daemon reports.
final sourceModeProvider = NotifierProvider<SourceModeNotifier, SourceMode>(
  SourceModeNotifier.new,
);

class SourceModeNotifier extends Notifier<SourceMode> {
  @override
  SourceMode build() => SourceMode.auto;

  void set(SourceMode value) => state = value;
}

/// The listing sort for the Movies/TV pages, persisted in the daemon's SQLite
/// settings so it survives both the UI and daemon restarting.
final browseSortProvider = AsyncNotifierProvider<BrowseSortNotifier, String>(
  BrowseSortNotifier.new,
  dependencies: [apiClientProvider, sessionProvider],
);

class BrowseSortNotifier extends AsyncNotifier<String> {
  static const sorts = {
    'title',
    'updated',
    'year',
    'rating',
    'runtime',
    'lastplayed',
  };

  @override
  Future<String> build() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/local/prefs');
      final sort = json['sort'] as String? ?? 'title';
      return sorts.contains(sort) ? sort : 'title';
    } on Object {
      return 'title';
    }
  }

  Future<void> set(String sort) async {
    if (!sorts.contains(sort)) return;
    state = AsyncData(sort);
    try {
      await ref
          .read(apiClientProvider)
          .put<void>('api/local/prefs', body: {'sort': sort});
    } on Object {
      // Keep the in-memory choice; the next launch shows the stored one.
    }
  }
}

/// Whether the shell reads the media server instead of the local library.
/// Single source of truth: the settings page labels the current source with
/// it too, so the two can never drift apart.
final useLibSourceProvider = Provider<bool>((ref) {
  final status = ref.watch(statusProvider);
  return switch (ref.watch(sourceModeProvider)) {
    SourceMode.local => false,
    SourceMode.lib => true,
    SourceMode.auto => status != null &&
        status.connected &&
        (!status.local || status.localItems == 0),
  };
}, dependencies: [statusProvider, sourceModeProvider, sessionProvider]);

/// The media source for the active library. Both backends implement the same
/// [MediaSource] contract, so pages never branch on which one is in use.
final mediaSourceProvider = Provider<MediaSource>((ref) {
  // Rebuild (and notify pages watching the source) when the server connects
  // or drops, so a page loaded while disconnected reloads once it is back.
  ref.watch(statusProvider.select((s) => s?.connected ?? false));
  final client = ref.watch(apiClientProvider);
  return ref.watch(useLibSourceProvider)
      ? LibSource(client)
      : LocalSource(
          client,
          builtinEnabled: () =>
              ref.read(statusProvider)?.playerDefault == 'builtin',
          onBuiltinSession: (session) =>
              ref.read(playerSessionProvider.notifier).open(session),
        );
}, dependencies: [apiClientProvider, useLibSourceProvider, statusProvider, sessionProvider]);

/// The source a search runs against. Unlike [mediaSourceProvider] this follows
/// the search bar's own scope: the local index by default, the media server
/// when that box is ticked, whatever the shell's global mode is.
final searchSourceProvider = Provider.family<MediaSource, bool>((
  ref,
  useServer,
) {
  final client = ref.watch(apiClientProvider);
  return useServer ? LibSource(client) : LocalSource(client);
}, dependencies: [apiClientProvider, sessionProvider]);

/// Configured direct media sources (M1). Auto-disposed so re-entering the
/// settings page always picks up changes made by the daemon.
final mediaSourcesProvider =
    FutureProvider.autoDispose<List<StoredMediaSource>>((ref) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/local/sources');
  final raw = json['sources'];
  if (raw is! List) return const [];
  return [
    for (final item in raw)
      if (item is Map) StoredMediaSource.fromJson(Map<String, dynamic>.from(item)),
  ];
}, dependencies: [apiClientProvider, sessionProvider]);

/// Saved media servers and the current selection. Read by the source picker
/// and refreshed after a runtime switch.
final embyServersProvider = FutureProvider.autoDispose<EmbyServers>((
  ref,
) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/emby/servers');
  return EmbyServers.fromJson(json);
}, dependencies: [apiClientProvider, sessionProvider]);

/// The home feed: billboard, shelves and ambience hints.
final homeFeedProvider = FutureProvider<HomeFeed>((ref) {
  // A scan or a manual match bumps the revision; the feed must follow it even
  // when the home page was unmounted while the scan ran.
  ref.watch(libraryRevisionProvider);
  return ref.watch(mediaSourceProvider).home();
}, dependencies: [mediaSourceProvider, sessionProvider]);

/// The library's unfiltered item count for one grid kind, used by the
/// "filtered / total" counter.
final browseTotalProvider = FutureProvider.autoDispose.family<int, String>((
  ref,
  kind,
) async {
  ref.watch(libraryRevisionProvider);
  final page = await ref
      .watch(mediaSourceProvider)
      .items(ItemQuery(kind: kind, limit: 1));
  return page.total ?? 0;
}, dependencies: [mediaSourceProvider, sessionProvider]);

/// Distinct certifications in the local index, for the filter dialog.
final localCertificationsProvider = FutureProvider.autoDispose
    .family<List<String>, String>((ref, kind) async {
      ref.watch(libraryRevisionProvider);
      final json = await ref
          .watch(apiClientProvider)
          .get<Map<String, dynamic>>(
            'api/local/certifications',
            query: {'kind': kind == 'tv' ? 'series' : 'movie'},
          );
      final list = json['certifications'];
      return list is List ? list.whereType<String>().toList() : const [];
    }, dependencies: [apiClientProvider, sessionProvider]);

/// Distinct genres in the local index, for the Movies/TV filter bar.
final localGenresProvider = FutureProvider.autoDispose<List<String>>((
  ref,
) async {
  ref.watch(libraryRevisionProvider);
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/local/genres');
  final list = json['genres'];
  return list is List ? list.whereType<String>().toList() : const [];
}, dependencies: [apiClientProvider, sessionProvider]);

/// Distinct genres for the active source (local index or media server), used
/// by the Movies/TV filter bar.
final sourceGenresProvider = FutureProvider.autoDispose<List<String>>((
  ref,
) async {
  ref.watch(libraryRevisionProvider);
  final fromServer = ref.watch(useLibSourceProvider);
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>(
        fromServer ? 'api/library/genres' : 'api/local/genres',
      );
  final list = json['genres'];
  return list is List ? list.whereType<String>().toList() : const [];
}, dependencies: [apiClientProvider, useLibSourceProvider, sessionProvider]);

/// Genre names with the title totals the home shelves report. Order is the
/// daemon's (most common first), so the nav picker lists promising genres
/// before the tail.
typedef GenreCount = ({String name, int count});

final localGenreCountsProvider = FutureProvider.autoDispose<List<GenreCount>>((
  ref,
) async {
  ref.watch(libraryRevisionProvider);
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/local/genres');
  final list = json['counts'];
  if (list is! List) return const [];
  return [
    for (final e in list.whereType<Map<String, dynamic>>())
      if ((e['name'] as String? ?? '').isNotEmpty)
        (name: e['name'] as String, count: (e['count'] as num?)?.toInt() ?? 0),
  ];
}, dependencies: [apiClientProvider, sessionProvider]);

/// Home-shelf counts for the shelf settings list: `kind` or `kind:genre` → N.
final localShelvesProvider = FutureProvider.autoDispose<Map<String, int>>((
  ref,
) async {
  ref.watch(libraryRevisionProvider);
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/local/shelves');
  final list = json['shelves'];
  final out = <String, int>{};
  if (list is List) {
    for (final e in list.whereType<Map<String, dynamic>>()) {
      final kind = e['kind'] as String? ?? '';
      final genre = e['genre'] as String?;
      final total = (e['total'] as num?)?.toInt() ?? 0;
      out[genre != null ? '$kind:$genre' : kind] = total;
    }
  }
  return out;
}, dependencies: [apiClientProvider, sessionProvider]);

/// Sibling episodes of one season for an episode detail page's "More from
/// season" shelf. Fetches the series episodes and filters client-side so both
/// the local index and a media server (which needs a season id rather than a
/// season number) work through the same MediaSource API.
final seasonEpisodesProvider = FutureProvider.autoDispose
    .family<List<MediaItem>, ({String seriesId, int season})>((ref, key) async {
      ref.watch(libraryRevisionProvider);
      final all = await ref
          .watch(mediaSourceProvider)
          .episodes(key.seriesId);
      return [
        for (final ep in all)
          if (ep.season == key.season) ep,
      ];
    }, dependencies: [mediaSourceProvider, sessionProvider]);

/// Movie collections in the library.
final collectionsProvider = FutureProvider.autoDispose<List<MediaItem>>((ref) {
  return ref.watch(mediaSourceProvider).collections();
}, dependencies: [mediaSourceProvider, sessionProvider]);

/// One collection and its movies.
final collectionProvider = FutureProvider.autoDispose
    .family<MediaCollection?, String>((ref, id) {
      return ref.watch(mediaSourceProvider).collection(id);
    }, dependencies: [mediaSourceProvider, sessionProvider]);

/// File versions, audio tracks and chapters for one item; the second tuple
/// member selects a version to probe (null = the first version).
final mediaInfoProvider = FutureProvider.autoDispose
    .family<MediaInfo, (String, String?)>((ref, key) {
      return ref.watch(mediaSourceProvider).mediaInfo(key.$1, path: key.$2);
    }, dependencies: [mediaSourceProvider, sessionProvider]);

/// Item plus episodes for one detail page. Auto-disposed so revisiting a page
/// after a scan or manual match fetches the new artwork instead of the cached
/// pre-scan detail; while mounted, the page's library listener refreshes it.
final detailProvider = FutureProvider.autoDispose
    .family<MediaDetail?, String>((ref, id) {
      return ref.watch(mediaSourceProvider).detail(id);
    }, dependencies: [mediaSourceProvider, sessionProvider]);

/// The fixed colour scheme from `ui.theme`. `MeowTheme.fromId` also maps the
/// legacy auto/light/dark values, so an old config or an older daemon still
/// lands on a valid scheme.
final effectiveThemeProvider = Provider<MeowTheme>((ref) {
  final status = ref.watch(statusProvider);
  return MeowTheme.fromId(status?.theme);
});

/// The resolved app font from `ui.font`. Only Windows honours the setting;
/// every other platform keeps its original stack. Read by the app root to
/// assemble the theme.
final appFontProvider = Provider<({String? family, List<String> fallback})>((
  ref,
) {
  final status = ref.watch(statusProvider);
  return resolveAppFont(status?.font ?? '');
});

/// The window material state: (mica active, dark). Mica only counts when the
/// config asks for it and the OS supports it, so every surface can fall back
/// to solid paper on one condition.
final windowBackdropProvider = Provider<(bool, bool, Color)>((ref) {
  final status = ref.watch(statusProvider);
  final mica = status?.backdrop == 'mica' && WindowBackdrop.isSupported;
  final scheme = ref.watch(effectiveThemeProvider);
  // The solid fallback / title-bar colour follows the selected scheme.
  final canvas = MeowTokens.forScheme(scheme).bg;
  return (mica, scheme.isDark, canvas);
});

/// Whether the shell should draw translucent surfaces over the system
/// backdrop. False on Windows 10 and every other platform.
final micaEnabledProvider = Provider<bool>(
  (ref) => ref.watch(windowBackdropProvider).$1,
);

/// True when a stage page (home/detail) is scrolled to the top, so the shell
/// can let the artwork show through a transparent top bar. Pages own the
/// scroll controller and update this; the shell only reads it.
final stageOverlayProvider = NotifierProvider<StageOverlayNotifier, bool>(
  StageOverlayNotifier.new,
);

class StageOverlayNotifier extends Notifier<bool> {
  /// Active stage pages in mount order (home or detail). Keeping a stack
  /// instead of a single boolean stops an outgoing page's disposal (which can
  /// finish after the incoming page's init during a route transition) from
  /// clearing the incoming page's overlay state.
  final Map<Object, bool> _stages = <Object, bool>{};

  @override
  bool build() => false;

  void _sync() {
    if (!ref.mounted) return;
    final value = _stages.isEmpty ? false : _stages.values.last;
    if (state != value) state = value;
  }

  /// Registers [owner] as the topmost stage page and applies its initial
  /// overlay state. Re-claiming moves the owner to the top.
  void claim(Object owner, bool over) {
    _stages.remove(owner);
    _stages[owner] = over;
    _sync();
  }

  /// Updates a mounted stage page's scroll-driven state. Updates from a page
  /// covered by a newer one are remembered for when it becomes visible again
  /// without changing the topmost state.
  void update(Object owner, bool over) {
    if (!_stages.containsKey(owner)) return;
    _stages[owner] = over;
    if (_stages.keys.last == owner) _sync();
  }

  /// Removes [owner]; the previous stage page (if any) becomes active again.
  void release(Object owner) {
    if (_stages.remove(owner) == null) return;
    _sync();
  }
}

/// The frame description, derived from the route and the config.
final pageChromeProvider = Provider.family<PageChrome, String>((ref, location) {
  final status = ref.watch(statusProvider);
  return PageChrome(
    nav: status?.nav == 'side' ? NavPosition.side : NavPosition.top,
    page: pageKindFor(location),
    brightness: ref.watch(effectiveThemeProvider).brightness,
  );
});

/// Source capabilities of the active library, used to show or hide entries.
/// Read from the source itself so an Emby/Jellyfin implementation can express
/// a different feature set instead of being inferred from `status.local`.
final sourceCapsProvider = Provider<SourceCapabilities>((ref) {
  return ref.watch(mediaSourceProvider).caps;
}, dependencies: [mediaSourceProvider, sessionProvider]);
