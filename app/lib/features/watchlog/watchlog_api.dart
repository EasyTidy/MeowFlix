import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'watchlog_models.dart';

/// CRUD client for the local watchlog endpoints (`/api/external-watches`).
class WatchlogApi {
  WatchlogApi(this._client);

  final ApiClient _client;

  Future<WatchlogList> list(WatchlogFilter filter) async {
    final json = await _client.get<Map<String, dynamic>>(
      'api/external-watches',
      query: filter.toQuery(),
    );
    final raw = json['items'];
    final items = raw is List
        ? raw
              .whereType<Map>()
              .map((e) => ExternalWatch.fromJson(Map<String, dynamic>.from(e)))
              .toList()
        : <ExternalWatch>[];
    return WatchlogList(
      items: items,
      total: (json['total'] as num?)?.toInt() ?? items.length,
      limit: (json['limit'] as num?)?.toInt() ?? 50,
      offset: (json['offset'] as num?)?.toInt() ?? 0,
    );
  }

  Future<ExternalWatch> create(Map<String, dynamic> body) async {
    final json = await _client.post<Map<String, dynamic>>(
      'api/external-watches',
      body: body,
    );
    return ExternalWatch.fromJson(json);
  }

  Future<ExternalWatch> update(int id, Map<String, dynamic> body) async {
    final json = await _client.request<Map<String, dynamic>>(
      'PATCH',
      'api/external-watches/$id',
      body: body,
    );
    return ExternalWatch.fromJson(json);
  }

  Future<void> delete(int id) async {
    await _client.delete<void>('api/external-watches/$id');
  }
}

final watchlogApiProvider = Provider<WatchlogApi>(
  (ref) => WatchlogApi(ref.watch(apiClientProvider)),
  dependencies: [apiClientProvider, sessionProvider],
);

final watchlogListProvider = FutureProvider.autoDispose
    .family<WatchlogList, WatchlogFilter>(
      (ref, filter) async => ref.watch(watchlogApiProvider).list(filter),
      dependencies: [watchlogApiProvider],
    );
