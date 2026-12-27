import 'dart:async';
import 'dart:collection';
import 'dart:io';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../api/api_client.dart';
import '../models/media.dart';
import '../providers.dart'
    show apiClientProvider, mediaSourceProvider, sessionProvider, statusProvider;
import '../theme/tokens.dart';
import 'disk_image_cache.dart';

/// Bounded in-memory cache of poster bytes. A 5,000-item grid only ever has a
/// few dozen cells on screen, so keeping the last [_maxEntries] is enough to
/// avoid re-fetching while scrolling without letting memory grow forever.
class ImageCache {
  ImageCache(this._client, {this.disk});

  final ApiClient _client;
  final DiskImageCache? disk;
  final Dio _dio = Dio(
    BaseOptions(
      connectTimeout: const Duration(seconds: 8),
      receiveTimeout: const Duration(seconds: 20),
    ),
  );
  final LinkedHashMap<String, Uint8List> _entries =
      LinkedHashMap<String, Uint8List>();
  final Map<String, Future<Uint8List?>> _inflight = {};

  static const int _maxEntries = 256;

  int get length => _entries.length;

  /// The loopback port can change between daemon runs, so only path + query
  /// identify an image; dropping the origin keeps the on-disk cache useful
  /// across launches.
  static String cacheKey(Uri uri) {
    if (uri.scheme == 'http' || uri.scheme == 'https') {
      return uri.hasQuery ? '${uri.path}?${uri.query}' : uri.path;
    }
    return uri.toString();
  }

  static bool _isSidecar(Uri uri) => uri.path.startsWith('/api/local/artwork/');

  Uint8List? peek(Uri uri) => _isSidecar(uri) ? null : _entries[cacheKey(uri)];

  Future<Uint8List?> load(Uri uri) {
    final key = cacheKey(uri);
    final cached = peek(uri);
    if (cached != null) return Future.value(cached);
    final pending = _inflight[key];
    if (pending != null) return pending;

    final future = _fetch(key, uri);
    _inflight[key] = future;
    return future;
  }

  Future<Uint8List?> _fetch(String key, Uri uri) async {
    // The disk layer outlives the process; a hit here is returned without
    // touching the daemon at all. A broken cache must never stop the network
    // path, so failures here are swallowed separately.
    // The daemon marks sidecars no-store so every new load respects its
    // visibility checks, even after a lock transition or a daemon restart.
    final sidecar = _isSidecar(uri);
    final diskCache = sidecar ? null : disk;
    try {
      final stored = await diskCache?.read(key);
      if (stored != null && stored.isNotEmpty) return _remember(key, stored);
    } catch (_) {
      // Fall through to the daemon.
    }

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
      if (!sidecar) _remember(key, bytes);
      unawaited(diskCache?.write(key, bytes));
      return bytes;
    } catch (_) {
      return null;
    } finally {
      _inflight.remove(key);
    }
  }

  Uint8List _remember(String key, Uint8List bytes) {
    _entries[key] = bytes;
    while (_entries.length > _maxEntries) {
      _entries.remove(_entries.keys.first);
    }
    return bytes;
  }

  void clear() => _entries.clear();
}

/// Image disk-cache settings from the daemon status (`ui.image_cache` and
/// `ui.image_cache_days`). Dart records compare by value, so the image cache
/// is rebuilt only when one of these two values changes, not on every status
/// event.
final imageCacheSettingsProvider = Provider<({bool enabled, int days})>((ref) {
  final status = ref.watch(statusProvider);
  final days = status?.imageCacheDays ?? 30;
  return (
    enabled: status?.imageCache ?? true,
    days: days > 0 ? days : 30,
  );
});

final imageCacheProvider = Provider<ImageCache>((ref) {
  final session = ref.watch(sessionProvider);
  final settings = ref.watch(imageCacheSettingsProvider);
  DiskImageCache? disk;
  if (settings.enabled) {
    disk = DiskImageCache(
      directory: _imageCacheDirectory(session.configPath),
      ttl: Duration(days: settings.days),
    );
    // Creates the directory and drops entries that lapsed while the app was
    // closed; runs in the background so the first frame is not blocked.
    unawaited(disk.prepare());
  }
  return ImageCache(ref.watch(apiClientProvider), disk: disk);
}, dependencies: [apiClientProvider, sessionProvider]);

/// `<config dir>/cache/images`. The config directory is the app's data
/// directory (instance record, log, database all live there), so this cache is
/// cleaned up with the rest of the app's state.
Directory _imageCacheDirectory(String configPath) {
  final root = File(configPath).absolute.parent.path;
  return Directory(
    '$root${Platform.pathSeparator}cache${Platform.pathSeparator}images',
  );
}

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
    this.fallback,
  });

  final ImageRef? ref;
  final double? width;
  final double? height;
  final BoxFit fit;
  final IconData icon;

  /// Replaces the default icon tile when there is no image, or the fetch
  /// fails. The source icon uses it for the server-type badge.
  final Widget? fallback;

  @override
  ConsumerState<MeowImage> createState() => _MeowImageState();
}

class _MeowImageState extends ConsumerState<MeowImage> {
  Uint8List? _bytes;
  String? _loadedKey;

  /// The fetch finished without bytes. Only then is the empty placeholder
  /// shown; while the request is in flight the skeleton is painted instead.
  bool _failed = false;
  int _attempts = 0;
  Timer? _retryTimer;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // A provider change (new auth/session/source) is a good moment to retry a
    // previously failed image instead of staying on the placeholder forever.
    if (_failed) {
      _retryTimer?.cancel();
      _failed = false;
      _bytes = null;
      _loadedKey = null;
      _attempts = 0;
    }
    _maybeLoad();
  }

  @override
  void didUpdateWidget(MeowImage old) {
    super.didUpdateWidget(old);
    // Retry a previously failed image when the parent rebuilds (for example
    // after a scan finishes), even if the reference itself is unchanged.
    if (old.ref != widget.ref || _failed) {
      _retryTimer?.cancel();
      setState(() {
        _bytes = null;
        _loadedKey = null;
        _failed = false;
        _attempts = 0;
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
    _attempts = 0;
    _fetch(uri);
  }

  void _fetch(Uri uri) {
    final cache = ref.read(imageCacheProvider);
    final cached = cache.peek(uri);
    if (cached != null) {
      setState(() {
        _bytes = cached;
        _failed = false;
      });
      return;
    }
    final attempt = ++_attempts;
    cache.load(uri).then((bytes) {
      if (!mounted ||
          uri.toString() != _loadedKey ||
          attempt != _attempts) {
        return;
      }
      if (bytes != null) {
        setState(() {
          _bytes = bytes;
          _failed = false;
        });
        return;
      }
      setState(() {
        _bytes = null;
        _failed = true;
      });
      _scheduleRetry(uri, attempt);
    });
  }

  void _scheduleRetry(Uri uri, int attempt) {
    if (attempt > 2) return;
    _retryTimer?.cancel();
    _retryTimer = Timer(Duration(milliseconds: 1500 * attempt), () {
      if (!mounted || uri.toString() != _loadedKey) return;
      setState(() => _failed = false);
      _fetch(uri);
    });
  }

  @override
  void dispose() {
    _retryTimer?.cancel();
    super.dispose();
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
      if (_failed || widget.ref == null) {
        return widget.fallback ??
            Container(
              width: widget.width,
              height: widget.height,
              color: tokens.placeholder,
              child: Icon(widget.icon, color: tokens.muted, size: 28),
            );
      }
      // Bytes are still on their way: a quiet pulse instead of the dead
      // placeholder, which now means "this image failed to load".
      return _ImageSkeleton(width: widget.width, height: widget.height);
    }
    return Image.memory(
      bytes,
      width: widget.width,
      height: widget.height,
      fit: widget.fit,
      gaplessPlayback: true,
      errorBuilder: (_, _, _) =>
          widget.fallback ??
          Container(
            width: widget.width,
            height: widget.height,
            color: tokens.placeholder,
            child: Icon(widget.icon, color: tokens.muted, size: 28),
          ),
    );
  }
}

/// The loading state of an artwork cell: the neutral tile breathing between
/// two surface tones. It stops (holds one tone) when the platform asks for
/// reduced motion.
class _ImageSkeleton extends StatefulWidget {
  const _ImageSkeleton({this.width, this.height});

  final double? width;
  final double? height;

  @override
  State<_ImageSkeleton> createState() => _ImageSkeletonState();
}

class _ImageSkeletonState extends State<_ImageSkeleton>
    with SingleTickerProviderStateMixin {
  late final AnimationController _pulse = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1100),
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context)) {
      _pulse.stop();
    } else if (!_pulse.isAnimating) {
      _pulse.repeat();
    }
  }

  @override
  void dispose() {
    _pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final dark = Theme.of(context).brightness == Brightness.dark;
    final base = tokens.placeholder;
    // A light sweep is more legible than a breathing fill, which disappeared
    // against the page background on dark themes.
    final highlight = Color.lerp(
      base,
      dark ? Colors.white : Colors.black,
      dark ? 0.10 : 0.06,
    )!;
    return AnimatedBuilder(
      animation: _pulse,
      builder: (context, _) {
        final t = _pulse.isAnimating ? _pulse.value : 0.5;
        final sweep = -1.8 + 3.6 * t;
        return Container(
          width: widget.width,
          height: widget.height,
          decoration: BoxDecoration(
            border: Border.all(color: tokens.border),
            gradient: LinearGradient(
              begin: Alignment(sweep - 0.5, 0),
              end: Alignment(sweep + 0.5, 0),
              colors: [base, highlight, base],
              stops: const [0.3, 0.5, 0.7],
            ),
          ),
        );
      },
    );
  }
}
