/// One public user from a server's /Users/Public endpoint.
class ServerPublicUser {
  const ServerPublicUser({required this.name, this.hasPassword = true});

  final String name;
  final bool hasPassword;

  factory ServerPublicUser.fromJson(Map<String, dynamic> json) =>
      ServerPublicUser(
        name: json['name'] as String? ?? '',
        hasPassword: json['has_password'] as bool? ?? true,
      );
}

/// An Emby/Jellyfin server found on the local network by
/// `GET /api/emby/servers/discover`.
class DiscoveredServer {
  const DiscoveredServer({
    required this.name,
    required this.type,
    required this.address,
    this.version = '',
    this.users = const [],
    this.noAuthUser = '',
    this.needsAuth = true,
    this.skipTlsVerify = false,
  });

  final String name;
  final String type;
  final String address;
  final String version;
  final List<ServerPublicUser> users;

  /// Username of a user that needs no password; empty when everyone has one.
  final String noAuthUser;
  final bool needsAuth;
  final bool skipTlsVerify;

  bool get canConnectWithoutPassword => noAuthUser.isNotEmpty;

  factory DiscoveredServer.fromJson(Map<String, dynamic> json) {
    final rawUsers = json['users'];
    return DiscoveredServer(
      name: json['name'] as String? ?? '',
      type: json['type'] as String? ?? 'emby',
      address: json['address'] as String? ?? '',
      version: json['version'] as String? ?? '',
      users: [
        if (rawUsers is List)
          for (final u in rawUsers)
            if (u is Map)
              ServerPublicUser.fromJson(Map<String, dynamic>.from(u)),
      ],
      noAuthUser: json['no_auth_user'] as String? ?? '',
      needsAuth: json['needs_auth'] as bool? ?? true,
      skipTlsVerify: json['skip_tls_verify'] as bool? ?? false,
    );
  }
}
