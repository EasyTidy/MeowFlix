import 'package:material_ui/material_ui.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';

/// One audio track exposed by the engine.
class PlaybackAudioTrack {
  const PlaybackAudioTrack({
    required this.id,
    this.title = '',
    this.language = '',
    this.codec = '',
    this.selected = false,
  });

  final int id;
  final String title;
  final String language;
  final String codec;
  final bool selected;
}

/// The renderer behind the built-in player. Tests provide a fake; production
/// uses [MediaKitPlayerEngine] (libmpv through media_kit).
abstract class PlayerEngine {
  Stream<Duration> get positionStream;
  Stream<Duration> get durationStream;
  Stream<bool> get playingStream;
  Stream<void> get completedStream;
  Stream<String> get errorStream;
  Stream<List<PlaybackAudioTrack>> get audioTracksStream;

  Widget buildVideo();

  Future<void> open(String path, {double start = 0});
  Future<void> play();
  Future<void> pause();
  Future<void> seek(Duration position);
  Future<void> setVolume(double volume); // 0..100
  Future<void> selectAudioTrack(int id);
  Future<void> dispose();
}

/// libmpv-backed engine rendered into a Flutter texture.
class MediaKitPlayerEngine implements PlayerEngine {
  MediaKitPlayerEngine() {
    _player = Player();
    _videoController = VideoController(_player);
  }

  late final Player _player;
  late final VideoController _videoController;

  @override
  Stream<Duration> get positionStream => _player.stream.position;
  @override
  Stream<Duration> get durationStream => _player.stream.duration;
  @override
  Stream<bool> get playingStream => _player.stream.playing;
  @override
  Stream<void> get completedStream =>
      _player.stream.completed.where((done) => done).map<void>((_) {});
  @override
  Stream<String> get errorStream => _player.stream.error;
  @override
  Stream<List<PlaybackAudioTrack>> get audioTracksStream =>
      _player.stream.tracks.map((tracks) {
        final selected = int.tryParse(_player.state.track.audio.id);
        final out = <PlaybackAudioTrack>[];
        for (final t in tracks.audio) {
          final id = int.tryParse(t.id);
          if (id == null) continue;
          out.add(PlaybackAudioTrack(
            id: id,
            title: t.title ?? '',
            language: t.language ?? '',
            codec: t.codec ?? '',
            selected: id == selected,
          ));
        }
        return out;
      });

  @override
  Widget buildVideo() => Video(
        controller: _videoController,
        controls: NoVideoControls,
        fill: Colors.black,
      );

  @override
  Future<void> open(String path, {double start = 0}) {
    final media = Media(
      path,
      start: start > 0
          ? Duration(milliseconds: (start * 1000).round())
          : null,
    );
    return _player.open(media, play: true);
  }

  @override
  Future<void> play() => _player.play();
  @override
  Future<void> pause() => _player.pause();
  @override
  Future<void> seek(Duration position) => _player.seek(position);
  @override
  Future<void> setVolume(double volume) => _player.setVolume(volume);
  @override
  Future<void> selectAudioTrack(int id) async {
    for (final t in _player.state.tracks.audio) {
      if (int.tryParse(t.id) == id) {
        await _player.setAudioTrack(t);
        return;
      }
    }
  }
  @override
  Future<void> dispose() => _player.dispose();
}
