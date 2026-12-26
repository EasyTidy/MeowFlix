import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/trakt.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/lumen.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/trakt_page.dart';

class _FixedTraktStatus extends TraktStatusNotifier {
  _FixedTraktStatus(this.value);

  final TraktStatus value;

  @override
  TraktStatus? build() => value;
}

class _FakeSyncClient extends ApiClient {
  _FakeSyncClient({
    required this.status,
    TraktSyncSettings? settings,
    this.preview = const TraktSyncPreview(),
    List<TraktConflict>? conflicts,
    List<TraktBackfillCandidate>? backfill,
  })  : settings = settings ?? const TraktSyncSettings(),
        conflicts = conflicts ?? [],
        backfill = backfill ?? [],
        super(baseUrl: 'http://test/', language: 'zh');

  TraktStatus status;
  TraktSyncSettings settings;
  TraktSyncPreview preview;
  List<TraktConflict> conflicts;
  List<TraktBackfillCandidate> backfill;

  /// When set, `POST /api/trakt/sync/run` waits for the completer, so tests
  /// can observe the button's loading/disabled state.
  Completer<void>? runGate;

  /// When set, `GET /api/trakt/sync` waits for the completer (loading state).
  Completer<void>? syncGetGate;

  /// Number of upcoming `GET /api/trakt/sync` calls that fail.
  int syncGetFailuresRemaining = 0;

  /// Total `GET /api/trakt/sync` calls (successful or failed).
  int syncGetCount = 0;

  /// When set, `POST /api/trakt/sync/run` throws it.
  Object? runError;

  final List<(String, Object?)> gets = [];
  final List<(String, Object?)> puts = [];
  final List<(String, Object?)> posts = [];

  TraktStatus _copyStatus({TraktSyncSummary? sync}) => TraktStatus(
        configured: status.configured,
        connected: status.connected,
        clientId: status.clientId,
        clientSecretSet: status.clientSecretSet,
        builtinAvailable: status.builtinAvailable,
        usingBuiltin: status.usingBuiltin,
        redirectUri: status.redirectUri,
        error: status.error,
        deviceCode: status.deviceCode,
        userCode: status.userCode,
        verificationUrl: status.verificationUrl,
        sync: sync ?? status.sync,
      );

  TraktSyncSummary _copySummary(
    TraktSyncSummary s, {
    bool? enabled,
    bool? syncing,
    int? lastSyncAt,
    String? lastError,
    int? pending,
    int? pendingConflicts,
    int? backfillCandidates,
    bool? needsInitialSync,
    bool? firstSyncDone,
  }) =>
      TraktSyncSummary(
        enabled: enabled ?? s.enabled,
        syncing: syncing ?? s.syncing,
        lastSyncAt: lastSyncAt ?? s.lastSyncAt,
        lastError: lastError ?? s.lastError,
        pending: pending ?? s.pending,
        pendingConflicts: pendingConflicts ?? s.pendingConflicts,
        backfillCandidates: backfillCandidates ?? s.backfillCandidates,
        needsInitialSync: needsInitialSync ?? s.needsInitialSync,
        firstSyncDone: firstSyncDone ?? s.firstSyncDone,
        nextRetryAt: s.nextRetryAt,
        backfillSkipped: s.backfillSkipped,
      );

  String _resolvedValue(TraktConflict c, String choice) {
    switch (choice) {
      case 'local':
        return c.localValue;
      case 'remote':
        return c.remoteValue;
      case 'farthest':
        final l = double.tryParse(c.localValue) ?? 0;
        final r = double.tryParse(c.remoteValue) ?? 0;
        return r >= l ? c.remoteValue : c.localValue;
      case 'latest':
        return c.remoteAt >= c.localAt ? c.remoteValue : c.localValue;
    }
    return '';
  }

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    gets.add((path, query));
    if (path == 'api/trakt/status') return status.toJson() as T;
    if (path == 'api/trakt/sync') {
      syncGetCount++;
      final gate = syncGetGate;
      if (gate != null) await gate.future;
      if (syncGetFailuresRemaining > 0) {
        syncGetFailuresRemaining--;
        throw ApiException(
          statusCode: 503,
          code: 'unavailable',
          message: 'sync settings unavailable',
        );
      }
      return settings.toJson() as T;
    }
    if (path == 'api/trakt/sync/preview') return preview.toJson() as T;
    if (path == 'api/trakt/sync/conflicts') {
      final Map<String, dynamic> out = {
        'conflicts': conflicts.map((c) => c.toJson()).toList(),
      };
      return out as T;
    }
    if (path == 'api/trakt/sync/backfill') {
      final Map<String, dynamic> out = {
        'candidates': backfill.map((c) => c.toJson()).toList(),
      };
      return out as T;
    }
    throw StateError('unexpected GET $path');
  }

  @override
  Future<T> put<T>(String path, {Object? body}) async {
    puts.add((path, body));
    if (path != 'api/trakt/sync') throw StateError('unexpected PUT $path');
    final map = Map<String, dynamic>.from(body as Map);
    settings = TraktSyncSettings.fromJson(map);
    final s = status.sync;
    if (s != null) {
      status = _copyStatus(sync: _copySummary(s, enabled: settings.enabled));
    }
    return settings.toJson() as T;
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    if (path == 'api/trakt/sync/run') {
      final gate = runGate;
      if (gate != null) await gate.future;
      final err = runError;
      if (err != null) throw err;
      final s = status.sync;
      if (s != null) {
        status = _copyStatus(
          sync: _copySummary(
            s,
            syncing: false,
            lastSyncAt: 1700000100,
            lastError: '',
            pending: 0,
            pendingConflicts: 0,
          ),
        );
      }
      return status.toJson() as T;
    }
    if (path == 'api/trakt/sync/confirm') {
      final s = status.sync;
      if (s != null) {
        status = _copyStatus(
          sync: _copySummary(
            s,
            needsInitialSync: false,
            firstSyncDone: true,
          ),
        );
      }
      return status.toJson() as T;
    }
    final conflictMatch =
        RegExp(r'^api/trakt/sync/conflicts/(\d+)/resolve$').firstMatch(path);
    if (conflictMatch != null) {
      final id = int.parse(conflictMatch.group(1)!);
      final choice =
          (body is Map ? body['choice'] : null) as String? ?? '';
      conflicts = [
        for (final c in conflicts)
          if (c.id == id)
            TraktConflict(
              id: c.id,
              entity: c.entity,
              field: c.field,
              localValue: c.localValue,
              remoteValue: c.remoteValue,
              localAt: c.localAt,
              remoteAt: c.remoteAt,
              resolution: choice,
              resolvedValue: _resolvedValue(c, choice),
              createdAt: c.createdAt,
              resolvedAt: 1700000200,
            )
          else
            c,
      ];
      final Map<String, dynamic> out = {
        'conflicts': conflicts.map((c) => c.toJson()).toList(),
      };
      return out as T;
    }
    final backfillMatch = RegExp(
      r'^api/trakt/sync/backfill/(\d+)/([^/]+)/resolve$',
    ).firstMatch(path);
    if (backfillMatch != null) {
      final lib = int.parse(backfillMatch.group(1)!);
      final series = Uri.decodeComponent(backfillMatch.group(2)!);
      backfill = backfill
          .where((c) => !(c.libraryId == lib && c.seriesKey == series))
          .toList();
      final Map<String, dynamic> out = {
        'candidates': backfill.map((c) => c.toJson()).toList(),
      };
      return out as T;
    }
    throw StateError('unexpected POST $path');
  }
}

TraktStatus _connectedStatus({
  bool needsInitialSync = false,
  String lastError = '',
  int pending = 0,
  int pendingConflicts = 0,
  int lastSyncAt = 0,
  bool syncing = false,
}) =>
    TraktStatus(
      configured: true,
      connected: true,
      builtinAvailable: true,
      usingBuiltin: true,
      redirectUri: defaultTraktRedirectUri,
      sync: TraktSyncSummary(
        enabled: true,
        syncing: syncing,
        lastSyncAt: lastSyncAt,
        lastError: lastError,
        pending: pending,
        pendingConflicts: pendingConflicts,
        needsInitialSync: needsInitialSync,
        firstSyncDone: !needsInitialSync,
      ),
    );

Future<ProviderContainer> _pump(
  WidgetTester tester,
  TraktStatus status,
  _FakeSyncClient client,
) async {
  tester.view.physicalSize = const Size(1200, 3200);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  final container = ProviderContainer(
    overrides: [
      traktStatusProvider.overrideWith(() => _FixedTraktStatus(status)),
      apiClientProvider.overrideWithValue(client),
      i18nProvider.overrideWithValue(I18n('zh')),
    ],
  );
  addTearDown(container.dispose);
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: TraktSettingsPage()),
      ),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 50));
  return container;
}

void main() {
  group('models', () {
    test('TraktStatus parses the sync summary', () {
      final status = TraktStatus.fromJson(const {
        'configured': true,
        'connected': true,
        'sync': {
          'enabled': true,
          'syncing': true,
          'last_sync_at': 1700000000,
          'last_error': 'boom',
          'pending': 4,
          'pending_conflicts': 2,
          'backfill_candidates': 1,
          'needs_initial_sync': true,
          'first_sync_done': false,
          'next_retry_at': 1700000600,
          'backfill_skipped': 5,
        },
      });
      final sync = status.sync!;
      expect(sync.enabled, isTrue);
      expect(sync.syncing, isTrue);
      expect(sync.lastSyncAt, 1700000000);
      expect(sync.lastError, 'boom');
      expect(sync.pending, 4);
      expect(sync.pendingConflicts, 2);
      expect(sync.backfillCandidates, 1);
      expect(sync.needsInitialSync, isTrue);
      expect(sync.nextRetryAt, 1700000600);
      expect(sync.backfillSkipped, 5);
    });

    test('TraktSyncSettings round-trips its JSON keys', () {
      final settings = TraktSyncSettings.fromJson(const {
        'enabled': false,
        'interval_minutes': 0,
        'progress_policy': 'latest',
        'watched_policy': 'ask',
        'rating_policy': 'remote',
        'allow_reset': false,
        'series_backfill': 'sync',
        'realtime_status': false,
        'emby_watch_sync': true,
      });
      expect(settings.enabled, isFalse);
      expect(settings.intervalMinutes, 0);
      expect(settings.progressPolicy, 'latest');
      expect(settings.watchedPolicy, 'ask');
      expect(settings.ratingPolicy, 'remote');
      expect(settings.allowReset, isFalse);
      expect(settings.seriesBackfill, 'sync');
      expect(settings.realtimeStatus, isFalse);
      expect(settings.embyWatchSync, isTrue);
      expect(settings.toJson(), {
        'enabled': false,
        'interval_minutes': 0,
        'progress_policy': 'latest',
        'watched_policy': 'ask',
        'rating_policy': 'remote',
        'allow_reset': false,
        'series_backfill': 'sync',
        'realtime_status': false,
        'emby_watch_sync': true,
      });
      expect(const TraktSyncSettings().toJson(), {
        'enabled': true,
        'interval_minutes': 15,
        'progress_policy': 'farthest',
        'watched_policy': 'watched_wins',
        'rating_policy': 'latest',
        'allow_reset': true,
        'series_backfill': 'ask',
        'realtime_status': true,
        'emby_watch_sync': false,
      });
    });

    test('preview, conflict and backfill candidates parse', () {
      final preview = TraktSyncPreview.fromJson(const {
        'watched_remote': 3,
        'watched_local': 4,
        'progress_conflicts': 1,
        'rating_conflicts': 2,
        'unmatched': 5,
        'backfill_series': 2,
        'backfill_episodes': 6,
        'examples': ['movie:1 progress'],
      });
      expect(preview.watchedRemote, 3);
      expect(preview.backfillEpisodes, 6);
      expect(preview.examples, ['movie:1 progress']);

      final conflict = TraktConflict.fromJson(const {
        'id': 7,
        'entity': 'movie:101',
        'field': 'progress',
        'local_value': '5',
        'remote_value': '10',
        'local_at': 100,
        'remote_at': 200,
        'resolution': 'pending',
        'resolved_value': '',
        'created_at': 300,
        'resolved_at': 0,
      });
      expect(conflict.isPending, isTrue);
      expect(conflict.remoteValue, '10');

      final cand = TraktBackfillCandidate.fromJson(const {
        'library_id': 3,
        'series_key': 's:show',
        'series_tmdb': 102,
        'watermark_season': 1,
        'watermark_episode': 5,
        'earlier': [11, 12, 13, 14],
        'skipped': 1,
      });
      expect(cand.libraryId, 3);
      expect(cand.seriesKey, 's:show');
      expect(cand.watermarkEpisode, 5);
      expect(cand.earlier, [11, 12, 13, 14]);
      expect(cand.skipped, 1);
    });
  });

  testWidgets('TestSyncSectionDefaults: renders sync controls with defaults', (
    tester,
  ) async {
    final status = _connectedStatus();
    final client = _FakeSyncClient(status: status);
    await _pump(tester, status, client);
    await tester.pumpAndSettle();

    expect(find.text('双向同步'), findsOneWidget);
    final enable = tester.widget<LumenSwitch>(
      find.descendant(
        of: find.byKey(const Key('traktSyncEnabled')),
        matching: find.byType(LumenSwitch),
      ),
    );
    expect(enable.value, isTrue);
    expect(find.text('每 15 分钟'), findsOneWidget);
    expect(find.text('最远进度优先'), findsOneWidget);
    expect(find.text('已看优先'), findsOneWidget);
    expect(find.text('最新评价优先'), findsOneWidget);
    expect(find.text('从头播放允许重置进度'), findsOneWidget);
    final allowReset = tester.widget<LumenSwitch>(
      find.descendant(
        of: find.byKey(const Key('traktSyncAllowReset')),
        matching: find.byType(LumenSwitch),
      ),
    );
    expect(allowReset.value, isTrue);
    expect(find.text('在 Trakt 显示正在观看'), findsOneWidget);
    final realtime = tester.widget<LumenSwitch>(
      find.descendant(
        of: find.byKey(const Key('traktSyncRealtimeStatus')),
        matching: find.byType(LumenSwitch),
      ),
    );
    expect(realtime.value, isTrue);
    expect(find.text('同步 Emby 媒体库观看记录'), findsOneWidget);
    final embyWatch = tester.widget<LumenSwitch>(
      find.descendant(
        of: find.byKey(const Key('traktSyncEmbyWatchSync')),
        matching: find.byType(LumenSwitch),
      ),
    );
    expect(embyWatch.value, isFalse);
    expect(find.text('剧集历史集补齐'), findsOneWidget);
    expect(find.text('询问'), findsOneWidget);
    // Data came from the sync endpoints.
    expect(client.gets.map((g) => g.$1), contains('api/trakt/sync'));
  });

  testWidgets('TestSyncPolicyChangeSaves: changing a policy PUTs the settings', (
    tester,
  ) async {
    final status = _connectedStatus();
    final client = _FakeSyncClient(status: status);
    await _pump(tester, status, client);
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('traktSyncProgress')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('最近播放优先').last);
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('traktSyncSave')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    final put = client.puts.single;
    expect(put.$1, 'api/trakt/sync');
    final body = Map<String, dynamic>.from(put.$2 as Map);
    expect(body['progress_policy'], 'latest');
    expect(body['enabled'], isTrue);
    expect(body['interval_minutes'], 15);
    expect(body['watched_policy'], 'watched_wins');
    expect(body['rating_policy'], 'latest');
    expect(body['allow_reset'], isTrue);
    expect(body['series_backfill'], 'ask');
    expect(body['realtime_status'], isTrue);
  });

  testWidgets('TestEmbyWatchSyncToggleSaves: enabling puts emby_watch_sync=true', (
    tester,
  ) async {
    final status = _connectedStatus();
    final client = _FakeSyncClient(status: status);
    await _pump(tester, status, client);
    await tester.pumpAndSettle();

    await tester.tap(
      find.descendant(
        of: find.byKey(const Key('traktSyncEmbyWatchSync')),
        matching: find.byType(LumenSwitch),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('traktSyncSave')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    final put = client.puts.single;
    expect(put.$1, 'api/trakt/sync');
    final body = Map<String, dynamic>.from(put.$2 as Map);
    expect(body['emby_watch_sync'], isTrue);
  });

  testWidgets(
    'TestInitialPreviewDialog: shows counts, confirm confirms, cancel sends nothing',
    (tester) async {
      final status = _connectedStatus(needsInitialSync: true);
      final client = _FakeSyncClient(
        status: status,
        preview: const TraktSyncPreview(
          watchedRemote: 3,
          watchedLocal: 4,
          progressConflicts: 1,
          ratingConflicts: 2,
          unmatched: 5,
          backfillSeries: 2,
          backfillEpisodes: 6,
          examples: ['movie:1 progress'],
        ),
      );
      await _pump(tester, status, client);
      await tester.pumpAndSettle();

      expect(find.text('首次同步预览'), findsOneWidget);
      expect(find.text('从 Trakt 拉取已看：3'), findsOneWidget);
      expect(find.text('本机待推送到 Trakt：4'), findsOneWidget);
      expect(find.text('进度冲突：1'), findsOneWidget);
      expect(find.text('评分冲突：2'), findsOneWidget);
      expect(find.text('未匹配条目：5'), findsOneWidget);
      expect(find.text('剧集补齐候选：2 部 / 6 集'), findsOneWidget);
      expect(find.text('确认'), findsOneWidget);
      expect(find.text('取消'), findsOneWidget);

      // Cancel closes the dialog and sends no write request.
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();
      expect(find.text('首次同步预览'), findsNothing);
      expect(client.puts, isEmpty);
      expect(client.posts, isEmpty);

      // Re-open from the explicit button and confirm.
      await tester.tap(find.byKey(const Key('traktSyncPreviewButton')));
      await tester.pumpAndSettle();
      expect(find.text('首次同步预览'), findsOneWidget);
      await tester.tap(find.text('确认'));
      await tester.pumpAndSettle();

      expect(
        client.posts.map((p) => p.$1),
        contains('api/trakt/sync/confirm'),
      );
      // Confirming resolves the pending initial sync and closes the dialog.
      expect(find.text('首次同步预览'), findsNothing);
    },
  );

  testWidgets(
    'enabling sync with pending initial sync previews first then confirms',
    (tester) async {
      final status = _connectedStatus(needsInitialSync: true);
      final client = _FakeSyncClient(
        status: status,
        settings: const TraktSyncSettings(enabled: false),
        preview: const TraktSyncPreview(watchedRemote: 1, watchedLocal: 2),
      );
      await _pump(tester, status, client);
      await tester.pumpAndSettle();

      // Disabled sync does not auto-open the preview.
      expect(find.text('首次同步预览'), findsNothing);
      final enableSwitch = find.descendant(
        of: find.byKey(const Key('traktSyncEnabled')),
        matching: find.byType(LumenSwitch),
      );

      await tester.tap(enableSwitch);
      await tester.pumpAndSettle();
      expect(find.text('首次同步预览'), findsOneWidget);
      expect(find.text('从 Trakt 拉取已看：1'), findsOneWidget);

      // Cancel explicitly writes enabled=false back and does not confirm.
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();
      expect(client.puts.length, 1);
      expect(client.puts.first.$1, 'api/trakt/sync');
      final cancelBody =
          Map<String, dynamic>.from(client.puts.first.$2 as Map);
      expect(cancelBody['enabled'], isFalse);
      expect(client.posts, isEmpty);
      expect(client.settings.enabled, isFalse);

      // Confirm enables sync (PUT enabled=true) and confirms the merge.
      await tester.tap(enableSwitch);
      await tester.pumpAndSettle();
      await tester.tap(find.text('确认'));
      await tester.pumpAndSettle();
      expect(client.puts.length, 2);
      expect(client.puts.last.$1, 'api/trakt/sync');
      final body = Map<String, dynamic>.from(client.puts.last.$2 as Map);
      expect(body['enabled'], isTrue);
      expect(
        client.posts.map((p) => p.$1),
        contains('api/trakt/sync/confirm'),
      );
    },
  );

  testWidgets(
    'settings loading disables the sync toggle and preview button until loaded',
    (tester) async {
      final status = _connectedStatus(needsInitialSync: true);
      final client = _FakeSyncClient(status: status);
      client.syncGetGate = Completer<void>();
      await _pump(tester, status, client);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));

      expect(find.text('正在加载同步设置…'), findsOneWidget);
      final guard = find.byKey(const Key('traktSyncEnableGuard'));
      expect(tester.widget<IgnorePointer>(guard).ignoring, isTrue);
      final enableSwitch = find.descendant(
        of: find.byKey(const Key('traktSyncEnabled')),
        matching: find.byType(LumenSwitch),
      );
      final preview = find.byKey(const Key('traktSyncPreviewButton'));
      expect(preview, findsOneWidget);
      expect(tester.widget<LumenButton>(preview).onPressed, isNull);

      // Both controls ignore taps while the settings are still loading.
      await tester.tap(enableSwitch, warnIfMissed: false);
      await tester.tap(preview, warnIfMissed: false);
      await tester.pump();
      expect(
        client.gets.where((g) => g.$1 == 'api/trakt/sync/preview'),
        isEmpty,
      );
      expect(client.puts, isEmpty);
      expect(client.posts, isEmpty);

      client.syncGetGate!.complete();
      await tester.pumpAndSettle();
      // Settings arrived; the pending initial sync opens its preview.
      expect(find.text('首次同步预览'), findsOneWidget);
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();
      expect(tester.widget<IgnorePointer>(guard).ignoring, isFalse);
      expect(tester.widget<LumenButton>(preview).onPressed, isNotNull);
    },
  );

  testWidgets(
    'settings load failure disables controls and retry recovers',
    (tester) async {
      final status = _connectedStatus(needsInitialSync: true);
      final client = _FakeSyncClient(status: status);
      client.syncGetFailuresRemaining = 1;
      await _pump(tester, status, client);
      await tester.pumpAndSettle();

      expect(find.text('加载失败'), findsOneWidget);
      expect(find.byKey(const Key('traktSyncRetry')), findsOneWidget);
      final guard = find.byKey(const Key('traktSyncEnableGuard'));
      expect(tester.widget<IgnorePointer>(guard).ignoring, isTrue);
      final preview = find.byKey(const Key('traktSyncPreviewButton'));
      expect(tester.widget<LumenButton>(preview).onPressed, isNull);

      final previewGets =
          client.gets.where((g) => g.$1 == 'api/trakt/sync/preview').length;
      await tester.tap(
        find.descendant(
          of: find.byKey(const Key('traktSyncEnabled')),
          matching: find.byType(LumenSwitch),
        ),
        warnIfMissed: false,
      );
      await tester.tap(preview, warnIfMissed: false);
      await tester.pump();
      expect(
        client.gets.where((g) => g.$1 == 'api/trakt/sync/preview').length,
        previewGets,
      );
      expect(client.puts, isEmpty);
      expect(client.posts, isEmpty);

      await tester.tap(find.byKey(const Key('traktSyncRetry')));
      await tester.pumpAndSettle();
      expect(client.syncGetCount, 2);
      // Retry loaded the settings and the pending initial sync previews.
      expect(find.text('首次同步预览'), findsOneWidget);
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();
      expect(tester.widget<IgnorePointer>(guard).ignoring, isFalse);
      expect(tester.widget<LumenButton>(preview).onPressed, isNotNull);
    },
  );

  testWidgets(
    'confirming preview refetches settings when the cache was cleared',
    (tester) async {
      final status = _connectedStatus(needsInitialSync: true);
      final client = _FakeSyncClient(status: status);
      final container = await _pump(tester, status, client);
      await tester.pumpAndSettle();
      expect(find.text('首次同步预览'), findsOneWidget);

      // A disconnect event clears the cached sync settings while the preview
      // dialog is still open; the server-side settings may be disabled.
      container.read(traktStatusProvider.notifier).apply(
            const TraktStatus(connected: false),
          );
      await tester.pumpAndSettle();
      client.settings = const TraktSyncSettings(
        enabled: false,
        intervalMinutes: 30,
        progressPolicy: 'local',
      );
      final getsBefore = client.syncGetCount;

      await tester.tap(find.text('确认'));
      await tester.pumpAndSettle();

      expect(client.syncGetCount, getsBefore + 1);
      final put = client.puts.single;
      expect(put.$1, 'api/trakt/sync');
      final body = Map<String, dynamic>.from(put.$2 as Map);
      expect(body['enabled'], isTrue);
      expect(body['interval_minutes'], 30);
      expect(body['progress_policy'], 'local');
      expect(
        client.posts.map((p) => p.$1),
        contains('api/trakt/sync/confirm'),
      );
    },
  );

  testWidgets(
    'confirming preview aborts when refetching settings fails',
    (tester) async {
      final status = _connectedStatus(needsInitialSync: true);
      final client = _FakeSyncClient(status: status);
      final container = await _pump(tester, status, client);
      await tester.pumpAndSettle();
      expect(find.text('首次同步预览'), findsOneWidget);

      container.read(traktStatusProvider.notifier).apply(
            const TraktStatus(connected: false),
          );
      await tester.pumpAndSettle();
      client.syncGetFailuresRemaining = 1;
      final getsBefore = client.syncGetCount;

      await tester.tap(find.text('确认'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));

      expect(client.syncGetCount, getsBefore + 1);
      expect(client.puts, isEmpty);
      expect(client.posts, isEmpty);
      expect(find.text('sync settings unavailable'), findsOneWidget);
    },
  );

  testWidgets(
    'TestConflictResolveButtons: pending conflict shows values and resolves remote',
    (tester) async {
      final status = _connectedStatus(pendingConflicts: 1);
      final client = _FakeSyncClient(
        status: status,
        conflicts: const [
          TraktConflict(
            id: 7,
            entity: 'movie:101',
            field: 'progress',
            localValue: '5',
            remoteValue: '10',
            localAt: 100,
            remoteAt: 200,
            resolution: 'pending',
            createdAt: 300,
          ),
          TraktConflict(
            id: 3,
            entity: 'episode:202:1:2',
            field: 'rating',
            localValue: '8',
            remoteValue: '6',
            localAt: 50,
            remoteAt: 60,
            resolution: 'auto:latest',
            resolvedValue: '8',
            createdAt: 70,
            resolvedAt: 70,
          ),
          TraktConflict(
            id: 4,
            entity: 'episode:34307:1:1',
            field: 'progress',
            localValue: '1.1004766654295788',
            remoteValue: '1.10048',
            localAt: 10,
            remoteAt: 20,
            resolution: 'auto:farthest',
            resolvedValue: '1.10048',
            createdAt: 30,
            resolvedAt: 30,
          ),
        ],
      );
      await _pump(tester, status, client);
      await tester.pumpAndSettle();

      expect(find.text('待确认冲突'), findsOneWidget);
      expect(find.textContaining('电影（TMDB 101）'), findsWidgets);
      expect(find.textContaining('本机 5%'), findsOneWidget);
      expect(find.textContaining('Trakt 10%'), findsOneWidget);
      expect(find.text('采用本机'), findsOneWidget);
      expect(find.text('采用 Trakt'), findsOneWidget);
      expect(find.text('取最远'), findsOneWidget);
      expect(find.text('取最新'), findsOneWidget);
      // The resolved record uses percent values and names the winning side.
      expect(find.textContaining('→ 采用 本机 8'), findsOneWidget);
      expect(find.textContaining('剧集 S01E02（TMDB 202）'), findsOneWidget);
      // Long float tails are trimmed and near-equal values read naturally.
      expect(
        find.textContaining(
          '剧集 S01E01（TMDB 34307） · 进度：本机与 Trakt 基本一致（1.1%）',
        ),
        findsOneWidget,
      );
      expect(find.textContaining('1.1004766654295788'), findsNothing);

      await tester.tap(find.widgetWithText(LumenButton, '采用 Trakt'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      final post = client.posts.single;
      expect(post.$1, 'api/trakt/sync/conflicts/7/resolve');
      expect(post.$2, {'choice': 'remote'});

      await tester.pumpAndSettle();
      // Pending list is gone; the record now shows the remote resolution.
      expect(find.text('待确认冲突'), findsNothing);
      expect(find.textContaining('→ 采用 Trakt 10%'), findsOneWidget);
    },
  );

  testWidgets(
    'TestBackfillActions: candidate rows call resolve with local, sync and dismiss',
    (tester) async {
      final status = _connectedStatus();
      final client = _FakeSyncClient(
        status: status,
        backfill: const [
          TraktBackfillCandidate(
            libraryId: 3,
            seriesKey: 's:show 1',
            seriesTmdb: 101,
            watermarkSeason: 1,
            watermarkEpisode: 5,
            earlier: [11, 12, 13, 14],
          ),
          TraktBackfillCandidate(
            libraryId: 3,
            seriesKey: 's:show 2',
            seriesTmdb: 102,
            watermarkSeason: 2,
            watermarkEpisode: 1,
            earlier: [21, 22],
          ),
          TraktBackfillCandidate(
            libraryId: 4,
            seriesKey: 's:unmapped',
            seriesTmdb: 0,
            watermarkSeason: 1,
            watermarkEpisode: 3,
            earlier: [31, 32],
          ),
        ],
      );
      await _pump(tester, status, client);
      await tester.pumpAndSettle();

      expect(find.text('剧集补齐候选'), findsOneWidget);
      expect(
        find.text('s:show 1 已同步到 S01E05，前面 4 集本机未看'),
        findsOneWidget,
      );
      expect(find.text('未匹配 TMDB，无法推送到 Trakt，仅可本地标记'), findsOneWidget);
      expect(find.text('仅本地标记'), findsNWidgets(3));
      expect(find.text('标记并同步'), findsNWidgets(3));
      expect(find.text('忽略'), findsNWidgets(3));

      await tester.tap(find.byKey(const Key('traktBackfill-3-s:show 1-local')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(client.posts.last.$1,
          'api/trakt/sync/backfill/3/s%3Ashow%201/resolve');
      expect(client.posts.last.$2, {'choice': 'local'});
      await tester.pumpAndSettle();
      expect(
        find.text('s:show 1 已同步到 S01E05，前面 4 集本机未看'),
        findsNothing,
      );

      await tester.tap(find.byKey(const Key('traktBackfill-3-s:show 2-sync')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(client.posts.last.$1,
          'api/trakt/sync/backfill/3/s%3Ashow%202/resolve');
      expect(client.posts.last.$2, {'choice': 'sync'});
      await tester.pumpAndSettle();

      await tester
          .tap(find.byKey(const Key('traktBackfill-4-s:unmapped-dismiss')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(client.posts.last.$1,
          'api/trakt/sync/backfill/4/s%3Aunmapped/resolve');
      expect(client.posts.last.$2, {'choice': 'dismiss'});
      await tester.pumpAndSettle();
      expect(find.text('剧集补齐候选'), findsNothing);
    },
  );

  testWidgets(
    'TestSyncStatusError_zh: last error uses error style and run shows loading',
    (tester) async {
      final status = _connectedStatus(
        lastError: '同步失败：网络错误',
        pending: 2,
        lastSyncAt: 1700000000,
      );
      final client = _FakeSyncClient(status: status);
      await _pump(tester, status, client);
      await tester.pumpAndSettle();

      expect(find.text('待推送：2'), findsOneWidget);
      expect(find.textContaining('上次同步：'), findsOneWidget);

      final errorFinder = find.byKey(const Key('traktSyncError'));
      expect(errorFinder, findsOneWidget);
      final errorText = find.descendant(
        of: errorFinder,
        matching: find.text('同步失败：网络错误'),
      );
      expect(errorText, findsOneWidget);
      final context = tester.element(errorText);
      expect(
        tester.widget<Text>(errorText).style?.color,
        LumenPalette.of(context).danger,
      );

      // Immediate sync: loading + disabled while the request is in flight.
      client.runGate = Completer<void>();
      final runButton = find.widgetWithText(LumenButton, '立即同步');
      await tester.tap(runButton);
      await tester.pump();
      expect(tester.widget<LumenButton>(runButton).loading, isTrue);
      expect(tester.widget<LumenButton>(runButton).onPressed, isNull);

      await tester.tap(runButton, warnIfMissed: false);
      await tester.pump();
      expect(
        client.posts.where((p) => p.$1 == 'api/trakt/sync/run').length,
        1,
      );

      client.runGate!.complete();
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(tester.widget<LumenButton>(runButton).loading, isFalse);
      expect(tester.widget<LumenButton>(runButton).onPressed, isNotNull);
      // The fresh status (last_error cleared) replaced the stale error.
      expect(find.text('同步失败：网络错误'), findsNothing);
    },
  );

  testWidgets('sync run API errors show the daemon message', (tester) async {
    final status = _connectedStatus(lastSyncAt: 1700000000);
    final client = _FakeSyncClient(status: status);
    await _pump(tester, status, client);
    await tester.pumpAndSettle();

    client.runError = ApiException(
      statusCode: 503,
      code: 'sync_backoff',
      message: '同步退避中，请稍后再试',
    );
    await tester.tap(find.widgetWithText(LumenButton, '立即同步'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    final errorFinder = find.byKey(const Key('traktSyncError'));
    expect(errorFinder, findsOneWidget);
    expect(
      find.descendant(
        of: errorFinder,
        matching: find.text('同步退避中，请稍后再试'),
      ),
      findsOneWidget,
    );
    expect(tester.widget<LumenButton>(find.widgetWithText(LumenButton, '立即同步')).loading,
        isFalse);
  });
}
