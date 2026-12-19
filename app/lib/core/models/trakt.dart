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
      );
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
