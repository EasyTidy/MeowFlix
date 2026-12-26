package playback

import "github.com/EasyTidy/MeowFlix/pkg/mediaserver"

// PlaybackPhase identifies one observer callback point in a play session.
type PlaybackPhase string

const (
	PlaybackStart    PlaybackPhase = "start"
	PlaybackProgress PlaybackPhase = "progress"
	PlaybackStopped  PlaybackPhase = "stopped"
)

// PlaybackEvent is delivered to an optional PlaybackObserver alongside the
// media-server reports. Position and Duration are seconds.
type PlaybackEvent struct {
	Phase    PlaybackPhase
	Item     *mediaserver.MediaItem
	Position float64
	Duration float64
	Paused   bool
}

// PlaybackObserver receives playback lifecycle events. Callbacks run on the
// playback goroutine, so implementations must return quickly and must not
// initiate blocking network work.
type PlaybackObserver interface {
	ObservePlayback(PlaybackEvent)
}

// PlaybackObserverFunc adapts a function to PlaybackObserver.
type PlaybackObserverFunc func(PlaybackEvent)

// ObservePlayback implements PlaybackObserver.
func (f PlaybackObserverFunc) ObservePlayback(e PlaybackEvent) {
	f(e)
}
