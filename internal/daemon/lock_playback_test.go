package daemon

import (
	"errors"
	"fmt"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/ui"
)

// TestLockDoesNotInterruptPlayback proves that locking the private library
// mid-playback keeps the already started session alive: now_playing, progress
// ticks and stop/settle all keep working, while a new session for the private
// item is refused with private_locked until the library is unlocked again.
func TestLockDoesNotInterruptPlayback(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	itemID := ids["m:2"]
	if err := st.SetPrivate([]int64{itemID}, true); err != nil {
		t.Fatal(err)
	}
	installPrivateTestManager(t, d, true, "secret1")

	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: itemID})
	if err != nil {
		t.Fatalf("start private playback while unlocked: %v", err)
	}
	if sess.ItemID != itemID {
		t.Fatalf("session item = %d, want %d", sess.ItemID, itemID)
	}

	// Locking must not touch the running session.
	if err := d.PrivateLock(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if d.PrivateUnlocked() {
		t.Fatal("library still unlocked after lock")
	}
	if np := d.builtinNowPlaying(); np == nil || np.ItemID != fmt.Sprint(itemID) || np.Player != "builtin" {
		t.Fatalf("now playing after lock = %+v, want active private item", np)
	}
	if _, err := d.PlaybackSession(sess.ID); err != nil {
		t.Fatalf("session vanished after lock: %v", err)
	}

	// Progress ticks keep saving to the local store while locked.
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 40, Duration: 100, State: "playing"}); err != nil {
		t.Fatalf("progress tick while locked: %v", err)
	}
	if pos, dur, ok := st.Progress(itemID); !ok || pos != 40 || dur != 100 {
		t.Fatalf("progress while locked = %v/%v ok=%v, want 40/100", pos, dur, ok)
	}
	if np := d.builtinNowPlaying(); np == nil || np.Position != 40 {
		t.Fatalf("now playing after tick = %+v, want position 40", np)
	}

	// Stopping settles the final position without needing an unlock.
	if err := d.StopPlaybackSession(sess.ID, 55, 100); err != nil {
		t.Fatalf("stop while locked: %v", err)
	}
	if pos, dur, ok := st.Progress(itemID); !ok || pos != 55 || dur != 100 {
		t.Fatalf("final progress = %v/%v ok=%v, want 55/100", pos, dur, ok)
	}
	if np := d.builtinNowPlaying(); np != nil {
		t.Fatalf("now playing after stop = %+v, want nil", np)
	}

	// Starting a new session for the private item requires unlocking again.
	if _, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: itemID}); !errors.Is(err, private.ErrLocked) {
		t.Fatalf("new private session while locked err = %v, want private_locked (ErrLocked)", err)
	}

	// Unlocking restores the ability to start the private item again.
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	again, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: itemID})
	if err != nil {
		t.Fatalf("restart private playback after unlock: %v", err)
	}
	if again.ItemID != itemID {
		t.Fatalf("restarted item = %d, want %d", again.ItemID, itemID)
	}
	if err := d.StopPlaybackSession(again.ID, 0, 0); err != nil {
		t.Fatal(err)
	}
}
