/// Helpers for the AI-access settings page: the LAN token shape, the LAN
/// address to paste, and the MCP client JSON the page copies to the clipboard.
library;

import 'dart:convert';
import 'dart:io';
import 'dart:math';

// Mixed-case alphanumerics without look-alikes (0/O, 1/l/I), so a token that
// is read off the screen or retyped survives the trip.
const _upper = 'ABCDEFGHJKLMNPQRSTUVWXYZ';
const _lower = 'abcdefghijkmnopqrstuvwxyz';
const _digits = '23456789';
const _all = _upper + _lower + _digits;

const _bodyLength = 32;

/// A LAN token: `MF_` plus [_bodyLength] characters, guaranteed to contain an
/// uppercase letter, a lowercase letter and a digit.
String generateAgentToken() {
  final random = Random.secure();
  String pick(String set) => set[random.nextInt(set.length)];
  final chars = <String>[pick(_upper), pick(_lower), pick(_digits)];
  while (chars.length < _bodyLength) {
    chars.add(pick(_all));
  }
  chars.shuffle(random);
  return 'MF_${chars.join()}';
}

/// The address another device on the same network should dial.
///
/// Private ranges win over anything else — 192.168 before 10.x before 172.16/12
/// — and the first candidate of a rank wins, so copying twice pastes the same
/// address. Loopback, link-local and broadcast entries are skipped, and an
/// empty list yields ''.
String preferredLanAddress(List<String> addresses) {
  final candidates = <String>[
    for (final raw in addresses)
      if (_dialable(raw.trim())) raw.trim(),
  ];
  if (candidates.isEmpty) return '';
  var best = candidates.first;
  var bestRank = _lanRank(best);
  for (final candidate in candidates.skip(1)) {
    final rank = _lanRank(candidate);
    if (rank < bestRank) {
      best = candidate;
      bestRank = rank;
    }
  }
  return best;
}

bool _dialable(String address) =>
    address.isNotEmpty &&
    !address.startsWith('127.') &&
    !address.startsWith('169.254.') &&
    !address.startsWith('0.') &&
    address != '255.255.255.255';

int _lanRank(String address) {
  if (address.startsWith('192.168.')) return 0;
  if (address.startsWith('10.')) return 1;
  final second = RegExp(r'^172\.(\d+)\.').firstMatch(address)?.group(1);
  final octet = second == null ? 0 : int.tryParse(second) ?? 0;
  if (octet >= 16 && octet <= 31) return 2;
  return 3;
}

/// The address to paste into a config meant for another device: this
/// machine's IPv4 interfaces ranked by [preferredLanAddress]. Empty when the
/// machine is on no network another device can name.
Future<String> detectLanAddress() async {
  try {
    final interfaces = await NetworkInterface.list(
      type: InternetAddressType.IPv4,
      includeLoopback: false,
      includeLinkLocal: false,
    );
    return preferredLanAddress([
      for (final interface in interfaces)
        for (final address in interface.addresses) address.address,
    ]);
  } on Object {
    return '';
  }
}

/// The stdio MCP config for one install, ready to paste into a client's
/// `mcpServers`. Naming the binary and the config file explicitly keeps a
/// client started from any directory pointed at this copy of MeowFlix.
String mcpClientJson({required String exe, required String configPath}) {
  final binary = exe.trim();
  final config = configPath.trim();
  const encoder = JsonEncoder.withIndent('  ');
  return encoder.convert({
    'mcpServers': {
      'meowflix': {
        'command': binary.isEmpty ? 'meowflix' : binary,
        'args': [
          'mcp',
          if (config.isNotEmpty) ...['--config', config],
        ],
      },
    },
  });
}

/// The streamable-HTTP MCP config for a client on another device: the LAN
/// endpoint plus the bearer token, so pasting it on that device is enough.
/// Without a token the header is left out rather than sent as an empty one.
String mcpRemoteJson({required String url, required String token}) {
  final endpoint = url.trim();
  final secret = token.trim();
  const encoder = JsonEncoder.withIndent('  ');
  return encoder.convert({
    'mcpServers': {
      'meowflix': {
        'type': 'http',
        'url': endpoint,
        if (secret.isNotEmpty)
          'headers': {'Authorization': 'Bearer $secret'},
      },
    },
  });
}
