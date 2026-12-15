import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';

import 'package:meowflix_ui/core/agent_export.dart';

void main() {
  test('the LAN token is MF_ plus mixed-case alphanumerics', () {
    final seen = <String>{};
    for (var i = 0; i < 200; i++) {
      final token = generateAgentToken();
      expect(token.startsWith('MF_'), isTrue, reason: token);
      expect(token.length, 35, reason: token);
      final body = token.substring(3);
      expect(RegExp(r'[A-Z]').hasMatch(body), isTrue, reason: token);
      expect(RegExp(r'[a-z]').hasMatch(body), isTrue, reason: token);
      expect(RegExp(r'[0-9]').hasMatch(body), isTrue, reason: token);
      expect(RegExp(r'^[A-Za-z0-9]+$').hasMatch(body), isTrue, reason: token);
      seen.add(token);
    }
    expect(seen.length, 200, reason: 'tokens repeat');
  });

  test('the MCP JSON names the binary and the config file', () {
    final json = jsonDecode(
      mcpClientJson(
        exe: r'D:\Apps\MeowFlix\meowflix.exe',
        configPath: r'D:\Data\meowflix.yaml',
      ),
    ) as Map<String, dynamic>;
    final server =
        (json['mcpServers'] as Map<String, dynamic>)['meowflix']
            as Map<String, dynamic>;
    expect(server['command'], r'D:\Apps\MeowFlix\meowflix.exe');
    expect(server['args'], ['mcp', '--config', r'D:\Data\meowflix.yaml']);
  });

  test('the MCP JSON degrades to what is known', () {
    final json = jsonDecode(
      mcpClientJson(exe: '', configPath: '  '),
    ) as Map<String, dynamic>;
    final server =
        (json['mcpServers'] as Map<String, dynamic>)['meowflix']
            as Map<String, dynamic>;
    expect(server['command'], 'meowflix');
    expect(server['args'], ['mcp']);
  });

  test('the LAN address prefers private ranges in a stable order', () {
    expect(
      preferredLanAddress(['203.0.113.7', '10.1.2.3', '192.168.1.20']),
      '192.168.1.20',
    );
    expect(
      preferredLanAddress(['172.20.0.5', '10.0.0.9']),
      '10.0.0.9',
    );
    expect(preferredLanAddress(['172.32.0.5']), '172.32.0.5');
    expect(
      preferredLanAddress(['192.168.1.30', '192.168.1.31']),
      '192.168.1.30',
    );
  });

  test('the LAN address skips addresses another device cannot dial', () {
    expect(
      preferredLanAddress([
        '  ',
        '127.0.0.1',
        '169.254.10.1',
        '0.0.0.0',
        '255.255.255.255',
        '192.168.0.12',
      ]),
      '192.168.0.12',
    );
    expect(preferredLanAddress(['127.0.0.1', '']), '');
    expect(preferredLanAddress(const []), '');
  });

  test('the remote MCP JSON carries the endpoint and the token', () {
    final json = jsonDecode(
      mcpRemoteJson(
        url: 'http://192.168.1.20:18097/mcp',
        token: ' MF_abcDEF123 ',
      ),
    ) as Map<String, dynamic>;
    final server =
        (json['mcpServers'] as Map<String, dynamic>)['meowflix']
            as Map<String, dynamic>;
    expect(server['type'], 'http');
    expect(server['url'], 'http://192.168.1.20:18097/mcp');
    expect(
      (server['headers'] as Map<String, dynamic>)['Authorization'],
      'Bearer MF_abcDEF123',
    );
    expect(server.containsKey('command'), isFalse);
  });

  test('the remote MCP JSON omits an empty token', () {
    final json = jsonDecode(
      mcpRemoteJson(url: 'http://192.168.1.20:18097/mcp', token: ''),
    ) as Map<String, dynamic>;
    final server =
        (json['mcpServers'] as Map<String, dynamic>)['meowflix']
            as Map<String, dynamic>;
    expect(server.containsKey('headers'), isFalse);
  });
}
