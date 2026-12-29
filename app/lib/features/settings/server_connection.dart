import '../../core/api/api_client.dart';
import '../../core/models/discovered_server.dart';

/// Shared by the server settings, discovery and first-run flow. Credentials
/// live only in the request, never in a provider or persisted UI state.
class ServerConnection {
  const ServerConnection(this.api);
  final ApiClient api;
  static const _path = 'api/emby/servers';

  static String normalize(String raw) {
    final text = raw.trim();
    if (text.isEmpty ||
        text.startsWith('http://') ||
        text.startsWith('https://')) {
      return text;
    }
    return 'http://$text';
  }

  Future<List<DiscoveredServer>> discover() async {
    final json = await api.get<Map<String, dynamic>>('$_path/discover');
    final raw = json['servers'];
    return [
      if (raw is List)
        for (final item in raw)
          if (item is Map)
            DiscoveredServer.fromJson(Map<String, dynamic>.from(item)),
    ];
  }

  /// Leave type empty for manual quick setup: the probe selects the flavor.
  Future<void> add(Map<String, dynamic> input, {bool activate = false}) async {
    final result = await api.post<Map<String, dynamic>>(
      '$_path/test',
      body: input,
    );
    final body = {...input};
    for (final key in ['name', 'username', 'type']) {
      final value = result[key];
      if (value is String && value.isNotEmpty && (body[key] ?? '') == '') {
        body[key] = value;
      }
    }
    final saved = await api.post<Map<String, dynamic>>(_path, body: body);
    final id = (saved['id'] as num?)?.toInt() ?? 0;
    if (activate && id > 0) {
      await api.post<void>('$_path/activate', body: {'id': id});
    }
  }
}
