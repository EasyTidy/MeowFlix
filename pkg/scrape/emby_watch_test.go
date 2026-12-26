package scrape

import (
	"path/filepath"
	"testing"
)

func openWatchTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func watchTestRecord() EmbyWatchRecord {
	return EmbyWatchRecord{
		ServerKey: "http://emby:8096", ItemID: "m1", ItemType: "Movie",
		Title: "Inception", TMDBID: 27205, IMDbID: "tt1375666",
		Position: 600, Duration: 1000, UpdatedAt: 100,
	}
}

func TestEmbyWatchStoreRoundTrip(t *testing.T) {
	st := openWatchTestStore(t)
	rec := watchTestRecord()
	if err := st.SaveEmbyWatchProgress(rec); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetEmbyWatch(rec.ServerKey, rec.ItemID)
	if err != nil || got == nil {
		t.Fatalf("get: %+v %v", got, err)
	}
	if got.Title != "Inception" || got.Position != 600 || got.Duration != 1000 || got.Watched || got.TMDBID != 27205 {
		t.Fatalf("record = %+v", got)
	}
	if err := st.MarkEmbyWatchWatched(rec, 200); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetEmbyWatch(rec.ServerKey, rec.ItemID)
	if !got.Watched || got.WatchedAt != 200 || got.Position != 0 || got.Duration != 1000 {
		t.Fatalf("watched record = %+v", got)
	}
	// Saving progress below threshold must not clear watched.
	rec.Position = 100
	rec.UpdatedAt = 300
	if err := st.SaveEmbyWatchProgress(rec); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetEmbyWatch(rec.ServerKey, rec.ItemID)
	if !got.Watched || got.WatchedAt != 200 || got.Position != 100 {
		t.Fatalf("after rewatch progress = %+v", got)
	}
	missing, err := st.GetEmbyWatch("x", "y")
	if err != nil || missing != nil {
		t.Fatalf("missing = %+v %v", missing, err)
	}
}

func TestEnqueueEmbyWatchProgressCoalesces(t *testing.T) {
	st := openWatchTestStore(t)
	p := EmbyWatchPush{
		ServerKey: "s", ItemID: "m1", EntityKey: "movie:1", ItemType: "Movie",
		TMDBID: 1, Value: 10, ChangedAt: 1000,
	}
	if err := st.EnqueueEmbyWatchProgress(p, false); err != nil {
		t.Fatal(err)
	}
	due, _ := st.DueEmbyWatchPushes(1029, 10)
	if len(due) != 0 {
		t.Fatalf("throttled progress due too early: %+v", due)
	}
	due, _ = st.DueEmbyWatchPushes(1030, 10)
	if len(due) != 1 || due[0].Value != 10 {
		t.Fatalf("due = %+v", due)
	}
	p.Value = 20
	p.ChangedAt = 1010
	if err := st.EnqueueEmbyWatchProgress(p, false); err != nil {
		t.Fatal(err)
	}
	due, _ = st.DueEmbyWatchPushes(1030, 10)
	if len(due) != 1 || due[0].Value != 20 || due[0].NextRetryAt != 1030 {
		t.Fatalf("coalesced = %+v", due)
	}
	p.Value = 25
	p.ChangedAt = 1015
	if err := st.EnqueueEmbyWatchProgress(p, true); err != nil {
		t.Fatal(err)
	}
	due, _ = st.DueEmbyWatchPushes(1015, 10)
	if len(due) != 1 || due[0].Value != 25 {
		t.Fatalf("immediate = %+v", due)
	}
	// Failure backoff must not be pulled earlier by a later immediate update.
	if err := st.RetryEmbyWatchPush(due[0].ID, 1, 2000); err != nil {
		t.Fatal(err)
	}
	p.Value = 30
	p.ChangedAt = 1100
	if err := st.EnqueueEmbyWatchProgress(p, true); err != nil {
		t.Fatal(err)
	}
	due, _ = st.DueEmbyWatchPushes(1999, 10)
	if len(due) != 0 {
		t.Fatalf("backoff was overridden: %+v", due)
	}
	due, _ = st.DueEmbyWatchPushes(2000, 10)
	if len(due) != 1 || due[0].Value != 30 {
		t.Fatalf("backoff retry = %+v", due)
	}
}

func TestEnqueueEmbyWatchWatchedRemovesProgress(t *testing.T) {
	st := openWatchTestStore(t)
	p := EmbyWatchPush{
		ServerKey: "s", ItemID: "e1", EntityKey: "episode:10:1:2", ItemType: "Episode",
		TMDBID: 10, Season: 1, Episode: 2, Value: 50, ChangedAt: 1000,
	}
	if err := st.EnqueueEmbyWatchProgress(p, true); err != nil {
		t.Fatal(err)
	}
	if err := st.RetryEmbyWatchPush(1, 2, 5000); err != nil {
		t.Fatal(err)
	}
	p.ChangedAt = 1100
	if err := st.EnqueueEmbyWatchWatched(p); err != nil {
		t.Fatal(err)
	}
	due, _ := st.DueEmbyWatchPushes(1100, 10)
	if len(due) != 1 || due[0].Field != "watched" || due[0].Attempts != 0 || due[0].Value != 1 {
		t.Fatalf("watched queue = %+v", due)
	}
	if err := st.DeleteEmbyWatchProgress(p.EntityKey); err != nil {
		t.Fatal(err)
	}
	due, _ = st.DueEmbyWatchPushes(1100, 10)
	if len(due) != 1 || due[0].Field != "watched" {
		t.Fatalf("watched removed with progress: %+v", due)
	}
}

func TestClearEmbyWatchPushes(t *testing.T) {
	st := openWatchTestStore(t)
	p := EmbyWatchPush{ServerKey: "s", ItemID: "m1", EntityKey: "movie:1", ItemType: "Movie", TMDBID: 1, ChangedAt: 10}
	if err := st.EnqueueEmbyWatchProgress(p, true); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearEmbyWatchPushes(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.NextEmbyWatchPushAt(); err != nil || ok {
		t.Fatalf("next after clear: ok=%v err=%v", ok, err)
	}
}
