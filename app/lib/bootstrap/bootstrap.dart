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
  Session({
    required this.client,
    required this.baseUrl,
    required this.apiLevel,
    required this.configPath,
    this.dev = false,
  });

  final ApiClient client;

  /// Loopback base URL. Mutable: after a daemon restart or a `ui.listen`
  /// change the shell re-reads the instance record and follows the new address
  /// without being restarted itself.
  String baseUrl;
  final int apiLevel;

  /// Config file path, used to re-read the instance record on reconnect.
  final String configPath;

  /// Whether the shell was launched in development mode.
  final bool dev;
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
    this.language = 'auto',
    this.timeout = bootstrapTimeout,
    this.onLanguage,
    this.dev = false,
  });

  final String configPath;
  final int expectedApiLevel;

  /// Language used before the daemon answers. After the handshake the daemon's
  /// ui.language wins (see [connect]).
  final String language;
  final Duration timeout;
  final bool dev;

  /// Called when the daemon's ui.language is adopted, so the waiting page and
  /// error pages can switch with it instead of staying in the launch language.
  final void Function(String language)? onLanguage;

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
        // Adopt ui.language before the version check, so even the mismatch
        // page is rendered in the daemon's language.
        final daemonLanguage = status['language'] as String?;
        if (daemonLanguage != null && daemonLanguage.isNotEmpty) {
          client.language = daemonLanguage;
          onLanguage?.call(daemonLanguage);
        }
        final level = (status['api_level'] as num?)?.toInt() ?? 0;
        if (level != expectedApiLevel) {
          throw ApiLevelMismatch(expectedApiLevel, level);
        }
        return Session(
          client: client,
          baseUrl: record.url,
          apiLevel: level,
          configPath: configPath,
          dev: dev,
        );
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

/// Parses `--config <path>`, `--route <path>` and `--dev` from the command
/// line. `--dev` is set by a development daemon so the window can use the dev
/// icon and title without touching an installed release.
class LaunchArgs {
  const LaunchArgs({required this.configPath, this.route, this.dev = false});

  final String configPath;
  final String? route;
  final bool dev;

  static LaunchArgs parse(List<String> args) {
    String? config;
    String? route;
    var dev = false;
    for (var i = 0; i < args.length; i++) {
      switch (args[i]) {
        case '--config':
          if (i + 1 < args.length) config = args[++i];
        case '--route':
          if (i + 1 < args.length) route = args[++i];
        case '--dev':
          dev = true;
        case '--help':
        case '-h':
          stdout.writeln(
              'meowflix_ui --config <config path> [--route /settings] [--dev]');
          exit(0);
      }
    }
    if (config == null || config.isEmpty) {
      stderr.writeln('meowflix_ui: --config <path> is required');
      exit(2);
    }
    return LaunchArgs(configPath: config, route: route, dev: dev);
  }
}
