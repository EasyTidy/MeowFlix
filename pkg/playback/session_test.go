package playback

import "testing"

func TestNowPlayingReportsPaused(t *testing.T) {
	s := &session{queue: []string{"a"}, paused: true}
	if np := s.nowPlaying(); !np.Paused {
		t.Fatalf("paused not reported: %+v", np)
	}
}
