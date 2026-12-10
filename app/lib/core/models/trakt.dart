/// Trakt authorization state from `GET /api/trakt/status` and the `trakt`
/// event. A pending device challenge is included while the daemon polls.
class TraktStatus {
  const TraktStatus({
    this.configured = false,
    this.connected = false,
    this.clientId = '',
    this.clientSecretSet = false,
    this.error = '',
    this.deviceCode = '',
    this.userCode = '',
    this.verificationUrl = '',
  });

  final bool configured;
  final bool connected;
  final String clientId;
  final bool clientSecretSet;
  final String error;
  final String deviceCode;
  final String userCode;
  final String verificationUrl;

  bool get pending => !connected && deviceCode.isNotEmpty;

  factory TraktStatus.fromJson(Map<String, dynamic> json) => TraktStatus(
        configured: json['configured'] as bool? ?? false,
        connected: json['connected'] as bool? ?? false,
        clientId: json['client_id'] as String? ?? '',
        clientSecretSet: json['client_secret_set'] as bool? ?? false,
        error: json['error'] as String? ?? '',
        deviceCode: json['device_code'] as String? ?? '',
        userCode: json['user_code'] as String? ?? '',
        verificationUrl: json['verification_url'] as String? ?? '',
      );
}
