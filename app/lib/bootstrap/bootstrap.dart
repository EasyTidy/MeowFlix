import 'dart:async';
import 'dart:io';

import '../core/api/api_client.dart';
import '../core/models/api_error.dart';
import 'instance_record.dart';

/// How long the shell waits for the daemon to appear before giving up.
const bootstrapTimeout = Duration(seconds: 45);
const _retryDelay = Duration(milliseconds: 800);

/// The result of a successful handshake with the daemon.
class Session {
  const Session({
    required this.client,
    required this.baseUrl,
    required this.apiLevel,
  });

  final ApiClient client;
  final String baseUrl;
  final int apiLevel;
}

/// Raised when the daemon reports an interface level this build cannot use.
class ApiLevelMismatch implements Exception {
  ApiLevelMismatch(this.expected, this.actual);

  final int expected;
  final int actual;

  @override
  String toString() => 'ApiLevelMismatch: expected $expected, daemon has $actual';
}

/// Connects to the daemon: reads the instance record, exchanges the launch key
/// for a token, and checks the interface level.
///
/// Steps 1–3 of the startup sequence in
/// docs/zh-CN/06-flutter-ui-migration.md §3.3. Retries until the daemon
/// answers or [bootstrapTimeout] passes.
class Bootstrapper {
  Bootstrapper({
    required this.configPath,
    required this.expectedApiLevel,
    this.language = 'zh',
    this.timeout = bootstrapTimeout,
  });

  final String configPath;
  final int expectedApiLevel;
  final String language;
  final Duration timeout;

  /// [onWaiting] is called on every retry so the shell can show progress.
  Future<Session> connect({void Function(String reason)? onWaiting}) async {
    final deadline = DateTime.now().add(timeout);
    var lastReason = 'waiting for the daemon';
    while (DateTime.now().isBefore(deadline)) {
      final record = InstanceRecord.read(configPath);
      if (record == null || !record.hasEndpoint) {
        lastReason = record?.uiError?.isNotEmpty == true
            ? record!.uiError!
            : 'waiting for the daemon';
        onWaiting?.call(lastReason);
        await Future<void>.delayed(_retryDelay);
        continue;
      }
      final client = ApiClient(baseUrl: record.url, language: language);
      try {
        await client.createSession(record.key);
        final status = await client.get<Map<String, dynamic>>('api/status');
        final level = (status['api_level'] as num?)?.toInt() ?? 0;
        if (level != expectedApiLevel) {
          throw ApiLevelMismatch(expectedApiLevel, level);
        }
        // The daemon owns ui.language; adopt it so the handshake, the event
        // stream and every translated string agree on one value.
        final daemonLanguage = status['language'] as String?;
        if (daemonLanguage != null && daemonLanguage.isNotEmpty) {
          client.language = daemonLanguage;
        }
        return Session(client: client, baseUrl: record.url, apiLevel: level);
      } on ApiLevelMismatch {
        rethrow;
      } on TransportException catch (e) {
        lastReason = e.message;
      } on ApiException catch (e) {
        lastReason = e.message;
      }
      onWaiting?.call(lastReason);
      await Future<void>.delayed(_retryDelay);
    }
    throw TimeoutException(lastReason, timeout);
  }
}

/// Parses `--config <path>` and `--route <path>` from the command line.
class LaunchArgs {
  const LaunchArgs({required this.configPath, this.route});

  final String configPath;
  final String? route;

  static LaunchArgs parse(List<String> args) {
    String? config;
    String? route;
    for (var i = 0; i < args.length; i++) {
      switch (args[i]) {
        case '--config':
          if (i + 1 < args.length) config = args[++i];
        case '--route':
          if (i + 1 < args.length) route = args[++i];
        case '--help':
        case '-h':
          stdout.writeln('meowflix_ui --config <config path> [--route /settings]');
          exit(0);
      }
    }
    if (config == null || config.isEmpty) {
      stderr.writeln('meowflix_ui: --config <path> is required');
      exit(2);
    }
    return LaunchArgs(configPath: config, route: route);
  }
}
