import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/events/event_stream.dart';

/// A Dio adapter that replays a fixed SSE body.
class _SseAdapter implements HttpClientAdapter {
  _SseAdapter(this.body);

  final String body;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    return ResponseBody.fromString(
      body,
      200,
      headers: {
        Headers.contentTypeHeader: [Headers.textPlainContentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

void main() {
  test('parses events, skips heartbeat comments', () async {
    final body = [
      ': ping',
      '',
      'event: status',
      'data: {"api_level":1,"state":"running"}',
      '',
      ': ping',
      '',
      'event: now_playing',
      'data: {"title":"猫和老鼠"}',
      '',
    ].join('\n');
    final dio = Dio()..httpClientAdapter = _SseAdapter(body);
    final client = EventStreamClient(
      baseUrl: 'http://127.0.0.1:1/',
      token: 't',
      dio: dio,
    );

    final events = await client.connect().toList();
    expect(events.map((e) => e.name), ['status', 'now_playing']);
    expect(events.first.data['api_level'], 1);
    expect(events.last.data['title'], '猫和老鼠');
  });

  test('ignores blocks without a name or data', () async {
    final body = [
      'data: {"a":1}',
      '',
      'event: broken',
      '',
      'event: ok',
      'data: {"a":2}',
      '',
    ].join('\n');
    final dio = Dio()..httpClientAdapter = _SseAdapter(body);
    final client = EventStreamClient(baseUrl: 'http://127.0.0.1:1/', token: 't', dio: dio);

    final events = await client.connect().toList();
    expect(events, hasLength(1));
    expect(events.single.name, 'ok');
    expect(jsonEncode(events.single.data), '{"a":2}');
  });
}
