/// One saved media server as `GET /api/emby/servers` reports it. Secrets are
/// only exposed as "set" flags, never as values.
class EmbyServer {
  const EmbyServer({
    required this.id,
    required this.name,
    this.type = 'emby',
    this.address = '',
    this.username = '',
    this.passwordSet = false,
    this.apiKeySet = false,
    this.deviceName = '',
    this.skipTlsVerify = false,
  });

  final int id;
  final String name;
  final String type;
  final String address;
  final String username;
  final bool passwordSet;
  final bool apiKeySet;
  final String deviceName;
  final bool skipTlsVerify;

  factory EmbyServer.fromJson(Map<String, dynamic> json) => EmbyServer(
        id: (json['id'] as num?)?.toInt() ?? 0,
        name: json['name'] as String? ?? '',
        type: json['type'] as String? ?? 'emby',
        address: json['address'] as String? ?? '',
        username: json['username'] as String? ?? '',
        passwordSet: json['password_set'] as bool? ?? false,
        apiKeySet: json['api_key_set'] as bool? ?? false,
        deviceName: json['device_name'] as String? ?? '',
        skipTlsVerify: json['skip_tls_verify'] as bool? ?? false,
      );
}

/// The saved server list plus both selections: `activeId` is the config
/// default, `currentId` the runtime switch (0 = follow the config).
class EmbyServers {
  const EmbyServers({
    this.servers = const [],
    this.activeId = 0,
    this.currentId = 0,
    this.configAddress = '',
    this.configName = '',
    this.configType = 'emby',
    this.configUsername = '',
    this.configPasswordSet = false,
    this.configApiKeySet = false,
    this.configDeviceName = '',
    this.configSkipTlsVerify = false,
  });

  final List<EmbyServer> servers;
  final int activeId;
  final int currentId;
  final String configAddress;

  /// Friendly name / type of the config-file server, used before it is saved.
  final String configName;
  final String configType;

  /// The config-file server's remaining fields, so the settings page can edit
  /// it through the same dialog as a saved server (secrets as "set" flags).
  final String configUsername;
  final bool configPasswordSet;
  final bool configApiKeySet;
  final String configDeviceName;
  final bool configSkipTlsVerify;

  /// The config-file server as a server object (id 0), or null when the
  /// config file does not name a server.
  EmbyServer? get configServer {
    if (configAddress.isEmpty) return null;
    return EmbyServer(
      id: 0,
      name: configName.isEmpty ? configAddress : configName,
      type: configType.isEmpty ? 'emby' : configType,
      address: configAddress,
      username: configUsername,
      passwordSet: configPasswordSet,
      apiKeySet: configApiKeySet,
      deviceName: configDeviceName,
      skipTlsVerify: configSkipTlsVerify,
    );
  }

  /// The server the daemon is actually reading from: the runtime switch wins,
  /// otherwise the config default, otherwise the first saved server.
  EmbyServer? get selected {
    for (final server in servers) {
      if (server.id == currentId) return server;
    }
    for (final server in servers) {
      if (server.id == activeId) return server;
    }
    return servers.isEmpty ? null : servers.first;
  }

  factory EmbyServers.fromJson(Map<String, dynamic> json) => EmbyServers(
        servers: (json['servers'] as List?)
                ?.whereType<Map<String, dynamic>>()
                .map(EmbyServer.fromJson)
                .toList() ??
            const [],
        activeId: (json['active_id'] as num?)?.toInt() ?? 0,
        currentId: (json['current_id'] as num?)?.toInt() ?? 0,
        configAddress: json['config_address'] as String? ?? '',
        configName: json['config_name'] as String? ?? '',
        configType: json['config_type'] as String? ?? 'emby',
        configUsername: json['config_username'] as String? ?? '',
        configPasswordSet: json['config_password_set'] as bool? ?? false,
        configApiKeySet: json['config_api_key_set'] as bool? ?? false,
        configDeviceName: json['config_device_name'] as String? ?? '',
        configSkipTlsVerify: json['config_skip_tls_verify'] as bool? ?? false,
      );
}
