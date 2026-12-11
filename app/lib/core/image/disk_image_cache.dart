import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

/// Persistent, self-describing image cache.
///
/// Every entry is a small custom container rather than a bare JPEG/PNG:
///
/// ```text
///   0..7    magic "MFCIMG01"
///   8..11   metadata length (uint32, little endian)
///   12..15  FNV-1a checksum of the payload (uint32, little endian)
///   16..    UTF-8 JSON metadata (see [_Metadata])
///   ...     raw image bytes
/// ```
///
/// The `.mfc` extension and the magic header keep image viewers, scanners and
/// the rest of the system from treating a cache entry as a normal picture, so
/// entries are only read or deleted by this app.
///
/// Entries use a rolling TTL: an entry that is read inside [renewWindow] of its
/// expiry is silently extended by another [ttl], once per window. If the app is
/// never opened, no read happens, the entry lapses, and [purgeExpired] deletes
/// it on the next launch; the next request downloads it again.
class DiskImageCache {
  DiskImageCache({
    required this.directory,
    this.ttl = defaultTtl,
    this.renewWindow = defaultRenewWindow,
    DateTime Function()? clock,
  }) : _clock = clock ?? DateTime.now;

  /// One month. A cache entry is only kept alive by being read.
  static const defaultTtl = Duration(days: 30);

  /// Renew when this little validity is left. A rolling TTL means an image the
  /// app keeps showing is never re-downloaded, while an image that disappears
  /// from use still expires a month after its last renewal.
  static const defaultRenewWindow = Duration(days: 7);

  static const _magic = <int>[
    0x4D, 0x46, 0x43, 0x49, 0x4D, 0x47, 0x30, 0x31, // "MFCIMG01"
  ];
  static const _headerSize = 16;
  static const _maxMetadata = 64 * 1024;
  static const _suffix = '.mfc';

  final Directory directory;
  final Duration ttl;
  final Duration renewWindow;
  final DateTime Function() _clock;

  Future<void>? _prepared;

  /// Creates the directory and removes lapsed entries. Safe to call from every
  /// read/write: the scan runs once.
  Future<void> prepare() => _prepared ??= _prepare();

  Future<void> _prepare() async {
    try {
      await directory.create(recursive: true);
      await purgeExpired();
    } on FileSystemException {
      // Best effort: a read-only or missing directory turns the cache into a
      // no-op and the in-memory layer keeps working.
    }
  }

  /// Returns the payload for [url], or null when there is no usable entry.
  ///
  /// A hit inside the renewal window extends the entry's expiry in place. A
  /// corrupt or expired entry is deleted and reported as a miss.
  Future<Uint8List?> read(String url) async {
    await prepare();
    final file = _fileFor(url);
    final data = await _readBytes(file);
    if (data == null) return null;

    final entry = _decode(data, url);
    if (entry == null) {
      await _delete(file);
      return null;
    }

    final now = _clock();
    if (!entry.expires.isAfter(now)) {
      await _delete(file);
      return null;
    }
    if (!entry.expires.isAfter(now.add(renewWindow))) {
      await _renew(file, entry, now);
    }
    return entry.payload;
  }

  /// Stores [payload] under [url]. Failures are swallowed: a cache write must
  /// never turn a successful image load into an error.
  Future<void> write(String url, Uint8List payload) async {
    await prepare();
    final now = _clock();
    final metadata = _Metadata(
      url: url,
      created: now,
      expires: now.add(ttl),
    );
    await _writeAtomic(_fileFor(url), metadata, payload);
  }

  /// Deletes every entry that has lapsed (or no longer parses). Called once on
  /// startup; this is what removes a cache the app has not touched in a month.
  Future<void> purgeExpired() async {
    final now = _clock();
    try {
      await for (final entity in directory.list(followLinks: false)) {
        if (entity is! File) continue;
        final path = entity.path.toLowerCase();
        if (path.endsWith('.tmp')) {
          await _delete(entity);
          continue;
        }
        if (!path.endsWith(_suffix)) continue;

        final metadata = await _readMetadata(entity);
        if (metadata == null || !metadata.expires.isAfter(now)) {
          await _delete(entity);
        }
      }
    } on FileSystemException {
      // Nothing to clean up.
    }
  }

  Future<void> _renew(File file, _Entry entry, DateTime now) async {
    final metadata = _Metadata(
      url: entry.url,
      created: entry.created,
      expires: now.add(ttl),
      renewed: now,
    );
    await _writeAtomic(file, metadata, entry.payload);
  }

  Future<void> _writeAtomic(
    File file,
    _Metadata metadata,
    Uint8List payload,
  ) async {
    File? temp;
    try {
      final framed = _frame(metadata, payload);
      temp = File('${file.path}.${_clock().microsecondsSinceEpoch}.tmp');
      await temp.writeAsBytes(framed, flush: true);
      if (await file.exists()) await file.delete();
      await temp.rename(file.path);
      temp = null;
    } on FileSystemException {
      // Best effort; the caller still has the image bytes in memory.
    } finally {
      if (temp != null) await _delete(temp);
    }
  }

  Future<Uint8List?> _readBytes(File file) async {
    try {
      return await file.readAsBytes();
    } on FileSystemException {
      return null;
    }
  }

  /// Reads only the header + metadata, so a large cache directory can be
  /// scanned at startup without loading every image into memory.
  Future<_Metadata?> _readMetadata(File file) async {
    RandomAccessFile? raf;
    try {
      raf = await file.open();
      final header = await raf.read(_headerSize);
      if (header.length < _headerSize || !_hasMagic(header)) return null;
      final length = ByteData.sublistView(header).getUint32(8, Endian.little);
      if (length == 0 || length > _maxMetadata) return null;
      final bytes = await raf.read(length);
      if (bytes.length != length) return null;
      return _Metadata.fromJson(jsonDecode(utf8.decode(bytes)));
    } on FileSystemException {
      return null;
    } on FormatException {
      return null;
    } finally {
      await raf?.close();
    }
  }

  static Future<void> _delete(File file) async {
    try {
      await file.delete();
    } on FileSystemException {
      // Already gone / locked; either way there is nothing to do.
    }
  }

  File _fileFor(String url) => File(
        '${directory.path}${Platform.pathSeparator}${_keyFor(url)}$_suffix',
      );

  /// FNV-1a 64-bit over the URL. Stable across launches, unlike `hashCode`.
  ///
  /// Dart ints are signed 64-bit, so the two halves are formatted separately;
  /// `toRadixString(16)` on a hash above 2^63 would otherwise start with `-`.
  static String _keyFor(String url) {
    var hash = 0xcbf29ce484222325;
    for (final byte in utf8.encode(url)) {
      hash ^= byte;
      hash *= 0x100000001b3;
    }
    final high = (hash >> 32) & 0xFFFFFFFF;
    final low = hash & 0xFFFFFFFF;
    return '${high.toRadixString(16).padLeft(8, '0')}'
        '${low.toRadixString(16).padLeft(8, '0')}';
  }

  static Uint8List _frame(_Metadata metadata, Uint8List payload) {
    final meta = utf8.encode(jsonEncode(metadata.toJson()));
    final out = Uint8List(_headerSize + meta.length + payload.length);
    out.setRange(0, _magic.length, _magic);
    final view = ByteData.sublistView(out);
    view.setUint32(8, meta.length, Endian.little);
    view.setUint32(12, _checksum(payload), Endian.little);
    out.setRange(_headerSize, _headerSize + meta.length, meta);
    out.setRange(_headerSize + meta.length, out.length, payload);
    return out;
  }

  static _Entry? _decode(Uint8List data, String url) {
    if (data.length < _headerSize || !_hasMagic(data)) return null;
    final view = ByteData.sublistView(data);
    final length = view.getUint32(8, Endian.little);
    if (length == 0 ||
        length > _maxMetadata ||
        _headerSize + length > data.length) {
      return null;
    }
    final checksum = view.getUint32(12, Endian.little);
    final metadata = _Metadata.fromJson(
      _tryJsonDecode(utf8.decode(data.sublist(_headerSize, _headerSize + length))),
    );
    if (metadata == null || metadata.url != url) return null;

    final payload = Uint8List.sublistView(data, _headerSize + length);
    if (_checksum(payload) != checksum) return null;
    return _Entry(metadata, payload);
  }

  static Object? _tryJsonDecode(String source) {
    try {
      return jsonDecode(source);
    } on FormatException {
      return null;
    }
  }

  static bool _hasMagic(List<int> bytes) {
    if (bytes.length < _magic.length) return false;
    for (var i = 0; i < _magic.length; i++) {
      if (bytes[i] != _magic[i]) return false;
    }
    return true;
  }

  static int _checksum(Uint8List bytes) {
    var hash = 0x811c9dc5;
    for (final byte in bytes) {
      hash ^= byte;
      hash = (hash * 0x01000193) & 0xFFFFFFFF;
    }
    return hash;
  }
}

class _Entry {
  const _Entry(this.metadata, this.payload);

  final _Metadata metadata;
  final Uint8List payload;

  String get url => metadata.url;
  DateTime get created => metadata.created;
  DateTime get expires => metadata.expires;
}

class _Metadata {
  const _Metadata({
    required this.url,
    required this.created,
    required this.expires,
    this.renewed,
  });

  final String url;
  final DateTime created;
  final DateTime expires;
  final DateTime? renewed;

  Map<String, Object> toJson() => {
        'url': url,
        'created': created.millisecondsSinceEpoch,
        'expires': expires.millisecondsSinceEpoch,
        if (renewed != null) 'renewed': renewed!.millisecondsSinceEpoch,
      };

  static _Metadata? fromJson(Object? json) {
    if (json is! Map) return null;
    final url = json['url'];
    final created = json['created'];
    final expires = json['expires'];
    if (url is! String || created is! int || expires is! int) return null;
    final renewed = json['renewed'];
    return _Metadata(
      url: url,
      created: DateTime.fromMillisecondsSinceEpoch(created),
      expires: DateTime.fromMillisecondsSinceEpoch(expires),
      renewed: renewed is int
          ? DateTime.fromMillisecondsSinceEpoch(renewed)
          : null,
    );
  }
}
