/// Fixed OAuth callback handled by the Cloudflare Worker
/// (deploy/cloudflare/trakt-oauth-worker.js).
const String defaultTraktRedirectUri =
    'https://auth.meowflix.easytidy.net/oauth/trakt/callback';

/// Trakt authorization state from `GET /api/trakt/status` and the `trakt`
/// event. A pending device challenge is included while the daemon polls.
class TraktStatus {
  const TraktStatus({
    this.configured = false,
    this.connected = false,
    this.clientId = '',
    this.clientSecretSet = false,
    this.builtinAvailable = false,
    this.usingBuiltin = false,
    this.redirectUri = '',
    this.error = '',
    this.deviceCode = '',
    this.userCode = '',
    this.verificationUrl = '',
    this.sync,
  });

  final bool configured;
  final bool connected;
  final String clientId;
  final bool clientSecretSet;
  final bool builtinAvailable;
  final bool usingBuiltin;
  final String redirectUri;
  final String error;
  final String deviceCode;
  final String userCode;
  final String verificationUrl;

  /// Two-way sync summary; null when no local library is open.
  final TraktSyncSummary? sync;

  bool get pending => !connected && deviceCode.isNotEmpty;

  factory TraktStatus.fromJson(Map<String, dynamic> json) => TraktStatus(
        configured: json['configured'] as bool? ?? false,
        connected: json['connected'] as bool? ?? false,
        clientId: json['client_id'] as String? ?? '',
        clientSecretSet: json['client_secret_set'] as bool? ?? false,
        builtinAvailable: json['builtin_available'] as bool? ?? false,
        usingBuiltin: json['using_builtin'] as bool? ?? false,
        redirectUri: json['redirect_uri'] as String? ?? '',
        error: json['error'] as String? ?? '',
        deviceCode: json['device_code'] as String? ?? '',
        userCode: json['user_code'] as String? ?? '',
        verificationUrl: json['verification_url'] as String? ?? '',
        sync: json['sync'] is Map
            ? TraktSyncSummary.fromJson(
                Map<String, dynamic>.from(json['sync'] as Map),
              )
            : null,
      );

  Map<String, dynamic> toJson() => {
        'configured': configured,
        'connected': connected,
        if (clientId.isNotEmpty) 'client_id': clientId,
        'client_secret_set': clientSecretSet,
        'builtin_available': builtinAvailable,
        'using_builtin': usingBuiltin,
        'redirect_uri': redirectUri,
        if (error.isNotEmpty) 'error': error,
        if (deviceCode.isNotEmpty) 'device_code': deviceCode,
        if (userCode.isNotEmpty) 'user_code': userCode,
        if (verificationUrl.isNotEmpty) 'verification_url': verificationUrl,
        if (sync != null) 'sync': sync!.toJson(),
      };
}

/// The `sync` object of `TraktStatus` (design §8.3).
class TraktSyncSummary {
  const TraktSyncSummary({
    this.enabled = false,
    this.syncing = false,
    this.lastSyncAt = 0,
    this.lastError = '',
    this.pending = 0,
    this.pendingConflicts = 0,
    this.backfillCandidates = 0,
    this.needsInitialSync = false,
    this.firstSyncDone = false,
    this.nextRetryAt = 0,
    this.backfillSkipped = 0,
  });

  final bool enabled;
  final bool syncing;
  final int lastSyncAt;
  final String lastError;
  final int pending;
  final int pendingConflicts;
  final int backfillCandidates;
  final bool needsInitialSync;
  final bool firstSyncDone;
  final int nextRetryAt;
  final int backfillSkipped;

  factory TraktSyncSummary.fromJson(Map<String, dynamic> json) =>
      TraktSyncSummary(
        enabled: json['enabled'] as bool? ?? false,
        syncing: json['syncing'] as bool? ?? false,
        lastSyncAt: (json['last_sync_at'] as num?)?.toInt() ?? 0,
        lastError: json['last_error'] as String? ?? '',
        pending: (json['pending'] as num?)?.toInt() ?? 0,
        pendingConflicts: (json['pending_conflicts'] as num?)?.toInt() ?? 0,
        backfillCandidates: (json['backfill_candidates'] as num?)?.toInt() ?? 0,
        needsInitialSync: json['needs_initial_sync'] as bool? ?? false,
        firstSyncDone: json['first_sync_done'] as bool? ?? false,
        nextRetryAt: (json['next_retry_at'] as num?)?.toInt() ?? 0,
        backfillSkipped: (json['backfill_skipped'] as num?)?.toInt() ?? 0,
      );

  Map<String, dynamic> toJson() => {
        'enabled': enabled,
        'syncing': syncing,
        'last_sync_at': lastSyncAt,
        'last_error': lastError,
        'pending': pending,
        'pending_conflicts': pendingConflicts,
        'backfill_candidates': backfillCandidates,
        'needs_initial_sync': needsInitialSync,
        if (firstSyncDone) 'first_sync_done': firstSyncDone,
        if (nextRetryAt > 0) 'next_retry_at': nextRetryAt,
        if (backfillSkipped > 0) 'backfill_skipped': backfillSkipped,
      };
}

/// Two-way sync settings from `GET/PUT /api/trakt/sync`.
class TraktSyncSettings {
  const TraktSyncSettings({
    this.enabled = true,
    this.intervalMinutes = 15,
    this.progressPolicy = 'farthest',
    this.watchedPolicy = 'watched_wins',
    this.ratingPolicy = 'latest',
    this.allowReset = true,
    this.seriesBackfill = 'ask',
    this.realtimeStatus = true,
    this.embyWatchSync = false,
  });

  final bool enabled;
  final int intervalMinutes;
  final String progressPolicy;
  final String watchedPolicy;
  final String ratingPolicy;
  final bool allowReset;
  final String seriesBackfill;
  final bool realtimeStatus;
  final bool embyWatchSync;

  factory TraktSyncSettings.fromJson(Map<String, dynamic> json) =>
      TraktSyncSettings(
        enabled: json['enabled'] as bool? ?? true,
        intervalMinutes: (json['interval_minutes'] as num?)?.toInt() ?? 15,
        progressPolicy: json['progress_policy'] as String? ?? 'farthest',
        watchedPolicy: json['watched_policy'] as String? ?? 'watched_wins',
        ratingPolicy: json['rating_policy'] as String? ?? 'latest',
        allowReset: json['allow_reset'] as bool? ?? true,
        seriesBackfill: json['series_backfill'] as String? ?? 'ask',
        realtimeStatus: json['realtime_status'] as bool? ?? true,
        embyWatchSync: json['emby_watch_sync'] as bool? ?? false,
      );

  Map<String, dynamic> toJson() => {
        'enabled': enabled,
        'interval_minutes': intervalMinutes,
        'progress_policy': progressPolicy,
        'watched_policy': watchedPolicy,
        'rating_policy': ratingPolicy,
        'allow_reset': allowReset,
        'series_backfill': seriesBackfill,
        'realtime_status': realtimeStatus,
        'emby_watch_sync': embyWatchSync,
      };

  TraktSyncSettings copyWith({
    bool? enabled,
    int? intervalMinutes,
    String? progressPolicy,
    String? watchedPolicy,
    String? ratingPolicy,
    bool? allowReset,
    String? seriesBackfill,
    bool? realtimeStatus,
    bool? embyWatchSync,
  }) =>
      TraktSyncSettings(
        enabled: enabled ?? this.enabled,
        intervalMinutes: intervalMinutes ?? this.intervalMinutes,
        progressPolicy: progressPolicy ?? this.progressPolicy,
        watchedPolicy: watchedPolicy ?? this.watchedPolicy,
        ratingPolicy: ratingPolicy ?? this.ratingPolicy,
        allowReset: allowReset ?? this.allowReset,
        seriesBackfill: seriesBackfill ?? this.seriesBackfill,
        realtimeStatus: realtimeStatus ?? this.realtimeStatus,
        embyWatchSync: embyWatchSync ?? this.embyWatchSync,
      );
}

/// Merge summary from `GET /api/trakt/sync/preview` (design §8.3).
class TraktSyncPreview {
  const TraktSyncPreview({
    this.watchedRemote = 0,
    this.watchedLocal = 0,
    this.progressConflicts = 0,
    this.ratingConflicts = 0,
    this.unmatched = 0,
    this.backfillSeries = 0,
    this.backfillEpisodes = 0,
    this.examples = const [],
  });

  final int watchedRemote;
  final int watchedLocal;
  final int progressConflicts;
  final int ratingConflicts;
  final int unmatched;
  final int backfillSeries;
  final int backfillEpisodes;
  final List<String> examples;

  factory TraktSyncPreview.fromJson(Map<String, dynamic> json) =>
      TraktSyncPreview(
        watchedRemote: (json['watched_remote'] as num?)?.toInt() ?? 0,
        watchedLocal: (json['watched_local'] as num?)?.toInt() ?? 0,
        progressConflicts: (json['progress_conflicts'] as num?)?.toInt() ?? 0,
        ratingConflicts: (json['rating_conflicts'] as num?)?.toInt() ?? 0,
        unmatched: (json['unmatched'] as num?)?.toInt() ?? 0,
        backfillSeries: (json['backfill_series'] as num?)?.toInt() ?? 0,
        backfillEpisodes: (json['backfill_episodes'] as num?)?.toInt() ?? 0,
        examples: json['examples'] is List
            ? (json['examples'] as List).map((e) => '$e').toList()
            : const [],
      );

  Map<String, dynamic> toJson() => {
        'watched_remote': watchedRemote,
        'watched_local': watchedLocal,
        'progress_conflicts': progressConflicts,
        'rating_conflicts': ratingConflicts,
        'unmatched': unmatched,
        'backfill_series': backfillSeries,
        'backfill_episodes': backfillEpisodes,
        'examples': examples,
      };
}

/// One recorded conflict from `GET /api/trakt/sync/conflicts`. Values are
/// canonical strings: `"true"`/`"false"` (watched), a percentage (progress,
/// e.g. `"5"`) or a 1..10 integer (`"0"` = unrated).
class TraktConflict {
  const TraktConflict({
    required this.id,
    this.entity = '',
    this.field = '',
    this.localValue = '',
    this.remoteValue = '',
    this.localAt = 0,
    this.remoteAt = 0,
    this.resolution = '',
    this.resolvedValue = '',
    this.createdAt = 0,
    this.resolvedAt = 0,
  });

  final int id;
  final String entity;
  final String field;
  final String localValue;
  final String remoteValue;
  final int localAt;
  final int remoteAt;
  final String resolution;
  final String resolvedValue;
  final int createdAt;
  final int resolvedAt;

  bool get isPending => resolution == 'pending';

  factory TraktConflict.fromJson(Map<String, dynamic> json) => TraktConflict(
        id: (json['id'] as num?)?.toInt() ?? 0,
        entity: json['entity'] as String? ?? '',
        field: json['field'] as String? ?? '',
        localValue: '${json['local_value'] ?? ''}',
        remoteValue: '${json['remote_value'] ?? ''}',
        localAt: (json['local_at'] as num?)?.toInt() ?? 0,
        remoteAt: (json['remote_at'] as num?)?.toInt() ?? 0,
        resolution: json['resolution'] as String? ?? '',
        resolvedValue: '${json['resolved_value'] ?? ''}',
        createdAt: (json['created_at'] as num?)?.toInt() ?? 0,
        resolvedAt: (json['resolved_at'] as num?)?.toInt() ?? 0,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'entity': entity,
        'field': field,
        'local_value': localValue,
        'remote_value': remoteValue,
        'local_at': localAt,
        'remote_at': remoteAt,
        'resolution': resolution,
        'resolved_value': resolvedValue,
        'created_at': createdAt,
        'resolved_at': resolvedAt,
      };
}

/// A pending series-backfill candidate from `GET /api/trakt/sync/backfill`.
class TraktBackfillCandidate {
  const TraktBackfillCandidate({
    required this.libraryId,
    required this.seriesKey,
    this.seriesTmdb = 0,
    this.watermarkSeason = 0,
    this.watermarkEpisode = 0,
    this.earlier = const [],
    this.skipped = 0,
  });

  final int libraryId;
  final String seriesKey;
  final int seriesTmdb;
  final int watermarkSeason;
  final int watermarkEpisode;
  final List<int> earlier;
  final int skipped;

  factory TraktBackfillCandidate.fromJson(Map<String, dynamic> json) =>
      TraktBackfillCandidate(
        libraryId: (json['library_id'] as num?)?.toInt() ?? 0,
        seriesKey: json['series_key'] as String? ?? '',
        seriesTmdb: (json['series_tmdb'] as num?)?.toInt() ?? 0,
        watermarkSeason: (json['watermark_season'] as num?)?.toInt() ?? 0,
        watermarkEpisode: (json['watermark_episode'] as num?)?.toInt() ?? 0,
        earlier: json['earlier'] is List
            ? (json['earlier'] as List)
                .map((e) => (e as num?)?.toInt() ?? 0)
                .toList()
            : const [],
        skipped: (json['skipped'] as num?)?.toInt() ?? 0,
      );

  Map<String, dynamic> toJson() => {
        'library_id': libraryId,
        'series_key': seriesKey,
        'series_tmdb': seriesTmdb,
        'watermark_season': watermarkSeason,
        'watermark_episode': watermarkEpisode,
        'earlier': earlier,
        'skipped': skipped,
      };
}

/// Response of `POST /api/trakt/auth/start`: the browser authorization URL
/// and the fixed redirect URI registered with Trakt.
class TraktAuthStart {
  const TraktAuthStart({this.url = '', this.redirectUri = ''});

  final String url;
  final String redirectUri;

  factory TraktAuthStart.fromJson(Map<String, dynamic> json) => TraktAuthStart(
        url: json['url'] as String? ?? '',
        redirectUri: json['redirect_uri'] as String? ?? '',
      );
}
