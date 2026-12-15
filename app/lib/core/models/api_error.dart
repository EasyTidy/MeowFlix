/// A failed `/api/*` call. [code] is the machine-readable value the daemon
/// sends in `{"error": …, "code": …}`; branch on it, show [message].
class ApiException implements Exception {
  ApiException({
    required this.statusCode,
    required this.code,
    required this.message,
  });

  final int statusCode;
  final String code;
  final String message;

  /// The daemon restarted or the session expired; the shell must reconnect.
  bool get isUnauthorized => statusCode == 401 || code == 'unauthorized';

  /// The config file changed since it was loaded (409 config_conflict).
  bool get isConfigConflict =>
      statusCode == 409 || code == 'config_conflict';

  @override
  String toString() => 'ApiException($statusCode $code): $message';
}

/// A transport failure: the daemon is not listening, the connection dropped,
/// or the request timed out.
class TransportException implements Exception {
  TransportException(this.message);

  final String message;

  @override
  String toString() => 'TransportException: $message';
}

/// The message to show to the user for any thrown request error: an
/// ApiException already carries the daemon's localized explanation, so the
/// "ApiException(422 invalid):" wrapper stays out of the UI.
String friendlyError(Object error) =>
    error is ApiException ? error.message : '$error';
