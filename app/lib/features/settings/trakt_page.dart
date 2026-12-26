import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/api_error.dart';
import '../../core/models/trakt.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_widgets.dart';

List<TraktConflict> _parseConflicts(Map<String, dynamic> json) {
  final raw = json['conflicts'];
  if (raw is! List) return const [];
  return raw
      .whereType<Map>()
      .map((e) => TraktConflict.fromJson(Map<String, dynamic>.from(e)))
      .toList();
}

List<TraktBackfillCandidate> _parseBackfill(Map<String, dynamic> json) {
  final raw = json['candidates'];
  if (raw is! List) return const [];
  return raw
      .whereType<Map>()
      .map(
        (e) => TraktBackfillCandidate.fromJson(Map<String, dynamic>.from(e)),
      )
      .toList();
}

String _two(int value) => value.toString().padLeft(2, '0');

String _formatTimestamp(int seconds) {
  if (seconds <= 0) return '';
  final d = DateTime.fromMillisecondsSinceEpoch(seconds * 1000);
  return '${d.year}-${_two(d.month)}-${_two(d.day)} '
      '${_two(d.hour)}:${_two(d.minute)}';
}

/// Turns an engine entity key (`movie:<tmdb>` or
/// `episode:<tmdb>:<season>:<episode>`) into a readable label.
String _entityLabel(I18n i18n, String entity) {
  final movie = RegExp(r'^movie:(\d+)$').firstMatch(entity);
  if (movie != null) {
    return i18n.t('settings.traktEntityMovie', {'id': movie.group(1)!});
  }
  final episode = RegExp(r'^episode:(\d+):(\d+):(\d+)$').firstMatch(entity);
  if (episode != null) {
    return i18n.t('settings.traktEntityEpisode', {
      'id': episode.group(1)!,
      'season': _two(int.parse(episode.group(2)!)),
      'episode': _two(int.parse(episode.group(3)!)),
    });
  }
  return entity;
}

String _formatProgressPercent(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return '0%';
  final value = double.tryParse(trimmed);
  if (value == null) return '$trimmed%';
  final rounded = (value * 100).round() / 100;
  var text = rounded.toStringAsFixed(2);
  text = text.replaceFirst(RegExp(r'\.?0+$'), '');
  return '$text%';
}

String _fieldLabel(I18n i18n, String field) {
  switch (field) {
    case 'progress':
      return i18n.t('settings.traktFieldProgress');
    case 'watched':
      return i18n.t('settings.traktFieldWatched');
    case 'rating':
      return i18n.t('settings.traktFieldRating');
  }
  return field;
}

/// Formats a canonical conflict value: progress is a completion percentage
/// (e.g. `"5"` -> `5%`), watched is watched/unwatched and rating is its
/// number or "unrated".
String _formatConflictValue(I18n i18n, String field, String raw) {
  switch (field) {
    case 'progress':
      return _formatProgressPercent(raw);
    case 'watched':
      return raw == 'true'
          ? i18n.t('settings.traktValueWatched')
          : i18n.t('settings.traktValueUnwatched');
    case 'rating':
      final v = raw.trim();
      if (v.isEmpty || v == '0') {
        return i18n.t('settings.traktValueUnrated');
      }
      return v;
  }
  return raw;
}

String _resolutionLabel(I18n i18n, String field, String resolution) {
  final key = resolution.startsWith('auto:')
      ? resolution.substring('auto:'.length)
      : resolution;
  switch (key) {
    case 'farthest':
      return i18n.t('settings.traktConflictPolicyFarthest');
    case 'local':
      return i18n.t('settings.traktConflictPolicyLocal');
    case 'remote':
      return i18n.t('settings.traktConflictPolicyRemote');
    case 'watched_wins':
      return i18n.t('settings.traktConflictPolicyWatchedWins');
    case 'ask':
      return i18n.t('settings.traktConflictPolicyAsk');
    case 'latest':
      switch (field) {
        case 'watched':
          return i18n.t('settings.traktConflictPolicyWatchedLatest');
        case 'rating':
          return i18n.t('settings.traktConflictPolicyRatingLatest');
        default:
          return i18n.t('settings.traktConflictPolicyLatest');
      }
  }
  return resolution;
}

bool _resolvedByRemote(TraktConflict conflict) {
  final resolved = conflict.resolvedValue;
  if (resolved.isNotEmpty) {
    if (resolved == conflict.remoteValue &&
        resolved != conflict.localValue) {
      return true;
    }
    if (resolved == conflict.localValue &&
        resolved != conflict.remoteValue) {
      return false;
    }
    final rn = double.tryParse(resolved);
    final ln = double.tryParse(conflict.localValue);
    final rrn = double.tryParse(conflict.remoteValue);
    if (rn != null && ln != null && rrn != null) {
      if (rn == rrn && rn != ln) return true;
      if (rn == ln && rn != rrn) return false;
    }
  }
  final choice = conflict.resolution.startsWith('auto:')
      ? conflict.resolution.substring('auto:'.length)
      : conflict.resolution;
  switch (choice) {
    case 'local':
      return false;
    case 'remote':
      return true;
    case 'farthest':
      final l = double.tryParse(conflict.localValue) ?? 0;
      final r = double.tryParse(conflict.remoteValue) ?? 0;
      return r >= l;
    case 'latest':
      return conflict.remoteAt >= conflict.localAt;
    case 'watched_wins':
      return conflict.remoteValue == 'true' &&
          conflict.localValue != 'true';
  }
  return true;
}

String _recordText(I18n i18n, TraktConflict c) {
  final local = _formatConflictValue(i18n, c.field, c.localValue);
  final remote = _formatConflictValue(i18n, c.field, c.remoteValue);
  final resolved = _formatConflictValue(i18n, c.field, c.resolvedValue);
  final winner = _resolvedByRemote(c)
      ? i18n.t('settings.traktConflictWinnerRemote')
      : i18n.t('settings.traktConflictWinnerLocal');
  final entity = _entityLabel(i18n, c.entity);
  final field = _fieldLabel(i18n, c.field);
  final policy = _resolutionLabel(i18n, c.field, c.resolution);
  if (c.field == 'progress' && local == remote && resolved == local) {
    return i18n.t('settings.traktConflictRecordSame', {
      'entity': entity,
      'field': field,
      'value': resolved,
      'winner': winner,
      'policy': policy,
    });
  }
  return i18n.t('settings.traktConflictRecord', {
    'entity': entity,
    'field': field,
    'local': local,
    'remote': remote,
    'winner': winner,
    'resolved': resolved,
    'policy': policy,
  });
}

/// Trakt authorization and two-way sync settings. The default is the built-in
/// MeowFlix Trakt application (PKCE, no Client Secret); advanced users can
/// switch to a custom Client ID. The daemon keeps the PKCE verifier and state,
/// so the auth area only opens the browser authorization URL and waits for the
/// `trakt` event. The sync section below reads `GET /api/trakt/sync` and its
/// conflicts/backfill lists once the account is connected.
String _localizedTraktError(I18n i18n, String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return '';
  final lower = trimmed.toLowerCase();
  if (lower.contains('not connected')) {
    return i18n.t('settings.traktSyncErrorNotConnected');
  }
  if (lower.contains('two-way sync is disabled') ||
      lower.contains('sync disabled')) {
    return i18n.t('settings.traktSyncErrorDisabled');
  }
  if (lower.contains('initial sync')) {
    return i18n.t('settings.traktSyncErrorInitialPending');
  }
  if (lower.contains('backing off') || lower.contains('backoff')) {
    return i18n.t('settings.traktSyncErrorBackoff');
  }
  if (lower.contains('conflict superseded') ||
      lower.contains('conflict stale')) {
    return i18n.t('settings.traktSyncErrorConflictStale');
  }
  if (lower.contains('already in progress') || lower.contains('sync busy')) {
    return i18n.t('settings.traktSyncErrorBusy');
  }
  if (lower.contains('deadline exceeded') ||
      lower.contains('timeout') ||
      lower.contains('timed out')) {
    return i18n.t('settings.traktSyncErrorTimeout');
  }
  if (lower.contains('context canceled') ||
      lower.contains('context cancelled') ||
      lower.contains('cancelled')) {
    return i18n.t('settings.traktSyncErrorCanceled');
  }
  if (lower.contains('http 401') ||
      lower.contains('http 403') ||
      lower.contains('unauthorized')) {
    return i18n.t('settings.traktSyncErrorAuth');
  }
  if (lower.contains('http 429')) {
    return i18n.t('settings.traktSyncErrorRateLimited');
  }
  if (lower.contains('dial tcp') ||
      lower.contains('no such host') ||
      lower.contains('connection refused') ||
      lower.contains('connection reset') ||
      lower.contains('tls handshake') ||
      lower.contains('network is unreachable') ||
      lower.contains('unexpected eof') ||
      lower.contains('eof')) {
    return i18n.t('settings.traktSyncErrorNetwork');
  }
  if (lower.startsWith('trakt:') || lower.startsWith('trakt sync:')) {
    return i18n.t('settings.traktSyncErrorFailed');
  }
  return trimmed;
}

class TraktSettingsPage extends ConsumerStatefulWidget {
  const TraktSettingsPage({super.key});

  @override
  ConsumerState<TraktSettingsPage> createState() => _TraktState();
}

class _TraktState extends ConsumerState<TraktSettingsPage> {
  bool _loaded = false;
  bool _saving = false;
  bool _starting = false;
  bool _useCustom = false;
  bool _waiting = false;
  bool _disconnecting = false;
  String _clientId = '';
  String _clientSecret = '';
  String _error = '';

  // Two-way sync state.
  bool _syncLoading = false;
  bool _syncLoaded = false;
  bool _syncLoadFailed = false;
  bool _savingSync = false;
  bool _runningSync = false;
  bool _previewPrompted = false;
  String _syncError = '';
  TraktSyncSettings? _settings;
  List<TraktConflict> _conflicts = const [];
  List<TraktBackfillCandidate> _backfill = const [];
  final Set<String> _resolving = {};

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _fetch();
      _maybeLoadSync();
    });
  }

  Future<void> _fetch() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/trakt/status');
      if (!mounted) return;
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
    } on Object {
      // The event snapshot usually arrives first; a failed fallback fetch is
      // not worth an error banner.
    }
    if (mounted) _maybeLoadSync();
  }

  void _maybeLoadSync() {
    final status = ref.read(traktStatusProvider);
    if (status == null || !status.connected || status.sync == null) return;
    if (_syncLoaded || _syncLoading) return;
    _loadSyncData();
  }

  Future<void> _loadSyncData() async {
    if (_syncLoaded || _syncLoading) return;
    _syncLoading = true;
    if (mounted) setState(() => _syncLoadFailed = false);
    final api = ref.read(apiClientProvider);
    try {
      final results = await Future.wait<Map<String, dynamic>>([
        api.get<Map<String, dynamic>>('api/trakt/sync'),
        api.get<Map<String, dynamic>>('api/trakt/sync/conflicts'),
        api.get<Map<String, dynamic>>('api/trakt/sync/backfill'),
      ]);
      if (!mounted) return;
      setState(() {
        _settings = TraktSyncSettings.fromJson(results[0]);
        _conflicts = _parseConflicts(results[1]);
        _backfill = _parseBackfill(results[2]);
        _syncLoaded = true;
        _syncLoadFailed = false;
      });
    } on Object {
      if (mounted) setState(() => _syncLoadFailed = true);
    } finally {
      _syncLoading = false;
    }
    if (mounted) _maybeAutoPreview();
  }

  void _resetSyncState() {
    _syncLoaded = false;
    _syncLoading = false;
    _syncLoadFailed = false;
    _previewPrompted = false;
    _syncError = '';
    _settings = null;
    _conflicts = const [];
    _backfill = const [];
  }

  /// The first sync merge must be confirmed by the user (design §8.1.1); the
  /// preview is shown once automatically when the page opens while it is
  /// still pending.
  void _maybeAutoPreview() {
    if (!mounted || _previewPrompted) return;
    final status = ref.read(traktStatusProvider);
    final settings = _settings;
    if (settings == null) return;
    if (status?.sync?.needsInitialSync != true || !settings.enabled) return;
    _previewPrompted = true;
    _openInitialPreview();
  }

  Future<void> _refreshLists() async {
    final api = ref.read(apiClientProvider);
    try {
      final json = await api.get<Map<String, dynamic>>(
        'api/trakt/sync/conflicts',
      );
      if (mounted) setState(() => _conflicts = _parseConflicts(json));
    } on Object {
      // Keep the previous list; the next action refreshes it again.
    }
    try {
      final json = await api.get<Map<String, dynamic>>(
        'api/trakt/sync/backfill',
      );
      if (mounted) setState(() => _backfill = _parseBackfill(json));
    } on Object {
      // Keep the previous list.
    }
  }

  Future<void> _refreshStatus() async {
    try {
      final json = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('api/trakt/status');
      if (!mounted) return;
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
    } on Object {
      // Status will catch up on the next daemon event.
    }
  }

  Future<void> _openInitialPreview({bool enableOnConfirm = false}) async {
    final api = ref.read(apiClientProvider);
    if (mounted) setState(() => _syncError = '');
    try {
      final json = await api.get<Map<String, dynamic>>(
        'api/trakt/sync/preview',
      );
      if (!mounted) return;
      final preview = TraktSyncPreview.fromJson(json);
      final confirmed = await showDialog<bool>(
        context: context,
        builder: (_) => _InitialPreviewDialog(preview: preview),
      );
      if (confirmed != true) {
        // Cancelling a preview that the user opened by enabling sync from the
        // off state must explicitly write enabled=false back; other toggle
        // states stay untouched.
        if (enableOnConfirm && mounted) {
          var current = _settings;
          if (current == null) {
            try {
              final freshJson = await api.get<Map<String, dynamic>>(
                'api/trakt/sync',
              );
              if (!mounted) return;
              current = TraktSyncSettings.fromJson(freshJson);
              setState(() {
                _settings = current;
                _syncLoaded = true;
                _syncLoadFailed = false;
              });
            } on Object catch (error) {
              if (mounted) {
                final message = _errorText(error);
                setState(() => _syncError = message);
                _toast(message);
              }
              return;
            }
          }
          await _putSettings(current.copyWith(enabled: false));
        }
        return;
      }
      if (!mounted) return;

      var current = _settings;
      if (current == null) {
        // The cache can be cleared while the dialog is open (e.g. a
        // disconnect event); re-read the stored settings instead of falling
        // back to defaults, so a disabled server-side setting is still
        // written back as enabled on confirm.
        final freshJson = await api.get<Map<String, dynamic>>(
          'api/trakt/sync',
        );
        if (!mounted) return;
        current = TraktSyncSettings.fromJson(freshJson);
        setState(() {
          _settings = current;
          _syncLoaded = true;
          _syncLoadFailed = false;
        });
      }
      final next = current.copyWith(enabled: true);
      if (enableOnConfirm || current.enabled != true) {
        final putJson = await api.put<Map<String, dynamic>>(
          'api/trakt/sync',
          body: next.toJson(),
        );
        if (!mounted) return;
        setState(() => _settings = TraktSyncSettings.fromJson(putJson));
      }
      final statusJson = await api.post<Map<String, dynamic>>(
        'api/trakt/sync/confirm',
      );
      if (!mounted) return;
      ref
          .read(traktStatusProvider.notifier)
          .apply(TraktStatus.fromJson(statusJson));
      await _refreshLists();
    } on Object catch (error) {
      if (!mounted) return;
      final message = _errorText(error);
      setState(() => _syncError = message);
      _toast(message);
    }
  }

  Future<bool> _putSettings(
    TraktSyncSettings next, {
    bool notify = false,
  }) async {
    if (mounted) {
      setState(() {
        _savingSync = true;
        _syncError = '';
      });
    }
    try {
      final json = await ref.read(apiClientProvider).put<Map<String, dynamic>>(
            'api/trakt/sync',
            body: next.toJson(),
          );
      if (!mounted) return false;
      setState(() => _settings = TraktSyncSettings.fromJson(json));
      if (notify) _toast(ref.read(i18nProvider).t('common.saved'));
      return true;
    } on Object catch (error) {
      if (mounted) {
        final message = _errorText(error);
        setState(() => _syncError = message);
        _toast(message);
      }
      return false;
    } finally {
      if (mounted) setState(() => _savingSync = false);
    }
  }

  Future<void> _toggleEnabled(bool value) async {
    final settings = _settings;
    if (settings == null || _savingSync) return;
    if (value) {
      final needsInitial =
          ref.read(traktStatusProvider)?.sync?.needsInitialSync ?? false;
      if (needsInitial) {
        _previewPrompted = true;
        await _openInitialPreview(enableOnConfirm: true);
        return;
      }
    }
    await _putSettings(settings.copyWith(enabled: value));
  }

  Future<void> _runSync() async {
    if (_runningSync) return;
    setState(() {
      _runningSync = true;
      _syncError = '';
    });
    try {
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/trakt/sync/run');
      if (!mounted) return;
      ref
          .read(traktStatusProvider.notifier)
          .apply(TraktStatus.fromJson(json));
      await _refreshLists();
    } on Object catch (error) {
      if (!mounted) return;
      final message = _errorText(error);
      setState(() => _syncError = message);
      _toast(message);
      await _refreshStatus();
    } finally {
      if (mounted) setState(() => _runningSync = false);
    }
  }

  Future<void> _resolveConflict(int id, String choice) async {
    final key = 'c$id';
    if (_resolving.contains(key)) return;
    setState(() {
      _resolving.add(key);
      _syncError = '';
    });
    try {
      final json = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
            'api/trakt/sync/conflicts/$id/resolve',
            body: {'choice': choice},
          );
      if (!mounted) return;
      setState(() => _conflicts = _parseConflicts(json));
      await _refreshStatus();
    } on Object catch (error) {
      if (!mounted) return;
      final message = _errorText(error);
      setState(() => _syncError = message);
      _toast(message);
    } finally {
      if (mounted) setState(() => _resolving.remove(key));
    }
  }

  Future<void> _resolveBackfill(
    TraktBackfillCandidate candidate,
    String choice,
  ) async {
    final key = 'b${candidate.libraryId}:${candidate.seriesKey}';
    if (_resolving.contains(key)) return;
    setState(() {
      _resolving.add(key);
      _syncError = '';
    });
    try {
      final series = Uri.encodeComponent(candidate.seriesKey);
      final json = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
            'api/trakt/sync/backfill/${candidate.libraryId}/$series/resolve',
            body: {'choice': choice},
          );
      if (!mounted) return;
      setState(() => _backfill = _parseBackfill(json));
      await _refreshStatus();
    } on Object catch (error) {
      if (!mounted) return;
      final message = _errorText(error);
      setState(() => _syncError = message);
      _toast(message);
    } finally {
      if (mounted) setState(() => _resolving.remove(key));
    }
  }

  void _init(TraktStatus status) {
    if (_loaded) return;
    _loaded = true;
    _clientId = status.clientId;
    _useCustom = !status.builtinAvailable || status.clientId.isNotEmpty;
  }

  void _toast(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  String _errorText(Object error) =>
      _localizedTraktError(ref.read(i18nProvider), friendlyError(error));

  bool _customSelected(TraktStatus? status) =>
      status == null ? _useCustom : (!status.builtinAvailable || _useCustom);

  /// Custom mode must never submit an empty Client ID: the daemon interprets
  /// an empty ID as "use the built-in app", which would silently override the
  /// user's explicit choice.
  bool _validateCustom(TraktStatus? status) {
    if (!_customSelected(status) || _clientId.trim().isNotEmpty) return true;
    setState(() => _error = ref.read(i18nProvider).t('settings.traktClientIdRequired'));
    return false;
  }

  Future<TraktStatus> _saveSettings({bool notify = true}) async {
    final status = ref.read(traktStatusProvider);
    final custom = _customSelected(status);
    final json = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
          'api/trakt/settings',
          body: {
            'client_id': custom ? _clientId.trim() : '',
            'client_secret': custom ? _clientSecret.trim() : '',
          },
        );
    final saved = TraktStatus.fromJson(json);
    ref.read(traktStatusProvider.notifier).apply(saved);
    _clientSecret = '';
    if (mounted) {
      setState(() {
        _error = '';
        if (saved.builtinAvailable) _useCustom = saved.clientId.isNotEmpty;
      });
    }
    if (notify) {
      _toast(ref.read(i18nProvider).t('common.saved'));
    }
    return saved;
  }

  Future<void> _save() async {
    if (!_validateCustom(ref.read(traktStatusProvider))) return;
    setState(() {
      _saving = true;
      _error = '';
    });
    try {
      await _saveSettings();
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _authorize() async {
    if (!_validateCustom(ref.read(traktStatusProvider))) return;
    setState(() {
      _starting = true;
      _waiting = false;
      _error = '';
    });
    try {
      await _saveSettings(notify: false);
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/trakt/auth/start');
      if (!mounted) return;
      final start = TraktAuthStart.fromJson(json);
      setState(() => _waiting = true);
      if (start.url.isNotEmpty) {
        final opened = await _open(start.url);
        if (mounted && !opened) setState(() => _waiting = false);
      }
    } on Object catch (error) {
      _toast('$error');
    } finally {
      if (mounted) setState(() => _starting = false);
    }
  }

  Future<void> _disconnect() async {
    if (_disconnecting) return;
    setState(() {
      _disconnecting = true;
      _error = '';
      _syncError = '';
    });
    try {
      final json = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/trakt/disconnect');
      if (!mounted) return;
      setState(() {
        _waiting = false;
        _error = '';
        _resetSyncState();
      });
      ref.read(traktStatusProvider.notifier).apply(TraktStatus.fromJson(json));
    } on Object catch (error) {
      // The daemon may have cleared the tokens before the sync metadata
      // reset failed; refresh so the page reflects the real connection state.
      await _refreshStatus();
      if (mounted) _toast(_errorText(error));
    } finally {
      if (mounted) setState(() => _disconnecting = false);
    }
  }

  Future<bool> _open(String url) async {
    if (url.isEmpty) return false;
    final uri = Uri.tryParse(url);
    if (uri == null) return false;
    try {
      return await launchUrl(uri, mode: LaunchMode.externalApplication);
    } on Object {
      return false;
    }
  }

  Future<void> _copy(String text, String done) async {
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    _toast(done);
  }

  List<(String, String)> _progressOptions(I18n i18n) => [
        ('farthest', i18n.t('settings.traktPolicyFarthest')),
        ('latest', i18n.t('settings.traktPolicyProgressLatest')),
        ('local', i18n.t('settings.traktPolicyLocal')),
        ('remote', i18n.t('settings.traktPolicyRemote')),
        ('ask', i18n.t('settings.traktPolicyAsk')),
      ];

  List<(String, String)> _watchedOptions(I18n i18n) => [
        ('watched_wins', i18n.t('settings.traktPolicyWatchedWins')),
        ('latest', i18n.t('settings.traktPolicyWatchedLatest')),
        ('local', i18n.t('settings.traktPolicyLocal')),
        ('remote', i18n.t('settings.traktPolicyRemote')),
        ('ask', i18n.t('settings.traktPolicyAsk')),
      ];

  List<(String, String)> _ratingOptions(I18n i18n) => [
        ('latest', i18n.t('settings.traktPolicyRatingLatest')),
        ('local', i18n.t('settings.traktPolicyLocal')),
        ('remote', i18n.t('settings.traktPolicyRemote')),
        ('ask', i18n.t('settings.traktPolicyAsk')),
      ];

  List<(String, String)> _backfillOptions(I18n i18n) => [
        ('ask', i18n.t('settings.traktBackfillPolicyAsk')),
        ('off', i18n.t('settings.traktBackfillPolicyOff')),
        ('local', i18n.t('settings.traktBackfillPolicyLocal')),
        ('sync', i18n.t('settings.traktBackfillPolicySync')),
      ];

  List<(int, String)> _intervalOptions(I18n i18n) => [
        (5, i18n.t('settings.traktSyncIntervalMinutes', {'n': 5})),
        (15, i18n.t('settings.traktSyncIntervalMinutes', {'n': 15})),
        (30, i18n.t('settings.traktSyncIntervalMinutes', {'n': 30})),
        (60, i18n.t('settings.traktSyncIntervalMinutes', {'n': 60})),
        (0, i18n.t('settings.traktSyncIntervalManual')),
      ];

  List<Widget> _syncSections(
    BuildContext context,
    I18n i18n,
    LumenPalette p,
    TraktSyncSummary sync,
  ) {
    final settings = _settings;
    final errorText = _localizedTraktError(
      i18n,
      _syncError.isNotEmpty ? _syncError : sync.lastError,
    );
    final pendingConflicts = _conflicts.where((c) => c.isPending).toList();
    final records = _conflicts.where((c) => !c.isPending).toList();

    Widget statusLine(String text) => Padding(
          padding: const EdgeInsets.only(bottom: LumenSpace.xxs),
          child: Text(text, style: SettingsText.body(context)),
        );

    final syncChildren = <Widget>[
      IgnorePointer(
        key: const Key('traktSyncEnableGuard'),
        ignoring: settings == null,
        child: Opacity(
          opacity: settings == null ? 0.55 : 1,
          child: SettingsToggle(
            key: const Key('traktSyncEnabled'),
            label: i18n.t('settings.traktSyncEnable'),
            helper: i18n.t('settings.traktSyncEnableHint'),
            value: settings?.enabled ?? sync.enabled,
            onChanged: (value) {
              if (settings == null || _savingSync) return;
              _toggleEnabled(value);
            },
          ),
        ),
      ),
      if (settings == null)
        SettingsBlock(
          children: [
            Text(
              _syncLoadFailed
                  ? i18n.t('common.loadFailed')
                  : i18n.t('settings.traktSyncLoading'),
              style: SettingsText.secondary(context),
            ),
            if (_syncLoadFailed) ...[
              const SizedBox(height: LumenSpace.sm),
              Align(
                alignment: Alignment.centerLeft,
                child: LumenButton(
                  key: const Key('traktSyncRetry'),
                  label: i18n.t('common.retry'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  onPressed: _syncLoading ? null : _loadSyncData,
                ),
              ),
            ],
          ],
        )
      else ...[
        SettingsField(
          label: i18n.t('settings.traktSyncInterval'),
          child: SettingsSelect<int>(
            key: const Key('traktSyncInterval'),
            value: settings.intervalMinutes,
            options: _intervalOptions(i18n),
            onChanged: (v) => setState(
              () => _settings = settings.copyWith(intervalMinutes: v),
            ),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.traktSyncProgressPolicy'),
          child: SettingsSelect<String>(
            key: const Key('traktSyncProgress'),
            value: settings.progressPolicy,
            options: _progressOptions(i18n),
            onChanged: (v) => setState(
              () => _settings = settings.copyWith(progressPolicy: v),
            ),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.traktSyncWatchedPolicy'),
          child: SettingsSelect<String>(
            key: const Key('traktSyncWatched'),
            value: settings.watchedPolicy,
            options: _watchedOptions(i18n),
            onChanged: (v) => setState(
              () => _settings = settings.copyWith(watchedPolicy: v),
            ),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.traktSyncRatingPolicy'),
          child: SettingsSelect<String>(
            key: const Key('traktSyncRating'),
            value: settings.ratingPolicy,
            options: _ratingOptions(i18n),
            onChanged: (v) => setState(
              () => _settings = settings.copyWith(ratingPolicy: v),
            ),
          ),
        ),
        SettingsToggle(
          key: const Key('traktSyncRealtimeStatus'),
          label: i18n.t('settings.traktSyncRealtimeStatus'),
          helper: i18n.t('settings.traktSyncRealtimeStatusHint'),
          value: settings.realtimeStatus,
          onChanged: (v) => setState(
            () => _settings = settings.copyWith(realtimeStatus: v),
          ),
        ),
        SettingsToggle(
          key: const Key('traktSyncEmbyWatchSync'),
          label: i18n.t('settings.traktEmbyWatchSync'),
          helper: i18n.t('settings.traktEmbyWatchSyncHint'),
          value: settings.embyWatchSync,
          onChanged: (v) => setState(
            () => _settings = settings.copyWith(embyWatchSync: v),
          ),
        ),
        SettingsToggle(
          key: const Key('traktSyncAllowReset'),
          label: i18n.t('settings.traktSyncAllowReset'),
          value: settings.allowReset,
          onChanged: (v) => setState(
            () => _settings = settings.copyWith(allowReset: v),
          ),
        ),
        SettingsField(
          label: i18n.t('settings.traktSyncSeriesBackfill'),
          child: SettingsSelect<String>(
            key: const Key('traktSyncBackfill'),
            value: settings.seriesBackfill,
            options: _backfillOptions(i18n),
            onChanged: (v) => setState(
              () => _settings = settings.copyWith(seriesBackfill: v),
            ),
          ),
        ),
        SettingsActions(
          children: [
            LumenButton(
              key: const Key('traktSyncSave'),
              label: i18n.t('common.save'),
              size: LumenButtonSize.medium,
              loading: _savingSync,
              onPressed: _savingSync
                  ? null
                  : () => _putSettings(_settings!, notify: true),
            ),
          ],
        ),
      ],
      SettingsBlock(
        children: [
          statusLine(
            sync.lastSyncAt > 0
                ? i18n.t('settings.traktSyncLast', {
                    'time': _formatTimestamp(sync.lastSyncAt),
                  })
                : i18n.t('settings.traktSyncLast', {
                    'time': i18n.t('settings.traktSyncNever'),
                  }),
          ),
          statusLine(i18n.t('settings.traktSyncPending', {'n': sync.pending})),
          statusLine(
            i18n.t('settings.traktSyncPendingConflicts', {
              'n': sync.pendingConflicts,
            }),
          ),
          if (sync.syncing || _runningSync)
            statusLine(i18n.t('settings.traktSyncSyncing')),
          if (sync.nextRetryAt > 0)
            statusLine(
              i18n.t('settings.traktSyncNextRetry', {
                'time': _formatTimestamp(sync.nextRetryAt),
              }),
            ),
          if (sync.needsInitialSync)
            Padding(
              padding: const EdgeInsets.only(top: LumenSpace.xs),
              child: Text(
                i18n.t('settings.traktSyncInitialPending'),
                style: SettingsText.secondary(context).copyWith(
                  color: p.warning,
                ),
              ),
            ),
          const SizedBox(height: LumenSpace.sm),
          SettingsActions(
            children: [
              LumenButton(
                key: const Key('traktSyncRun'),
                label: i18n.t('settings.traktSyncRun'),
                icon: Icons.sync,
                size: LumenButtonSize.medium,
                loading: _runningSync,
                onPressed: _runningSync || _disconnecting ? null : _runSync,
              ),
              if (sync.needsInitialSync)
                LumenButton(
                  key: const Key('traktSyncPreviewButton'),
                  label: i18n.t('settings.traktSyncPreviewButton'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  onPressed: settings == null || _runningSync || _disconnecting
                      ? null
                      : _openInitialPreview,
                ),
            ],
          ),
        ],
      ),
      if (errorText.isNotEmpty)
        KeyedSubtree(
          key: const Key('traktSyncError'),
          child: SettingsNotice(text: errorText, error: true),
        ),
    ];

    LumenButton action(
      TraktConflict c,
      String choice,
      String keySuffix,
      String label,
      LumenButtonVariant variant,
    ) =>
        LumenButton(
          key: Key('traktConflict-${c.id}-$keySuffix'),
          label: label,
          variant: variant,
          size: LumenButtonSize.medium,
          onPressed: _resolving.contains('c${c.id}')
              ? null
              : () => _resolveConflict(c.id, choice),
        );

    Widget conflictRow(TraktConflict c) => SettingsBlock(
          children: [
            Text(
              '${_entityLabel(i18n, c.entity)} · ${_fieldLabel(i18n, c.field)}',
              style: SettingsText.label(context),
            ),
            const SizedBox(height: LumenSpace.xs),
            Text(
              i18n.t('settings.traktConflictLocalLine', {
                'value': _formatConflictValue(i18n, c.field, c.localValue),
                'time': c.localAt > 0 ? _formatTimestamp(c.localAt) : '—',
              }),
              style: SettingsText.body(context),
            ),
            Text(
              i18n.t('settings.traktConflictRemoteLine', {
                'value': _formatConflictValue(i18n, c.field, c.remoteValue),
                'time': c.remoteAt > 0 ? _formatTimestamp(c.remoteAt) : '—',
              }),
              style: SettingsText.body(context),
            ),
            const SizedBox(height: LumenSpace.sm),
            Wrap(
              spacing: LumenSpace.sm,
              runSpacing: LumenSpace.sm,
              children: [
                action(
                  c,
                  'local',
                  'local',
                  i18n.t('settings.traktConflictUseLocal'),
                  LumenButtonVariant.secondary,
                ),
                action(
                  c,
                  'remote',
                  'remote',
                  i18n.t('settings.traktConflictUseRemote'),
                  LumenButtonVariant.secondary,
                ),
                action(
                  c,
                  'farthest',
                  'farthest',
                  i18n.t('settings.traktConflictUseFarthest'),
                  LumenButtonVariant.secondary,
                ),
                action(
                  c,
                  'latest',
                  'latest',
                  i18n.t('settings.traktConflictUseLatest'),
                  LumenButtonVariant.secondary,
                ),
              ],
            ),
          ],
        );

    return [
      SettingsSection(
        title: i18n.t('settings.traktSync'),
        children: syncChildren,
      ),
      if (pendingConflicts.isNotEmpty)
        SettingsSection(
          title: i18n.t('settings.traktSyncConflictsTitle'),
          children: [
            for (final c in pendingConflicts) conflictRow(c),
          ],
        ),
      if (records.isNotEmpty)
        SettingsSection(
          title: i18n.t('settings.traktSyncRecordsTitle'),
          children: [
            SettingsBlock(
              children: [
                for (final c in records.take(20))
                  Padding(
                    padding: const EdgeInsets.only(bottom: LumenSpace.xs),
                    child: Text(
                      _recordText(i18n, c),
                      style: SettingsText.secondary(context),
                    ),
                  ),
              ],
            ),
          ],
        ),
      if (_backfill.isNotEmpty)
        SettingsSection(
          title: i18n.t('settings.traktSyncBackfillTitle'),
          children: [
            for (final c in _backfill)
              SettingsBlock(
                children: [
                  Text(
                    i18n.t('settings.traktBackfillLine', {
                      'series': c.seriesKey,
                      'season': _two(c.watermarkSeason),
                      'episode': _two(c.watermarkEpisode),
                      'n': c.earlier.length,
                    }),
                    style: SettingsText.label(context),
                  ),
                  if (c.seriesTmdb <= 0 || c.skipped > 0) ...[
                    const SizedBox(height: LumenSpace.xs),
                    Text(
                      c.seriesTmdb <= 0
                          ? i18n.t('settings.traktBackfillUnmapped')
                          : i18n.t('settings.traktBackfillSkipped', {
                              'n': c.skipped,
                            }),
                      style: SettingsText.secondary(context).copyWith(
                        color: p.warning,
                      ),
                    ),
                  ],
                  const SizedBox(height: LumenSpace.sm),
                  Wrap(
                    spacing: LumenSpace.sm,
                    runSpacing: LumenSpace.sm,
                    children: [
                      LumenButton(
                        key: Key(
                          'traktBackfill-${c.libraryId}-${c.seriesKey}-local',
                        ),
                        label: i18n.t('settings.traktBackfillActionLocal'),
                        variant: LumenButtonVariant.secondary,
                        size: LumenButtonSize.medium,
                        onPressed: _resolving
                                .contains('b${c.libraryId}:${c.seriesKey}')
                            ? null
                            : () => _resolveBackfill(c, 'local'),
                      ),
                      LumenButton(
                        key: Key(
                          'traktBackfill-${c.libraryId}-${c.seriesKey}-sync',
                        ),
                        label: i18n.t('settings.traktBackfillActionSync'),
                        size: LumenButtonSize.medium,
                        onPressed: _resolving
                                .contains('b${c.libraryId}:${c.seriesKey}')
                            ? null
                            : () => _resolveBackfill(c, 'sync'),
                      ),
                      LumenButton(
                        key: Key(
                          'traktBackfill-${c.libraryId}-${c.seriesKey}-dismiss',
                        ),
                        label: i18n.t('settings.traktBackfillActionDismiss'),
                        variant: LumenButtonVariant.ghost,
                        size: LumenButtonSize.medium,
                        onPressed: _resolving
                                .contains('b${c.libraryId}:${c.seriesKey}')
                            ? null
                            : () => _resolveBackfill(c, 'dismiss'),
                      ),
                    ],
                  ),
                ],
              ),
          ],
        ),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final status = ref.watch(traktStatusProvider);
    ref.listen<TraktStatus?>(traktStatusProvider, (previous, next) {
      if (next == null) return;
      if (!next.connected || next.sync == null) {
        // Disconnect (or losing the local library) drops the cached lists so
        // the next connection starts from a fresh preview.
        if (_syncLoaded || _settings != null) {
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (!mounted) return;
            setState(_resetSyncState);
          });
        }
        return;
      }
      if (!_syncLoaded && !_syncLoading && !_syncLoadFailed) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) _maybeLoadSync();
        });
      }
    });
    if (status == null) {
      return const Center(
        child: SizedBox(
          width: 22,
          height: 22,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      );
    }
    _init(status);

    final connected = status.connected;
    final useCustom = !status.builtinAvailable || _useCustom;
    final waiting = !connected && _waiting;
    final redirectUri = status.redirectUri.isNotEmpty
        ? status.redirectUri
        : defaultTraktRedirectUri;

    Widget stateIcon(IconData icon, Color color) =>
        Icon(icon, size: 16, color: color);

    return SettingsScroll(
      children: [
        SettingsSection(
          title: i18n.t('settings.trakt'),
          children: [
            SettingsRow(
              label: i18n.t('settings.traktHint'),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  stateIcon(
                    connected ? Icons.check_circle : Icons.link_off_rounded,
                    connected ? p.success : p.textTertiary,
                  ),
                  const SizedBox(width: LumenSpace.sm),
                  Text(
                    connected
                        ? i18n.t('settings.traktConnected')
                        : i18n.t('settings.traktNotConnected'),
                    style: SettingsText.body(context).copyWith(
                      color: connected ? p.success : p.textSecondary,
                    ),
                  ),
                ],
              ),
            ),
            if (connected)
              SettingsActions(
                children: [
                  LumenButton(
                    label: i18n.t('settings.traktDisconnect'),
                    variant: LumenButtonVariant.danger,
                    size: LumenButtonSize.medium,
                    icon: Icons.link_off_rounded,
                    loading: _disconnecting,
                    onPressed: _disconnecting ? null : _disconnect,
                  ),
                ],
              )
            else ...[
              if (status.builtinAvailable)
                SettingsToggle(
                  label: i18n.t('settings.traktUseCustom'),
                  helper: useCustom
                      ? i18n.t('settings.traktUseCustomHint')
                      : i18n.t('settings.traktHint'),
                  value: _useCustom,
                  onChanged: (v) => setState(() {
                    _useCustom = v;
                    _waiting = false;
                    _error = '';
                  }),
                )
              else
                SettingsRow(
                  label: i18n.t('settings.traktCustomRequired'),
                  labelColor: p.warning,
                ),
              if (!useCustom)
                SettingsRow(
                  label: i18n.t('settings.traktBuiltinActive'),
                  child: stateIcon(
                    Icons.verified_user_outlined,
                    p.success,
                  ),
                ),
              if (useCustom) ...[
                SettingsField(
                  label: i18n.t('settings.traktClientId'),
                  child: SettingsTextField(
                    value: _clientId,
                    onChanged: (v) => setState(() {
                      _clientId = v;
                      _error = '';
                    }),
                  ),
                ),
                SettingsField(
                  label: i18n.t('settings.traktClientSecretOptional'),
                  helper: status.clientSecretSet
                      ? i18n.t('settings.traktSecretSet')
                      : i18n.t('settings.traktSecretOptionalHint'),
                  helperColor: status.clientSecretSet ? p.success : null,
                  child: SettingsTextField(
                    value: _clientSecret,
                    obscure: true,
                    onChanged: (v) => setState(() => _clientSecret = v),
                  ),
                ),
              ],
              SettingsRow(
                label: i18n.t('settings.traktRedirectUri'),
                helper: redirectUri,
                child: LumenButton(
                  label: i18n.t('settings.traktCopy'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  icon: Icons.copy,
                  onPressed: () =>
                      _copy(redirectUri, i18n.t('settings.traktCopied')),
                ),
              ),
              if (waiting)
                SettingsBlock(
                  children: [
                    Text(
                      i18n.t('settings.traktWaitingBrowser'),
                      style: SettingsText.body(context),
                    ),
                    const SizedBox(height: LumenSpace.xxs),
                    Text(
                      i18n.t('settings.traktWaitingHint'),
                      style: SettingsText.secondary(context),
                    ),
                  ],
                ),
              if (_error.isNotEmpty || status.error.isNotEmpty)
                SettingsRow(
                  label: _error.isNotEmpty ? _error : status.error,
                  labelColor: p.danger,
                ),
              SettingsActions(
                children: [
                  if (useCustom)
                    LumenButton(
                      label: i18n.t('common.save'),
                      size: LumenButtonSize.medium,
                      loading: _saving,
                      onPressed: _saving ? null : _save,
                    ),
                  LumenButton(
                    label: i18n.t('settings.traktConnect'),
                    icon: Icons.link,
                    size: LumenButtonSize.medium,
                    loading: _starting,
                    onPressed: _starting ? null : _authorize,
                  ),
                ],
              ),
            ],
          ],
        ),
        if (connected && status.sync != null)
          ..._syncSections(context, i18n, p, status.sync!),
      ],
    );
  }
}

class _InitialPreviewDialog extends ConsumerWidget {
  const _InitialPreviewDialog({required this.preview});

  final TraktSyncPreview preview;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    Widget line(String text) => Padding(
          padding: const EdgeInsets.only(bottom: LumenSpace.xs),
          child: Text(text, style: SettingsText.body(context)),
        );
    return AlertDialog(
      title: Text(i18n.t('settings.traktSyncPreview')),
      content: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              line(i18n.t('settings.traktSyncPreviewWatchedRemote', {
                'n': preview.watchedRemote,
              })),
              line(i18n.t('settings.traktSyncPreviewWatchedLocal', {
                'n': preview.watchedLocal,
              })),
              line(i18n.t('settings.traktSyncPreviewProgressConflicts', {
                'n': preview.progressConflicts,
              })),
              line(i18n.t('settings.traktSyncPreviewRatingConflicts', {
                'n': preview.ratingConflicts,
              })),
              line(i18n.t('settings.traktSyncPreviewUnmatched', {
                'n': preview.unmatched,
              })),
              line(i18n.t('settings.traktSyncPreviewBackfill', {
                'series': preview.backfillSeries,
                'episodes': preview.backfillEpisodes,
              })),
              if (preview.examples.isNotEmpty) ...[
                const SizedBox(height: LumenSpace.sm),
                Text(
                  i18n.t('settings.traktSyncPreviewExamples'),
                  style: SettingsText.label(context),
                ),
                for (final example in preview.examples)
                  Padding(
                    padding: const EdgeInsets.only(top: LumenSpace.xxs),
                    child: Text(
                      example,
                      style: SettingsText.secondary(context),
                    ),
                  ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: Text(i18n.t('common.cancel')),
        ),
        TextButton(
          onPressed: () => Navigator.of(context).pop(true),
          child: Text(i18n.t('settings.traktSyncConfirm')),
        ),
      ],
    );
  }
}
