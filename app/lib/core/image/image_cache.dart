import 'dart:collection';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../api/api_client.dart';
import '../models/media.dart';
import '../providers.dart'
    show apiClientProvider, mediaSourceProvider, sessionProvider;
import '../theme/tokens.dart';

/// Bounded in-memory cache of poster bytes. A 5,000-item grid only ever has a
/// few dozen cells on screen, so keeping the last [_maxEntries] is enough to
/// avoid re-fetching while scrolling without letting memory grow forever.
class ImageCache {
  ImageCache(this._client);

  final ApiClient _client;
  final Dio _dio = Dio();
  final LinkedHashMap<String, Uint8List> _entries =
      LinkedHashMap<String, Uint8List>();
  final Map<String, Future<Uint8List?>> _inflight = {};

  static const int _maxEntries = 256;

  int get length => _entries.length;

  Uint8List? peek(Uri uri) => _entries[uri.toString()];

  Future<Uint8List?> load(Uri uri) {
    final key = uri.toString();
    final cached = _entries[key];
    if (cached != null) return Future.value(cached);
    final pending = _inflight[key];
    if (pending != null) return pending;

    final future = _fetch(key, uri);
    _inflight[key] = future;
    return future;
  }

  Future<Uint8List?> _fetch(String key, Uri uri) async {
    try {
      final resp = await _dio.get<List<int>>(
        uri.toString(),
        options: Options(
          responseType: ResponseType.bytes,
          headers: _client.authHeaders,
        ),
      );
      final data = resp.data;
      if (data == null || data.isEmpty) return null;
      final bytes = Uint8List.fromList(data);
      _entries[key] = bytes;
      while (_entries.length > _maxEntries) {
        _entries.remove(_entries.keys.first);
      }
      return bytes;
    } catch (_) {
      return null;
    } finally {
      _inflight.remove(key);
    }
  }

  void clear() => _entries.clear();
}

final imageCacheProvider = Provider<ImageCache>((ref) {
  return ImageCache(ref.watch(apiClientProvider));
}, dependencies: [apiClientProvider, sessionProvider]);

/// A poster/backdrop cell that shows a neutral tile until the bytes arrive.
/// Failures stay neutral instead of surfacing an error, so one missing image
/// cannot break a whole shelf.
class MeowImage extends ConsumerStatefulWidget {
  const MeowImage({
    super.key,
    required this.ref,
    this.width,
    this.height,
    this.fit = BoxFit.cover,
    this.icon = Icons.image_outlined,
  });

  final ImageRef? ref;
  final double? width;
  final double? height;
  final BoxFit fit;
  final IconData icon;

  @override
  ConsumerState<MeowImage> createState() => _MeowImageState();
}

class _MeowImageState extends ConsumerState<MeowImage> {
  Uint8List? _bytes;
  String? _loadedKey;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _maybeLoad();
  }

  @override
  void didUpdateWidget(MeowImage old) {
    super.didUpdateWidget(old);
    if (old.ref != widget.ref) {
      setState(() {
        _bytes = null;
        _loadedKey = null;
      });
      _maybeLoad();
    }
  }

  void _maybeLoad() {
    final imageRef = widget.ref;
    if (imageRef == null) return;
    // Called from lifecycle hooks, so read rather than watch.
    final source = ref.read(mediaSourceProvider);
    final uri = source.imageUrl(imageRef, width: widthHint);
    if (uri.toString() == _loadedKey) return;
    _loadedKey = uri.toString();

    final cache = ref.read(imageCacheProvider);
    final cached = cache.peek(uri);
    if (cached != null) {
      setState(() => _bytes = cached);
      return;
    }
    cache.load(uri).then((bytes) {
      if (mounted && uri.toString() == _loadedKey) {
        setState(() => _bytes = bytes);
      }
    });
  }

  int? get widthHint {
    final w = widget.width;
    if (w == null) return null;
    final dpr = MediaQuery.devicePixelRatioOf(context);
    return (w * dpr).round();
  }

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final bytes = _bytes;
    if (bytes == null) {
      return Container(
        width: widget.width,
        height: widget.height,
        color: tokens.placeholder,
        child: Icon(widget.icon, color: tokens.muted, size: 28),
      );
    }
    return Image.memory(
      bytes,
      width: widget.width,
      height: widget.height,
      fit: widget.fit,
      gaplessPlayback: true,
      errorBuilder: (_, __, ___) => Container(
        width: widget.width,
        height: widget.height,
        color: tokens.placeholder,
        child: Icon(widget.icon, color: tokens.muted, size: 28),
      ),
    );
  }
}
