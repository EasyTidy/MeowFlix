import 'media.dart';

/// One named, ordered playlist.
class MediaPlaylist {
  const MediaPlaylist({
    required this.id,
    required this.name,
    this.count = 0,
  });

  final int id;
  final String name;
  final int count;

  factory MediaPlaylist.fromJson(Map<String, dynamic> json) => MediaPlaylist(
        id: (json['id'] as num?)?.toInt() ?? 0,
        name: json['name'] as String? ?? '',
        count: (json['count'] as num?)?.toInt() ?? 0,
      );
}

/// A playlist plus its ordered items.
class MediaPlaylistDetail {
  const MediaPlaylistDetail({required this.playlist, required this.items});

  final MediaPlaylist playlist;
  final List<MediaItem> items;
}
