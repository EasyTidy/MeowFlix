import '../../core/api/api_client.dart';
import '../../core/models/config_doc.dart';
import '../../core/models/emby_server.dart';
import '../../core/models/status.dart';
import '../settings/server_connection.dart';

/// Called once at bootstrap, not on navigation or SSE reconnects.
Future<String> onboardingRoute(ApiClient api, String route) async {
  if (route != '/settings' && route != '/home') return route;
  try {
    final data = await api
        .get<Map<String, dynamic>>('api/onboarding')
        .timeout(const Duration(seconds: 2));
    if (data['state'] == 'pending') {
      return route == '/home' ? '/onboarding?from=home' : '/onboarding';
    }
  } on Object {
    /* Older daemons and unavailable stores keep the original route. */
  }
  return route;
}

Uri? serverWebUri(String address) {
  final uri = Uri.tryParse(address);
  if (uri == null ||
      !['http', 'https'].contains(uri.scheme) ||
      uri.host.isEmpty ||
      uri.userInfo.isNotEmpty ||
      uri.hasQuery ||
      uri.hasFragment) {
    return null;
  }
  return uri;
}

EmbyServer? activeServer(EmbyServers data) {
  if (data.currentId == 0 && data.activeId == 0 && data.configServer != null) {
    return data.configServer;
  }
  return data.selected ?? data.configServer;
}

class OnboardingController {
  const OnboardingController(this.api);
  final ApiClient api;

  Future<void> mark(String state) async {
    await api
        .put<void>('api/onboarding', body: {'state': state})
        .timeout(const Duration(seconds: 3));
  }

  Future<EmbyServer?> _existing() async => activeServer(
    EmbyServers.fromJson(
      await api.get<Map<String, dynamic>>('api/emby/servers'),
    ),
  );

  Future<void> connect(Map<String, dynamic> body) async {
    // A second window, or a response lost after the first insert, may have
    // already created the default. Never implicitly add a second server.
    if (await _existing() != null) return;
    try {
      await ServerConnection(api).add({...body, 'first_only': true});
    } on Object {
      final saved = await _existing();
      if (saved == null || saved.address != body['address']) rethrow;
    }
  }

  Future<void> selectPlayer(String driver, String? path) async {
    final doc = ConfigDocument.fromJson(
      await api.get<Map<String, dynamic>>('api/config'),
    );
    if (doc.parseError != null || doc.revision.isEmpty) {
      throw StateError('Invalid configuration');
    }
    await api.put<void>(
      'api/config',
      body: {
        'revision': doc.revision,
        'players': {
          'cast': driver,
          if (path != null) 'exe': {driver: path},
        },
      },
    );
  }
}

/// Baseline is taken on entry. A reconnect cannot reuse an old success.
class CastVerification {
  CastVerification(CastStatus? initial)
    : _session = initial?.session,
      _baseline = initial?.attempt ?? 0;
  int? _session;
  int _baseline;
  bool observe(CastStatus? status) {
    if (status == null || !status.ready) {
      _session = null;
      _baseline = 0;
      return false;
    }
    if (_session != status.session) {
      _session = status.session;
      _baseline = status.attempt;
      return false;
    }
    return status.attempt > _baseline;
  }
}
