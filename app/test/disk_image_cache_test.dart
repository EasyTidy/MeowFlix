import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/image/disk_image_cache.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;

const _url = '/api/local/image?size=w180&path=demo.jpg';
final _bytes = Uint8List.fromList(
  List<int>.generate(512, (index) => index & 0xFF),
);

void main() {
  late Directory directory;
  late DateTime now;

  DiskImageCache cache() =>
      DiskImageCache(directory: directory, clock: () => now);

  setUp(() {
    directory = Directory.systemTemp.createTempSync('meowflix-image-cache-');
    now = DateTime(2026, 1, 1, 12);
  });

  tearDown(() {
    if (directory.existsSync()) directory.deleteSync(recursive: true);
  });

  test('round-trips bytes through the custom container', () async {
    final store = cache();
    await store.write(_url, _bytes);

    final files = directory.listSync().whereType<File>().toList();
    expect(files, hasLength(1));
    expect(files.single.path, endsWith('.mfc'));
    expect(
      files.single.uri.pathSegments.last,
      matches(RegExp(r'^[0-9a-f]{16}\.mfc$')),
    );

    final raw = files.single.readAsBytesSync();
    expect(utf8.decode(raw.sublist(0, 8)), 'MFCIMG01');
    // The magic means no image viewer or thumbnailer recognises the payload.
    expect(raw[0], isNot(0xFF));

    expect(await store.read(_url), _bytes);
  });

  test('expires after the ttl and removes the entry', () async {
    final store = cache();
    await store.write(_url, _bytes);

    now = now.add(const Duration(days: 30));
    expect(await store.read(_url), isNull);
    expect(directory.listSync(), isEmpty);
  });

  test('renews silently inside the renewal window', () async {
    final store = cache();
    await store.write(_url, _bytes);

    // Six days left: the read extends the expiry by another month.
    now = now.add(const Duration(days: 24));
    expect(await store.read(_url), _bytes);

    // Past the original 30-day expiry, still inside the renewed window.
    now = now.add(const Duration(days: 20));
    expect(await store.read(_url), _bytes);

    // Past the renewed expiry.
    now = now.add(const Duration(days: 11));
    expect(await store.read(_url), isNull);
  });

  test('purge removes entries that lapsed while the app was closed', () async {
    final store = cache();
    await store.write(_url, _bytes);

    now = now.add(const Duration(days: 31));
    await store.purgeExpired();
    expect(directory.listSync(), isEmpty);
  });

  test('a corrupt entry is a miss and is deleted', () async {
    final store = cache();
    await store.write(_url, _bytes);

    final file = directory.listSync().whereType<File>().single;
    final raw = file.readAsBytesSync();
    raw[raw.length - 1] ^= 0xFF;
    file.writeAsBytesSync(raw);

    expect(await store.read(_url), isNull);
    expect(directory.listSync(), isEmpty);
  });

  test('files without the magic are removed by purge', () async {
    final store = cache();
    await store.prepare();
    File('${directory.path}${Platform.pathSeparator}junk.mfc')
        .writeAsBytesSync(utf8.encode('not an entry'));

    await store.purgeExpired();
    expect(directory.listSync(), isEmpty);
  });

  test('different urls are cached separately', () async {
    final store = cache();
    await store.write('$_url&w=180', _bytes);
    await store.write('$_url&w=360', Uint8List.fromList([1, 2, 3]));

    expect(directory.listSync().whereType<File>(), hasLength(2));
    expect(await store.read('$_url&w=180'), _bytes);
    expect(await store.read('$_url&w=360'), [1, 2, 3]);
  });

  test('cache keys ignore the loopback origin', () {
    const path = '/api/local/image?size=w180&path=demo.jpg';
    expect(
      app.ImageCache.cacheKey(Uri.parse('http://127.0.0.1:18096$path')),
      path,
    );
    expect(
      app.ImageCache.cacheKey(Uri.parse('http://127.0.0.1:19000$path')),
      path,
    );
  });
}
