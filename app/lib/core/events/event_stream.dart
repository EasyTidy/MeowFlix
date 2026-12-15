import 'dart:async';
import 'dart:convert';

import 'package:dio/dio.dart';

/// A server-sent event from `GET /api/events`.
class DaemonEvent {
  const DaemonEvent(this.name, this.data);

  final String name;
  final Map<String, dynamic> data;
}

/// Reads the daemon's event stream. The daemon sends a snapshot (status,
/// now_playing, scrape) immediately after connecting, then pushes changes.
///
/// The stream is state, not deltas: after a reconnect the snapshot restores
/// consistency, so nothing is replayed.
class EventStreamClient {
  EventStreamClient({
    required this.baseUrl,
    required this.token,
    this.language = 'zh',
    Dio? dio,
  }) : _dio = dio ?? Dio();

  final String baseUrl;
  final String token;
  final String language;
  final Dio _dio;

  CancelToken? _cancel;

  /// Opens the stream. The returned stream closes when the connection drops;
  /// the caller decides whether and when to reconnect.
  Stream<DaemonEvent> connect() {
    final controller = StreamController<DaemonEvent>();
    _cancel = CancelToken();

    () async {
      try {
        final resp = await _dio.get<ResponseBody>(
          '${baseUrl.endsWith('/') ? baseUrl : '$baseUrl/'}api/events',
          options: Options(
            responseType: ResponseType.stream,
            headers: {
              'Authorization': 'Bearer $token',
              'Accept': 'text/event-stream',
              'X-MeowFlix-Lang': language,
            },
            receiveTimeout: null,
          ),
          cancelToken: _cancel,
        );
        final body = resp.data;
        if (body == null) {
          throw StateError('empty event stream');
        }
        var buffer = '';
        void drain({bool final_ = false}) {
          // Events are separated by a blank line; comments (": ping") are
          // heartbeats and carry no data.
          while (true) {
            final idx = buffer.indexOf('\n\n');
            if (idx < 0) break;
            final block = buffer.substring(0, idx);
            buffer = buffer.substring(idx + 2);
            final ev = _parse(block);
            if (ev != null) controller.add(ev);
          }
          // The last event may end at EOF without a trailing blank line.
          if (final_ && buffer.trim().isNotEmpty) {
            final ev = _parse(buffer);
            if (ev != null) controller.add(ev);
            buffer = '';
          }
        }

        await for (final chunk in body.stream) {
          buffer += utf8.decode(chunk, allowMalformed: true);
          drain();
        }
        drain(final_: true);
      } on Object catch (e) {
        if (!controller.isClosed) controller.addError(e);
      } finally {
        if (!controller.isClosed) await controller.close();
      }
    }();

    return controller.stream;
  }

  static DaemonEvent? _parse(String block) {
    String? name;
    final data = StringBuffer();
    for (final line in block.split('\n')) {
      if (line.startsWith(':')) continue;
      if (line.startsWith('event:')) {
        name = line.substring(6).trim();
      } else if (line.startsWith('data:')) {
        data.write(line.substring(5).trimLeft());
      }
    }
    if (name == null || data.isEmpty) return null;
    try {
      final decoded = jsonDecode(data.toString());
      return DaemonEvent(
        name,
        decoded is Map<String, dynamic> ? decoded : {'value': decoded},
      );
    } on FormatException {
      return null;
    }
  }

  void close() {
    _cancel?.cancel('closed');
    _cancel = null;
  }
}
