import 'package:dio/dio.dart';

import '../models/api_error.dart';

/// Header carrying the launch key on `POST /api/session`.
const launchKeyHeader = 'X-MeowFlix-Launch-Key';

/// Header carrying the interface language on API requests.
const langHeader = 'X-MeowFlix-Lang';

/// The loopback HTTP client. Every call goes through [request], which adds the
/// Bearer token and the language header and turns the daemon's error body into
/// an [ApiException].
class ApiClient {
  ApiClient({
    required String baseUrl,
    required this.language,
    Dio? dio,
  })  : _dio = dio ?? Dio(),
        _baseUrl = baseUrl.endsWith('/') ? baseUrl : '$baseUrl/';

  final Dio _dio;
  String _baseUrl;
  String language;
  String? _token;

  String get baseUrl => _baseUrl;
  bool get hasToken => _token != null;

  void setToken(String? token) => _token = token;

  /// Points the client at a new loopback address after the daemon moved
  /// (`ui.listen` changed). The session token and language are kept.
  void setBaseUrl(String url) {
    _baseUrl = url.endsWith('/') ? url : '$url/';
  }

  /// Exchanges the launch key for a Bearer token and returns the daemon's
  /// interface level, so a reconnect can refuse an incompatible daemon.
  Future<int> createSession(String launchKey) async {
    final resp = await _dio.post<Map<String, dynamic>>(
      '${_baseUrl}api/session',
      // The daemon rejects body-carrying methods without a JSON content type
      // (CSRF guard), so send an empty object rather than no content type.
      data: const <String, dynamic>{},
      options: Options(
        contentType: Headers.jsonContentType,
        headers: {
          launchKeyHeader: launchKey,
          langHeader: language,
        },
      ),
    );
    final token = resp.data?['token'] as String?;
    if (token == null || token.isEmpty) {
      throw ApiException(
        statusCode: resp.statusCode ?? 0,
        code: 'unauthorized',
        message: 'session response carried no token',
      );
    }
    _token = token;
    return (resp.data?['api_level'] as num?)?.toInt() ?? 0;
  }

  Future<T> get<T>(String path, {Map<String, dynamic>? query}) =>
      request<T>('GET', path, query: query);

  Future<T> post<T>(String path, {Object? body}) =>
      request<T>('POST', path, body: body);

  Future<T> put<T>(String path, {Object? body}) =>
      request<T>('PUT', path, body: body);

  Future<T> delete<T>(String path) => request<T>('DELETE', path);

  Future<T> request<T>(
    String method,
    String path, {
    Map<String, dynamic>? query,
    Object? body,
  }) async {
    // Every method the daemon expects a body on must be declared JSON: the
    // CSRF guard answers 415 otherwise, even for an empty payload.
    final jsonBody = method != 'GET' && method != 'HEAD' && method != 'DELETE';
    final Response<dynamic> resp;
    try {
      resp = await _dio.request<dynamic>(
        '$_baseUrl${path.startsWith('/') ? path.substring(1) : path}',
        queryParameters: query,
        data: jsonBody ? (body ?? const <String, dynamic>{}) : body,
        options: Options(
          method: method,
          headers: {
            langHeader: language,
            if (_token != null) 'Authorization': 'Bearer $_token',
            if (jsonBody) 'Content-Type': 'application/json',
          },
          // The daemon answers 4xx with a JSON body we want to read.
          validateStatus: (_) => true,
          responseType: ResponseType.json,
        ),
      );
    } on DioException catch (e) {
      throw TransportException(e.message ?? e.type.name);
    }

    final status = resp.statusCode ?? 0;
    if (status >= 200 && status < 300) {
      return resp.data as T;
    }
    final data = resp.data;
    final map = data is Map<String, dynamic> ? data : const <String, dynamic>{};
    throw ApiException(
      statusCode: status,
      code: map['code'] as String? ?? 'internal',
      message: map['error'] as String? ?? 'HTTP $status',
    );
  }

  /// Absolute URL for a source-relative image path.
  Uri resolve(String path) =>
      Uri.parse(path).hasScheme ? Uri.parse(path) : Uri.parse('$_baseUrl${path.replaceFirst(RegExp(r'^/'), '')}');

  Map<String, String> get authHeaders => {
        if (_token != null) 'Authorization': 'Bearer $_token',
      };

  /// The raw session token, for clients that open their own connection (the
  /// event stream).
  String? get token => _token;
}
