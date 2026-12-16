import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/models/media.dart';
import '../../core/models/playlist.dart';
import '../../core/providers.dart';
import '../../core/source/local_source.dart';

/// All named playlists, most recently updated first.
final playlistsProvider = FutureProvider.autoDispose<List<MediaPlaylist>>((
  ref,
) async {
  final json = await ref
      .watch(apiClientProvider)
      .get<Map<String, dynamic>>('api/local/playlists');
  final raw = json['items'];
  return raw is List
      ? raw
            .whereType<Map<String, dynamic>>()
            .map(MediaPlaylist.fromJson)
            .where((p) => p.id > 0)
            .toList()
      : const [];
}, dependencies: [apiClientProvider, sessionProvider]);

/// One playlist with its ordered items.
final playlistDetailProvider = FutureProvider.autoDispose
    .family<MediaPlaylistDetail?, int>((ref, id) async {
      final json = await ref
          .watch(apiClientProvider)
          .get<Map<String, dynamic>>('api/local/playlists/$id');
      final raw = json['playlist'];
      if (raw is! Map<String, dynamic>) return null;
      final itemsRaw = json['items'];
      final items = itemsRaw is List
          ? itemsRaw
                .whereType<Map<String, dynamic>>()
                .map(LocalSource.fromJson)
                .toList()
          : const <MediaItem>[];
      return MediaPlaylistDetail(
        playlist: MediaPlaylist.fromJson(raw),
        items: items,
      );
    }, dependencies: [apiClientProvider, sessionProvider]);
